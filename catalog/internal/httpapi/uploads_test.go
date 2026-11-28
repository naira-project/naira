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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestKubeconfigUploadAPIAndWriteOnlyCredentials(t *testing.T) {
	// Given a private workspace backed by a fake Secret store, test the HTTP contract and its side effects.
	client := fake.NewClientset()
	store := clusterregistry.NewMemoryStore()
	registrations := clusterregistry.NewService(store)
	managed := connectiontest.NewManagedKubeconfigStore(client.CoreV1().Secrets("credentials"))
	var candidateUID = "different-installation"
	initialReport := clusterregistry.ValidationResult{Checks: []clusterregistry.AccessCheck{{
		Name: "connection",
		Code: "TIMEOUT",
	}}}
	rotationProbe := func(context.Context, clusterregistry.Cluster) clusterregistry.ValidationResult {
		return clusterregistry.ValidationResult{
			KubeSystemUID: candidateUID,
			Checks: []clusterregistry.AccessCheck{{
				Name:   "services",
				Passed: true,
				Code:   "OK",
			}},
		}
	}
	registry := &clusters.Registry{
		Registrations: registrations,
		ConnectionTests: connectiontest.NewService(registrations, store, func(context.Context, clusterregistry.Cluster) clusterregistry.ValidationResult {
			return initialReport
		}),
		Uploads: clusters.NewUploadService(registrations, store, managed, rotationProbe),
	}
	router, err := NewRouter(nil, nil, nil, nil, keycloak.Config{Client: workspaceTokenDecoder{}, Issuer: testIssuer}, registry)
	require.NoError(t, err)
	owned, err := registrations.CreateWorkspace(t.Context(), clusterregistry.Caller{Issuer: testIssuer, Subject: "alice"}, "Private workspace")
	require.NoError(t, err)
	workspace := owned.Workspace
	path := "/v1/workspaces/" + workspace.ID + "/registrations"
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
	require.NotEqual(t, uuid.Nil, registration.ID)
	require.False(t, registration.CreatedAt.IsZero())
	createdAt := registration.CreatedAt.Format(time.RFC3339Nano)
	require.NotNil(t, registration.LastValidation)
	checkedAt := registration.LastValidation.CheckedAt.Format(time.RFC3339Nano)
	assert.JSONEq(t, fmt.Sprintf(`{
		"id": %q,
		"workspaceId": %q,
		"name": "uploaded",
		"kubernetes": {
			"apiEndpoint": "https://target.example.com",
			"context": "reader"
		},
		"validationStatus": "FAILED",
		"lastValidationAt": %q,
		"lastValidation": {
			"status": "FAILED",
			"checkedAt": %q,
			"checks": [{"name":"connection","passed":false,"code":"TIMEOUT","message":""}]
		},
		"createdAt": %q,
		"updatedAt": %q
	}`, registration.ID.String(), workspace.ID, checkedAt, checkedAt, createdAt, checkedAt), created.Body.String())
	assert.Equal(t, "no-store", created.Header().Get("Cache-Control"))
	url := path + "/" + registration.ID.String()
	assert.Equal(t, http.StatusOK, call("alice", http.MethodGet, url, "").Code)
	// When Bob tries to use Alice's registration, the API rejects him before touching Secrets.
	client.ClearActions()
	assert.Equal(t, http.StatusNotFound, call("bob", http.MethodPost, path, body).Code)
	assert.Equal(t, http.StatusNotFound, call("bob", http.MethodPut, url, body).Code)
	assert.Equal(t, http.StatusNotFound, call("bob", http.MethodPost, url+":test", "").Code)
	assert.Equal(t, http.StatusNotFound, call("bob", http.MethodDelete, url, "").Code)
	assert.Empty(t, client.Actions(), "foreign users must not access the credential store")
	assert.Equal(t, http.StatusNoContent, call("alice", http.MethodPut, url, `{"name":"renamed"}`).Code)
	// When an unverified registration receives working credentials, the edit
	// finishes with a fresh report without an explicit request to the test action.
	failed, err := store.GetCluster(t.Context(), workspace, registration.ID)
	require.NoError(t, err)
	require.Equal(t, clusterregistry.ValidationFailed, failed.ValidationStatus)
	initialReport = clusterregistry.ValidationResult{
		KubeSystemUID: "original-installation",
		Checks: []clusterregistry.AccessCheck{{
			Name:   "services",
			Passed: true,
			Code:   "OK",
		}},
	}
	assert.Equal(t, http.StatusNoContent, call("alice", http.MethodPut, url, strings.Replace(body, `"uploaded"`, `"renamed"`, 1)).Code)
	var recovered registrationResource
	get := call("alice", http.MethodGet, url, "")
	require.Equal(t, http.StatusOK, get.Code)
	require.NoError(t, json.Unmarshal(get.Body.Bytes(), &recovered))
	assert.Equal(t, registration.ID, recovered.ID)
	assert.Equal(t, clusterregistry.ValidationReady, recovered.ValidationStatus)
	require.NotNil(t, recovered.LastValidation)
	assert.Equal(t, "original-installation", recovered.KubeSystemUID)
	assert.Equal(t, initialReport.Checks, recovered.LastValidation.Checks)
	secrets, err := client.CoreV1().Secrets("credentials").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	assert.Len(t, secrets.Items, 1)
	assert.Equal(t, http.StatusBadRequest, call("alice", http.MethodPost, path, `{"name":"bad","kubeconfig":"private-invalid-config"}`).Code)
	assert.Equal(t, http.StatusBadRequest, call("alice", http.MethodPost, path, strings.Replace(body, `"name":"uploaded"`, `"name":"uploaded","credentialRef":"other-reference"`, 1)).Code)
	for _, tt := range []struct {
		name string
		body string
	}{
		{
			name: "context without credentials",
			body: `{"name":"invalid","kubernetes":{"context":"other"}}`,
		},
		{
			name: "upload with operator reference",
			body: `{"name":"invalid","credentialRef":"other-reference","kubeconfig":"unused"}`,
		},
		{
			name: "upload with explicit endpoint",
			body: `{"name":"invalid","kubernetes":{"apiEndpoint":"https://other.example.com"},"kubeconfig":"unused"}`,
		},
		{
			name: "operator reference without endpoint",
			body: `{"name":"invalid","credentialRef":"other-reference"}`,
		},
		{
			name: "endpoint without operator reference",
			body: `{"name":"invalid","kubernetes":{"apiEndpoint":"https://other.example.com"}}`,
		},
		{
			name: "operator connection on uploaded registration",
			body: `{"name":"invalid","credentialRef":"other-reference","kubernetes":{"apiEndpoint":"https://other.example.com"}}`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, http.StatusBadRequest, call("alice", http.MethodPut, url, tt.body).Code)
		})
	}
	assert.Equal(t, http.StatusBadRequest, call("alice", http.MethodPost, path, `{"name":"oversized","kubeconfig":"`+strings.Repeat("a", 4<<20)+`"}`).Code)
	assert.Equal(t, http.StatusBadRequest, call("alice", http.MethodPost, path, `{"name":"bad","credentialRef":"managed-kubeconfig:00000000-0000-0000-0000-000000000001","kubernetes":{"apiEndpoint":"https://target.example.com"}}`).Code)
	assert.Equal(t, http.StatusNotFound, call("alice", http.MethodPost, strings.Replace(path, workspace.ID, "other", 1), body).Code)

	assert.Equal(t, http.StatusNoContent, call("alice", http.MethodDelete, url, "").Code)
	secrets, err = client.CoreV1().Secrets("credentials").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	assert.Empty(t, secrets.Items, "deletion removes the current uploaded credential")
	created = call("alice", http.MethodPost, path, strings.Replace(body, `"uploaded"`, `"renamed"`, 1))
	require.Equal(t, http.StatusCreated, created.Code)
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &registration))
	url = path + "/" + registration.ID.String()
	before, err := store.GetCluster(t.Context(), workspace, registration.ID)
	require.NoError(t, err)
	assert.Equal(t, "renamed", before.Name)
	require.NoError(t, store.SaveClusterValidation(t.Context(), workspace, before.ID, before.UpdatedAt, clusterregistry.ValidationResult{
		Status:        clusterregistry.ValidationReady,
		CheckedAt:     before.UpdatedAt,
		KubeSystemUID: "original-installation",
		Checks:        []clusterregistry.AccessCheck{{Name: "services", Passed: true, Code: "OK"}},
	}))
	before, err = store.GetCluster(t.Context(), workspace, registration.ID)
	require.NoError(t, err)

	// When the proposed credential points to another installation, return only the safe report.
	rejected := call("alice", http.MethodPut, url, strings.Replace(body, `"uploaded"`, `"rejected"`, 1))
	require.Equal(t, http.StatusUnprocessableEntity, rejected.Code, rejected.Body.String())
	assert.Contains(t, rejected.Body.String(), "CLUSTER_CHANGED")
	assert.NotContains(t, rejected.Body.String(), candidateUID)
	unchanged, err := store.GetCluster(t.Context(), workspace, registration.ID)
	require.NoError(t, err)
	assert.Equal(t, before, unchanged)
	candidateUID = "original-installation"
	// Given a cleanup failure after commit, the response must still describe the saved change.
	client.PrependReactor("delete", "secrets", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("delete failed")
	})
	require.Equal(t, http.StatusNoContent, call("alice", http.MethodPut, url, strings.Replace(body, `"uploaded"`, `"replaced"`, 1)).Code)
	after, err := store.GetCluster(t.Context(), workspace, registration.ID)
	require.NoError(t, err)
	assert.Equal(t, "replaced", after.Name)
	assert.NotEqual(t, before.CredentialRef, after.CredentialRef)
	assert.Equal(t, clusterregistry.ValidationReady, after.ValidationStatus)
	_, err = managed.LoadKubeconfig(t.Context(), workspace, after.CredentialRef)
	require.NoError(t, err)
	secrets, err = client.CoreV1().Secrets("credentials").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	assert.Len(t, secrets.Items, 2, "cleanup failed but the replacement was committed")
	assert.Equal(t, http.StatusNoContent, call("alice", http.MethodDelete, url, "").Code)
	assert.Equal(t, http.StatusNotFound, call("alice", http.MethodGet, url, "").Code)
}
