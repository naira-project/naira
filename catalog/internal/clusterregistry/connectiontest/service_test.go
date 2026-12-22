package connectiontest

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Only workspace lookup is allowed; other calls panic through the nil interface.
type inaccessibleStore struct{ clusterregistry.Store }

func (inaccessibleStore) GetWorkspace(context.Context, clusterregistry.Workspace) (clusterregistry.OwnedWorkspace, error) {
	return clusterregistry.OwnedWorkspace{}, clusterregistry.ErrWorkspaceNotFound
}

func TestCallerAccessIsCheckedBeforeLoadingClustersOrProbing(t *testing.T) {
	// Given a user without access to the workspace.
	// When they request a connection test.
	// Then the service rejects the request before it reads the registration.
	registry := clusterregistry.NewService(inaccessibleStore{})
	saveValidation := func(
		context.Context,
		clusterregistry.Workspace,
		uuid.UUID,
		time.Time,
		clusterregistry.ValidationResult,
	) error {
		t.Fatal("validation must not be saved without access")
		return nil
	}
	probe := func(context.Context, clusterregistry.Cluster) clusterregistry.ValidationResult {
		t.Fatal("connection test must not run without access")
		return clusterregistry.ValidationResult{}
	}
	service := NewService(registry, saveValidation, probe)
	caller := clusterregistry.Caller{
		Issuer:  "https://issuer.example.com",
		Subject: "alice",
	}
	workspace := clusterregistry.Workspace{ID: "private-workspace"}
	_, err := service.TestConnection(t.Context(), clusterregistry.Caller{}, workspace, uuid.New())
	require.ErrorIs(t, err, clusterregistry.ErrUnauthenticated)
	_, err = service.TestConnection(t.Context(), caller, clusterregistry.Workspace{ID: "other"}, uuid.New())
	require.ErrorIs(t, err, clusterregistry.ErrWorkspaceNotFound)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = service.TestConnection(ctx, caller, workspace, uuid.New())
	require.ErrorIs(t, err, context.Canceled)
}

func validationFixture(
	t *testing.T,
	probe ProbeFunc,
) (*clusterregistry.MemoryStore, *Service, clusterregistry.Caller, clusterregistry.Cluster) {
	t.Helper()
	store := clusterregistry.NewMemoryStore()
	registry := clusterregistry.NewService(store)
	service := NewService(registry, store.SaveClusterValidation, probe)
	caller := clusterregistry.Caller{
		Issuer:  "https://issuer.example.com",
		Subject: "alice",
	}
	workspace, err := registry.CreateWorkspace(t.Context(), caller, "Private workspace")
	require.NoError(t, err)
	cluster, err := clusterregistry.NewCluster(clusterregistry.CreateParams{
		Name:          "production",
		Workspace:     workspace.Workspace,
		CredentialRef: "credential-a",
		Kubernetes:    clusterregistry.KubernetesConnection{APIEndpoint: "https://cluster.example.com"},
	})
	require.NoError(t, err)
	require.NoError(t, store.CreateCluster(t.Context(), cluster))
	return store, service, caller, cluster
}

