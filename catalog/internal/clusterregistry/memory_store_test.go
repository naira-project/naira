package clusterregistry

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newStoreWithWorkspaces(t *testing.T) *MemoryStore {
	t.Helper()
	store := NewMemoryStore()
	for _, id := range []string{"workspace-a", "workspace-b"} {
		require.NoError(t, store.CreateWorkspace(t.Context(), OwnedWorkspace{
			Workspace: Workspace{ID: id},
			Name:      id,
			Owner: Caller{
				Issuer:  "https://issuer.example.com",
				Subject: "alice",
			},
		}))
	}
	return store
}

func TestMemoryStoreCreateGetAndList(t *testing.T) {
	store := newStoreWithWorkspaces(t)
	clusters := make([]Cluster, 0, 3)
	for _, params := range []CreateParams{
		{
			Name:          "production",
			Workspace:     Workspace{ID: "workspace-a"},
			CredentialRef: "secret:production",
			Kubernetes:    KubernetesConnection{APIEndpoint: "https://production.example.com"},
		},
		{
			Name:          "development",
			Workspace:     Workspace{ID: "workspace-a"},
			CredentialRef: "secret:development",
			Kubernetes:    KubernetesConnection{APIEndpoint: "https://development.example.com"},
		},
		{
			Name:          "production",
			Workspace:     Workspace{ID: "workspace-b"},
			CredentialRef: "secret:other-production",
			Kubernetes:    KubernetesConnection{APIEndpoint: "https://other-production.example.com"},
		},
	} {
		cluster, err := NewCluster(params)
		require.NoError(t, err)
		require.NoError(t, store.CreateCluster(t.Context(), cluster))
		clusters = append(clusters, cluster)
		got, err := store.GetCluster(t.Context(), cluster.Workspace, cluster.ID)
		require.NoError(t, err)
		assert.Equal(t, cluster, got)
	}

	got, err := store.ListClusters(t.Context(), Workspace{ID: "workspace-a"})
	require.NoError(t, err)
	assert.Equal(t, []Cluster{clusters[1], clusters[0]}, got)
	got, err = store.ListClusters(t.Context(), Workspace{ID: "workspace-b"})
	require.NoError(t, err)
	assert.Equal(t, []Cluster{clusters[2]}, got)
	got, err = store.ListClusters(t.Context(), Workspace{ID: "unknown-workspace"})
	require.NoError(t, err)
	assert.Equal(t, []Cluster{}, got)

	got, err = NewMemoryStore().ListClusters(t.Context(), Workspace{ID: "workspace-a"})
	require.NoError(t, err)
	assert.Empty(t, got, "new store instances do not share state")
}

func TestMemoryStoreDeleteWorkspaceRacesWithClusterCreation(t *testing.T) {
	// Given two workspaces, race a new registration in A against deletion of A.
	store := newStoreWithWorkspaces(t)
	workspace := Workspace{ID: "workspace-a"}
	first, err := NewCluster(CreateParams{
		Name:          "development",
		Workspace:     workspace,
		CredentialRef: "secret:reader",
		Kubernetes:    KubernetesConnection{APIEndpoint: "https://target.example.com"},
	})
	require.NoError(t, err)
	require.NoError(t, store.CreateCluster(t.Context(), first))
	second := first
	second.ID = uuid.New()
	second.Name = "staging"
	other := first
	other.ID = uuid.New()
	other.Workspace = Workspace{ID: "workspace-b"}
	require.NoError(t, store.CreateCluster(t.Context(), other))

	start := make(chan struct{})
	created := make(chan error, 1)
	go func() {
		<-start
		created <- store.CreateCluster(t.Context(), second)
	}()
	close(start)
	deleted, err := store.DeleteWorkspace(t.Context(), workspace)
	require.NoError(t, err)
	// Then creation is either included in the deletion or rejected; it cannot leave an orphan.
	if err := <-created; err == nil {
		assert.ElementsMatch(t, []Cluster{first, second}, deleted)
	} else {
		require.ErrorIs(t, err, ErrWorkspaceNotFound)
		assert.Equal(t, []Cluster{first}, deleted)
	}
	_, err = store.GetWorkspace(t.Context(), workspace)
	require.ErrorIs(t, err, ErrWorkspaceNotFound)
	remaining, err := store.ListClusters(t.Context(), workspace)
	require.NoError(t, err)
	assert.Empty(t, remaining)
	require.ErrorIs(t, store.CreateCluster(t.Context(), second), ErrWorkspaceNotFound)
	got, err := store.GetCluster(t.Context(), other.Workspace, other.ID)
	require.NoError(t, err)
	assert.Equal(t, other, got)
}

