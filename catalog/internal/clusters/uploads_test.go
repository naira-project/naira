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

func newRotationTestRegistry(client *fake.Clientset) *Registry {
	store := clusterregistry.NewMemoryStore()
	registrations := clusterregistry.NewService(store)
	managed := NewManagedKubeconfigStore(client.CoreV1().Secrets("credentials"))
	probe := func(context.Context, clusterregistry.Cluster) clusterregistry.ValidationResult {
		return passedProbe("installation-a")
	}
	return &Registry{
		Registrations:   registrations,
		ConnectionTests: connectiontest.NewService(registrations, store.SaveClusterValidation, probe),
		Uploads:         NewUploadService(registrations, store.CreateCluster, managed, probe),
	}
}

func TestUploadedClusterLifecycle(t *testing.T) {
	// Given a private workspace owned by Alice.
	client := fake.NewClientset()
	registry := newRotationTestRegistry(client)
	alice := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	bob := clusterregistry.Caller{Issuer: alice.Issuer, Subject: "bob"}
	owned, err := registry.Registrations.CreateWorkspace(t.Context(), alice, "Production")
	require.NoError(t, err)
	workspace := owned.Workspace

	// When Alice registers a cluster with an uploaded kubeconfig.
	cluster, err := registry.Uploads.CreateCluster(t.Context(), alice, workspace, "production", []byte(uploadedKubeconfig), "")
	require.NoError(t, err)
	assert.Equal(t, clusterregistry.ValidationPending, cluster.ValidationStatus)
	assert.Equal(t, "https://target.example.com:6443", cluster.Kubernetes.Connection.APIEndpoint)
	assert.Equal(t, "reader", cluster.Kubernetes.Connection.Context)

	// Then the registration and its Secret have different IDs.
	secrets, err := client.CoreV1().Secrets("credentials").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	require.Len(t, secrets.Items, 1)
	secret := secrets.Items[0]
	credentialID, ok := strings.CutPrefix(cluster.CredentialRef, "managed-kubeconfig:")
	require.True(t, ok, "uploaded credentials use a managed reference")
	assert.NotEqual(t, cluster.ID.String(), credentialID)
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

	// When Alice reuses a name, we reject the upload and delete the new Secret.
	_, err = registry.Uploads.CreateCluster(t.Context(), alice, workspace, "production", []byte(uploadedKubeconfig), "")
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
	result, err := registry.ConnectionTests.TestConnection(t.Context(), alice, workspace, updated.ID)
	require.NoError(t, err)
	require.Equal(t, clusterregistry.ValidationReady, result.Status)

	// When Alice replaces the kubeconfig, we save a new Secret and a new report.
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
	// When Alice deletes her workspace, Bob keeps his credentials.
	client := fake.NewClientset()
	registry := newRegistry(client.CoreV1().Secrets("credentials"))
	alice := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	bob := clusterregistry.Caller{Issuer: alice.Issuer, Subject: "bob"}
	workspace := newOwnedWorkspace(t, registry.Registrations, alice)
	other := newOwnedWorkspace(t, registry.Registrations, bob)
	for _, name := range []string{"staging", "development"} {
		_, err := registry.Uploads.CreateCluster(t.Context(), alice, workspace, name, []byte(uploadedKubeconfig), "")
		require.NoError(t, err)
	}
	retained, err := registry.Uploads.CreateCluster(t.Context(), bob, other, "production", []byte(uploadedKubeconfig), "")
	require.NoError(t, err)
	client.ClearActions()
	require.ErrorIs(t, registry.DeleteWorkspace(t.Context(), bob, workspace), clusterregistry.ErrWorkspaceNotFound)
	assert.Empty(t, client.Actions())
	require.NoError(t, registry.DeleteWorkspace(t.Context(), alice, workspace))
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
			// Given working credentials, we keep using them while we check the new ones.
			client := fake.NewClientset()
			registry := newRotationTestRegistry(client)
			caller, before := registerVerifiedUpload(t, registry)
			registry.Uploads.probe = func(_ context.Context, candidate clusterregistry.Cluster) clusterregistry.ValidationResult {
				assert.NotEqual(t, before.CredentialRef, candidate.CredentialRef)
				stored, err := registry.Registrations.GetCluster(t.Context(), caller, before.Workspace, before.ID)
				assert.NoError(t, err)
				assert.Equal(t, before, stored, "the candidate must not be visible during the probe")
				return tt.result
			}

			// When the new account lacks permissions or connects to a different cluster.
			_, err := registry.Uploads.ReplaceKubeconfig(t.Context(), caller, before.Workspace, before.ID, "proposed", []byte(uploadedKubeconfig), "")

			// Then we delete only the new Secret and keep the old credentials and report.
			var rejected *connectiontest.RotationError
			require.ErrorAs(t, err, &rejected)
			assert.Equal(t, tt.code, rejected.Report.Checks[len(rejected.Report.Checks)-1].Code)
			assert.Empty(t, rejected.Report.KubeSystemUID)
			assertRetainedUpload(t, registry, client, caller, before)
		})
	}
}

