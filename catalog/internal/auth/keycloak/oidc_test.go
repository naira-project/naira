package keycloak

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/naira-project/naira/plugins/pkg/oidctest"
)

const testRealm = "naira"

func newTestVerifier(t *testing.T, srv *oidctest.Server) Verifier {
	t.Helper()
	v, err := NewOIDCVerifier(t.Context(), OIDCConfig{
		JWKSURL:         srv.BaseURL + "/realms/" + testRealm + "/protocol/openid-connect/certs",
		Issuer:          srv.Issuer,
		BrowserAudience: "naira-portal",
		APIAudience:     oidctest.APIAudience,
	})
	require.NoError(t, err)
	return v
}

func TestOIDCVerifier(t *testing.T) {
	srv := oidctest.New(t, testRealm)
	v := newTestVerifier(t, srv)

	tests := []struct {
		name    string
		claims  jwt.MapClaims
		wantErr string
	}{
		{name: "ID token for the portal", claims: jwt.MapClaims{"typ": TypeID, "aud": "naira-portal"}},
		{name: "access token for the API", claims: jwt.MapClaims{"typ": TypeBearer, "aud": []string{"account", oidctest.APIAudience}}},
		{name: "access token for another audience", claims: jwt.MapClaims{"typ": TypeBearer, "aud": "account"}, wantErr: "needs aud naira-catalog"},
		{name: "ID token for another client", claims: jwt.MapClaims{"typ": TypeID, "aud": "other-client"}, wantErr: "needs aud naira-portal"},
		{name: "ID token with the API audience", claims: jwt.MapClaims{"typ": TypeID, "aud": oidctest.APIAudience}, wantErr: "needs aud naira-portal"},
		{name: "refresh token", claims: jwt.MapClaims{"typ": "Refresh"}, wantErr: `typ "Refresh" is not accepted`},
		{name: "no typ", claims: jwt.MapClaims{"typ": nil}, wantErr: `typ "" is not accepted`},
		{name: "other issuer", claims: jwt.MapClaims{"iss": "http://evil/realms/naira"}, wantErr: "issued by a different provider"},
		{name: "expired", claims: jwt.MapClaims{"exp": time.Now().Add(-time.Minute).Unix()}, wantErr: "expired"},
		{name: "no sub", claims: jwt.MapClaims{"sub": nil}, wantErr: "no sub"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			claims := jwt.MapClaims{"sub": "u1"}
			for k, val := range tt.claims {
				claims[k] = val
			}

			p, err := v.Verify(t.Context(), srv.SignToken(t, claims))

			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, Principal{Subject: "u1", Username: "u1", Email: "u1@example.com"}, p)
		})
	}
}

func TestOIDCVerifierRejectsForeignKey(t *testing.T) {
	srv := oidctest.New(t, testRealm)
	v := newTestVerifier(t, srv)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	token, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": srv.Issuer, "sub": "u1", "typ": TypeBearer, "aud": oidctest.APIAudience,
		"exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString(key)
	require.NoError(t, err)

	_, err = v.Verify(t.Context(), token)
	require.Error(t, err)
}

func TestAuthMiddleware(t *testing.T) {
	srv := oidctest.New(t, testRealm)
	mw, err := NewAuthMiddleware(Config{Verifier: newTestVerifier(t, srv)})
	require.NoError(t, err)

	var got Principal
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = PrincipalFrom(r.Context())
		w.WriteHeader(http.StatusNoContent)
	}))

	tests := []struct {
		name       string
		header     string
		wantStatus int
	}{
		{name: "valid", header: "Bearer " + srv.SignAccessToken(t, "u1"), wantStatus: http.StatusNoContent},
		{name: "missing", header: "", wantStatus: http.StatusUnauthorized},
		{name: "not bearer", header: "Basic dTE6cHc=", wantStatus: http.StatusUnauthorized},
		{name: "garbage", header: "Bearer x.y.z", wantStatus: http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got = Principal{}
			req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/nodes", nil)
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			assert.Equal(t, tt.wantStatus, rec.Code)
			if tt.wantStatus == http.StatusNoContent {
				assert.Equal(t, "u1", got.Subject)
			}
		})
	}
}