func TestMemoryStoreCreateRejectsDuplicatesAndInvalidClusters(t *testing.T) {
	base, err := NewCluster(CreateParams{
		Name:          "production",
		Workspace:     Workspace{ID: "workspace-a"},
		CredentialRef: "secret:production",
		Kubernetes:    KubernetesConnection{APIEndpoint: "https://production.example.com"},
	})
	require.NoError(t, err)
	tests := []struct {
		name    string
		change  func(*Cluster)
		wantErr error
	}{
		{
			name:    "duplicate ID",
			change:  func(r *Cluster) { r.Name = "different-name" },
			wantErr: ErrAlreadyExists,
		},
		{
			name:    "duplicate ID across workspaces",
			change:  func(r *Cluster) { r.Workspace.ID = "workspace-b" },
			wantErr: ErrAlreadyExists,
		},
		{
			name:    "duplicate name within workspace",
			change:  func(r *Cluster) { r.ID = uuid.New() },
			wantErr: ErrAlreadyExists,
		},
		{
			name:    "invalid cluster",
			change:  func(r *Cluster) { r.Name = "" },
			wantErr: ErrInvalidCluster,
		},
		{
			name:    "missing workspace",
			change:  func(r *Cluster) { r.Workspace.ID = "" },
			wantErr: ErrInvalidCluster,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newStoreWithWorkspaces(t)
			require.NoError(t, store.CreateCluster(t.Context(), base))
			candidate := base
			tt.change(&candidate)
			err := store.CreateCluster(t.Context(), candidate)
			require.ErrorIs(t, err, tt.wantErr)
			got, err := store.ListClusters(t.Context(), base.Workspace)
			require.NoError(t, err)
			assert.Equal(t, []Cluster{base}, got)
		})
	}
}

func TestMemoryStoreRejectsCrossWorkspaceAccess(t *testing.T) {
	// Given a known cluster ID from workspace A, using it under workspace B is no better than guessing.
	store := newStoreWithWorkspaces(t)
	cluster, err := NewCluster(CreateParams{
		Name:          "private-name",
		Workspace:     Workspace{ID: "workspace-a"},
		CredentialRef: "private-reference",
		Kubernetes:    KubernetesConnection{APIEndpoint: "https://private-endpoint.example.com"},
	})
	require.NoError(t, err)
	require.NoError(t, store.CreateCluster(t.Context(), cluster))

	got, denied := store.GetCluster(t.Context(), Workspace{ID: "workspace-b"}, cluster.ID)
	require.ErrorIs(t, denied, ErrNotFound)
	assert.Equal(t, Cluster{}, got)
	_, missing := store.GetCluster(t.Context(), Workspace{ID: "workspace-b"}, uuid.New())
	require.ErrorIs(t, missing, ErrNotFound)
	assert.EqualError(t, denied, missing.Error())

	params := UpdateParams{
		Name:          "changed",
		CredentialRef: "replacement-reference",
		Kubernetes:    KubernetesConnection{APIEndpoint: "https://replacement.example.com"},
	}
	denied = store.RenameCluster(t.Context(), Workspace{ID: "workspace-b"}, cluster.ID, params.Name)
	require.ErrorIs(t, denied, ErrNotFound)
	missing = store.RenameCluster(t.Context(), Workspace{ID: "workspace-b"}, uuid.New(), params.Name)
	require.ErrorIs(t, missing, ErrNotFound)
	assert.EqualError(t, denied, missing.Error())
	_, denied = store.UpdateClusterConnection(t.Context(), Workspace{ID: "workspace-b"}, cluster.ID, cluster.UpdatedAt, params, nil)
	require.ErrorIs(t, denied, ErrNotFound)
	_, missing = store.UpdateClusterConnection(t.Context(), Workspace{ID: "workspace-b"}, uuid.New(), cluster.UpdatedAt, params, nil)
	require.ErrorIs(t, missing, ErrNotFound)
	assert.EqualError(t, denied, missing.Error())
	assert.NotContains(t, denied.Error(), cluster.Name)
	assert.NotContains(t, denied.Error(), cluster.CredentialRef)
	assert.NotContains(t, denied.Error(), cluster.Kubernetes.Connection.APIEndpoint)
	got, err = store.GetCluster(t.Context(), cluster.Workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, cluster, got)
}