func TestRotationDoesNotOverwriteConcurrentChanges(t *testing.T) {
	// Given a verified registration with working credentials.
	client := fake.NewClientset()
	registry := newRotationTestRegistry(client)
	caller, before := registerVerifiedUpload(t, registry)
	var renamed clusterregistry.Cluster
	registry.Uploads.probe = func(ctx context.Context, _ clusterregistry.Cluster) clusterregistry.ValidationResult {
		// When the user renames the registration while we check the new credentials.
		require.NoError(t, registry.Registrations.RenameCluster(ctx, caller, before.Workspace, before.ID, "concurrent"))
		var err error
		renamed, err = registry.Registrations.GetCluster(ctx, caller, before.Workspace, before.ID)
		require.NoError(t, err)
		return passedProbe("installation-a")
	}
	_, err := registry.Uploads.ReplaceKubeconfig(t.Context(), caller, before.Workspace, before.ID, "proposed", []byte(uploadedKubeconfig), "")

	// Then we keep the new name and the old credentials, even if the check passes.
	require.ErrorIs(t, err, clusterregistry.ErrValidationConflict)
	require.Equal(t, before.CredentialRef, renamed.CredentialRef)
	assertRetainedUpload(t, registry, client, caller, renamed)
}

func registerVerifiedUpload(t *testing.T, registry *Registry) (clusterregistry.Caller, clusterregistry.Cluster) {
	t.Helper()
	caller := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	workspace := newOwnedWorkspace(t, registry.Registrations, caller)
	cluster, err := registry.Uploads.CreateCluster(t.Context(), caller, workspace, "production", []byte(uploadedKubeconfig), "")
	require.NoError(t, err)
	result, err := registry.ConnectionTests.TestConnection(t.Context(), caller, workspace, cluster.ID)
	require.NoError(t, err)
	require.Equal(t, clusterregistry.ValidationReady, result.Status)
	stored, err := registry.Registrations.GetCluster(t.Context(), caller, workspace, cluster.ID)
	require.NoError(t, err)
	return caller, stored
}

func assertRetainedUpload(
	t *testing.T,
	registry *Registry,
	client *fake.Clientset,
	caller clusterregistry.Caller,
	want clusterregistry.Cluster,
) {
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
	// When we cannot save the new Secret, we keep the old credentials.
	client := fake.NewClientset()
	registry := newRegistry(client.CoreV1().Secrets("credentials"))
	caller := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	workspace := newOwnedWorkspace(t, registry.Registrations, caller)
	cluster, err := registry.Uploads.CreateCluster(t.Context(), caller, workspace, "production", []byte(uploadedKubeconfig), "")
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
	// Given one registration with a saved kubeconfig.
	client := fake.NewClientset()
	registry := newRegistry(client.CoreV1().Secrets("credentials"))
	caller := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	workspace := newOwnedWorkspace(t, registry.Registrations, caller)
	cluster, err := registry.Uploads.CreateCluster(t.Context(), caller, workspace, "production", []byte(uploadedKubeconfig), "")
	require.NoError(t, err)

	// When several requests replace the same kubeconfig at once.
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() {
			_, errs[i] = registry.Uploads.ReplaceKubeconfig(t.Context(), caller, workspace, cluster.ID, "production", []byte(uploadedKubeconfig), "")
		})
	}
	wg.Wait()

	// Then some updates may fail, but only the active Secret should remain.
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
			// Given two workspaces with separate credentials.
			client := fake.NewClientset()
			secrets := client.CoreV1().Secrets("credentials")
			store := clusterregistry.NewMemoryStore()
			registrations := clusterregistry.NewService(store)
			caller := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
			workspace := newOwnedWorkspace(t, registrations, caller)
			other := newOwnedWorkspace(t, registrations, caller)
			uploads := NewUploadService(registrations, store.CreateCluster, NewManagedKubeconfigStore(secrets), nil)
			first, err := uploads.CreateCluster(t.Context(), caller, workspace, "first", []byte(uploadedKubeconfig), "")
			require.NoError(t, err)
			second, err := uploads.CreateCluster(t.Context(), caller, other, "second", []byte(uploadedKubeconfig), "")
			require.NoError(t, err)
			credentialID, ok := strings.CutPrefix(first.CredentialRef, "managed-kubeconfig:")
			require.True(t, ok)
			pause := pausedSecretDeletion{
				SecretInterface: secrets,
				name:            "cluster-" + credentialID,
				started:         make(chan struct{}),
				resume:          make(chan struct{}),
			}
			uploads = NewUploadService(registrations, store.CreateCluster, NewManagedKubeconfigStore(pause), nil)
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

			// When we pause deletion of the old Secret in the first workspace.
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

			// Then we can still replace the credentials in the other workspace.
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

