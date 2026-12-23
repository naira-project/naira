package httpapi

import (
	"fmt"
	"log"
	"net/http"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"

	"github.com/naira-project/naira/catalog/internal/auth/keycloak"
	"github.com/naira-project/naira/catalog/internal/catalog"
	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/naira-project/naira/catalog/internal/pluginrun"
)

// NewRouter constructs the Catalog HTTP API for graph queries, asynchronous
// plugin runs and private workspaces.
func NewRouter(
	catalogReader catalog.Reader,
	runner pluginrun.PluginRunner,
	plugins catalog.PluginConfigsByName,
	logger *log.Logger,
	kc keycloak.Config,
	workspaces *clusterregistry.Service,
) (http.Handler, error) {
	if workspaces == nil {
		return nil, fmt.Errorf("workspace service is required")
	}

	authMiddleware, err := keycloak.NewAuthMiddleware(kc)
	if err != nil {
		return nil, fmt.Errorf("creating auth middleware: %w", err)
	}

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

		r.Get("/workspaces", newListWorkspacesHandler(workspaces))
		r.Post("/workspaces", newCreateWorkspaceHandler(workspaces))
		r.Route("/workspaces/{workspaceID}", func(r chi.Router) {
			r.Get("/", newGetWorkspaceHandler(workspaces))
			r.Delete("/", newDeleteWorkspaceHandler(workspaces))
		})

		r.Get("/plugins", newListPluginsHandler(plugins, logger))
		r.Get("/plugins/{plugin}", newGetPluginHandler(plugins))
		r.Post("/plugins:run", newRunAllPluginsHandler(runner))
		r.Post("/plugins/{plugin}:run", newRunPluginHandler(runner))

		r.Get("/operations", newListOperationsHandler(runner, logger))
		r.Get("/operations/{operationId}", newGetOperationHandler(runner))

		r.Get("/nodes", newListNodesHandler(catalogReader, logger))
		r.Get("/nodes/{kind}/*", newGetNodeHandler(catalogReader))

		r.Get("/relations", newListRelationsHandler(catalogReader, logger))
		r.Get("/kinds", newListKindsHandler(catalogReader, logger))
	})

	return router, nil
}
