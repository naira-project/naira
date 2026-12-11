package clusters

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/naira-project/naira/catalog/internal/clusterregistry/connectiontest"
	"github.com/naira-project/naira/plugins/pkg/kubeaccess"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	typedcorev1 "k8s.io/client-go/kubernetes/typed/core/v1"
	clienttesting "k8s.io/client-go/testing"
)

const uploadedKubeconfig = `apiVersion: v1
kind: Config
current-context: reader
clusters:
- name: target
  cluster:
    server: https://target.example.com:6443
users:
- name: reader
  user:
    token: private-uploaded-token
contexts:
- name: reader
  context:
    cluster: target
    user: reader
`

func TestUploadedClusterLifecycle(t *testing.T) {
	// Given an owned workspace, keep registration identity separate from credential identity.
	client := fake.NewClientset()
	registry, err := newRegistry(nil, client.CoreV1(), "credentials")
	require.NoError(t, err)
	alice := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	bob := clusterregistry.Caller{Issuer: alice.Issuer, Subject: "bob"}
	owned, err := registry.Registrations.CreateWorkspace(t.Context(), alice, "Production")
	require.NoError(t, err)
	workspace := owned.Workspace
	cluster, err := registry.Uploads.CreateClusterWithKubeconfig(t.Context(), alice, workspace, "production", []byte(uploadedKubeconfig), "")
	require.NoError(t, err)
	assert.Equal(t, clusterregistry.ValidationPending, cluster.ValidationStatus)
	assert.Equal(t, "https://target.example.com:6443", cluster.Kubernetes.Connection.APIEndpoint)
	assert.Equal(t, "reader", cluster.Kubernetes.Connection.Context)

	// The registration ID identifies the catalog record; CredentialRef holds a
	// separate UUID (managed-kubeconfig:<credential-uuid>) that selects its Secret:
	//
	//   metadata:
	//     namespace: credentials
	//     name: cluster-<credential-uuid>
	//     labels:
	//       app.kubernetes.io/managed-by: naira
	//     annotations:
	//       naira.io/workspace: <workspace-uuid>
	//       naira.io/registration: <registration-uuid>
	//   type: Opaque
	//   immutable: true
	//   data:
	//     kubeconfig: <base64 of the selected-context kubeconfig>
	secrets, err := client.CoreV1().Secrets("credentials").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	require.Len(t, secrets.Items, 1)
	secret := secrets.Items[0]
	credentialID, ok := strings.CutPrefix(cluster.CredentialRef, "managed-kubeconfig:")
	require.True(t, ok, "uploaded credentials use a managed reference")
	assert.Equal(t, "cluster-"+credentialID, secret.Name)
	assert.Equal(t, "naira", secret.Labels["app.kubernetes.io/managed-by"])
	assert.Equal(t, map[string]string{
		"naira.io/workspace":    workspace.ID,
		"naira.io/registration": cluster.ID.String(),
	}, secret.Annotations)
	assert.Equal(t, corev1.SecretTypeOpaque, secret.Type)
	require.NotNil(t, secret.Immutable)
	assert.True(t, *secret.Immutable)
	assert.NotEmpty(t, secret.Data["kubeconfig"])

	// When saving a duplicate name fails, the newly written Secret must not be left behind.
	_, err = registry.Uploads.CreateClusterWithKubeconfig(t.Context(), alice, workspace, "production", []byte(uploadedKubeconfig), "")
	require.ErrorIs(t, err, clusterregistry.ErrAlreadyExists)
	secrets, err = client.CoreV1().Secrets("credentials").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	assert.Len(t, secrets.Items, 1, "failed registration cleans up its Secret")

	client.ClearActions()
	require.ErrorIs(t, registry.DeleteCluster(t.Context(), bob, workspace, cluster.ID), clusterregistry.ErrWorkspaceNotFound)
	assert.Empty(t, client.Actions(), "failed authorization must not touch Secrets")
	require.NoError(t, registry.Registrations.RenameCluster(t.Context(), alice, workspace, cluster.ID, "renamed"))
	updated, err := registry.Registrations.GetCluster(t.Context(), alice, workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, cluster.CredentialRef, updated.CredentialRef)
	registry.Uploads.probe = func(context.Context, clusterregistry.Cluster) clusterregistry.ValidationResult {
		return passedProbe("installation-a")
	}
	require.NoError(t, registry.Uploads.store.SaveClusterValidation(t.Context(), workspace, updated.ID, updated.UpdatedAt, clusterregistry.ValidationResult{
		Status:        clusterregistry.ValidationReady,
		CheckedAt:     updated.UpdatedAt,
		KubeSystemUID: "installation-a",
		Checks:        []clusterregistry.AccessCheck{{Name: "services", Passed: true}},
	}))

	// When rewriting a verified kubeconfig, the new Secret has its own validation report.
	_, err = registry.Uploads.ReplaceKubeconfig(t.Context(), alice, workspace, cluster.ID, "renamed", []byte(uploadedKubeconfig), "")
	require.NoError(t, err)
	updated, err = registry.Registrations.GetCluster(t.Context(), alice, workspace, cluster.ID)
	require.NoError(t, err)
	assert.NotEqual(t, cluster.CredentialRef, updated.CredentialRef)
	assert.Equal(t, cluster.ID, updated.ID)
	assert.Equal(t, clusterregistry.ValidationReady, updated.ValidationStatus)
	require.NotNil(t, updated.LastValidation)
	assert.Equal(t, "installation-a", updated.LastValidation.KubeSystemUID)
	assert.Equal(t, "installation-a", updated.Kubernetes.KubeSystemUID)
	secrets, err = client.CoreV1().Secrets("credentials").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	assert.Len(t, secrets.Items, 1, "replacement removes old credentials")

	// Deleting the registration also removes its active Secret.
	require.NoError(t, registry.DeleteCluster(t.Context(), alice, workspace, cluster.ID))
	secrets, err = client.CoreV1().Secrets("credentials").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	assert.Empty(t, secrets.Items)
}