func TestMemoryStoreRejectsInvalidWorkspace(t *testing.T) {
	store := NewMemoryStore()
	for _, workspace := range []string{"", " ", " workspace-a", "workspace-a ", "workspace\na", "workspace\ta"} {
		t.Run(fmt.Sprintf("%q", workspace), func(t *testing.T) {
			got, err := store.GetCluster(t.Context(), Workspace{ID: workspace}, uuid.New())
			require.ErrorIs(t, err, ErrInvalidWorkspace)
			assert.Equal(t, Cluster{}, got)
			list, err := store.ListClusters(t.Context(), Workspace{ID: workspace})
			require.ErrorIs(t, err, ErrInvalidWorkspace)
			assert.Nil(t, list)
			err = store.RenameCluster(t.Context(), Workspace{ID: workspace}, uuid.New(), "renamed")
			require.ErrorIs(t, err, ErrInvalidWorkspace)
			_, err = store.UpdateClusterConnection(t.Context(), Workspace{ID: workspace}, uuid.New(), time.Time{}, UpdateParams{}, nil)
			require.ErrorIs(t, err, ErrInvalidWorkspace)
		})
	}
}

func TestMemoryStoreConnectionChangesClearFailedValidation(t *testing.T) {
	// A registration that has never been verified may save new settings before probing again.
	createdAt := time.Now().UTC().Add(-time.Hour)
	validatedAt := createdAt.Add(time.Minute)
	base := Cluster{
		ID:               uuid.New(),
		Name:             "production",
		Workspace:        Workspace{ID: "workspace-a"},
		CredentialRef:    "secret:production",
		ValidationStatus: ValidationFailed,
		LastValidationAt: &validatedAt,
		LastValidation: &ValidationResult{
			Status:    ValidationFailed,
			CheckedAt: validatedAt,
			Checks:    []AccessCheck{{Name: "services", Code: "FORBIDDEN"}},
		},
		CreatedAt: createdAt,
		UpdatedAt: validatedAt,
		Kubernetes: KubernetesDetails{
			Connection: KubernetesConnection{APIEndpoint: "https://production.example.com"},
		},
	}
	tests := []struct {
		name   string
		change func(*UpdateParams)
	}{
		{
			name:   "credential reference changes",
			change: func(p *UpdateParams) { p.CredentialRef = "replacement-reference" },
		},
		{
			name:   "endpoint changes",
			change: func(p *UpdateParams) { p.Kubernetes.APIEndpoint = "https://replacement.example.com" },
		},
		{
			name:   "context changes",
			change: func(p *UpdateParams) { p.Kubernetes.Context = "another-context" },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newStoreWithWorkspaces(t)
			require.NoError(t, store.CreateCluster(t.Context(), base))
			params := UpdateParams{
				Name:          base.Name,
				CredentialRef: base.CredentialRef,
				Kubernetes:    base.Kubernetes.Connection,
			}
			tt.change(&params)
			before := time.Now().UTC()
			updated, err := store.UpdateClusterConnection(t.Context(), base.Workspace, base.ID, base.UpdatedAt, params, nil)
			require.NoError(t, err)
			after := time.Now().UTC()
			got, err := store.GetCluster(t.Context(), base.Workspace, base.ID)
			require.NoError(t, err)
			assert.WithinRange(t, got.UpdatedAt, before, after)
			want := base
			want.Name = params.Name
			want.CredentialRef = params.CredentialRef
			want.UpdatedAt = got.UpdatedAt
			want.Kubernetes.Connection = params.Kubernetes
			want.ValidationStatus = ValidationPending
			want.LastValidationAt = nil
			want.LastValidation = nil
			assert.Equal(t, want, got)
			assert.Equal(t, got, updated)
		})
	}
}

