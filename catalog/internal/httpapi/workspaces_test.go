package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/naira-project/naira/catalog/internal/auth/keycloak"
	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/naira-project/naira/catalog/internal/clusterregistry/connectiontest"
	"github.com/naira-project/naira/catalog/internal/clusters"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type workspaceTokenDecoder struct{}

func (workspaceTokenDecoder) DecodeAccessToken(_ context.Context, token, _ string) (*jwt.Token, *jwt.MapClaims, error) {
	if token != "alice" && token != "bob" && token != "wrong-issuer" && token != "missing-subject" {
		return nil, nil, errors.New("invalid token")
	}
	claims := jwt.MapClaims{"sub": token, "iss": testIssuer}
	if token == "wrong-issuer" {
		claims["iss"] = "https://other.example"
	}
	if token == "missing-subject" {
		delete(claims, "sub")
	}
	return nil, &claims, nil
}

func TestWorkspaceRegistrationAPI(t *testing.T) {
	clusterRegistry := newTestClusterRegistry(t)
	router, err := NewRouter(nil, nil, nil, nil, keycloak.Config{
		Client: workspaceTokenDecoder{},
		Issuer: testIssuer,
	}, clusterRegistry)
	require.NoError(t, err)
	request := func(token, method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	const collection = "/v1/workspaces"
	// Given an empty registry, ownership and IDs come from the server, not the request body.
	assert.JSONEq(t, `{"workspaces":[]}`, request("alice", http.MethodGet, collection, "").Body.String())
	for _, body := range []string{`{}`, `null`, `{"name":" "}`, `{"name":"x\ny"}`, `{"name":"x","owner":"bob"}`, `{"name":"x","id":"chosen"}`} {
		assert.Equal(t, http.StatusBadRequest, request("alice", http.MethodPost, collection, body).Code)
	}
	created := request("alice", http.MethodPost, collection, `{"name":"Private workspace"}`)
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	var workspace workspaceResource
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &workspace))
	_, err = uuid.Parse(workspace.ID)
	require.NoError(t, err)
	assert.Equal(t, "Private workspace", workspace.Name)
	assert.NotContains(t, created.Body.String(), "owner")
	base := collection + "/" + workspace.ID
	assert.Equal(t, base, created.Header().Get("Location"))
	bobCreated := request("bob", http.MethodPost, collection, `{"name":"Private workspace"}`)
	require.Equal(t, http.StatusCreated, bobCreated.Code)
	assert.NotEqual(t, base, bobCreated.Header().Get("Location"))
	const createBody = `{"name":"cluster-a","credentialRef":"private-reference","kubernetes":{"apiEndpoint":"https://cluster.example.com","context":"production"}}`
	// When callers lack a valid identity, none of the management routes let them through.
	for _, token := range []string{"", "invalid", "wrong-issuer", "missing-subject"} {
		for _, attempt := range []struct {
			method string
			path   string
		}{
			{method: http.MethodGet, path: "/v1/workspaces"},
			{method: http.MethodPost, path: "/v1/workspaces"},
			{method: http.MethodGet, path: base},
			{method: http.MethodGet, path: base + "/registrations"},
			{method: http.MethodPost, path: base + "/registrations"},
			{method: http.MethodGet, path: base + "/registrations/" + uuid.NewString()},
			{method: http.MethodPut, path: base + "/registrations/" + uuid.NewString()},
			{method: http.MethodDelete, path: base + "/registrations/" + uuid.NewString()},
		} {
			assert.Equal(t, http.StatusUnauthorized, request(token, attempt.method, attempt.path, createBody).Code)
		}
	}
	// Then each authenticated caller sees only their workspace, even when the names match.
	listed := request("alice", http.MethodGet, collection, "")
	require.Equal(t, http.StatusOK, listed.Code)
	assert.JSONEq(t, `{"workspaces":[`+created.Body.String()+`]}`, listed.Body.String())
	assert.Equal(t, "no-store", listed.Header().Get("Cache-Control"))
	assert.JSONEq(t, `{"workspaces":[`+bobCreated.Body.String()+`]}`, request("bob", http.MethodGet, collection, "").Body.String())
	assert.JSONEq(t, created.Body.String(), request("alice", http.MethodGet, base, "").Body.String())
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch} {
		assert.Equal(t, http.StatusMethodNotAllowed, request("alice", method, base, `{"name":"renamed"}`).Code, method)
	}
	assert.JSONEq(t, `{"registrations":[]}`, request("alice", http.MethodGet, base+"/registrations", "").Body.String())

	// When a registration is incomplete or tries to set server-owned fields, reject it.
	for _, body := range []string{
		`{`, `null`, `{}`, createBody + ` {}`,
		`{"name":"cluster-a","credentialRef":"private-reference"}`,
		`{"name":"cluster-a","credentialRef":"private-reference","kubernetes":null}`,
		`{"name":"cluster-a","credentialRef":"private-reference","kubernetes":{}}`,
		`{"name":"` + strings.Repeat("x", 1<<20) + `"}`,
	} {
		assert.Equal(t, http.StatusBadRequest, request("alice", http.MethodPost, base+"/registrations", body).Code)
	}
	for _, field := range []string{`"kind":"kubernetes"`, `"kind":"github"`, `"workspaceId":"other"`, `"owner":"bob"`, `"id":"chosen"`, `"validationStatus":"READY"`, `"kubeSystemUid":"fake"`, `"credential":"raw-secret"`} {
		body := strings.TrimSuffix(createBody, "}") + "," + field + "}"
		assert.Equal(t, http.StatusBadRequest, request("alice", http.MethodPost, base+"/registrations", body).Code)
	}
	// Then a valid registration is saved even if its first connection test fails.
	rec := request("alice", http.MethodPost, base+"/registrations", createBody)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var registration registrationResource
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &registration))
	assert.Equal(t, workspace.ID, registration.WorkspaceID)
	assert.Equal(t, clusterregistry.ValidationFailed, registration.ValidationStatus)
	require.NotNil(t, registration.LastValidation)
	assert.Equal(t, "CREDENTIAL_UNAVAILABLE", registration.LastValidation.Checks[0].Code)
	assert.NotContains(t, rec.Body.String(), "private-reference")
	assert.NotContains(t, rec.Body.String(), "credentialRef")
	assert.NotContains(t, rec.Body.String(), `"kind"`)
	path := base + "/registrations/" + registration.ID.String()
	assert.Equal(t, path, rec.Header().Get("Location"))
	assert.Equal(t, http.StatusConflict, request("alice", http.MethodPost, base+"/registrations", createBody).Code)
	// Given Bob's own workspace, he may reuse the name but not Alice's registration ID.
	bobBase := bobCreated.Header().Get("Location")
	assert.Equal(t, http.StatusCreated, request("bob", http.MethodPost, bobBase+"/registrations", createBody).Code)
	assert.Equal(t, http.StatusNotFound, request("bob", http.MethodGet, bobBase+"/registrations/"+registration.ID.String(), "").Code)
	// When Bob targets Alice's workspace, authorization wins even over malformed input.
	for _, attempt := range []struct{ method, path string }{
		{method: http.MethodGet, path: base},
		{method: http.MethodGet, path: base + "/registrations"},
		{method: http.MethodPost, path: base + "/registrations"},
		{method: http.MethodGet, path: path},
		{method: http.MethodPut, path: path},
		{method: http.MethodDelete, path: path},
		{method: http.MethodPost, path: path + ":test"},
	} {
		denied := request("bob", attempt.method, attempt.path, "malformed JSON")
		assert.Equal(t, http.StatusNotFound, denied.Code, "%s %s", attempt.method, attempt.path)
		assert.JSONEq(t, `{"error":"Not Found"}`, denied.Body.String())
	}

	// Then a foreign workspace and an unknown one have the same public error.
	for _, other := range []string{"other-workspace", "test-workspace-extra", "TEST-WORKSPACE", uuid.NewString()} {
		otherBase := "/v1/workspaces/" + other
		for _, attempt := range []struct {
			method string
			path   string
		}{
			{method: http.MethodGet, path: otherBase},
			{method: http.MethodGet, path: otherBase + "/registrations"},
			{method: http.MethodPost, path: otherBase + "/registrations"},
			{method: http.MethodGet, path: otherBase + "/registrations/" + registration.ID.String()},
			{method: http.MethodPut, path: otherBase + "/registrations/invalid"},
		} {
			rec = request("alice", attempt.method, attempt.path, "malformed JSON")
			require.Equal(t, http.StatusNotFound, rec.Code)
			assert.JSONEq(t, `{"error":"Not Found"}`, rec.Body.String())
		}
	}
	assert.Equal(t, http.StatusNotFound, request("alice", http.MethodGet, base+"/registrations/"+uuid.NewString(), "").Code)
	assert.Equal(t, http.StatusBadRequest, request("alice", http.MethodGet, base+"/registrations/invalid", "").Code)
	// When Alice updates the registration, bad input leaves it unchanged and a valid edit keeps its identity.
	const updateBody = `{"name":"renamed","credentialRef":"replacement-reference","kubernetes":{"apiEndpoint":"https://replacement.example.com"}}`
	for _, field := range []string{`"kind":"github"`, `"workspaceId":"other"`} {
		assert.Equal(t, http.StatusBadRequest, request("alice", http.MethodPut, path, strings.TrimSuffix(updateBody, "}")+","+field+"}").Code)
	}
	for _, invalidConnection := range []string{
		`{"name":"renamed","credentialRef":"replacement-reference"}`,
		`{"name":"renamed","credentialRef":"replacement-reference","kubernetes":null}`,
		`{"name":"renamed","credentialRef":"replacement-reference","kubernetes":{}}`,
	} {
		assert.Equal(t, http.StatusBadRequest, request("alice", http.MethodPut, path, invalidConnection).Code)
		unchanged, err := clusterRegistry.Registrations.GetCluster(t.Context(), clusterregistry.Caller{Issuer: testIssuer, Subject: "alice"}, clusterregistry.Workspace{ID: workspace.ID}, registration.ID)
		require.NoError(t, err)
		assert.Equal(t, registration, registrationResponse(unchanged))
		assert.Equal(t, "private-reference", unchanged.CredentialRef)
	}
	rec = request("alice", http.MethodPut, path, updateBody)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	stored, err := clusterRegistry.Registrations.GetCluster(t.Context(), clusterregistry.Caller{Issuer: testIssuer, Subject: "alice"}, clusterregistry.Workspace{ID: workspace.ID}, registration.ID)
	require.NoError(t, err)
	assert.Equal(t, registration.ID, stored.ID)
	assert.Equal(t, workspace.ID, stored.Workspace.ID)
	assert.Equal(t, registration.CreatedAt, stored.CreatedAt)
	assert.Equal(t, "renamed", stored.Name)
	assert.Equal(t, "replacement-reference", stored.CredentialRef)
	rec = request("alice", http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "renamed")
	assert.NotContains(t, rec.Body.String(), "replacement-reference")
	// When Alice deletes only the registration, she can reuse its name in the same workspace.
	assert.Equal(t, http.StatusNoContent, request("alice", http.MethodDelete, path, "").Code)
	assert.Equal(t, http.StatusNotFound, request("alice", http.MethodGet, path, "").Code)
	assert.Equal(t, http.StatusNotFound, request("alice", http.MethodDelete, path, "").Code)
	assert.JSONEq(t, `{"registrations":[]}`, request("alice", http.MethodGet, base+"/registrations", "").Body.String())
	assert.Equal(t, http.StatusCreated, request("alice", http.MethodPost, base+"/registrations", updateBody).Code)
	assert.Equal(t, http.StatusCreated, request("alice", http.MethodPost, base+"/registrations", createBody).Code)
	// When Alice deletes the workspace itself, the whole scope disappears, but Bob's is untouched.
	assert.Equal(t, http.StatusUnauthorized, request("", http.MethodDelete, base, "").Code)
	denied := request("bob", http.MethodDelete, base, "")
	assert.Equal(t, http.StatusNotFound, denied.Code)
	assert.JSONEq(t, `{"error":"Not Found"}`, denied.Body.String())
	assert.Equal(t, http.StatusOK, request("alice", http.MethodGet, base, "").Code)
	deleted := request("alice", http.MethodDelete, base, "")
	require.Equal(t, http.StatusNoContent, deleted.Code)
	assert.Empty(t, deleted.Body.String())
	assert.Equal(t, http.StatusNotFound, request("alice", http.MethodDelete, base, "").Code)
	assert.Equal(t, http.StatusNotFound, request("alice", http.MethodGet, base+"/registrations", "").Code)
	assert.JSONEq(t, `{"workspaces":[]}`, request("alice", http.MethodGet, collection, "").Body.String())
	assert.JSONEq(t, `{"workspaces":[`+bobCreated.Body.String()+`]}`, request("bob", http.MethodGet, collection, "").Body.String())
	assert.Contains(t, request("bob", http.MethodGet, bobBase+"/registrations", "").Body.String(), "cluster-a")
}