func TestDeleteWorkspaceCleansOnlyItsUploadedCredentials(t *testing.T) {
	// Given uploaded and operator-managed credentials, only owned uploads belong to the deletion lifecycle.
	client := fake.NewClientset()
	registry, err := newRegistry(nil, client.CoreV1(), "credentials")
	require.NoError(t, err)
	alice := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	bob := clusterregistry.Caller{Issuer: alice.Issuer, Subject: "bob"}
	workspace := newOwnedWorkspace(t, registry.Registrations, alice)
	other := newOwnedWorkspace(t, registry.Registrations, bob)
	for _, name := range []string{"staging", "development"} {
		_, err := registry.Uploads.CreateClusterWithKubeconfig(t.Context(), alice, workspace, name, []byte(uploadedKubeconfig), "")
		require.NoError(t, err)
	}
	_, err = registry.Registrations.CreateCluster(t.Context(), alice, clusterregistry.CreateParams{
		Name:          "operator-managed",
		Workspace:     workspace,
		CredentialRef: "kubernetes-secret:operator/reader#kubeconfig",
		Kubernetes:    clusterregistry.KubernetesConnection{APIEndpoint: "https://target.example.com"},
	})
	require.NoError(t, err)
	retained, err := registry.Uploads.CreateClusterWithKubeconfig(t.Context(), bob, other, "production", []byte(uploadedKubeconfig), "")
	require.NoError(t, err)
	client.ClearActions()
	require.ErrorIs(t, registry.DeleteWorkspace(t.Context(), bob, workspace), clusterregistry.ErrWorkspaceNotFound)
	assert.Empty(t, client.Actions())
	// When the owner deletes her workspace, Bob's Secret and operator-managed Secrets are out of scope.
	require.NoError(t, registry.DeleteWorkspace(t.Context(), alice, workspace))
	for _, action := range client.Actions() {
		assert.Equal(t, "credentials", action.GetNamespace(), "operator Secrets must not be accessed")
	}
	secrets, err := client.CoreV1().Secrets("credentials").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	require.Len(t, secrets.Items, 1)
	assert.Equal(t, retained.ID.String(), secrets.Items[0].Annotations["naira.io/registration"])
}

