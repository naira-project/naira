package httpapi

import (
	"log"
	"net/http"

	"github.com/naira-project/naira/catalog/internal/auth/keycloak"
	"github.com/naira-project/naira/catalog/internal/authz"
)

const platformObject = "platform:naira"

// requireRelation returns a middleware that passes a request on only if its
// Principal has relation on object: 403 if denied, 503 if the authorizer
// fails. It must run after the auth middleware.
func requireRelation(authorizer authz.Authorizer, relation, object string, logger *log.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := keycloak.PrincipalFrom(r.Context())
			if !ok {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
				return
			}

			allowed, err := authorizer.Check(r.Context(), "user:"+principal.Subject, relation, object)
			if err != nil {
				if logger != nil {
					logger.Printf("authorization failed, denying: %v", err)
				}
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "authorization unavailable"})
				return
			}
			if !allowed {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
