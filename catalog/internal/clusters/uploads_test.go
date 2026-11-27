package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/naira-project/naira/catalog/internal/clusterregistry/connectiontest"
	"github.com/naira-project/naira/plugins/pkg/kubeaccess"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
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

func TestUploadedClusterLifecycleAndSharedWorkspace(t *testing.T) {
	// Stored Secret (relevant fields; data.kubeconfig shown decoded, not as base64):
	//   metadata:
	//     namespace: credentials
	//     name: cluster-<credential-uuid>
	//     labels:
	//       app.kubernetes.io/managed-by: naira
	//     annotations:
	//       naira.io/workspace: test-workspace
	//       naira.io/registration: <registration-uuid>
	//   type: Opaque
	//   immutable: true
	//   data:
	//     kubeconfig: <selected-context kubeconfig>
	// Registration.ID is <registration-uuid>; CredentialRef is managed-kubeconfig:<credential-uuid>.
	// Replacement gives a new credential UUID while preserving the registration UUID.
	client := fake.NewClientset()
	registry, err := newRegistry(nil, client.CoreV1(), "credentials")
	require.NoError(t, err)
	alice := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	bob := clusterregistry.Caller{Issuer: alice.Issuer, Subject: "bob"}
	workspace := clusterregistry.Workspace{ID: clusterregistry.TestWorkspaceID}
	cluster, err := registry.Uploads.Create(t.Context(), alice, workspace, "production", []byte(uploadedKubeconfig), "")
	require.NoError(t, err)
	assert.Equal(t, clusterregistry.ValidationPending, cluster.ValidationStatus)
	assert.Equal(t, "https://target.example.com:6443", cluster.Kubernetes.Connection.APIEndpoint)
	assert.Equal(t, "reader", cluster.Kubernetes.Connection.Context)
	assert.True(t, connectiontest.IsManagedReference(cluster.CredentialRef))
	secrets, err := client.CoreV1().Secrets("credentials").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	require.Len(t, secrets.Items, 1)
	assert.Equal(t, workspace.ID, secrets.Items[0].Annotations["naira.io/workspace"])
	assert.Equal(t, cluster.ID.String(), secrets.Items[0].Annotations["naira.io/registration"])
	require.NotNil(t, secrets.Items[0].Immutable)
	assert.True(t, *secrets.Items[0].Immutable)

	_, err = registry.Uploads.Create(t.Context(), alice, workspace, "production", []byte(uploadedKubeconfig), "")
	require.ErrorIs(t, err, clusterregistry.ErrAlreadyExists)
	secrets, err = client.CoreV1().Secrets("credentials").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	assert.Len(t, secrets.Items, 1, "failed registration cleans up its Secret")

	require.NoError(t, registry.Uploads.Update(t.Context(), bob, workspace, cluster.ID, "renamed", nil, ""))
	updated, err := registry.Registrations.Get(t.Context(), alice, workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, cluster.CredentialRef, updated.CredentialRef)
	require.NoError(t, registry.Uploads.store.SaveValidation(t.Context(), workspace, updated.ID, updated.UpdatedAt, clusterregistry.ValidationResult{
		Status:        clusterregistry.ValidationReady,
		CheckedAt:     updated.UpdatedAt,
		KubeSystemUID: "installation-a",
		Checks:        []clusterregistry.AccessCheck{{Name: "services", Passed: true}},
	}))
	require.NoError(t, registry.Uploads.Update(t.Context(), bob, workspace, cluster.ID, "renamed", []byte(uploadedKubeconfig), ""))
	updated, err = registry.Registrations.Get(t.Context(), alice, workspace, cluster.ID)
	require.NoError(t, err)
	assert.NotEqual(t, cluster.CredentialRef, updated.CredentialRef)
	assert.Equal(t, cluster.ID, updated.ID)
	assert.Equal(t, clusterregistry.ValidationPending, updated.ValidationStatus)
	assert.Nil(t, updated.LastValidation)
	assert.Equal(t, "installation-a", updated.Kubernetes.KubeSystemUID)
	secrets, err = client.CoreV1().Secrets("credentials").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	assert.Len(t, secrets.Items, 1, "replacement removes old credentials")
	encoded, err := json.Marshal(updated.LastValidation)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), "private-uploaded-token")
}

func TestUploadSecretFailureDoesNotChangeRegistration(t *testing.T) {
	client := fake.NewClientset()
	registry, err := newRegistry(nil, client.CoreV1(), "credentials")
	require.NoError(t, err)
	caller := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	workspace := clusterregistry.Workspace{ID: clusterregistry.TestWorkspaceID}
	cluster, err := registry.Uploads.Create(t.Context(), caller, workspace, "production", []byte(uploadedKubeconfig), "")
	require.NoError(t, err)
	client.PrependReactor("create", "secrets", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "", fmt.Errorf("private-api-error"))
	})
	err = registry.Uploads.Update(t.Context(), caller, workspace, cluster.ID, "replacement", []byte(uploadedKubeconfig), "")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "private-api-error")
	stored, err := registry.Registrations.Get(t.Context(), caller, workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, cluster, stored)
}

