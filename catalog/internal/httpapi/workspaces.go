package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/naira-project/naira/catalog/internal/auth/keycloak"
	"github.com/naira-project/naira/catalog/internal/clusterregistry"
)

var errInvalidManagementRequest = errors.New("invalid request")

type workspaceResource struct {
	ID   string `json:"id"`
	Name string `json:"name"`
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

func managementHandler(next routeHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		err := next(w, r)
		if err == nil {
			return
		}

		status := http.StatusInternalServerError
		switch {
		case errors.Is(err, clusterregistry.ErrUnauthenticated):
			status = http.StatusUnauthorized
		case errors.Is(err, clusterregistry.ErrWorkspaceNotFound):
			status = http.StatusNotFound
		case errors.Is(err, clusterregistry.ErrAlreadyExists):
			status = http.StatusConflict
		case errors.Is(err, clusterregistry.ErrInvalidWorkspace), errors.Is(err, errInvalidManagementRequest):
			status = http.StatusBadRequest
		}
		// Do not expose request data or distinguish missing and foreign workspaces.
		writeJSON(w, status, map[string]string{"error": http.StatusText(status)})
	}
}

func newListWorkspacesHandler(service *clusterregistry.Service) http.HandlerFunc {
	return managementHandler(func(w http.ResponseWriter, r *http.Request) error {
		workspaces, err := service.ListWorkspaces(r.Context(), requestCaller(r))
		if err != nil {
			return fmt.Errorf("list workspaces: %w", err)
		}
		resources := make([]workspaceResource, len(workspaces))
		for i, workspace := range workspaces {
			resources[i] = workspaceResponse(workspace)
		}
		writeJSON(w, http.StatusOK, map[string][]workspaceResource{"workspaces": resources})
		return nil
	})
}

func newCreateWorkspaceHandler(service *clusterregistry.Service) http.HandlerFunc {
	return managementHandler(func(w http.ResponseWriter, r *http.Request) error {
		var input struct {
			Name string `json:"name"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			return errInvalidManagementRequest
		}
		// Only whitespace may follow the workspace object.
		if _, err := decoder.Token(); err != io.EOF {
			return errInvalidManagementRequest
		}
		workspace, err := service.CreateWorkspace(r.Context(), requestCaller(r), input.Name)
		if err != nil {
			return fmt.Errorf("create workspace: %w", err)
		}
		w.Header().Set("Location", "/v1/workspaces/"+workspace.ID)
		writeJSON(w, http.StatusCreated, workspaceResponse(workspace))
		return nil
	})
}

func newGetWorkspaceHandler(service *clusterregistry.Service) http.HandlerFunc {
	return managementHandler(func(w http.ResponseWriter, r *http.Request) error {
		id := clusterregistry.Workspace{ID: chi.URLParam(r, "workspaceID")}
		workspace, err := service.GetWorkspace(r.Context(), requestCaller(r), id)
		if err != nil {
			return fmt.Errorf("get workspace: %w", err)
		}
		writeJSON(w, http.StatusOK, workspaceResponse(workspace))
		return nil
	})
}

func newDeleteWorkspaceHandler(service *clusterregistry.Service) http.HandlerFunc {
	return managementHandler(func(w http.ResponseWriter, r *http.Request) error {
		workspace := clusterregistry.Workspace{ID: chi.URLParam(r, "workspaceID")}
		if err := service.DeleteWorkspace(r.Context(), requestCaller(r), workspace); err != nil {
			return fmt.Errorf("delete workspace: %w", err)
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
}