func passedProbe(uid string) clusterregistry.ValidationResult {
	return clusterregistry.ValidationResult{
		KubeSystemUID: uid,
		Checks: []clusterregistry.AccessCheck{{
			Name:   "services",
			Passed: true,
			Code:   "OK",
		}},
	}
}

func TestRejectedRotationKeepsActiveRegistration(t *testing.T) {
	for _, tt := range []struct {
		name   string
		result clusterregistry.ValidationResult
		code   string
	}{
		{
			name: "insufficient permissions",
			result: clusterregistry.ValidationResult{
				KubeSystemUID: "installation-a",
				Checks: []clusterregistry.AccessCheck{{
					Name: "services",
					Code: "FORBIDDEN",
				}},
			},
			code: "FORBIDDEN",
		},
		{
			name:   "different installation",
			result: passedProbe("installation-b"),
			code:   "CLUSTER_CHANGED",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := fake.NewClientset()
			registry, err := newRegistry(nil, client.CoreV1(), "credentials")
			require.NoError(t, err)
			caller, before := registerVerifiedUpload(t, registry)
			registry.Uploads.probe = func(_ context.Context, candidate clusterregistry.Cluster) clusterregistry.ValidationResult {
				assert.NotEqual(t, before.CredentialRef, candidate.CredentialRef)
				stored, err := registry.Registrations.GetCluster(t.Context(), caller, before.Workspace, before.ID)
				assert.NoError(t, err)
				assert.Equal(t, before, stored, "the candidate must not be visible during the probe")
				return tt.result
			}
			_, err = registry.Uploads.ReplaceKubeconfig(t.Context(), caller, before.Workspace, before.ID, "proposed", []byte(uploadedKubeconfig), "")
			var rejected *connectiontest.RotationError
			require.ErrorAs(t, err, &rejected)
			assert.Equal(t, tt.code, rejected.Report.Checks[len(rejected.Report.Checks)-1].Code)
			assert.Empty(t, rejected.Report.KubeSystemUID)
			assertRetainedUpload(t, registry, client, caller, before)
		})
	}
}

func TestRotationDoesNotOverwriteConcurrentChanges(t *testing.T) {
	client := fake.NewClientset()
	registry, err := newRegistry(nil, client.CoreV1(), "credentials")
	require.NoError(t, err)
	caller, before := registerVerifiedUpload(t, registry)
	var renamed clusterregistry.Cluster
	registry.Uploads.probe = func(ctx context.Context, _ clusterregistry.Cluster) clusterregistry.ValidationResult {
		// A rename while the probe runs must not be blocked or lost.
		require.NoError(t, registry.Registrations.RenameCluster(ctx, caller, before.Workspace, before.ID, "concurrent"))
		var err error
		renamed, err = registry.Registrations.GetCluster(ctx, caller, before.Workspace, before.ID)
		require.NoError(t, err)
		return passedProbe("installation-a")
	}
	_, err = registry.Uploads.ReplaceKubeconfig(t.Context(), caller, before.Workspace, before.ID, "proposed", []byte(uploadedKubeconfig), "")
	require.ErrorIs(t, err, clusterregistry.ErrValidationConflict)
	require.Equal(t, before.CredentialRef, renamed.CredentialRef)
	assertRetainedUpload(t, registry, client, caller, renamed)
}

func registerVerifiedUpload(t *testing.T, registry *Registry) (clusterregistry.Caller, clusterregistry.Cluster) {
	t.Helper()
	caller := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	workspace := newOwnedWorkspace(t, registry.Registrations, caller)
	cluster, err := registry.Uploads.CreateClusterWithKubeconfig(t.Context(), caller, workspace, "production", []byte(uploadedKubeconfig), "")
	require.NoError(t, err)
	report := passedProbe("installation-a")
	report.Status, report.CheckedAt = clusterregistry.ValidationReady, time.Now().UTC()
	require.NoError(t, registry.Uploads.store.SaveClusterValidation(t.Context(), workspace, cluster.ID, cluster.UpdatedAt, report))
	stored, err := registry.Registrations.GetCluster(t.Context(), caller, workspace, cluster.ID)
	require.NoError(t, err)
	return caller, stored
}

