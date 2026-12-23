package httpapi

import (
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
)

// TestWorkspaceAPIWithSignedTokens checks workspace isolation without stubbing token verification.
// A local OIDC provider signs Alice's and Bob's access tokens (JWTs). GoCloak fetches
// the provider's public key over HTTP and verifies the signatures, just as with Keycloak.
func TestWorkspaceAPIWithSignedTokens(t *testing.T) {
	const realm = "workspaces"
	oidc := oidctest.New(t, realm)
	router, err := NewRouter(nil, nil, nil, nil, keycloak.Config{
		Client: gocloak.NewClient(oidc.BaseURL),
		Realm:  realm,
		Issuer: oidc.Issuer,
	}, clusterregistry.NewService(clusterregistry.NewMemoryStore()))
	require.NoError(t, err)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	call := func(token, method, path, body string, wantStatus int) (http.Header, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, strings.NewReader(body))
		require.NoError(t, err)
		response, err := server.Client().Do(withAuth(req, token))
		require.NoError(t, err)
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.Equal(t, wantStatus, response.StatusCode, "%s %s: %s", method, path, data)
		return response.Header, string(data)
	}

	const collection = "/v1/workspaces"
	alice := oidc.SignAccessToken(t, "alice")
	headers, created := call(alice, http.MethodPost, collection, `{"name":"Production"}`, http.StatusCreated)
	path := headers.Get("Location")
	require.NotEmpty(t, path)

	// Bob is authenticated, but Alice's workspace must look absent to him.
	bob := oidc.SignAccessToken(t, "bob")
	_, list := call(bob, http.MethodGet, collection, "", http.StatusOK)
	assert.JSONEq(t, `{"workspaces":[]}`, list)
	_, denied := call(bob, http.MethodDelete, path, "", http.StatusNotFound)
	assert.JSONEq(t, `{"error":"Not Found"}`, denied)

	// The same subject from an untrusted provider fails authentication instead.
	other := oidctest.New(t, realm)
	call(other.SignAccessToken(t, "alice"), http.MethodGet, path, "", http.StatusUnauthorized)

	_, got := call(alice, http.MethodGet, path, "", http.StatusOK)
	assert.JSONEq(t, created, got)
}
