package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naira-project/naira/catalog/internal/auth/keycloak"
	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/naira-project/naira/catalog/internal/clusterregistry/connectiontest"
	"github.com/naira-project/naira/catalog/internal/clusters"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestKubeconfigUploadAPIAndWriteOnlyCredentials(t *testing.T) {
	// Initial POST response, relevant fields (<registration-uuid> is generated):
	//   {
	//     "id": "<registration-uuid>",
	//     "workspaceId": "test-workspace",
	//     "name": "uploaded",
	//     "kubernetes": {"apiEndpoint": "https://target.example.com", "context": "reader"},
	//     "validationStatus": "PENDING"
	//   }
	// Timestamps are omitted here. Neither kubeconfig nor credentialRef is returned.
	// Stored Secret layout: TestUploadedClusterLifecycleAndSharedWorkspace in clusters/uploads_test.go.
	client := fake.NewClientset()
	store := clusterregistry.NewMemoryStore()
	registrations := clusterregistry.NewService(store)
	managed := connectiontest.NewManagedKubeconfigStore(client.CoreV1().Secrets("credentials"))
	tester := connectiontest.NewKubernetesTester(managed.LoadKubeconfig)
	registry := &clusters.Registry{
		Registrations:   registrations,
		ConnectionTests: connectiontest.NewService(registrations, store, tester.Test),
		Uploads:         clusters.NewUploadService(registrations, store, managed),
	}
	router, err := NewRouter(nil, nil, nil, nil, keycloak.Config{Client: workspaceTokenDecoder{}, Issuer: testIssuer}, registry)
	require.NoError(t, err)
	const path = "/v1/workspaces/test-workspace/registrations"
	const body = `{"name":"uploaded","kubeconfig":"apiVersion: v1\nkind: Config\ncurrent-context: reader\nclusters:\n- name: target\n  cluster:\n    server: https://target.example.com\nusers:\n- name: reader\n  user:\n    token: private-upload-token\ncontexts:\n- name: reader\n  context:\n    cluster: target\n    user: reader\n"}`
	call := func(token, method, url, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, url, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assert.NotContains(t, rec.Body.String(), "private-upload-token")
		assert.NotContains(t, rec.Body.String(), "credentialRef")
		return rec
	}
	assert.Equal(t, http.StatusUnauthorized, call("", http.MethodPost, path, body).Code)
	assert.Empty(t, client.Actions())
	created := call("alice", http.MethodPost, path, body)
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	var registration registrationResource
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &registration))
	assert.Equal(t, "https://target.example.com", registration.Kubernetes.APIEndpoint)
	assert.Equal(t, clusterregistry.ValidationPending, registration.ValidationStatus)
	assert.Equal(t, "no-store", created.Header().Get("Cache-Control"))
	url := path + "/" + registration.ID.String()
	assert.Equal(t, http.StatusOK, call("bob", http.MethodGet, url, "").Code)
	assert.Equal(t, http.StatusNoContent, call("bob", http.MethodPut, url, `{"name":"renamed"}`).Code)
	assert.Equal(t, http.StatusNoContent, call("bob", http.MethodPut, url, strings.Replace(body, `"uploaded"`, `"renamed"`, 1)).Code)
	secrets, err := client.CoreV1().Secrets("credentials").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	assert.Len(t, secrets.Items, 1)
	assert.Equal(t, http.StatusBadRequest, call("alice", http.MethodPost, path, `{"name":"bad","kubeconfig":"private-invalid-config"}`).Code)
	assert.Equal(t, http.StatusBadRequest, call("alice", http.MethodPost, path, strings.Replace(body, `"name":"uploaded"`, `"name":"uploaded","credentialRef":"other-reference"`, 1)).Code)
	assert.Equal(t, http.StatusBadRequest, call("alice", http.MethodPut, url, `{"name":"renamed","kubernetes":{"context":"other"}}`).Code)
	assert.Equal(t, http.StatusBadRequest, call("alice", http.MethodPost, path, `{"name":"oversized","kubeconfig":"`+strings.Repeat("a", 4<<20)+`"}`).Code)
	assert.Equal(t, http.StatusBadRequest, call("alice", http.MethodPost, path, `{"name":"bad","credentialRef":"managed-kubeconfig:00000000-0000-0000-0000-000000000001","kubernetes":{"apiEndpoint":"https://target.example.com"}}`).Code)
	assert.Equal(t, http.StatusNotFound, call("alice", http.MethodPost, strings.Replace(path, "test-workspace", "other", 1), body).Code)
}