func TestMemoryStoreUpdateFailureIsAtomic(t *testing.T) {
	// Given an existing registration, a rejected edit must leave the saved state untouched.
	base, err := NewCluster(CreateParams{
		Name:          "production",
		Workspace:     Workspace{ID: "workspace-a"},
		CredentialRef: "secret:production",
		Kubernetes:    KubernetesConnection{APIEndpoint: "https://production.example.com"},
	})
	require.NoError(t, err)
	other := base
	other.ID = uuid.New()
	other.Name = "already-taken"
	for _, tt := range []struct {
		name    string
		newName string
		wantErr error
	}{
		{
			name:    "invalid metadata",
			newName: "",
			wantErr: ErrInvalidCluster,
		},
		{
			name:    "name conflict",
			newName: "already-taken",
			wantErr: ErrAlreadyExists,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := newStoreWithWorkspaces(t)
			require.NoError(t, store.CreateCluster(t.Context(), base))
			require.NoError(t, store.CreateCluster(t.Context(), other))
			_, err := store.UpdateClusterConnection(t.Context(), base.Workspace, base.ID, base.UpdatedAt, UpdateParams{
				Name:          tt.newName,
				CredentialRef: "replacement-reference",
				Kubernetes:    KubernetesConnection{APIEndpoint: "https://replacement.example.com"},
			}, nil)
			require.ErrorIs(t, err, tt.wantErr)
			got, err := store.GetCluster(t.Context(), base.Workspace, base.ID)
			require.NoError(t, err)
			assert.Equal(t, base, got)
			got, err = store.GetCluster(t.Context(), other.Workspace, other.ID)
			require.NoError(t, err)
			assert.Equal(t, other, got)
		})
	}
}

func TestMemoryStoreCopiesMutableFields(t *testing.T) {
	// Given validation data with pointers and slices, reading a registration must not expose shared state.
	store := newStoreWithWorkspaces(t)
	createdAt := time.Now().UTC().Add(-time.Hour)
	cluster := Cluster{
		ID:               uuid.New(),
		Name:             "production",
		Workspace:        Workspace{ID: "workspace-a"},
		CredentialRef:    "secret:production",
		ValidationStatus: ValidationReady,
		LastValidationAt: new(createdAt.Add(time.Minute)),
		CreatedAt:        createdAt,
		UpdatedAt:        createdAt.Add(time.Minute),
		Kubernetes: KubernetesDetails{
			Connection:    KubernetesConnection{APIEndpoint: "https://production.example.com"},
			KubeSystemUID: "installation-uid",
		},
	}
	want := cluster
	want.LastValidationAt = new(*cluster.LastValidationAt)
	require.NoError(t, store.CreateCluster(t.Context(), cluster))
	cluster.Kubernetes.KubeSystemUID = "mutated-input"
	*cluster.LastValidationAt = time.Time{}

	got, err := store.GetCluster(t.Context(), want.Workspace, want.ID)
	require.NoError(t, err)
	assert.Equal(t, want, got)
	got.Kubernetes.Connection.APIEndpoint = "https://mutated-output.example.com"
	*got.LastValidationAt = time.Time{}

	list, err := store.ListClusters(t.Context(), want.Workspace)
	require.NoError(t, err)
	require.Equal(t, []Cluster{want}, list)
	list[0].Kubernetes.KubeSystemUID = "mutated-list"
	*list[0].LastValidationAt = time.Time{}
	got, err = store.GetCluster(t.Context(), want.Workspace, want.ID)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestMemoryStoreNameUniquenessAfterRename(t *testing.T) {
	store := newStoreWithWorkspaces(t)
	cluster, err := NewCluster(CreateParams{
		Name:          "production",
		Workspace:     Workspace{ID: "workspace-a"},
		CredentialRef: "secret:production",
		Kubernetes:    KubernetesConnection{APIEndpoint: "https://production.example.com"},
	})
	require.NoError(t, err)
	require.NoError(t, store.CreateCluster(t.Context(), cluster))
	other := cluster
	other.ID = uuid.New()
	other.Workspace.ID = "workspace-b"
	other.Name = "renamed"
	require.NoError(t, store.CreateCluster(t.Context(), other))

	require.NoError(t, store.RenameCluster(t.Context(), cluster.Workspace, cluster.ID, "renamed"))

	for _, name := range []string{"production", "Renamed"} {
		candidate := cluster
		candidate.ID = uuid.New()
		candidate.Name = name
		require.NoError(t, store.CreateCluster(t.Context(), candidate))
	}
	list, err := store.ListClusters(t.Context(), cluster.Workspace)
	require.NoError(t, err)
	require.Len(t, list, 3)
	assert.Equal(t, []string{"Renamed", "production", "renamed"}, []string{list[0].Name, list[1].Name, list[2].Name})
}

func TestMemoryStoreCanceledContext(t *testing.T) {
	store := newStoreWithWorkspaces(t)
	cluster, err := NewCluster(CreateParams{
		Name:          "production",
		Workspace:     Workspace{ID: "workspace-a"},
		CredentialRef: "secret:production",
		Kubernetes:    KubernetesConnection{APIEndpoint: "https://production.example.com"},
	})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, store.CreateCluster(ctx, cluster), context.Canceled)
	list, err := store.ListClusters(t.Context(), cluster.Workspace)
	require.NoError(t, err)
	assert.Empty(t, list)
	require.NoError(t, store.CreateCluster(t.Context(), cluster))
	got, err := store.GetCluster(ctx, cluster.Workspace, cluster.ID)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, Cluster{}, got)
	list, err = store.ListClusters(ctx, cluster.Workspace)
	require.ErrorIs(t, err, context.Canceled)
	assert.Nil(t, list)
	err = store.RenameCluster(ctx, cluster.Workspace, cluster.ID, "renamed")
	require.ErrorIs(t, err, context.Canceled)
	_, err = store.UpdateClusterConnection(ctx, cluster.Workspace, cluster.ID, cluster.UpdatedAt, UpdateParams{}, nil)
	require.ErrorIs(t, err, context.Canceled)
	got, err = store.GetCluster(t.Context(), cluster.Workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, cluster, got)
}

