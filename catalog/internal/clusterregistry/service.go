package clusterregistry

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// Service permits authenticated callers to manage clusters in the shared test workspace.
type Service struct {
	store Store
}

func NewService(store Store) *Service {
	return &Service{store: store}
}

func (s *Service) Create(ctx context.Context, caller Caller, params CreateParams) (Cluster, error) {
	if err := s.CheckAccess(ctx, caller, params.Workspace); err != nil {
		return Cluster{}, fmt.Errorf("authorize cluster creation: %w", err)
	}
	cluster, err := NewCluster(params)
	if err != nil {
		return Cluster{}, fmt.Errorf("construct cluster: %w", err)
	}
	if err := s.store.Create(ctx, cluster); err != nil {
		return Cluster{}, fmt.Errorf("create cluster: %w", err)
	}
	return cluster, nil
}

func (s *Service) Get(ctx context.Context, caller Caller, workspace Workspace, id uuid.UUID) (Cluster, error) {
	if err := s.CheckAccess(ctx, caller, workspace); err != nil {
		return Cluster{}, fmt.Errorf("authorize cluster read: %w", err)
	}
	cluster, err := s.store.Get(ctx, workspace, id)
	if err != nil {
		return Cluster{}, fmt.Errorf("get cluster: %w", err)
	}
	return cluster, nil
}

func (s *Service) List(ctx context.Context, caller Caller, workspace Workspace) ([]Cluster, error) {
	if err := s.CheckAccess(ctx, caller, workspace); err != nil {
		return nil, fmt.Errorf("authorize cluster list: %w", err)
	}
	clusters, err := s.store.List(ctx, workspace)
	if err != nil {
		return nil, fmt.Errorf("list clusters: %w", err)
	}
	return clusters, nil
}

func (s *Service) Rename(ctx context.Context, caller Caller, workspace Workspace, id uuid.UUID, name string) error {
	if err := s.CheckAccess(ctx, caller, workspace); err != nil {
		return fmt.Errorf("authorize cluster rename: %w", err)
	}
	if err := s.store.Rename(ctx, workspace, id, name); err != nil {
		return fmt.Errorf("rename cluster: %w", err)
	}
	return nil
}

func (s *Service) Update(ctx context.Context, caller Caller, workspace Workspace, id uuid.UUID, params UpdateParams) error {
	if err := s.CheckAccess(ctx, caller, workspace); err != nil {
		return fmt.Errorf("authorize cluster update: %w", err)
	}
	if err := s.store.Update(ctx, workspace, id, params); err != nil {
		return fmt.Errorf("update cluster: %w", err)
	}
	return nil
}
