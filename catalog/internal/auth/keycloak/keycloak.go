package keycloak

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type contextKey string

const principalKey contextKey = "principal"

// Principal is the identity of a verified caller.
type Principal struct {
	// Subject is the token's sub claim; the identity used for authorization.
	Subject string
	// Username is preferred_username; for display only, as usernames can change.
	Username string
	Email    string
	// Groups is the groups claim, empty unless the realm maps it.
	Groups []string
}

// Verifier turns a raw bearer token into a Principal.
type Verifier interface {
	Verify(ctx context.Context, rawToken string) (Principal, error)
}

// Config holds what NewAuthMiddleware needs to authenticate requests.
type Config struct {
	Verifier Verifier
}

// NewAuthMiddleware returns an HTTP middleware that authenticates the Bearer
// token of each request with cfg.Verifier, rejecting the request with 401 if
// the header is missing or the token does not verify. On success it stores
// the Principal on the request context; see PrincipalFrom.
func NewAuthMiddleware(cfg Config) (func(http.Handler) http.Handler, error) {
	if cfg.Verifier == nil {
		return nil, errors.New("keycloak: Config.Verifier must not be nil")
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

			principal, err := cfg.Verifier.Verify(r.Context(), strings.TrimSpace(after))
			if err != nil {
				writeJSONError(w, http.StatusUnauthorized, "invalid token")
				return
			}

			ctx := context.WithValue(r.Context(), principalKey, principal)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}

	return middleware, nil
}

// PrincipalFrom returns the Principal NewAuthMiddleware stored on ctx.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey).(Principal)
	return p, ok
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
