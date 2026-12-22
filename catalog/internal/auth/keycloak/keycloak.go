package keycloak

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

type contextKey string

const claimsKey contextKey = "claims"

type TokenDecoder interface {
	DecodeAccessToken(ctx context.Context, accessToken, realm string) (*jwt.Token, *jwt.MapClaims, error)
}

// Config holds the settings for token verification.
type Config struct {
	Client TokenDecoder
	Realm  string
	// Issuer is the trusted OIDC realm URL (e.g. https://sso.example.com/realms/naira).
	// It must match the token's iss claim exactly to reject tokens from other issuers.
	Issuer string
}

// TokenClaims holds the user identity extracted from a verified Keycloak JWT.
// Issuer (iss) and UserID (sub) identify the user together; sub is scoped to its issuer.
type TokenClaims struct {
	Issuer            string
	UserID            string
	Email             string
	PreferredUsername string
}

// ClaimsFromContext returns verified TokenClaims: Issuer and UserID are set;
// Email (email) and PreferredUsername (preferred_username) may be empty.
// If the context has no verified claims, it returns TokenClaims{}.
func ClaimsFromContext(ctx context.Context) TokenClaims {
	claims, _ := ctx.Value(claimsKey).(TokenClaims)
	return claims
}

// NewAuthMiddleware verifies the request's Bearer token with cfg.Client and
// checks its issuer against cfg.Issuer. It returns HTTP 401 on authentication
// failure and stores TokenClaims in the request context on success.
// It does not check permissions.
func NewAuthMiddleware(cfg Config) (func(http.Handler) http.Handler, error) {
	if cfg.Client == nil {
		return nil, errors.New("keycloak: Config.Client must not be nil")
	}
	if cfg.Issuer == "" {
		return nil, errors.New("keycloak: Config.Issuer must not be empty")
	}

	middleware := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" {
				writeJSONError(w, http.StatusUnauthorized, "missing authorization header")
				return
			}

			before, after, found := strings.Cut(authHeader, " ")
			if !found || !strings.EqualFold(before, "Bearer") {
				writeJSONError(w, http.StatusUnauthorized, "authorization header must be Bearer {token}")
				return
			}
			tokenString := strings.TrimSpace(after)

			_, rawClaims, err := cfg.Client.DecodeAccessToken(r.Context(), tokenString, cfg.Realm)
			if err != nil || rawClaims == nil {
				writeJSONError(w, http.StatusUnauthorized, "invalid token")
				return
			}

			if stringClaim(*rawClaims, "iss") != cfg.Issuer {
				writeJSONError(w, http.StatusUnauthorized, "invalid token")
				return
			}

			claims := parseTokenClaims(rawClaims)
			if claims.UserID == "" {
				writeJSONError(w, http.StatusUnauthorized, "invalid token")
				return
			}

			ctx := context.WithValue(r.Context(), claimsKey, claims)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}

	return middleware, nil
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

func parseTokenClaims(rawClaims *jwt.MapClaims) TokenClaims {
	claims := *rawClaims
	tc := TokenClaims{
		Issuer:            stringClaim(claims, "iss"),
		UserID:            stringClaim(claims, "sub"),
		Email:             stringClaim(claims, "email"),
		PreferredUsername: stringClaim(claims, "preferred_username"),
	}

	return tc
}

func stringClaim(claims map[string]interface{}, key string) string {
	if v, ok := claims[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}
