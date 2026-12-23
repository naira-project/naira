package clusterregistry

import (
	"context"
	"fmt"
	"sort"
	"sync"
)

// MemoryStore stores workspaces in process memory. Data is not shared between
// instances and is lost on restart. Use NewMemoryStore to initialize it.
type MemoryStore struct {
	mu         sync.RWMutex
	workspaces map[string]OwnedWorkspace
}

var _ Store = (*MemoryStore)(nil)

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{workspaces: make(map[string]OwnedWorkspace)}
}

func (s *MemoryStore) CreateWorkspace(ctx context.Context, workspace OwnedWorkspace) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("create workspace: %w", err)
	}
	if err := workspace.Validate(); err != nil {
		return fmt.Errorf("validate workspace: %w", err)
	}
	if _, exists := s.workspaces[workspace.ID]; exists {
		return ErrAlreadyExists
	}
	s.workspaces[workspace.ID] = workspace
	return nil
}

func (s *MemoryStore) GetWorkspace(ctx context.Context, workspace Workspace) (OwnedWorkspace, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return OwnedWorkspace{}, fmt.Errorf("get workspace: %w", err)
	}
	stored, exists := s.workspaces[workspace.ID]
	if !exists {
		return OwnedWorkspace{}, ErrWorkspaceNotFound
	}
	return stored, nil
}

func (s *MemoryStore) ListWorkspaces(ctx context.Context, owner Caller) ([]OwnedWorkspace, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	result := make([]OwnedWorkspace, 0)
	s.mu.RLock()
	for _, workspace := range s.workspaces {
		if workspace.Owner == owner {
			result = append(result, workspace)
		}
	}
	s.mu.RUnlock()

	sort.Slice(result, func(i, j int) bool {
		if result[i].Name == result[j].Name {
			return result[i].ID < result[j].ID
		}
		return result[i].Name < result[j].Name
	})
	return result, nil
}

func (s *MemoryStore) DeleteWorkspace(ctx context.Context, workspace Workspace) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("delete workspace: %w", err)
	}
	if _, exists := s.workspaces[workspace.ID]; !exists {
		return ErrWorkspaceNotFound
	}
	delete(s.workspaces, workspace.ID)
	return nil
}
