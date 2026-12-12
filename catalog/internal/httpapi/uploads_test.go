package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naira-project/naira/catalog/internal/auth/keycloak"
	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/naira-project/naira/catalog/internal/clusterregistry/connectiontest"
	"github.com/naira-project/naira/catalog/internal/clusters"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

const uploadBody = `{"name":"uploaded","kubeconfig":"apiVersion: v1\nkind: Config\ncurrent-context: reader\nclusters:\n- name: target\n  cluster:\n    server: https://target.example.com\nusers:\n- name: reader\n  user:\n    token: private-upload-token\ncontexts:\n- name: reader\n  context:\n    cluster: target\n    user: reader\n"}`

func newUploadTestAPI(t *testing.T, registry *clusters.Registry) (string, func(string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	router, err := NewRouter(nil, nil, nil, nil, keycloak.Config{Client: workspaceTokenDecoder{}, Issuer: testIssuer}, registry)
	require.NoError(t, err)
	workspace, err := registry.Registrations.CreateWorkspace(t.Context(), clusterregistry.Caller{Issuer: testIssuer, Subject: "alice"}, "Private workspace")
	require.NoError(t, err)
	return "/v1/workspaces/" + workspace.ID + "/registrations", func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, withAuth(req, "alice"))
		return rec
	}
}

func newUploadTestRegistry(store clusterregistry.Store, client *fake.Clientset, probe connectiontest.ProbeFunc) *clusters.Registry {
	registrations := clusterregistry.NewService(store)
	managed := clusters.NewManagedKubeconfigStore(client.CoreV1().Secrets("credentials"))
	return &clusters.Registry{
		Registrations:   registrations,
		ConnectionTests: connectiontest.NewService(registrations, store, probe),
		Uploads:         clusters.NewUploadService(registrations, store, managed, probe),
	}
}

func successfulUploadCheck(uid string) clusterregistry.ValidationResult {
	return clusterregistry.ValidationResult{
		KubeSystemUID: uid,
		Checks:        []clusterregistry.AccessCheck{{Name: "services", Passed: true, Code: "OK"}},
	}
}

type registrationReadCounter struct {
	*clusterregistry.MemoryStore
	reads int
}

func (s *registrationReadCounter) GetCluster(ctx context.Context, workspace clusterregistry.Workspace, id uuid.UUID) (clusterregistry.Cluster, error) {
	s.reads++
	cluster, err := s.MemoryStore.GetCluster(ctx, workspace, id)
	if err != nil {
		return clusterregistry.Cluster{}, fmt.Errorf("get registration: %w", err)
	}
	return cluster, nil
}

