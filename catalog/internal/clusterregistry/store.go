package clusterregistry

import (
	"context"
	"errors"
)

var ErrAlreadyExists = errors.New("workspace already exists")

// Store keeps workspaces and their immutable owners. Lookups by ID do not
// authorize the caller.
type Store interface {
	CreateWorkspace(ctx context.Context, workspace OwnedWorkspace) error
	GetWorkspace(ctx context.Context, workspace Workspace) (OwnedWorkspace, error)
	// ListWorkspaces returns only workspaces owned by the supplied identity, ordered by name then ID.
	ListWorkspaces(ctx context.Context, owner Caller) ([]OwnedWorkspace, error)
	DeleteWorkspace(ctx context.Context, workspace Workspace) error
}
