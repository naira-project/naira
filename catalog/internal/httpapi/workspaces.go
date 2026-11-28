package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/naira-project/naira/catalog/internal/auth/keycloak"
	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/naira-project/naira/catalog/internal/clusterregistry/connectiontest"
	"github.com/naira-project/naira/catalog/internal/clusters"
	"github.com/naira-project/naira/plugins/pkg/kubeaccess"
)

var errInvalidManagementRequest = errors.New("invalid request")

func registerWorkspaceRoutes(router chi.Router, registry *clusters.Registry, logger *log.Logger) {
	registrations := registry.Registrations
	router.Get("/workspaces", newListWorkspacesHandler(registrations))
	router.Post("/workspaces", newCreateWorkspaceHandler(registrations))
	router.Route("/workspaces/{workspaceID}", func(r chi.Router) {
		r.Use(newWorkspaceAccessMiddleware(registrations))
		r.Get("/", newGetWorkspaceHandler(registrations))
		r.Delete("/", newDeleteWorkspaceHandler(registry))
		r.Get("/registrations", newListRegistrationsHandler(registrations))
		r.Post("/registrations", newCreateRegistrationHandler(registry, logger))
		r.Get("/registrations/{registrationID}", newGetRegistrationHandler(registrations))
		r.Post("/registrations/{registrationID}:test", newTestClusterConnectionHandler(registry.ConnectionTests))
		r.Put("/registrations/{registrationID}", newUpdateRegistrationHandler(registry, logger))
		r.Delete("/registrations/{registrationID}", newDeleteRegistrationHandler(registry))
	})
}

type workspaceResource struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type kubernetesConnection struct {
	APIEndpoint string `json:"apiEndpoint"`
	Context     string `json:"context,omitempty"`
}

// registrationRequest accepts either an uploaded kubeconfig or an operator reference with an endpoint.
// Name-only updates preserve the saved connection and credentials.
type registrationRequest struct {
	Name          string               `json:"name"`
	CredentialRef string               `json:"credentialRef"`
	Kubernetes    kubernetesConnection `json:"kubernetes"`
	Kubeconfig    string               `json:"kubeconfig,omitempty"`
}

// registrationResource deliberately excludes credential references and values.
type registrationResource struct {
	ID               uuid.UUID                         `json:"id"`
	WorkspaceID      string                            `json:"workspaceId"`
	Name             string                            `json:"name"`
	Kubernetes       kubernetesConnection              `json:"kubernetes"`
	KubeSystemUID    string                            `json:"kubeSystemUid,omitempty"`
	ValidationStatus clusterregistry.ValidationStatus  `json:"validationStatus"`
	LastValidationAt *time.Time                        `json:"lastValidationAt,omitempty"`
	LastValidation   *clusterregistry.ValidationResult `json:"lastValidation,omitempty"`
	CreatedAt        time.Time                         `json:"createdAt"`
	UpdatedAt        time.Time                         `json:"updatedAt"`
}

func requestCaller(r *http.Request) clusterregistry.Caller {
	claims := keycloak.ClaimsFromContext(r.Context())
	return clusterregistry.Caller{
		Issuer:  claims.Issuer,
		Subject: claims.UserID,
	}
}

func workspaceResponse(workspace clusterregistry.OwnedWorkspace) workspaceResource {
	return workspaceResource{
		ID:   workspace.ID,
		Name: workspace.Name,
	}
}

func registrationResponse(registration clusterregistry.Cluster) registrationResource {
	return registrationResource{
		ID:          registration.ID,
		WorkspaceID: registration.Workspace.ID,
		Name:        registration.Name,
		Kubernetes: kubernetesConnection{
			APIEndpoint: registration.Kubernetes.Connection.APIEndpoint,
			Context:     registration.Kubernetes.Connection.Context,
		},
		KubeSystemUID:    registration.Kubernetes.KubeSystemUID,
		ValidationStatus: registration.ValidationStatus,
		LastValidationAt: registration.LastValidationAt,
		LastValidation:   registration.LastValidation,
		CreatedAt:        registration.CreatedAt,
		UpdatedAt:        registration.UpdatedAt,
	}
}

func connectionParams(connection kubernetesConnection) clusterregistry.KubernetesConnection {
	return clusterregistry.KubernetesConnection{
		APIEndpoint: connection.APIEndpoint,
		Context:     connection.Context,
	}
}

func decodeManagementRequest(w http.ResponseWriter, r *http.Request, target any) error {
	// JSON escaping can expand kubeconfig text; the decoded credential has a separate size limit.
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("decode request body: %w", errInvalidManagementRequest)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("request must contain one JSON object: %w", errInvalidManagementRequest)
	}
	return nil
}