func assertRetainedUpload(t *testing.T, registry *Registry, client *fake.Clientset, caller clusterregistry.Caller, want clusterregistry.Cluster) {
	t.Helper()
	stored, err := registry.Registrations.GetCluster(t.Context(), caller, want.Workspace, want.ID)
	require.NoError(t, err)
	assert.Equal(t, want, stored)
	secrets, err := client.CoreV1().Secrets("credentials").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	require.Len(t, secrets.Items, 1, "the rejected candidate's Secret must be removed")
	data, err := registry.Uploads.kubeconfigs.LoadKubeconfig(t.Context(), want.Workspace, want.CredentialRef)
	require.NoError(t, err, "the previously selected Secret must still exist")
	clear(data)
}

func TestUploadSecretFailureDoesNotChangeRegistration(t *testing.T) {
	// Given a working registration, failure to store its replacement must leave the old one selected.
	client := fake.NewClientset()
	registry, err := newRegistry(nil, client.CoreV1(), "credentials")
	require.NoError(t, err)
	caller := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	workspace := newOwnedWorkspace(t, registry.Registrations, caller)
	cluster, err := registry.Uploads.CreateClusterWithKubeconfig(t.Context(), caller, workspace, "production", []byte(uploadedKubeconfig), "")
	require.NoError(t, err)
	client.PrependReactor("create", "secrets", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "", fmt.Errorf("private-api-error"))
	})
	_, err = registry.Uploads.ReplaceKubeconfig(t.Context(), caller, workspace, cluster.ID, "replacement", []byte(uploadedKubeconfig), "")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "private-api-error")
	stored, err := registry.Registrations.GetCluster(t.Context(), caller, workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, cluster, stored)
}

func TestConcurrentUploadReplacementsKeepOnlySelectedCredential(t *testing.T) {
	// Given several rotations of one registration, cleanup must never remove the winning Secret.
	client := fake.NewClientset()
	registry, err := newRegistry(nil, client.CoreV1(), "credentials")
	require.NoError(t, err)
	caller := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	workspace := newOwnedWorkspace(t, registry.Registrations, caller)
	cluster, err := registry.Uploads.CreateClusterWithKubeconfig(t.Context(), caller, workspace, "production", []byte(uploadedKubeconfig), "")
	require.NoError(t, err)
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() {
			_, errs[i] = registry.Uploads.ReplaceKubeconfig(t.Context(), caller, workspace, cluster.ID, "production", []byte(uploadedKubeconfig), "")
		})
	}
	wg.Wait()
	succeeded := 0
	for _, err := range errs {
		if err == nil {
			succeeded++
			continue
		}
		require.ErrorIs(t, err, clusterregistry.ErrValidationConflict)
	}
	assert.Positive(t, succeeded)
	stored, err := registry.Registrations.GetCluster(t.Context(), caller, workspace, cluster.ID)
	require.NoError(t, err)
	secrets, err := client.CoreV1().Secrets("credentials").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	assert.Len(t, secrets.Items, 1)
	data, err := registry.Uploads.kubeconfigs.LoadKubeconfig(t.Context(), workspace, stored.CredentialRef)
	require.NoError(t, err)
	assert.Contains(t, string(data), "private-uploaded-token")
	clear(data)
}

type pausedSecretDeletion struct {
	typedcorev1.SecretInterface
	name    string
	started chan struct{}
	resume  chan struct{}
}

func (s pausedSecretDeletion) Delete(ctx context.Context, name string, opts metav1.DeleteOptions) error {
	if name == s.name {
		close(s.started)
		<-s.resume
	}
	if err := s.SecretInterface.Delete(ctx, name, opts); err != nil {
		return fmt.Errorf("delete Secret: %w", err)
	}
	return nil
}