func TestConcurrentUploadReplacementsKeepOnlySelectedCredential(t *testing.T) {
	client := fake.NewClientset()
	registry, err := newRegistry(nil, client.CoreV1(), "credentials")
	require.NoError(t, err)
	caller := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	workspace := clusterregistry.Workspace{ID: clusterregistry.TestWorkspaceID}
	cluster, err := registry.Uploads.Create(t.Context(), caller, workspace, "production", []byte(uploadedKubeconfig), "")
	require.NoError(t, err)
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() {
			errs[i] = registry.Uploads.Update(t.Context(), caller, workspace, cluster.ID, "production", []byte(uploadedKubeconfig), "")
		})
	}
	wg.Wait()
	for _, err := range errs {
		require.NoError(t, err)
	}
	stored, err := registry.Registrations.Get(t.Context(), caller, workspace, cluster.ID)
	require.NoError(t, err)
	secrets, err := client.CoreV1().Secrets("credentials").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	assert.Len(t, secrets.Items, 1)
	data, err := registry.Uploads.kubeconfigs.LoadKubeconfig(t.Context(), workspace, stored.CredentialRef)
	require.NoError(t, err)
	assert.Contains(t, string(data), "private-uploaded-token")
	clear(data)
}

type canceledCreateStore struct {
	clusterregistry.Store
	cancel context.CancelFunc
}

func (s canceledCreateStore) Create(context.Context, clusterregistry.Cluster) error {
	s.cancel()
	return fmt.Errorf("create canceled registration: %w", context.Canceled)
}

func TestUploadRollbackCleansSecretsAfterRequestCancellation(t *testing.T) {
	client := fake.NewClientset()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	store := canceledCreateStore{Store: clusterregistry.NewMemoryStore(), cancel: cancel}
	service := NewUploadService(clusterregistry.NewService(store), store, connectiontest.NewManagedKubeconfigStore(client.CoreV1().Secrets("credentials")))
	_, err := service.Create(ctx, clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}, clusterregistry.Workspace{ID: clusterregistry.TestWorkspaceID}, "production", []byte(uploadedKubeconfig), "")
	require.ErrorIs(t, err, context.Canceled)
	secrets, err := client.CoreV1().Secrets("credentials").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	assert.Empty(t, secrets.Items)
}

func TestUploadsAuthorizeAndValidateBeforeWritingSecrets(t *testing.T) {
	client := fake.NewClientset()
	registry, err := newRegistry(nil, client.CoreV1(), "credentials")
	require.NoError(t, err)
	caller := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	workspace := clusterregistry.Workspace{ID: clusterregistry.TestWorkspaceID}
	_, err = registry.Uploads.Create(t.Context(), clusterregistry.Caller{}, workspace, "cluster", []byte(uploadedKubeconfig), "")
	require.ErrorIs(t, err, clusterregistry.ErrUnauthenticated)
	_, err = registry.Uploads.Create(t.Context(), caller, clusterregistry.Workspace{ID: "other"}, "cluster", []byte(uploadedKubeconfig), "")
	require.ErrorIs(t, err, clusterregistry.ErrWorkspaceNotFound)
	_, err = registry.Uploads.Create(t.Context(), caller, workspace, "cluster", []byte("private-invalid-config"), "")
	require.ErrorIs(t, err, kubeaccess.ErrInvalidKubeconfig)
	assert.NotContains(t, err.Error(), "private-invalid-config")
	_, err = registry.Uploads.Create(t.Context(), caller, workspace, " ", []byte(uploadedKubeconfig), "")
	require.ErrorIs(t, err, clusterregistry.ErrInvalidCluster)
	assert.Empty(t, client.Actions())
}

func TestUploadedConnectionLoadsManagedCredentialsAndRestrictsTargetAccess(t *testing.T) {
	target := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("uploaded credentials must not allow loopback target requests")
	}))
	defer target.Close()
	client := fake.NewClientset()
	registry, err := newRegistry(nil, client.CoreV1(), "credentials")
	require.NoError(t, err)
	caller := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	workspace := clusterregistry.Workspace{ID: clusterregistry.TestWorkspaceID}
	data := strings.Replace(uploadedKubeconfig, "https://target.example.com:6443", target.URL, 1)
	cluster, err := registry.Uploads.Create(t.Context(), caller, workspace, "loopback", []byte(data), "")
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
	stored, err := registry.Registrations.Get(t.Context(), caller, workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, &result, stored.LastValidation)
}