func TestKubeconfigUploadReturnsFailedInitialCheckWithoutCredentials(t *testing.T) {
	// Given a valid kubeconfig for an unreachable target.
	store := &registrationReadCounter{MemoryStore: clusterregistry.NewMemoryStore()}
	registry := newUploadTestRegistry(store, fake.NewClientset(), func(_ context.Context, cluster clusterregistry.Cluster) clusterregistry.ValidationResult {
		if cluster.Name == "recovered" {
			return successfulUploadCheck("original-installation")
		}
		return clusterregistry.ValidationResult{Checks: []clusterregistry.AccessCheck{{Name: "connection", Code: "TIMEOUT"}}}
	})
	path, call := newUploadTestAPI(t, registry)

	// When the initial check times out after the upload succeeds.
	created := call(http.MethodPost, path, uploadBody)

	// Then the saved registration exposes the failure, not the credentials.
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	var registration registrationResource
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &registration))
	require.NotEqual(t, uuid.Nil, registration.ID)
	require.False(t, registration.CreatedAt.IsZero())
	require.NotNil(t, registration.LastValidation)
	assert.Equal(t, path, "/v1/workspaces/"+registration.WorkspaceID+"/registrations")
	checkedAt := registration.LastValidation.CheckedAt.Format(time.RFC3339Nano)
	assert.JSONEq(t, fmt.Sprintf(`{
		"id": %q, "workspaceId": %q, "name": "uploaded",
		"kubernetes": {"apiEndpoint":"https://target.example.com","context":"reader"},
		"validationStatus": "FAILED", "lastValidationAt": %q,
		"lastValidation": {
			"status": "FAILED", "checkedAt": %q,
			"checks": [{"name":"connection","passed":false,"code":"TIMEOUT","message":""}]
		},
		"createdAt": %q, "updatedAt": %q
	}`, registration.ID.String(), registration.WorkspaceID, checkedAt, checkedAt, registration.CreatedAt.Format(time.RFC3339Nano), checkedAt), created.Body.String())
	url := path + "/" + registration.ID.String()
	assert.Equal(t, url, created.Header().Get("Location"))
	assert.Equal(t, "no-store", created.Header().Get("Cache-Control"))
	get := call(http.MethodGet, url, "")
	require.Equal(t, http.StatusOK, get.Code)
	assert.JSONEq(t, created.Body.String(), get.Body.String())

	// When credentials are replaced before any installation has been verified.
	store.reads = 0
	require.Equal(t, http.StatusNoContent, call(http.MethodPut, url, strings.Replace(uploadBody, `"uploaded"`, `"recovered"`, 1)).Code)
	assert.Equal(t, 1, store.reads, "PUT needs the current revision, but no refresh for a 204 response")

	// Then the new check establishes the installation UID without changing the registration ID.
	get = call(http.MethodGet, url, "")
	require.Equal(t, http.StatusOK, get.Code)
	var recovered registrationResource
	require.NoError(t, json.Unmarshal(get.Body.Bytes(), &recovered))
	assert.Equal(t, registration.ID, recovered.ID)
	assert.Equal(t, clusterregistry.ValidationReady, recovered.ValidationStatus)
	assert.Equal(t, "original-installation", recovered.KubeSystemUID)
	require.NotNil(t, recovered.LastValidation)
	assert.Equal(t, successfulUploadCheck("original-installation").Checks, recovered.LastValidation.Checks)
	assert.NotContains(t, get.Body.String(), "private-upload-token")
	assert.NotContains(t, get.Body.String(), `"credentialRef"`)
}