func TestMemoryStoreConcurrentCreate(t *testing.T) {
	store := newStoreWithWorkspaces(t)
	const writers = 20
	results := make(chan error, writers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range writers {
		cluster, err := NewCluster(CreateParams{
			Name:          "production",
			Workspace:     Workspace{ID: "workspace-a"},
			CredentialRef: "secret:production",
			Kubernetes:    KubernetesConnection{APIEndpoint: "https://production.example.com"},
		})
		require.NoError(t, err)
		wg.Go(func() {
			<-start
			results <- store.CreateCluster(t.Context(), cluster)
		})
	}
	close(start)
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else {
			require.ErrorIs(t, err, ErrAlreadyExists)
		}
	}
	assert.Equal(t, 1, successes)
	list, err := store.ListClusters(t.Context(), Workspace{ID: "workspace-a"})
	require.NoError(t, err)
	assert.Len(t, list, 1)
}

func TestMemoryStoreConcurrentRenameAndRead(t *testing.T) {
	store := newStoreWithWorkspaces(t)
	const writers = 20
	results := make(chan error, writers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range writers {
		cluster, err := NewCluster(CreateParams{
			Name:          fmt.Sprintf("cluster-%02d", i),
			Workspace:     Workspace{ID: "workspace-a"},
			CredentialRef: "secret:production",
			Kubernetes:    KubernetesConnection{APIEndpoint: "https://production.example.com"},
		})
		require.NoError(t, err)
		require.NoError(t, store.CreateCluster(t.Context(), cluster))
		wg.Go(func() {
			<-start
			results <- store.RenameCluster(t.Context(), cluster.Workspace, cluster.ID, "shared-name")
			got, err := store.GetCluster(t.Context(), cluster.Workspace, cluster.ID)
			if assert.NoError(t, err) {
				got.Kubernetes.KubeSystemUID = "local-only"
			}
			list, err := store.ListClusters(t.Context(), cluster.Workspace)
			if assert.NoError(t, err) {
				for _, item := range list {
					assert.Empty(t, item.Kubernetes.KubeSystemUID)
					item.Kubernetes.KubeSystemUID = "local-only"
				}
			}
		})
	}
	close(start)
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else {
			require.ErrorIs(t, err, ErrAlreadyExists)
		}
	}
	assert.Equal(t, 1, successes)
	list, err := store.ListClusters(t.Context(), Workspace{ID: "workspace-a"})
	require.NoError(t, err)
	assert.Len(t, list, writers)
}

