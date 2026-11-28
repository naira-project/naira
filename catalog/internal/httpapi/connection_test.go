package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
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
)

type cancelAfterRegistrationBody struct {
	*strings.Reader
	cancel context.CancelFunc
}

func (r cancelAfterRegistrationBody) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if r.Reader.Len() == 0 {
		r.cancel()
	}
	return n, err //nolint // Preserve io.EOF exactly, as required by io.Reader.
}

func TestRegistrationSurvivesClientDisconnect(t *testing.T) {
	for _, when := range []string{"after reading the body", "during the probe"} {
		t.Run(when, func(t *testing.T) {
			testRegistrationDisconnect(t, when)
		})
	}
}

func testRegistrationDisconnect(t *testing.T, when string) {
	t.Helper()
	store := clusterregistry.NewMemoryStore()
	registrations := clusterregistry.NewService(store)
	caller := clusterregistry.Caller{Issuer: testIssuer, Subject: "alice"}
	workspace, err := registrations.CreateWorkspace(t.Context(), caller, "Private workspace")
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	connectionTests := connectiontest.NewService(registrations, store, func(probeCtx context.Context, cluster clusterregistry.Cluster) clusterregistry.ValidationResult {
		// Given a probe in progress, the registration is already visible and pending.
		stored, err := store.GetCluster(probeCtx, cluster.Workspace, cluster.ID)
		assert.NoError(t, err)
		assert.Equal(t, clusterregistry.ValidationPending, stored.ValidationStatus)
		assert.Nil(t, stored.LastValidation)
		// When the client disconnects, the bounded probe and its eventual write can still finish.
		if when == "during the probe" {
			cancel()
		}
		_, bounded := probeCtx.Deadline()
		assert.True(t, bounded)
		assert.NoError(t, probeCtx.Err())
		return clusterregistry.ValidationResult{
			KubeSystemUID: "installation-a",
			Checks: []clusterregistry.AccessCheck{{
				Name:   "services",
				Passed: true,
				Code:   "OK",
			}},
		}
	})
	router, err := NewRouter(nil, nil, nil, nil, keycloak.Config{
		Client: workspaceTokenDecoder{},
		Issuer: testIssuer,
	}, &clusters.Registry{
		Registrations:   registrations,
		ConnectionTests: connectionTests,
	})
	require.NoError(t, err)
	path := "/v1/workspaces/" + workspace.ID + "/registrations"
	body := strings.NewReader(`{
		"name":"target",
		"credentialRef":"approved-reference",
		"kubernetes":{"apiEndpoint":"https://cluster.example.com"}
	}`)
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, body)
	if when == "after reading the body" {
		req.Body = io.NopCloser(cancelAfterRegistrationBody{Reader: body, cancel: cancel})
	}
	req.Header.Set("Authorization", "Bearer alice")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.ErrorIs(t, ctx.Err(), context.Canceled)

	// Then a later request still sees the saved registration and its completed validation.
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var created registrationResource
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	assert.Equal(t, clusterregistry.ValidationReady, created.ValidationStatus)
	assert.Equal(t, path+"/"+created.ID.String(), rec.Header().Get("Location"))
	stored, err := registrations.GetCluster(t.Context(), caller, workspace.Workspace, created.ID)
	require.NoError(t, err)
	assert.Equal(t, "installation-a", stored.Kubernetes.KubeSystemUID)
	assert.Equal(t, clusterregistry.ValidationReady, stored.ValidationStatus)
}

