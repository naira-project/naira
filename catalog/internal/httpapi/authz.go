package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"

	"github.com/naira-project/naira/catalog/internal/auth/keycloak"
	"github.com/naira-project/naira/catalog/internal/authz"
)

const platformObject = "platform:naira"

// Error reasons for clients to branch on; messages are for people.
const (
	reasonPermissionDenied = "PERMISSION_DENIED"
	reasonAuthzUnavailable = "AUTHZ_UNAVAILABLE"
)

// maxCheckedRelations matches OpenFGA's default BatchCheck limit.
const maxCheckedRelations = 50

var (
	objectPattern   = regexp.MustCompile(`^[a-z][a-z0-9_]*:[^\s]+$`)
	relationPattern = regexp.MustCompile(`^can_[a-z0-9_]+$`)

	errInvalidPermissionCheck = errors.New("invalid permission check")
)

type reasonedError struct {
	Error  string `json:"error"`
	Reason string `json:"reason"`
}

func writeAuthzUnavailable(w http.ResponseWriter, err error, logger *log.Logger) {
	if logger != nil {
		logger.Printf("authorization failed, denying: %v", err)
	}
	writeJSON(w, http.StatusServiceUnavailable, reasonedError{Error: "authorization unavailable", Reason: reasonAuthzUnavailable})
}

// requireRelation returns a middleware that passes a request on only if its
// Principal has relation on object: 403 with deniedMessage if not, 503 if the
// authorizer fails. It must run after the auth middleware.
func requireRelation(authorizer authz.Authorizer, relation, object, deniedMessage string, logger *log.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := keycloak.PrincipalFrom(r.Context())
			if !ok {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
				return
			}

			allowed, err := authorizer.Check(r.Context(), "user:"+principal.Subject, relation, object)
			if err != nil {
				writeAuthzUnavailable(w, err, logger)
				return
			}
			if !allowed {
				writeJSON(w, http.StatusForbidden, reasonedError{Error: deniedMessage, Reason: reasonPermissionDenied})
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

type CheckPermissionsRequest struct {
	Object    string   `json:"object"`
	Relations []string `json:"relations"`
}

type CheckPermissionsResponse struct {
	// Relations is the subset of the requested relations the caller has.
	Relations []string `json:"relations"`
}

// newCheckPermissionsHandler answers which of the requested can_* relations
// the caller has on one object. It reports on the caller only.
func newCheckPermissionsHandler(authorizer authz.Authorizer, logger *log.Logger) http.HandlerFunc {
	return handle(func(w http.ResponseWriter, r *http.Request) error {
		principal, ok := keycloak.PrincipalFrom(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
			return nil
		}

		var req CheckPermissionsRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
			return fmt.Errorf("%w: decoding body: %w", errInvalidPermissionCheck, err)
		}
		if err := validatePermissionCheck(req); err != nil {
			return fmt.Errorf("validating request: %w", err)
		}

		allowed, err := authorizer.CheckRelations(r.Context(), "user:"+principal.Subject, req.Object, req.Relations)
		if err != nil {
			writeAuthzUnavailable(w, err, logger)
			return nil
		}

		writeJSON(w, http.StatusOK, CheckPermissionsResponse{Relations: allowed})
		return nil
	})
}

func validatePermissionCheck(req CheckPermissionsRequest) error {
	if !objectPattern.MatchString(req.Object) {
		return fmt.Errorf("%w: object must be type:id, got %q", errInvalidPermissionCheck, req.Object)
	}
	if len(req.Relations) == 0 || len(req.Relations) > maxCheckedRelations {
		return fmt.Errorf("%w: between 1 and %d relations required", errInvalidPermissionCheck, maxCheckedRelations)
	}
	for _, relation := range req.Relations {
		if !relationPattern.MatchString(relation) {
			return fmt.Errorf("%w: relation must be can_*, got %q", errInvalidPermissionCheck, relation)
		}
	}
	return nil
}