func TestConnectionResultsAndContinuity(t *testing.T) {
	// Given a registration with no saved cluster UID.
	report := clusterregistry.ValidationResult{
		KubeSystemUID: "installation-a",
		Checks: []clusterregistry.AccessCheck{{
			Name:   "connection",
			Passed: true,
			Code:   "OK",
		}},
	}
	store, service, caller, cluster := validationFixture(t, func(context.Context, clusterregistry.Cluster) clusterregistry.ValidationResult { return report })

	// When the first connection test passes, the service saves the cluster UID.
	result, err := service.TestConnection(t.Context(), caller, cluster.Workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, clusterregistry.ValidationReady, result.Status)
	got, err := store.GetCluster(t.Context(), cluster.Workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, cluster.ID, got.ID)
	assert.Equal(t, cluster.CreatedAt, got.CreatedAt)
	assert.Equal(t, "installation-a", got.Kubernetes.KubeSystemUID)
	assert.Equal(t, result, *got.LastValidation)
	assert.Equal(t, result.CheckedAt, *got.LastValidationAt)

	// Then changing either copy does not change the saved report.
	result.Checks[0].Message = "mutated outside store"
	got.LastValidation.Checks[0].Message = "mutated read"
	list, err := store.ListClusters(t.Context(), cluster.Workspace)
	require.NoError(t, err)
	assert.Empty(t, list[0].LastValidation.Checks[0].Message)
	list[0].LastValidation.Checks[0].Message = "mutated list"

	// When we cannot load the credentials, we keep the saved UID.
	report.Checks = []clusterregistry.AccessCheck{{
		Name:    "credential",
		Code:    "CREDENTIAL_UNAVAILABLE",
		Message: "Credential unavailable.",
	}}
	report.KubeSystemUID = ""
	result, err = service.TestConnection(t.Context(), caller, cluster.Workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, clusterregistry.ValidationFailed, result.Status)
	got, err = store.GetCluster(t.Context(), cluster.Workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, "installation-a", got.Kubernetes.KubeSystemUID)
	assert.Equal(t, clusterregistry.ValidationFailed, got.ValidationStatus)

	// When another cluster responds, we reject it even if all access checks pass.
	report.KubeSystemUID = "installation-b"
	report.Checks = []clusterregistry.AccessCheck{{
		Name:   "connection",
		Passed: true,
		Code:   "OK",
	}}
	result, err = service.TestConnection(t.Context(), caller, cluster.Workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, clusterregistry.ValidationFailed, result.Status)
	require.Len(t, result.Checks, 2)
	assert.Equal(t, "CLUSTER_CHANGED", result.Checks[1].Code)
	got, err = store.GetCluster(t.Context(), cluster.Workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, "installation-a", got.Kubernetes.KubeSystemUID)
	assert.Empty(t, got.LastValidation.Checks[0].Message)

	// Then the registration is READY again once the original cluster passes the check.
	report.KubeSystemUID = "installation-a"
	result, err = service.TestConnection(t.Context(), caller, cluster.Workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, clusterregistry.ValidationReady, result.Status)
}

func TestStaleProbeCannotOverwriteRegistration(t *testing.T) {
	// Given a connection test that is still running.
	started, finish := make(chan struct{}), make(chan struct{})
	store, service, caller, cluster := validationFixture(t, func(ctx context.Context, _ clusterregistry.Cluster) clusterregistry.ValidationResult {
		_, hasDeadline := ctx.Deadline()
		assert.True(t, hasDeadline)
		close(started)
		<-finish
		return clusterregistry.ValidationResult{
			KubeSystemUID: "installation-a",
			Checks: []clusterregistry.AccessCheck{{
				Name:   "connection",
				Passed: true,
			}},
		}
	})
	done := make(chan error, 1)
	go func() {
		_, err := service.TestConnection(t.Context(), caller, cluster.Workspace, cluster.ID)
		done <- err
	}()
	<-started

	// When the user renames the registration before the test finishes.
	editErr := service.registry.RenameCluster(t.Context(), caller, cluster.Workspace, cluster.ID, "changed")
	close(finish)

	// Then we keep the new name and discard the old test result.
	require.ErrorIs(t, <-done, clusterregistry.ErrValidationConflict)
	require.NoError(t, editErr)
	got, err := store.GetCluster(t.Context(), cluster.Workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, clusterregistry.ValidationPending, got.ValidationStatus)
	assert.Nil(t, got.LastValidation)
	assert.Equal(t, "changed", got.Name)
}

func TestEmptyValidationResultFailsClosed(t *testing.T) {
	// When the probe returns no checks, the service saves FAILED, not READY.
	store, service, caller, cluster := validationFixture(t, func(context.Context, clusterregistry.Cluster) clusterregistry.ValidationResult {
		return clusterregistry.ValidationResult{}
	})
	result, err := service.TestConnection(t.Context(), caller, cluster.Workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, clusterregistry.ValidationFailed, result.Status)
	require.Len(t, result.Checks, 1)
	assert.Equal(t, "NO_RESULT", result.Checks[0].Code)
	stored, err := store.GetCluster(t.Context(), cluster.Workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, result, *stored.LastValidation)
}