func TestCredentialCleanupDoesNotBlockAnotherWorkspace(t *testing.T) {
	for _, operation := range []string{"replace kubeconfig", "delete cluster", "delete workspace"} {
		t.Run(operation, func(t *testing.T) {
			// Given two workspaces, pause cleanup of the first workspace's retired Secret.
			client := fake.NewClientset()
			secrets := client.CoreV1().Secrets("credentials")
			store := clusterregistry.NewMemoryStore()
			registrations := clusterregistry.NewService(store)
			caller := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
			workspace := newOwnedWorkspace(t, registrations, caller)
			other := newOwnedWorkspace(t, registrations, caller)
			uploads := NewUploadService(registrations, store, connectiontest.NewManagedKubeconfigStore(secrets), nil)
			first, err := uploads.CreateClusterWithKubeconfig(t.Context(), caller, workspace, "first", []byte(uploadedKubeconfig), "")
			require.NoError(t, err)
			second, err := uploads.CreateClusterWithKubeconfig(t.Context(), caller, other, "second", []byte(uploadedKubeconfig), "")
			require.NoError(t, err)
			credentialID, ok := strings.CutPrefix(first.CredentialRef, "managed-kubeconfig:")
			require.True(t, ok)
			pause := pausedSecretDeletion{
				SecretInterface: secrets,
				name:            "cluster-" + credentialID,
				started:         make(chan struct{}),
				resume:          make(chan struct{}),
			}
			uploads = NewUploadService(registrations, store, connectiontest.NewManagedKubeconfigStore(pause), nil)
			registry := Registry{
				Registrations: registrations,
				Uploads:       uploads,
			}
			var wg sync.WaitGroup
			var resumeOnce sync.Once
			resume := func() { resumeOnce.Do(func() { close(pause.resume) }) }
			defer func() {
				resume()
				wg.Wait()
			}()
			firstResult := make(chan error, 1)
			wg.Go(func() {
				switch operation {
				case "replace kubeconfig":
					_, err := uploads.ReplaceKubeconfig(t.Context(), caller, workspace, first.ID, first.Name, []byte(uploadedKubeconfig), "")
					firstResult <- err
				case "delete cluster":
					firstResult <- registry.DeleteCluster(t.Context(), caller, workspace, first.ID)
				case "delete workspace":
					firstResult <- registry.DeleteWorkspace(t.Context(), caller, workspace)
				}
			})
			select {
			case <-pause.started:
			case err := <-firstResult:
				t.Fatalf("operation finished before cleanup: %v", err)
			case <-time.After(5 * time.Second):
				t.Fatal("credential cleanup did not start")
			}

			// Then the other workspace can rotate and clean up its own Secret before the first cleanup resumes.
			secondResult := make(chan error, 1)
			wg.Go(func() {
				_, err := uploads.ReplaceKubeconfig(t.Context(), caller, other, second.ID, second.Name, []byte(uploadedKubeconfig), "")
				secondResult <- err
			})
			select {
			case err := <-secondResult:
				require.NoError(t, err)
			case <-time.After(5 * time.Second):
				t.Fatal("cleanup blocked credential rotation in the other workspace")
			}
			resume()
			require.NoError(t, <-firstResult)
		})
	}
}

type canceledCreateStore struct {
	clusterregistry.Store
	cancel context.CancelFunc
}

func (s canceledCreateStore) CreateCluster(context.Context, clusterregistry.Cluster) error {
	s.cancel()
	return fmt.Errorf("create canceled registration: %w", context.Canceled)
}

