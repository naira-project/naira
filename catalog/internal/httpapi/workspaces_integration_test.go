package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Nerzal/gocloak/v13"
	"github.com/naira-project/naira/catalog/internal/auth/keycloak"
	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/naira-project/naira/plugins/pkg/oidctest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/kubernetes/fake"
)

func TestWorkspaceAPIWithSignedTokens(t *testing.T) {
	// Given an empty registry and two users authenticated by the same trusted issuer.
	oidc := oidctest.New(t, "workspaces")
	router, err := NewRouter(nil, nil, nil, nil, keycloak.Config{
		Client: gocloak.NewClient(oidc.BaseURL),
		Realm:  "workspaces",
		Issuer: oidc.Issuer,
	}, newUploadTestRegistry(clusterregistry.NewMemoryStore(), fake.NewClientset(), nil))
	require.NoError(t, err)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	alice := oidc.SignAccessToken(t, "alice")
	bob := oidc.SignAccessToken(t, "bob")
	call := func(token, method, path, body string) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+token)
		response, err := server.Client().Do(req)
		require.NoError(t, err)
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		return response.StatusCode, string(data)
	}

	// When Alice first opens the workspace list, there is no default workspace.
	status, body := call(alice, http.MethodGet, "/v1/workspaces", "")
	require.Equal(t, http.StatusOK, status, body)
	assert.JSONEq(t, `{"workspaces":[]}`, body)

	// When Alice creates a workspace, she can register a cluster using its returned ID.
	status, body = call(alice, http.MethodPost, "/v1/workspaces", `{"name":"Production"}`)
	require.Equal(t, http.StatusCreated, status, body)
	var workspace workspaceResource
	require.NoError(t, json.Unmarshal([]byte(body), &workspace))
	path := "/v1/workspaces/" + workspace.ID + "/registrations"
	status, body = call(alice, http.MethodPost, path, uploadBody)
	// Then the registration succeeds without exposing the credential reference.
	require.Equal(t, http.StatusCreated, status, body)
	assert.NotContains(t, body, "private-upload-token")
	assert.NotContains(t, body, "credentialRef")

	// When Bob looks for Alice's workspace, his valid token does not grant access.
	// Then the workspace is omitted from his list and looks just like a missing one by ID.
	status, body = call(bob, http.MethodGet, path, "")
	require.Equal(t, http.StatusNotFound, status)
	assert.JSONEq(t, `{"error":"Not Found"}`, body)
	status, body = call(bob, http.MethodGet, "/v1/workspaces", "")
	require.Equal(t, http.StatusOK, status)
	assert.JSONEq(t, `{"workspaces":[]}`, body)
	status, body = call(bob, http.MethodGet, "/v1/workspaces/other/registrations", "")
	assert.Equal(t, http.StatusNotFound, status)
	assert.JSONEq(t, `{"error":"Not Found"}`, body)

	// Given another issuer claiming the same subject, its token is rejected at
	// authentication rather than treated as a signed-in user without access.
	untrustedIssuer := oidctest.New(t, "workspaces")
	status, _ = call(untrustedIssuer.SignAccessToken(t, "alice"), http.MethodGet, path, "")
	assert.Equal(t, http.StatusUnauthorized, status)
}
