package clusterregistry

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrNotFound           = errors.New("cluster not found")
	ErrAlreadyExists      = errors.New("cluster already exists")
	ErrValidationConflict = errors.New("cluster changed during validation; retry")
)

// CreateClusterFunc persists a new registration under the [Store.CreateCluster] contract.
type CreateClusterFunc func(ctx context.Context, cluster Cluster) error

// SaveClusterValidationFunc records a result under the [Store.SaveClusterValidation] contract.
type SaveClusterValidationFunc func(
	ctx context.Context,
	workspace Workspace,
	id uuid.UUID,
	expectedUpdate time.Time,
	result ValidationResult,
) error

// Store persists workspace ownership and cluster registrations. Cluster IDs are
// globally unique and cluster names are unique within a workspace. Implementations
// must reject empty workspace IDs and scope every cluster read and write to the
// supplied workspace. Workspace scoping does not authorize the caller.
// Durability depends on the implementation.
type Store interface {
	CreateWorkspace(ctx context.Context, workspace OwnedWorkspace) error
	GetWorkspace(ctx context.Context, workspace Workspace) (OwnedWorkspace, error)
	// ListWorkspaces returns only workspaces owned by the supplied identity, ordered by name then ID.
	ListWorkspaces(ctx context.Context, owner Caller) ([]OwnedWorkspace, error)
	// DeleteWorkspace atomically removes the workspace and returns all its deleted registrations.
	DeleteWorkspace(ctx context.Context, workspace Workspace) ([]Cluster, error)

	// CreateCluster requires an existing workspace, even when creation races with deletion.
	CreateCluster(ctx context.Context, cluster Cluster) error
	GetCluster(ctx context.Context, workspace Workspace, id uuid.UUID) (Cluster, error)
	// ListClusters returns clusters ordered by name, using case-sensitive comparison.
	ListClusters(ctx context.Context, workspace Workspace) ([]Cluster, error)
	// RenameCluster atomically changes the name without changing the connection or its validation result.
	RenameCluster(ctx context.Context, workspace Workspace, id uuid.UUID, name string) error
	// UpdateClusterConnection atomically applies a connection edit and its optional
	// validation report, returning the saved registration. It rejects stale
	// revisions. Changes to a verified connection require a successful report
	// for the same installation.
	UpdateClusterConnection(
		ctx context.Context,
		workspace Workspace,
		id uuid.UUID,
		expectedUpdate time.Time,
		params UpdateParams,
		report *ValidationResult,
	) (Cluster, error)
	// DeleteCluster removes and returns the stored registration atomically.
	DeleteCluster(ctx context.Context, workspace Workspace, id uuid.UUID) (Cluster, error)
	// SaveClusterValidation rejects stale revisions and never replaces an existing installation UID.
	SaveClusterValidation(
		ctx context.Context,
		workspace Workspace,
		id uuid.UUID,
		expectedUpdate time.Time,
		result ValidationResult,
	) error
}