func managementHandler(next routeHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if err := next(w, r); err != nil {
			var rejected *connectiontest.RotationError
			if errors.As(err, &rejected) {
				writeJSON(w, http.StatusUnprocessableEntity, struct {
					Error      string                           `json:"error"`
					Validation clusterregistry.ValidationResult `json:"validation"`
				}{
					Error:      "Replacement connection did not pass validation.",
					Validation: rejected.Report,
				})
				return
			}
			status := http.StatusInternalServerError
			switch {
			case errors.Is(err, clusterregistry.ErrUnauthenticated):
				status = http.StatusUnauthorized
			case errors.Is(err, clusterregistry.ErrNotFound), errors.Is(err, clusterregistry.ErrWorkspaceNotFound):
				status = http.StatusNotFound
			case errors.Is(err, clusterregistry.ErrAlreadyExists):
				status = http.StatusConflict
			case errors.Is(err, clusterregistry.ErrValidationConflict):
				status = http.StatusConflict
			case errors.Is(err, connectiontest.ErrUnavailable), errors.Is(err, connectiontest.ErrManagedUnavailable):
				status = http.StatusServiceUnavailable
			case errors.Is(err, clusterregistry.ErrInvalidCluster), errors.Is(err, clusterregistry.ErrInvalidWorkspace), errors.Is(err, errInvalidManagementRequest), errors.Is(err, kubeaccess.ErrInvalidKubeconfig):
				status = http.StatusBadRequest
			}
			// Internal errors may contain credential or upstream details; return only the category.
			writeJSON(w, status, map[string]string{"error": http.StatusText(status)})
		}
	}
}

func newListWorkspacesHandler(clusterService *clusterregistry.Service) http.HandlerFunc {
	return managementHandler(func(w http.ResponseWriter, r *http.Request) error {
		workspaces, err := clusterService.ListWorkspaces(r.Context(), requestCaller(r))
		if err != nil {
			return fmt.Errorf("list workspaces: %w", err)
		}
		resources := make([]workspaceResource, 0, len(workspaces))
		for _, workspace := range workspaces {
			resources = append(resources, workspaceResponse(workspace))
		}
		writeJSON(w, http.StatusOK, map[string]any{"workspaces": resources})
		return nil
	})
}

func newCreateWorkspaceHandler(clusterService *clusterregistry.Service) http.HandlerFunc {
	return managementHandler(func(w http.ResponseWriter, r *http.Request) error {
		var input struct {
			Name string `json:"name"`
		}
		if err := decodeManagementRequest(w, r, &input); err != nil {
			return fmt.Errorf("decode workspace: %w", err)
		}
		workspace, err := clusterService.CreateWorkspace(r.Context(), requestCaller(r), input.Name)
		if err != nil {
			return fmt.Errorf("create workspace: %w", err)
		}
		w.Header().Set("Location", "/v1/workspaces/"+workspace.ID)
		writeJSON(w, http.StatusCreated, workspaceResponse(workspace))
		return nil
	})
}

// newWorkspaceAccessMiddleware rejects inaccessible workspaces before handlers
// can disclose anything about the registration ID or request body.
func newWorkspaceAccessMiddleware(clusterService *clusterregistry.Service) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return managementHandler(func(w http.ResponseWriter, r *http.Request) error {
			if err := clusterService.CheckWorkspaceAccess(r.Context(), requestCaller(r), clusterregistry.Workspace{ID: chi.URLParam(r, "workspaceID")}); err != nil {
				return fmt.Errorf("authorize workspace: %w", err)
			}
			next.ServeHTTP(w, r)
			return nil
		})
	}
}

func newGetWorkspaceHandler(clusterService *clusterregistry.Service) http.HandlerFunc {
	return managementHandler(func(w http.ResponseWriter, r *http.Request) error {
		workspace, err := clusterService.GetWorkspace(r.Context(), requestCaller(r), clusterregistry.Workspace{ID: chi.URLParam(r, "workspaceID")})
		if err != nil {
			return fmt.Errorf("get workspace: %w", err)
		}
		writeJSON(w, http.StatusOK, workspaceResponse(workspace))
		return nil
	})
}