func TestUploadRollbackCleansSecretsAfterRequestCancellation(t *testing.T) {
	// Given an upload that saves the Secret first.
	client := fake.NewClientset()
	secrets := client.CoreV1().Secrets("credentials")
	registrations := clusterregistry.NewService(clusterregistry.NewMemoryStore())
	caller := clusterregistry.Caller{
		Issuer:  "https://issuer.example.com",
		Subject: "alice",
	}
	workspace := newOwnedWorkspace(t, registrations, caller)

	// When the user cancels the request while we save the registration.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	createCluster := func(ctx context.Context, _ clusterregistry.Cluster) error {
		cancel()
		return fmt.Errorf("create registration: %w", ctx.Err())
	}
	service := NewUploadService(registrations, createCluster, NewManagedKubeconfigStore(secrets), nil)
	_, err := service.CreateCluster(ctx, caller, workspace, "production", []byte(uploadedKubeconfig), "")

	// Then we still delete the new Secret.
	require.ErrorIs(t, err, context.Canceled)
	remaining, err := secrets.List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	assert.Empty(t, remaining.Items)
}

func TestUploadsAuthorizeAndValidateBeforeWritingSecrets(t *testing.T) {
	// When the user lacks access or the input is invalid, we never contact the Secret store.
	client := fake.NewClientset()
	registry := newRegistry(client.CoreV1().Secrets("credentials"))
	caller := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	workspace := newOwnedWorkspace(t, registry.Registrations, caller)
	_, err := registry.Uploads.CreateCluster(t.Context(), clusterregistry.Caller{}, workspace, "cluster", []byte(uploadedKubeconfig), "")
	require.ErrorIs(t, err, clusterregistry.ErrUnauthenticated)
	bob := clusterregistry.Caller{
		Issuer:  caller.Issuer,
		Subject: "bob",
	}
	_, err = registry.Uploads.CreateCluster(t.Context(), bob, workspace, "cluster", []byte(uploadedKubeconfig), "")
	require.ErrorIs(t, err, clusterregistry.ErrWorkspaceNotFound)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = registry.Uploads.CreateCluster(ctx, caller, workspace, "cluster", []byte(uploadedKubeconfig), "")
	require.ErrorIs(t, err, context.Canceled)
	_, err = registry.Uploads.CreateCluster(t.Context(), caller, clusterregistry.Workspace{ID: "other"}, "cluster", []byte(uploadedKubeconfig), "")
	require.ErrorIs(t, err, clusterregistry.ErrWorkspaceNotFound)
	_, err = registry.Uploads.CreateCluster(t.Context(), caller, workspace, "cluster", []byte("private-invalid-config"), "")
	require.ErrorIs(t, err, kubeaccess.ErrInvalidKubeconfig)
	assert.NotContains(t, err.Error(), "private-invalid-config")
	_, err = registry.Uploads.CreateCluster(t.Context(), caller, workspace, " ", []byte(uploadedKubeconfig), "")
	require.ErrorIs(t, err, clusterregistry.ErrInvalidCluster)
	assert.Empty(t, client.Actions())
}

func TestUploadedConnectionLoadsManagedCredentialsAndRestrictsTargetAccess(t *testing.T) {
	// Given a valid kubeconfig, the network policy can still block the connection.
	target := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("uploaded credentials must not allow loopback target requests")
	}))
	defer target.Close()
	client := fake.NewClientset()
	registry := newRegistry(client.CoreV1().Secrets("credentials"))
	caller := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	workspace := newOwnedWorkspace(t, registry.Registrations, caller)
	data := strings.Replace(uploadedKubeconfig, "https://target.example.com:6443", target.URL, 1)
	cluster, err := registry.Uploads.CreateCluster(t.Context(), caller, workspace, "loopback", []byte(data), "")
	require.NoError(t, err)
	result, err := registry.ConnectionTests.TestConnection(t.Context(), caller, workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, clusterregistry.ValidationFailed, result.Status)
	require.Len(t, result.Checks, 3)
	assert.Equal(t, clusterregistry.AccessCheck{
		Name:    "credential",
		Passed:  true,
		Code:    "OK",
		Message: "Saved kubeconfig loaded.",
	}, result.Checks[0])
	assert.True(t, result.Checks[1].Passed, "the uploaded configuration was parsed")
	assert.False(t, result.Checks[2].Passed, "the target network policy denies the request")
	assert.Equal(t, "TARGET_NOT_ALLOWED", result.Checks[2].Code)
	assert.Contains(t, result.Checks[2].Message, "loopback")
	stored, err := registry.Registrations.GetCluster(t.Context(), caller, workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, &result, stored.LastValidation)
}

func newOwnedWorkspace(
	t *testing.T,
	service *clusterregistry.Service,
	caller clusterregistry.Caller,
) clusterregistry.Workspace {
	t.Helper()
	workspace, err := service.CreateWorkspace(t.Context(), caller, "Production")
	require.NoError(t, err)
	return workspace.Workspace
}
