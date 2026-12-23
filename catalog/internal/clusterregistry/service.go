// Package clusterregistry manages private workspaces independently of the catalog graph.
package clusterregistry

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/google/uuid"
)

// Service permits authenticated callers to manage only their own workspaces.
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

func (s *Service) DeleteWorkspace(ctx context.Context, caller Caller, workspace Workspace) error {
	if err := s.CheckWorkspaceAccess(ctx, caller, workspace); err != nil {
		return fmt.Errorf("authorize workspace deletion: %w", err)
	}
	if err := s.store.DeleteWorkspace(ctx, workspace); err != nil {
		return fmt.Errorf("delete workspace: %w", err)
	}
	return nil
}