func TestRenameRegistrationWithoutUploads(t *testing.T) {
	// Given a validated registration with uploads disabled, a rename must still be possible.
	store := clusterregistry.NewMemoryStore()
	registrations := clusterregistry.NewService(store)
	registry := &clusters.Registry{
		Registrations:   registrations,
		ConnectionTests: connectiontest.NewService(registrations, store, nil),
	}
	router, err := NewRouter(nil, nil, nil, nil, keycloak.Config{
		Client: workspaceTokenDecoder{},
		Issuer: testIssuer,
	}, registry)
	require.NoError(t, err)
	caller := clusterregistry.Caller{Issuer: testIssuer, Subject: "alice"}
	owned, err := registrations.CreateWorkspace(t.Context(), caller, "Private workspace")
	require.NoError(t, err)
	workspace := owned.Workspace
	cluster, err := registrations.CreateCluster(t.Context(), caller, clusterregistry.CreateParams{
		Workspace:     workspace,
		Name:          "original",
		CredentialRef: "operator-reference",
		Kubernetes: clusterregistry.KubernetesConnection{
			APIEndpoint: "https://cluster.example.com",
			Context:     "reader",
		},
	})
	require.NoError(t, err)
	require.NoError(t, store.SaveClusterValidation(t.Context(), workspace, cluster.ID, cluster.UpdatedAt, clusterregistry.ValidationResult{
		Status:        clusterregistry.ValidationReady,
		CheckedAt:     time.Now().UTC(),
		KubeSystemUID: "installation-a",
		Checks:        []clusterregistry.AccessCheck{{Name: "services", Passed: true}},
	}))
	want, err := store.GetCluster(t.Context(), workspace, cluster.ID)
	require.NoError(t, err)

	path := "/v1/workspaces/" + workspace.ID + "/registrations/" + cluster.ID.String()
	req := httptest.NewRequest(http.MethodPut, path, strings.NewReader(`{"name":"renamed"}`))
	req.Header.Set("Authorization", "Bearer alice")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	got, err := store.GetCluster(t.Context(), workspace, cluster.ID)
	require.NoError(t, err)
	assert.False(t, got.UpdatedAt.Before(want.UpdatedAt))
	want.Name, want.UpdatedAt = "renamed", got.UpdatedAt
	assert.Equal(t, want, got)
}