func newDeleteWorkspaceHandler(registry *clusters.Registry) http.HandlerFunc {
	return managementHandler(func(w http.ResponseWriter, r *http.Request) error {
		workspace := clusterregistry.Workspace{ID: chi.URLParam(r, "workspaceID")}
		if err := registry.DeleteWorkspace(r.Context(), requestCaller(r), workspace); err != nil {
			return fmt.Errorf("delete workspace: %w", err)
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
}

// newListRegistrationsHandler lists clusters registered in the requested workspace.
func newListRegistrationsHandler(clusterService *clusterregistry.Service) http.HandlerFunc {
	return managementHandler(func(w http.ResponseWriter, r *http.Request) error {
		list, err := clusterService.ListClusters(r.Context(), requestCaller(r), clusterregistry.Workspace{ID: chi.URLParam(r, "workspaceID")})
		if err != nil {
			return fmt.Errorf("list registrations: %w", err)
		}
		result := make([]registrationResource, 0, len(list))
		for _, registration := range list {
			result = append(result, registrationResponse(registration))
		}
		writeJSON(w, http.StatusOK, map[string]any{"registrations": result})
		return nil
	})
}

// newCreateRegistrationHandler saves a pending registration before testing its connection.
func newCreateRegistrationHandler(registry *clusters.Registry, logger *log.Logger) http.HandlerFunc {
	return managementHandler(func(w http.ResponseWriter, r *http.Request) error {
		var input registrationRequest
		if err := decodeManagementRequest(w, r, &input); err != nil {
			return fmt.Errorf("decode registration: %w", err)
		}
		caller := requestCaller(r)
		workspace := clusterregistry.Workspace{ID: chi.URLParam(r, "workspaceID")}
		// Once the authenticated body has arrived, finish saving even if the client disconnects.
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
		defer cancel()
		registration, err := saveNewRegistration(saveCtx, registry, caller, workspace, input)
		cancel()
		input.Kubeconfig = ""
		if err != nil {
			return fmt.Errorf("create registration: %w", err)
		}
		registration = testPendingRegistration(r.Context(), registry, logger, caller, registration)
		w.Header().Set("Location", "/v1/workspaces/"+registration.Workspace.ID+"/registrations/"+registration.ID.String())
		writeJSON(w, http.StatusCreated, registrationResponse(registration))
		return nil
	})
}

func testPendingRegistration(ctx context.Context, registry *clusters.Registry, logger *log.Logger, caller clusterregistry.Caller, registration clusterregistry.Cluster) clusterregistry.Cluster {
	if registration.ValidationStatus != clusterregistry.ValidationPending {
		return registration
	}
	// The write already succeeded. A disconnected client must not interrupt the
	// bounded probe, and a failure to record it must not undo the saved change.
	testCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 35*time.Second)
	defer stop()
	if err := registry.ConnectionTests.TestSavedRevision(testCtx, registration); err != nil &&
		!errors.Is(err, connectiontest.ErrUnavailable) && logger != nil {
		logger.Printf("connection test not recorded for registration %s: %v", registration.ID, err)
	}
	if current, err := registry.Registrations.GetCluster(testCtx, caller, registration.Workspace, registration.ID); err == nil {
		return current
	}
	return registration
}

func saveNewRegistration(ctx context.Context, registry *clusters.Registry, caller clusterregistry.Caller, workspace clusterregistry.Workspace, input registrationRequest) (clusterregistry.Cluster, error) {
	if input.Kubeconfig != "" {
		if input.CredentialRef != "" || input.Kubernetes.APIEndpoint != "" {
			return clusterregistry.Cluster{}, fmt.Errorf("conflicting credential fields: %w", errInvalidManagementRequest)
		}
		if registry.Uploads == nil {
			return clusterregistry.Cluster{}, fmt.Errorf("initialize uploads: %w", connectiontest.ErrManagedUnavailable)
		}
		data := []byte(input.Kubeconfig)
		defer clear(data)
		registration, err := registry.Uploads.CreateClusterWithKubeconfig(ctx, caller, workspace, input.Name, data, input.Kubernetes.Context)
		if err != nil {
			return clusterregistry.Cluster{}, fmt.Errorf("register uploaded cluster: %w", err)
		}
		return registration, nil
	}
	if connectiontest.IsManagedReference(input.CredentialRef) {
		return clusterregistry.Cluster{}, fmt.Errorf("managed references are not accepted: %w", errInvalidManagementRequest)
	}
	registration, err := registry.Registrations.CreateCluster(ctx, caller, clusterregistry.CreateParams{
		Name:          input.Name,
		Workspace:     workspace,
		CredentialRef: input.CredentialRef,
		Kubernetes:    connectionParams(input.Kubernetes),
	})
	if err != nil {
		return clusterregistry.Cluster{}, fmt.Errorf("register operator-managed cluster: %w", err)
	}
	return registration, nil
}

// newGetRegistrationHandler returns one cluster registration without credential references.
func newGetRegistrationHandler(clusterService *clusterregistry.Service) http.HandlerFunc {
	return managementHandler(func(w http.ResponseWriter, r *http.Request) error {
		id, err := uuid.Parse(chi.URLParam(r, "registrationID"))
		if err != nil {
			return fmt.Errorf("parse registration ID: %w", errInvalidManagementRequest)
		}
		registration, err := clusterService.GetCluster(r.Context(), requestCaller(r), clusterregistry.Workspace{ID: chi.URLParam(r, "workspaceID")}, id)
		if err != nil {
			return fmt.Errorf("get registration: %w", err)
		}
		writeJSON(w, http.StatusOK, registrationResponse(registration))
		return nil
	})
}

// newTestClusterConnectionHandler tests a saved connection without running discovery.
func newTestClusterConnectionHandler(connectionTestService *connectiontest.Service) http.HandlerFunc {
	return managementHandler(func(w http.ResponseWriter, r *http.Request) error {
		id, err := uuid.Parse(chi.URLParam(r, "registrationID"))
		if err != nil {
			return fmt.Errorf("parse registration ID: %w", errInvalidManagementRequest)
		}
		result, err := connectionTestService.TestConnection(r.Context(), requestCaller(r), clusterregistry.Workspace{ID: chi.URLParam(r, "workspaceID")}, id)
		if err != nil {
			return fmt.Errorf("test cluster connection: %w", err)
		}
		// FAILED is a completed test result, not a failure to execute this HTTP action.
		writeJSON(w, http.StatusOK, result)
		return nil
	})
}

func newUpdateRegistrationHandler(registry *clusters.Registry, logger *log.Logger) http.HandlerFunc {
	return managementHandler(func(w http.ResponseWriter, r *http.Request) error {
		id, err := uuid.Parse(chi.URLParam(r, "registrationID"))
		if err != nil {
			return fmt.Errorf("parse registration ID: %w", errInvalidManagementRequest)
		}
		var input registrationRequest
		if err := decodeManagementRequest(w, r, &input); err != nil {
			return fmt.Errorf("decode update: %w", err)
		}
		ctx, caller := r.Context(), requestCaller(r)
		workspace := clusterregistry.Workspace{ID: chi.URLParam(r, "workspaceID")}
		var updated clusterregistry.Cluster
		switch {
		case input.Kubeconfig != "":
			if input.CredentialRef != "" || input.Kubernetes.APIEndpoint != "" {
				return fmt.Errorf("conflicting credential fields: %w", errInvalidManagementRequest)
			}
			if registry.Uploads == nil {
				return fmt.Errorf("replace kubeconfig: %w", connectiontest.ErrManagedUnavailable)
			}
			data := []byte(input.Kubeconfig)
			input.Kubeconfig = ""
			defer clear(data)
			updated, err = registry.Uploads.ReplaceKubeconfig(ctx, caller, workspace, id, input.Name, data, input.Kubernetes.Context)
			clear(data)
			if err != nil {
				return fmt.Errorf("replace kubeconfig: %w", err)
			}
		case input.CredentialRef != "" || input.Kubernetes.APIEndpoint != "":
			if input.CredentialRef == "" || input.Kubernetes.APIEndpoint == "" {
				return fmt.Errorf("operator-managed updates require a credential reference and endpoint: %w", errInvalidManagementRequest)
			}
			updated, err = registry.ConnectionTests.ReplaceOperatorConnection(ctx, caller, workspace, id, clusterregistry.UpdateParams{
				Name:          input.Name,
				CredentialRef: input.CredentialRef,
				Kubernetes:    connectionParams(input.Kubernetes),
			})
			if err != nil {
				return fmt.Errorf("update operator-managed connection: %w", err)
			}
		default:
			if input.Kubernetes.Context != "" {
				return fmt.Errorf("context changes require connection credentials: %w", errInvalidManagementRequest)
			}
			if err := registry.Registrations.RenameCluster(ctx, caller, workspace, id, input.Name); err != nil {
				return fmt.Errorf("rename registration: %w", err)
			}
		}
		if updated.ID != uuid.Nil {
			testPendingRegistration(ctx, registry, logger, caller, updated)
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
}

func newDeleteRegistrationHandler(registry *clusters.Registry) http.HandlerFunc {
	return managementHandler(func(w http.ResponseWriter, r *http.Request) error {
		id, err := uuid.Parse(chi.URLParam(r, "registrationID"))
		if err != nil {
			return fmt.Errorf("parse registration ID: %w", errInvalidManagementRequest)
		}
		workspace := clusterregistry.Workspace{ID: chi.URLParam(r, "workspaceID")}
		if err := registry.DeleteCluster(r.Context(), requestCaller(r), workspace, id); err != nil {
			return fmt.Errorf("delete registration: %w", err)
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
}