func TestValidationResultComplete(t *testing.T) {
	// Given the check results and cluster UID, the service sets the status itself.
	checkedAt := time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name     string
		knownUID string
		input    clusterregistry.ValidationResult
		want     clusterregistry.ValidationResult
	}{
		{
			name: "successful checks with a new fingerprint",
			input: clusterregistry.ValidationResult{
				KubeSystemUID: "installation-a",
				Checks:        []clusterregistry.AccessCheck{{Name: "connection", Passed: true}},
			},
			want: clusterregistry.ValidationResult{
				Status:        clusterregistry.ValidationReady,
				CheckedAt:     checkedAt,
				KubeSystemUID: "installation-a",
				Checks:        []clusterregistry.AccessCheck{{Name: "connection", Passed: true}},
			},
		},
		{
			name:     "matching known fingerprint",
			knownUID: "installation-a",
			input: clusterregistry.ValidationResult{
				KubeSystemUID: "installation-a",
				Checks:        []clusterregistry.AccessCheck{{Name: "connection", Passed: true}},
			},
			want: clusterregistry.ValidationResult{
				Status:        clusterregistry.ValidationReady,
				CheckedAt:     checkedAt,
				KubeSystemUID: "installation-a",
				Checks:        []clusterregistry.AccessCheck{{Name: "connection", Passed: true}},
			},
		},
		{
			name: "a failed check overrides adapter status",
			input: clusterregistry.ValidationResult{
				Status:        clusterregistry.ValidationReady,
				CheckedAt:     checkedAt.Add(-time.Hour),
				KubeSystemUID: "installation-a",
				Checks: []clusterregistry.AccessCheck{
					{Name: "connection", Passed: true},
					{Name: "services", Code: "FORBIDDEN"},
				},
			},
			want: clusterregistry.ValidationResult{
				Status:        clusterregistry.ValidationFailed,
				CheckedAt:     checkedAt,
				KubeSystemUID: "installation-a",
				Checks: []clusterregistry.AccessCheck{
					{Name: "connection", Passed: true},
					{Name: "services", Code: "FORBIDDEN"},
				},
			},
		},
		{
			name: "a missing fingerprint prevents readiness",
			input: clusterregistry.ValidationResult{
				Checks: []clusterregistry.AccessCheck{{Name: "connection", Passed: true}},
			},
			want: clusterregistry.ValidationResult{
				Status:    clusterregistry.ValidationFailed,
				CheckedAt: checkedAt,
				Checks:    []clusterregistry.AccessCheck{{Name: "connection", Passed: true}},
			},
		},
		{
			name: "no checks fail closed even with a fingerprint",
			input: clusterregistry.ValidationResult{
				KubeSystemUID: "installation-a",
			},
			want: clusterregistry.ValidationResult{
				Status:        clusterregistry.ValidationFailed,
				CheckedAt:     checkedAt,
				KubeSystemUID: "installation-a",
				Checks: []clusterregistry.AccessCheck{{
					Name:    "validation",
					Code:    "NO_RESULT",
					Message: "The validator did not return any access checks.",
				}},
			},
		},
		{
			name:     "different installation fails continuity",
			knownUID: "installation-a",
			input: clusterregistry.ValidationResult{
				KubeSystemUID: "installation-b",
				Checks:        []clusterregistry.AccessCheck{{Name: "connection", Passed: true}},
			},
			want: clusterregistry.ValidationResult{
				Status:        clusterregistry.ValidationFailed,
				CheckedAt:     checkedAt,
				KubeSystemUID: "installation-b",
				Checks: []clusterregistry.AccessCheck{
					{Name: "connection", Passed: true},
					{
						Name:    "continuity",
						Code:    "CLUSTER_CHANGED",
						Message: "The installation fingerprint differs from the registered cluster; it was not replaced.",
					},
				},
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := completeResult(tt.input, tt.knownUID, checkedAt)
			assert.Equal(t, tt.want, got)
		})
	}
}