func TestSaveValidationRejectsInvalidState(t *testing.T) {
	store := newStoreWithWorkspaces(t)
	cluster, err := NewCluster(CreateParams{
		Name:          "production",
		Workspace:     Workspace{ID: "workspace-a"},
		CredentialRef: "approved-reference",
		Kubernetes:    KubernetesConnection{APIEndpoint: "https://cluster.example.com"},
	})
	require.NoError(t, err)
	require.NoError(t, store.CreateCluster(t.Context(), cluster))
	result := ValidationResult{Status: ValidationReady, CheckedAt: time.Now().UTC()}
	for _, tt := range []struct {
		name      string
		workspace Workspace
		id        uuid.UUID
		result    ValidationResult
		want      error
	}{
		{
			name:      "missing cluster",
			workspace: cluster.Workspace,
			id:        uuid.New(),
			result:    result,
			want:      ErrNotFound,
		},
		{
			name:      "other workspace",
			workspace: Workspace{ID: "other"},
			id:        cluster.ID,
			result:    result,
			want:      ErrNotFound,
		},
		{
			name:   "empty workspace",
			id:     cluster.ID,
			result: result,
			want:   ErrInvalidWorkspace,
		},
		{
			name:      "ready missing UID",
			workspace: cluster.Workspace,
			id:        cluster.ID,
			result:    result,
			want:      ErrInvalidCluster,
		},
		{
			name:      "pending result",
			workspace: cluster.Workspace,
			id:        cluster.ID,
			result:    ValidationResult{Status: ValidationPending},
			want:      ErrInvalidCluster,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.ErrorIs(t, store.SaveClusterValidation(t.Context(), tt.workspace, tt.id, cluster.UpdatedAt, tt.result), tt.want)
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, store.SaveClusterValidation(ctx, cluster.Workspace, cluster.ID, cluster.UpdatedAt, result), context.Canceled)
	got, err := store.GetCluster(t.Context(), cluster.Workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, cluster, got)
}

func TestMemoryStoreRenamePreservesValidation(t *testing.T) {
	// Given a validated connection, a name-only edit keeps its credentials and evidence.
	store := newStoreWithWorkspaces(t)
	cluster, err := NewCluster(CreateParams{
		Name:          "production",
		Workspace:     Workspace{ID: "workspace-a"},
		CredentialRef: "approved-reference",
		Kubernetes:    KubernetesConnection{APIEndpoint: "https://cluster.example.com"},
	})
	require.NoError(t, err)
	require.NoError(t, store.CreateCluster(t.Context(), cluster))
	result := ValidationResult{
		Status:        ValidationReady,
		CheckedAt:     time.Now().UTC(),
		KubeSystemUID: "installation-a",
		Checks: []AccessCheck{{
			Name:   "connection",
			Passed: true,
		}},
	}
	require.NoError(t, store.SaveClusterValidation(t.Context(), cluster.Workspace, cluster.ID, cluster.UpdatedAt, result))
	want, err := store.GetCluster(t.Context(), cluster.Workspace, cluster.ID)
	require.NoError(t, err)
	require.NoError(t, store.RenameCluster(t.Context(), cluster.Workspace, cluster.ID, "renamed"))
	got, err := store.GetCluster(t.Context(), cluster.Workspace, cluster.ID)
	require.NoError(t, err)
	want.Name = "renamed"
	want.UpdatedAt = got.UpdatedAt
	assert.Equal(t, want, got)

	got.LastValidation.Checks[0].Message = "changed outside store"
	*got.LastValidationAt = time.Time{}
	again, err := store.GetCluster(t.Context(), cluster.Workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, want, again)
	assert.Empty(t, result.Checks[0].Message)
}