func TestWorkspaceRoutesCheckAccessBeforeParsing(t *testing.T) {
	// Given malformed input, the first error should come from the earliest boundary:
	// authentication, workspace access, then parsing within an owned workspace.
	registry := newTestClusterRegistry(t)
	owned, err := registry.Registrations.CreateWorkspace(t.Context(), clusterregistry.Caller{Issuer: testIssuer, Subject: "alice"}, "Private workspace")
	require.NoError(t, err)
	base := "/v1/workspaces/" + owned.ID
	router, err := NewRouter(nil, nil, nil, nil, keycloak.Config{
		Client: workspaceTokenDecoder{},
		Issuer: testIssuer,
	}, registry)
	require.NoError(t, err)

	for _, tt := range []struct {
		name   string
		method string
		path   string
		token  string
		want   int
	}{
		{
			name:   "workspace with trailing slash",
			method: http.MethodGet,
			path:   base + "/",
			token:  "alice",
			want:   http.StatusOK,
		},
		{
			name:   "authentication before workspace lookup",
			method: http.MethodGet,
			path:   "/v1/workspaces/unknown",
			want:   http.StatusUnauthorized,
		},
		{
			name:   "authentication before test ID parsing",
			method: http.MethodPost,
			path:   base + "/registrations/invalid:test",
			want:   http.StatusUnauthorized,
		},
		{
			name:   "workspace before create body parsing",
			method: http.MethodPost,
			path:   "/v1/workspaces/unknown/registrations",
			token:  "alice",
			want:   http.StatusNotFound,
		},
		{
			name:   "workspace before read ID parsing",
			method: http.MethodGet,
			path:   "/v1/workspaces/unknown/registrations/invalid",
			token:  "alice",
			want:   http.StatusNotFound,
		},
		{
			name:   "workspace before update parsing",
			method: http.MethodPut,
			path:   "/v1/workspaces/unknown/registrations/invalid",
			token:  "alice",
			want:   http.StatusNotFound,
		},
		{
			name:   "workspace before test ID parsing",
			method: http.MethodPost,
			path:   "/v1/workspaces/unknown/registrations/invalid:test",
			token:  "alice",
			want:   http.StatusNotFound,
		},
		{
			name:   "test parses ID after access check",
			method: http.MethodPost,
			path:   base + "/registrations/invalid:test",
			token:  "alice",
			want:   http.StatusBadRequest,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader("invalid JSON"))
			if tt.token != "" {
				req.Header.Set("Authorization", "Bearer "+tt.token)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			assert.Equal(t, tt.want, rec.Code, rec.Body.String())
			if tt.token != "" {
				assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
			}
		})
	}
}
