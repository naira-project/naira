package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/naira-project/naira/catalog/internal/auth/keycloak"
	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type workspaceTokenDecoder struct{}

func (workspaceTokenDecoder) DecodeAccessToken(_ context.Context, token, _ string) (*jwt.Token, *jwt.MapClaims, error) {
	claims := jwt.MapClaims{"iss": testIssuer}
	switch token {
	case "alice", "bob":
		claims["sub"] = token
	case "wrong-issuer":
		claims["sub"] = "alice"
		claims["iss"] = "https://other.example"
	case "missing-subject":
		claims["preferred_username"] = "alice"
	default:
		return nil, nil, errors.New("invalid token")
	}
	return nil, &claims, nil
}

func newWorkspaceTestAPI(t *testing.T) func(token, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	router, err := NewRouter(nil, nil, nil, nil, keycloak.Config{
		Client: workspaceTokenDecoder{},
		Issuer: testIssuer,
	}, clusterregistry.NewService(clusterregistry.NewMemoryStore()))
	require.NoError(t, err)
	return func(token, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		if token != "" {
			withAuth(req, token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
}

func TestWorkspaceLifecycle(t *testing.T) {
	request := newWorkspaceTestAPI(t)
	const collection = "/v1/workspaces"
	initial := request("alice", http.MethodGet, collection, "")
	require.Equal(t, http.StatusOK, initial.Code)
	assert.Equal(t, "no-store", initial.Header().Get("Cache-Control"))
	assert.JSONEq(t, `{"workspaces":[]}`, initial.Body.String())

	created := request("alice", http.MethodPost, collection, `{"name":"Production"}`)
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	var workspace workspaceResource
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &workspace))
	require.NoError(t, uuid.Validate(workspace.ID))
	assert.JSONEq(t, `{"id":"`+workspace.ID+`","name":"Production"}`, created.Body.String())
	path := collection + "/" + workspace.ID
	assert.Equal(t, path, created.Header().Get("Location"))
	assert.Equal(t, "no-store", created.Header().Get("Cache-Control"))

	for _, url := range []string{path, path + "/"} {
		got := request("alice", http.MethodGet, url, "")
		require.Equal(t, http.StatusOK, got.Code)
		assert.JSONEq(t, created.Body.String(), got.Body.String())
		assert.Equal(t, "no-store", got.Header().Get("Cache-Control"))
	}
	list := request("alice", http.MethodGet, collection, "")
	require.Equal(t, http.StatusOK, list.Code)
	assert.JSONEq(t, `{"workspaces":[`+created.Body.String()+`]}`, list.Body.String())

	deleted := request("alice", http.MethodDelete, path, "")
	require.Equal(t, http.StatusNoContent, deleted.Code)
	assert.Empty(t, deleted.Body.String())
	assert.Equal(t, "no-store", deleted.Header().Get("Cache-Control"))
	assert.Equal(t, http.StatusNotFound, request("alice", http.MethodGet, path, "").Code)
	assert.Equal(t, http.StatusNotFound, request("alice", http.MethodDelete, path, "").Code)
	assert.JSONEq(t, `{"workspaces":[]}`, request("alice", http.MethodGet, collection, "").Body.String())
}

func TestWorkspaceAPIHidesForeignWorkspaces(t *testing.T) {
	request := newWorkspaceTestAPI(t)
	const collection = "/v1/workspaces"
	created := request("alice", http.MethodPost, collection, `{"name":"Production"}`)
	require.Equal(t, http.StatusCreated, created.Code)
	path := created.Header().Get("Location")
	require.NotEmpty(t, path)

	list := request("bob", http.MethodGet, collection, "")
	require.Equal(t, http.StatusOK, list.Code)
	assert.JSONEq(t, `{"workspaces":[]}`, list.Body.String())
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		denied := request("bob", method, path, "")
		missing := request("bob", method, collection+"/unknown", "")
		require.Equal(t, http.StatusNotFound, denied.Code)
		assert.Equal(t, denied.Code, missing.Code)
		assert.JSONEq(t, `{"error":"Not Found"}`, denied.Body.String())
		assert.Equal(t, denied.Body.String(), missing.Body.String())
		assert.Equal(t, "no-store", denied.Header().Get("Cache-Control"))
	}
	assert.Equal(t, http.StatusOK, request("alice", http.MethodGet, path, "").Code)
}

func TestWorkspaceRoutesRequireVerifiedIdentity(t *testing.T) {
	request := newWorkspaceTestAPI(t)
	for _, token := range []string{"", "invalid", "wrong-issuer", "missing-subject"} {
		for _, endpoint := range []struct{ method, path string }{
			{http.MethodGet, "/v1/workspaces"},
			{http.MethodPost, "/v1/workspaces"},
			{http.MethodGet, "/v1/workspaces/unknown"},
			{http.MethodDelete, "/v1/workspaces/unknown"},
		} {
			rec := request(token, endpoint.method, endpoint.path, "invalid JSON")
			assert.Equal(t, http.StatusUnauthorized, rec.Code, "%s %s, token %q", endpoint.method, endpoint.path, token)
		}
	}
}

func TestWorkspaceCreationRejectsInvalidRequests(t *testing.T) {
	request := newWorkspaceTestAPI(t)
	const path = "/v1/workspaces"
	for _, body := range []string{
		``, `null`, `{}`, `{"name":" "}`, `{"name":"x\ny"}`, `{"name":123}`,
		`{"name":"x","owner":"bob"}`, `{"name":"x","id":"chosen"}`,
		`{"name":"x"} {}`, `{"name":"x"} invalid`, `{"name":"x"}` + strings.Repeat(" ", 4096),
	} {
		rec := request("alice", http.MethodPost, path, body)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "body %.50q", body)
		assert.JSONEq(t, `{"error":"Bad Request"}`, rec.Body.String())
	}
	assert.JSONEq(t, `{"workspaces":[]}`, request("alice", http.MethodGet, path, "").Body.String())
}