func TestKubeconfigUploadRejectsInvalidRequests(t *testing.T) {
	path, call := newUploadTestAPI(t, newUploadTestRegistry(clusterregistry.NewMemoryStore(), fake.NewClientset(), nil))
	created := call(http.MethodPost, path, uploadBody)
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	url := created.Header().Get("Location")
	require.NotEmpty(t, url)
	for _, tt := range []struct{ name, method, body string }{
		{"create with invalid kubeconfig", http.MethodPost, `{"name":"invalid","kubeconfig":"private-invalid-config"}`},
		{"create with a credential reference", http.MethodPost, `{"name":"invalid","credentialRef":"other-reference"}`},
		{"create with an explicit endpoint", http.MethodPost, `{"name":"invalid","kubernetes":{"apiEndpoint":"https://other.example.com"},"kubeconfig":"unused"}`},
		{"create with oversized request", http.MethodPost, `{"name":"oversized","kubeconfig":"` + strings.Repeat("a", 4<<20) + `"}`},
		{"create with managed reference", http.MethodPost, `{"name":"invalid","credentialRef":"managed-kubeconfig:00000000-0000-0000-0000-000000000001","kubernetes":{"apiEndpoint":"https://target.example.com"}}`},
		{"update context without credentials", http.MethodPut, `{"name":"invalid","kubernetes":{"context":"other"}}`},
		{"replace with a credential reference", http.MethodPut, `{"name":"invalid","credentialRef":"other-reference"}`},
		{"replace with upload and explicit endpoint", http.MethodPut, `{"name":"invalid","kubernetes":{"apiEndpoint":"https://other.example.com"},"kubeconfig":"unused"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			requestPath := path
			if tt.method == http.MethodPut {
				requestPath = url
			}
			response := call(tt.method, requestPath, tt.body)
			require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
			assert.JSONEq(t, `{"error":"Bad Request"}`, response.Body.String())
		})
	}
}

func TestKubeconfigRotationReturnsSafeRejectionReport(t *testing.T) {
	// Given a registration with a trusted installation UID.
	registry := newUploadTestRegistry(clusterregistry.NewMemoryStore(), fake.NewClientset(), func(_ context.Context, cluster clusterregistry.Cluster) clusterregistry.ValidationResult {
		if cluster.Name == "rejected" {
			return successfulUploadCheck("different-installation")
		}
		return successfulUploadCheck("original-installation")
	})
	path, call := newUploadTestAPI(t, registry)
	created := call(http.MethodPost, path, uploadBody)
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	url := created.Header().Get("Location")
	require.NotEmpty(t, url)

	// When the replacement connects successfully to a different installation.
	rejected := call(http.MethodPut, url, strings.Replace(uploadBody, `"uploaded"`, `"rejected"`, 1))

	// Then explain the rejection without exposing the candidate's UID or credentials.
	require.Equal(t, http.StatusUnprocessableEntity, rejected.Code, rejected.Body.String())
	var report struct {
		Error      string                           `json:"error"`
		Validation clusterregistry.ValidationResult `json:"validation"`
	}
	require.NoError(t, json.Unmarshal(rejected.Body.Bytes(), &report))
	assert.Equal(t, "Replacement connection did not pass validation.", report.Error)
	assert.Equal(t, clusterregistry.ValidationFailed, report.Validation.Status)
	assert.Contains(t, report.Validation.Checks, clusterregistry.AccessCheck{
		Name: "continuity", Code: "CLUSTER_CHANGED",
		Message: "The installation fingerprint differs from the registered cluster; it was not replaced.",
	})
	assert.NotContains(t, rejected.Body.String(), "different-installation")
	assert.NotContains(t, rejected.Body.String(), "private-upload-token")
	assert.NotContains(t, rejected.Body.String(), `"credentialRef"`)
}

func TestKubeconfigManagementCommitsDespiteCleanupFailure(t *testing.T) {
	// Given a verified registration whose retired Secrets cannot be deleted.
	client := fake.NewClientset()
	registry := newUploadTestRegistry(clusterregistry.NewMemoryStore(), client, func(context.Context, clusterregistry.Cluster) clusterregistry.ValidationResult {
		return successfulUploadCheck("original-installation")
	})
	path, call := newUploadTestAPI(t, registry)
	created := call(http.MethodPost, path, uploadBody)
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	url := created.Header().Get("Location")
	require.NotEmpty(t, url)
	cleanupAttempts := 0
	client.PrependReactor("delete", "secrets", func(k8stesting.Action) (bool, runtime.Object, error) {
		cleanupAttempts++
		return true, nil, errors.New("delete failed")
	})

	// When rotation commits before cleanup fails.
	replaced := call(http.MethodPut, url, strings.Replace(uploadBody, `"uploaded"`, `"replaced"`, 1))

	// Then the replacement remains active and a later deletion can still commit.
	require.Equal(t, http.StatusNoContent, replaced.Code, replaced.Body.String())
	get := call(http.MethodGet, url, "")
	require.Equal(t, http.StatusOK, get.Code)
	var current registrationResource
	require.NoError(t, json.Unmarshal(get.Body.Bytes(), &current))
	assert.Equal(t, "replaced", current.Name)
	assert.Equal(t, clusterregistry.ValidationReady, current.ValidationStatus)
	assert.Equal(t, http.StatusNoContent, call(http.MethodDelete, url, "").Code)
	assert.Equal(t, http.StatusNotFound, call(http.MethodGet, url, "").Code)
	assert.Equal(t, 2, cleanupAttempts, "both writes must attempt cleanup despite returning success")
}
