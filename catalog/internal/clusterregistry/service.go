package clusterregistry

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/google/uuid"
)

// Service permits authenticated callers to manage clusters in their own workspaces.
type Service struct {
	store Store
}

func NewService(store Store) *Service {
	return &Service{store: store}
}

func (s *Service) CreateWorkspace(ctx context.Context, caller Caller, name string) (OwnedWorkspace, error) {
	if err := checkCaller(ctx, caller); err != nil {
		return OwnedWorkspace{}, fmt.Errorf("check workspace creator: %w", err)
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 128 || strings.ContainsFunc(name, unicode.IsControl) {
		return OwnedWorkspace{}, fmt.Errorf("workspace name must be 1–128 bytes without control characters: %w", ErrInvalidWorkspace)
	}
	workspace := OwnedWorkspace{
		Workspace: Workspace{ID: uuid.NewString()},
		Name:      name,
		Owner:     caller,
	}
	if err := s.store.CreateWorkspace(ctx, workspace); err != nil {
		return OwnedWorkspace{}, fmt.Errorf("create workspace: %w", err)
	}
	return workspace, nil
}

func (s *Service) GetWorkspace(ctx context.Context, caller Caller, workspace Workspace) (OwnedWorkspace, error) {
	if err := checkCaller(ctx, caller); err != nil {
		return OwnedWorkspace{}, fmt.Errorf("check workspace caller: %w", err)
	}
	stored, err := s.store.GetWorkspace(ctx, workspace)
	if err != nil {
		return OwnedWorkspace{}, fmt.Errorf("get workspace: %w", err)
	}
	if stored.Owner != caller {
		return OwnedWorkspace{}, fmt.Errorf("get workspace: %w", ErrWorkspaceNotFound)
	}
	return stored, nil
}

func (s *Service) ListWorkspaces(ctx context.Context, caller Caller) ([]OwnedWorkspace, error) {
	if err := checkCaller(ctx, caller); err != nil {
		return nil, fmt.Errorf("check workspace caller: %w", err)
	}
	workspaces, err := s.store.ListWorkspaces(ctx, caller)
	if err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	return workspaces, nil
}

// DeleteWorkspace removes an owned workspace and returns its deleted registrations.
func (s *Service) DeleteWorkspace(ctx context.Context, caller Caller, workspace Workspace) ([]Cluster, error) {
	if err := s.CheckWorkspaceAccess(ctx, caller, workspace); err != nil {
		return nil, fmt.Errorf("authorize workspace deletion: %w", err)
	}
	deleted, err := s.store.DeleteWorkspace(ctx, workspace)
	if err != nil {
		return nil, fmt.Errorf("delete workspace: %w", err)
	}
	return deleted, nil
}

func (s *Service) CreateCluster(ctx context.Context, caller Caller, params CreateParams) (Cluster, error) {
	if err := s.CheckWorkspaceAccess(ctx, caller, params.Workspace); err != nil {
		return Cluster{}, fmt.Errorf("authorize cluster creation: %w", err)
	}
	cluster, err := NewCluster(params)
	if err != nil {
		return Cluster{}, fmt.Errorf("construct cluster: %w", err)
	}
	if err := s.store.CreateCluster(ctx, cluster); err != nil {
		return Cluster{}, fmt.Errorf("create cluster: %w", err)
	}
	return cluster, nil
}

func (s *Service) GetCluster(ctx context.Context, caller Caller, workspace Workspace, id uuid.UUID) (Cluster, error) {
	if err := s.CheckWorkspaceAccess(ctx, caller, workspace); err != nil {
		return Cluster{}, fmt.Errorf("authorize cluster read: %w", err)
	}
	cluster, err := s.store.GetCluster(ctx, workspace, id)
	if err != nil {
		return Cluster{}, fmt.Errorf("get cluster: %w", err)
	}
	return cluster, nil
}

func (s *Service) ListClusters(ctx context.Context, caller Caller, workspace Workspace) ([]Cluster, error) {
	if err := s.CheckWorkspaceAccess(ctx, caller, workspace); err != nil {
		return nil, fmt.Errorf("authorize cluster list: %w", err)
	}
	clusters, err := s.store.ListClusters(ctx, workspace)
	if err != nil {
		return nil, fmt.Errorf("list clusters: %w", err)
	}
	return clusters, nil
}

func (s *Service) RenameCluster(ctx context.Context, caller Caller, workspace Workspace, id uuid.UUID, name string) error {
	if err := s.CheckWorkspaceAccess(ctx, caller, workspace); err != nil {
		return fmt.Errorf("authorize cluster rename: %w", err)
	}
	if err := s.store.RenameCluster(ctx, workspace, id, name); err != nil {
		return fmt.Errorf("rename cluster: %w", err)
	}
	return nil
}

func (s *Service) UpdateCluster(ctx context.Context, caller Caller, workspace Workspace, id uuid.UUID, params UpdateParams) error {
	if err := s.CheckWorkspaceAccess(ctx, caller, workspace); err != nil {
		return fmt.Errorf("authorize cluster update: %w", err)
	}
	if err := s.store.UpdateCluster(ctx, workspace, id, params); err != nil {
		return fmt.Errorf("update cluster: %w", err)
	}
	return nil
}

func (s *Service) DeleteCluster(ctx context.Context, caller Caller, workspace Workspace, id uuid.UUID) (Cluster, error) {
	if err := s.CheckWorkspaceAccess(ctx, caller, workspace); err != nil {
		return Cluster{}, fmt.Errorf("authorize cluster deletion: %w", err)
	}
	cluster, err := s.store.DeleteCluster(ctx, workspace, id)
	if err != nil {
		return Cluster{}, fmt.Errorf("delete cluster: %w", err)
	}
	return cluster, nil
}

// UpdateClusterConnection applies an edit against the supplied registration's
// revision and returns the previous state.
func (s *Service) UpdateClusterConnection(ctx context.Context, caller Caller, cluster Cluster, params UpdateParams, report *ValidationResult) (Cluster, error) {
	if err := s.CheckWorkspaceAccess(ctx, caller, cluster.Workspace); err != nil {
		return Cluster{}, fmt.Errorf("authorize connection update: %w", err)
	}
	previous, err := s.store.UpdateClusterConnection(ctx, cluster.Workspace, cluster.ID, cluster.UpdatedAt, params, report)
	if err != nil {
		return Cluster{}, fmt.Errorf("update cluster connection: %w", err)
	}
	return previous, nil
}