func TestManualConnectionEndpoint(t *testing.T) {
	// Given a saved registration, count probe calls to distinguish rejection from a completed check.
	store := clusterregistry.NewMemoryStore()
	caller := clusterregistry.Caller{Issuer: testIssuer, Subject: "alice"}
	report := clusterregistry.ValidationResult{
		KubeSystemUID: "installation-a",
		Checks: []clusterregistry.AccessCheck{
			{
				Name:    "services",
				Passed:  true,
				Code:    "OK",
				Message: "Services are readable.",
			},
		},
	}
	called := 0
	service := clusterregistry.NewService(store)
	workspace, err := service.CreateWorkspace(t.Context(), caller, "Private workspace")
	require.NoError(t, err)
	connectionTestService := connectiontest.NewService(service, store, func(context.Context, clusterregistry.Cluster) clusterregistry.ValidationResult {
		called++
		return report
	})
	cluster, err := service.CreateCluster(t.Context(), caller, clusterregistry.CreateParams{
		Name:          "target",
		Workspace:     workspace.Workspace,
		CredentialRef: "private-reference",
		Kubernetes:    clusterregistry.KubernetesConnection{APIEndpoint: "https://cluster.example.com"},
	})
	require.NoError(t, err)
	router, err := NewRouter(nil, nil, nil, nil, keycloak.Config{Client: workspaceTokenDecoder{}, Issuer: testIssuer}, &clusters.Registry{
		Registrations:   service,
		ConnectionTests: connectionTestService,
	})
	require.NoError(t, err)
	path := "/v1/workspaces/" + workspace.ID + "/registrations/" + cluster.ID.String() + ":test"
	request := func(token, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	assert.Equal(t, http.StatusUnauthorized, request("", path).Code)
	assert.Equal(t, http.StatusNotFound, request("alice", strings.Replace(path, workspace.ID, "other", 1)).Code)
	assert.Equal(t, http.StatusNotFound, request("bob", path).Code)
	assert.Equal(t, http.StatusNotFound, request("alice", strings.Replace(path, cluster.ID.String(), uuid.NewString(), 1)).Code)
	assert.Equal(t, 0, called)
	legacyPath := strings.TrimSuffix(path, ":test") + "/test"
	assert.Equal(t, http.StatusNotFound, request("alice", legacyPath).Code)
	assert.Equal(t, 0, called, "the removed subresource route must not invoke validation")
	// When the owner runs the probe, the action returns the report without wrapping it.
	rec := request("alice", path)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var result clusterregistry.ValidationResult
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	require.False(t, result.CheckedAt.IsZero())
	assert.JSONEq(t, fmt.Sprintf(`{
		"status": "READY",
		"checkedAt": %q,
		"kubeSystemUid": "installation-a",
		"checks": [
			{"name": "services", "passed": true, "code": "OK", "message": "Services are readable."}
		]
	}`, result.CheckedAt.Format(time.RFC3339Nano)), rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "private-reference")
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	get := httptest.NewRequest(http.MethodGet, strings.TrimSuffix(path, ":test"), nil)
	get.Header.Set("Authorization", "Bearer alice")
	saved := httptest.NewRecorder()
	router.ServeHTTP(saved, get)
	require.Equal(t, http.StatusOK, saved.Code)
	// Unlike the action response, GET nests the same report under lastValidation.
	var registration registrationResource
	require.NoError(t, json.Unmarshal(saved.Body.Bytes(), &registration))
	assert.Equal(t, clusterregistry.ValidationReady, registration.ValidationStatus)
	assert.Equal(t, &result, registration.LastValidation)
	// Then an access failure is still a completed test, not an HTTP request failure.
	report.Checks[0].Passed = false
	report.Checks[0].Code = "FORBIDDEN"
	rec = request("alice", path)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	assert.Equal(t, clusterregistry.ValidationFailed, result.Status)
	assert.Equal(t, "FORBIDDEN", result.Checks[0].Code)
}

func TestManualConnectionEndpointWithoutValidator(t *testing.T) {
	// Given a saved registration but no validator, a test request must not change its state.
	store := clusterregistry.NewMemoryStore()
	registry := clusterregistry.NewService(store)
	caller := clusterregistry.Caller{
		Issuer:  testIssuer,
		Subject: "alice",
	}
	workspace, err := registry.CreateWorkspace(t.Context(), caller, "Private workspace")
	require.NoError(t, err)
	cluster, err := registry.CreateCluster(t.Context(), caller, clusterregistry.CreateParams{
		Name:          "target",
		Workspace:     workspace.Workspace,
		CredentialRef: "private-reference",
		Kubernetes:    clusterregistry.KubernetesConnection{APIEndpoint: "https://cluster.example.com"},
	})
	require.NoError(t, err)
	router, err := NewRouter(nil, nil, nil, nil, keycloak.Config{
		Client: workspaceTokenDecoder{},
		Issuer: testIssuer,
	}, &clusters.Registry{
		Registrations:   registry,
		ConnectionTests: connectiontest.NewService(registry, store, nil),
	})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/v1/workspaces/"+workspace.ID+"/registrations/"+cluster.ID.String()+":test", nil)
	req.Header.Set("Authorization", "Bearer alice")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.JSONEq(t, `{"error":"Service Unavailable"}`, rec.Body.String())
	stored, err := store.GetCluster(t.Context(), cluster.Workspace, cluster.ID)
	require.NoError(t, err)
	assert.Equal(t, cluster, stored)
}