func TestUploadRollbackCleansSecretsAfterRequestCancellation(t *testing.T) {
	// Given cancellation after a Secret was written, rollback must outlive the request.
	client := fake.NewClientset()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	store := canceledCreateStore{Store: clusterregistry.NewMemoryStore(), cancel: cancel}
	registrations := clusterregistry.NewService(store)
	caller := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	workspace := newOwnedWorkspace(t, registrations, caller)
	service := NewUploadService(registrations, store, connectiontest.NewManagedKubeconfigStore(client.CoreV1().Secrets("credentials")), nil)
	_, err := service.CreateClusterWithKubeconfig(ctx, caller, workspace, "production", []byte(uploadedKubeconfig), "")
	require.ErrorIs(t, err, context.Canceled)
	secrets, err := client.CoreV1().Secrets("credentials").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	assert.Empty(t, secrets.Items)
}

func TestUploadsAuthorizeAndValidateBeforeWritingSecrets(t *testing.T) {
	// Given rejected callers or invalid input, none of the attempts should reach Secret storage.
	client := fake.NewClientset()
	registry, err := newRegistry(nil, client.CoreV1(), "credentials")
	require.NoError(t, err)
	caller := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	workspace := newOwnedWorkspace(t, registry.Registrations, caller)
	_, err = registry.Uploads.CreateClusterWithKubeconfig(t.Context(), clusterregistry.Caller{}, workspace, "cluster", []byte(uploadedKubeconfig), "")
	require.ErrorIs(t, err, clusterregistry.ErrUnauthenticated)
	_, err = registry.Uploads.CreateClusterWithKubeconfig(t.Context(), caller, clusterregistry.Workspace{ID: "other"}, "cluster", []byte(uploadedKubeconfig), "")
	require.ErrorIs(t, err, clusterregistry.ErrWorkspaceNotFound)
	_, err = registry.Uploads.CreateClusterWithKubeconfig(t.Context(), caller, workspace, "cluster", []byte("private-invalid-config"), "")
	require.ErrorIs(t, err, kubeaccess.ErrInvalidKubeconfig)
	assert.NotContains(t, err.Error(), "private-invalid-config")
	_, err = registry.Uploads.CreateClusterWithKubeconfig(t.Context(), caller, workspace, " ", []byte(uploadedKubeconfig), "")
	require.ErrorIs(t, err, clusterregistry.ErrInvalidCluster)
	assert.Empty(t, client.Actions())
}

func TestUploadedConnectionLoadsManagedCredentialsAndRestrictsTargetAccess(t *testing.T) {
	// Given a well-formed upload, offline acceptance must not imply that the target is allowed.
	target := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("uploaded credentials must not allow loopback target requests")
	}))
	defer target.Close()
	client := fake.NewClientset()
	registry, err := newRegistry(nil, client.CoreV1(), "credentials")
	require.NoError(t, err)
	caller := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	workspace := newOwnedWorkspace(t, registry.Registrations, caller)
	data := strings.Replace(uploadedKubeconfig, "https://target.example.com:6443", target.URL, 1)
	cluster, err := registry.Uploads.CreateClusterWithKubeconfig(t.Context(), caller, workspace, "loopback", []byte(data), "")
	require.NoError(t, err)
	result, err := registry.ConnectionTests.TestConnection(t.Context(), caller, workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, clusterregistry.ValidationFailed, result.Status)
	require.Len(t, result.Checks, 3)
	assert.Equal(t, clusterregistry.AccessCheck{
		Name:    "credential",
		Passed:  true,
		Code:    "OK",
		Message: "Approved credential loaded.",
	}, result.Checks[0])
	assert.True(t, result.Checks[1].Passed, "the uploaded configuration was parsed")
	assert.False(t, result.Checks[2].Passed, "the target network policy denies the request")
	assert.Equal(t, "TARGET_NOT_ALLOWED", result.Checks[2].Code)
	assert.Contains(t, result.Checks[2].Message, "loopback")
	stored, err := registry.Registrations.GetCluster(t.Context(), caller, workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, &result, stored.LastValidation)
}

func newOwnedWorkspace(t *testing.T, service *clusterregistry.Service, caller clusterregistry.Caller) clusterregistry.Workspace {
	t.Helper()
	workspace, err := service.CreateWorkspace(t.Context(), caller, "Production")
	require.NoError(t, err)
	return workspace.Workspace
}
