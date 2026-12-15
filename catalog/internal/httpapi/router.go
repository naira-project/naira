package httpapi

import (
	"errors"
	"fmt"
	"log"
	"net/http"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"

	"github.com/naira-project/naira/catalog/internal/auth/keycloak"
	"github.com/naira-project/naira/catalog/internal/authz"
	"github.com/naira-project/naira/catalog/internal/catalog"
	"github.com/naira-project/naira/catalog/internal/pluginrun"
)

// NewRouter wires up the catalog HTTP API.
// catalogReader serves read-only graph queries (nodes/relations);
// runner drives and reports on asynchronous plugin runs (plugins/operations);
// authorizer decides who may run plugins and answers permission checks.
func NewRouter(catalogReader catalog.Reader, runner pluginrun.PluginRunner, plugins catalog.PluginConfigsByName, logger *log.Logger, kc keycloak.Config, authorizer authz.Authorizer) (http.Handler, error) {
	authMiddleware, err := keycloak.NewAuthMiddleware(kc)
	if err != nil {
		return nil, fmt.Errorf("creating auth middleware: %w", err)
	}
	if authorizer == nil {
		return nil, errors.New("authorizer must not be nil")
	}
	canRunPlugins := requireRelation(authorizer, "can_run_plugins", platformObject, "running plugins needs operator on "+platformObject, logger)

	router := chi.NewRouter()
	router.Use(chimiddleware.RequestID)
	router.Use(chimiddleware.Recoverer)
	if logger != nil {
		router.Use(requestLogger(logger))
	}

	router.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	router.Route("/v1", func(r chi.Router) {
		r.Use(authMiddleware)

		r.Get("/auth/verify", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})

		r.Get("/plugins", newListPluginsHandler(plugins, logger))
		r.Get("/plugins/{plugin}", newGetPluginHandler(plugins))
		r.With(canRunPlugins).Post("/plugins:run", newRunAllPluginsHandler(runner))
		r.With(canRunPlugins).Post("/plugins/{plugin}:run", newRunPluginHandler(runner))

		r.Get("/operations", newListOperationsHandler(runner, logger))
		r.Get("/operations/{operationId}", newGetOperationHandler(runner))

		r.Get("/nodes", newListNodesHandler(catalogReader, logger))
		r.Get("/nodes/{kind}/*", newGetNodeHandler(catalogReader))

		r.Post("/permissions:check", newCheckPermissionsHandler(authorizer, logger))

		r.Get("/relations", newListRelationsHandler(catalogReader, logger))
		r.Get("/kinds", newListKindsHandler(catalogReader, logger))
	})

	return router, nil
}
