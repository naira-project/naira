package clusterregistry

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// MemoryStore stores workspaces and clusters in process memory with concurrent access protection.
// Data is not shared between instances and is lost on restart. Use NewMemoryStore to initialize it.
type MemoryStore struct {
	mu         sync.RWMutex
	clusters   map[uuid.UUID]Cluster
	workspaces map[string]OwnedWorkspace
}

var _ Store = (*MemoryStore)(nil)

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		clusters:   make(map[uuid.UUID]Cluster),
		workspaces: make(map[string]OwnedWorkspace),
	}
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
		return fmt.Errorf("create workspace: %w", ErrAlreadyExists)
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
		return OwnedWorkspace{}, fmt.Errorf("get workspace: %w", ErrWorkspaceNotFound)
	}
	return stored, nil
}

func (s *MemoryStore) ListWorkspaces(ctx context.Context, owner Caller) ([]OwnedWorkspace, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	result := make([]OwnedWorkspace, 0)
	for _, workspace := range s.workspaces {
		if workspace.Owner == owner {
			result = append(result, workspace)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Name == result[j].Name {
			return result[i].ID < result[j].ID
		}
		return result[i].Name < result[j].Name
	})
	return result, nil
}

func (s *MemoryStore) DeleteWorkspace(ctx context.Context, workspace Workspace) ([]Cluster, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("delete workspace: %w", err)
	}
	if _, exists := s.workspaces[workspace.ID]; !exists {
		return nil, fmt.Errorf("delete workspace: %w", ErrWorkspaceNotFound)
	}
	deleted := make([]Cluster, 0)
	for id, cluster := range s.clusters {
		if cluster.Workspace == workspace {
			deleted = append(deleted, cluster)
			delete(s.clusters, id)
		}
	}
	delete(s.workspaces, workspace.ID)
	return deleted, nil
}

func (s *MemoryStore) CreateCluster(ctx context.Context, cluster Cluster) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("create cluster: %w", err)
	}
	if err := cluster.Validate(); err != nil {
		return fmt.Errorf("validate cluster: %w", err)
	}
	// Check under the same lock as deletion: the workspace may have disappeared after authorization.
	if _, exists := s.workspaces[cluster.Workspace.ID]; !exists {
		return fmt.Errorf("create cluster: %w", ErrWorkspaceNotFound)
	}
	if _, exists := s.clusters[cluster.ID]; exists {
		return fmt.Errorf("create cluster: %w", ErrAlreadyExists)
	}
	if s.clusterNameTaken(cluster.Workspace, cluster.ID, cluster.Name) {
		return fmt.Errorf("create cluster: %w", ErrAlreadyExists)
	}
	s.clusters[cluster.ID] = cloneCluster(cluster)
	return nil
}

func (s *MemoryStore) GetCluster(ctx context.Context, workspace Workspace, id uuid.UUID) (Cluster, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if err := ctx.Err(); err != nil {
		return Cluster{}, fmt.Errorf("get cluster: %w", err)
	}
	if err := workspace.Validate(); err != nil {
		return Cluster{}, fmt.Errorf("validate workspace ID: %w", err)
	}
	cluster, exists := s.clusters[id]
	if !exists || cluster.Workspace != workspace {
		return Cluster{}, fmt.Errorf("get cluster: %w", ErrNotFound)
	}
	return cloneCluster(cluster), nil
}

func (s *MemoryStore) ListClusters(ctx context.Context, workspace Workspace) ([]Cluster, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("list clusters: %w", err)
	}
	if err := workspace.Validate(); err != nil {
		return nil, fmt.Errorf("validate workspace ID: %w", err)
	}
	result := make([]Cluster, 0)
	for _, cluster := range s.clusters {
		if cluster.Workspace == workspace {
			result = append(result, cloneCluster(cluster))
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Name < result[j].Name
	})
	return result, nil
}

func (s *MemoryStore) RenameCluster(ctx context.Context, workspace Workspace, id uuid.UUID, name string) error {
	return s.updateCluster(ctx, workspace, id, func(cluster Cluster) UpdateParams {
		return UpdateParams{
			Name:          name,
			CredentialRef: cluster.CredentialRef,
			Kubernetes:    cluster.Kubernetes.Connection,
		}
	})
}

func (s *MemoryStore) UpdateCluster(ctx context.Context, workspace Workspace, id uuid.UUID, params UpdateParams) error {
	return s.updateCluster(ctx, workspace, id, func(Cluster) UpdateParams { return params })
}

func (s *MemoryStore) updateCluster(ctx context.Context, workspace Workspace, id uuid.UUID, buildParams func(Cluster) UpdateParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("update cluster: %w", err)
	}
	if err := workspace.Validate(); err != nil {
		return fmt.Errorf("validate workspace ID: %w", err)
	}
	cluster, exists := s.clusters[id]
	if !exists || cluster.Workspace != workspace {
		return fmt.Errorf("update cluster: %w", ErrNotFound)
	}
	if err := cluster.ApplyUpdate(buildParams(cluster)); err != nil {
		return fmt.Errorf("apply cluster update: %w", err)
	}
	if s.clusterNameTaken(workspace, id, cluster.Name) {
		return fmt.Errorf("update cluster: %w", ErrAlreadyExists)
	}
	s.clusters[id] = cluster
	return nil
}

func (s *MemoryStore) DeleteCluster(ctx context.Context, workspace Workspace, id uuid.UUID) (Cluster, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Cluster{}, fmt.Errorf("delete cluster: %w", err)
	}
	if err := workspace.Validate(); err != nil {
		return Cluster{}, fmt.Errorf("validate workspace: %w", err)
	}
	cluster, exists := s.clusters[id]
	if !exists || cluster.Workspace != workspace {
		return Cluster{}, fmt.Errorf("delete cluster: %w", ErrNotFound)
	}
	delete(s.clusters, id)
	return cluster, nil
}

func (s *MemoryStore) UpdateClusterConnection(ctx context.Context, workspace Workspace, id uuid.UUID, expectedUpdate time.Time, params UpdateParams, report *ValidationResult) (Cluster, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Cluster{}, fmt.Errorf("update cluster connection: %w", err)
	}
	if err := workspace.Validate(); err != nil {
		return Cluster{}, fmt.Errorf("validate workspace: %w", err)
	}
	previous, exists := s.clusters[id]
	if !exists || previous.Workspace != workspace {
		return Cluster{}, fmt.Errorf("get cluster: %w", ErrNotFound)
	}
	if !previous.UpdatedAt.Equal(expectedUpdate) {
		return Cluster{}, fmt.Errorf("compare connection revision: %w", ErrValidationConflict)
	}
	changed := previous.CredentialRef != params.CredentialRef || previous.Kubernetes.Connection != params.Kubernetes
	if changed && previous.Kubernetes.KubeSystemUID != "" && report == nil {
		return Cluster{}, fmt.Errorf("verified connection changes require a validation report: %w", ErrInvalidCluster)
	}
	updated := previous
	if err := updated.ApplyUpdate(params); err != nil {
		return Cluster{}, fmt.Errorf("apply connection update: %w", err)
	}
	if report != nil {
		if report.Status != ValidationReady || report.CheckedAt.Before(expectedUpdate) {
			return Cluster{}, fmt.Errorf("connection update requires a successful current report: %w", ErrInvalidCluster)
		}
		committedAt := updated.UpdatedAt
		if err := updated.applyValidation(*report); err != nil {
			return Cluster{}, fmt.Errorf("apply connection report: %w", err)
		}
		// The report records the probe time, not the revision at which it was committed.
		if committedAt.After(updated.UpdatedAt) {
			updated.UpdatedAt = committedAt
		}
	}
	if !updated.UpdatedAt.After(previous.UpdatedAt) {
		updated.UpdatedAt = previous.UpdatedAt.Add(time.Nanosecond)
	}
	if s.clusterNameTaken(workspace, id, updated.Name) {
		return Cluster{}, fmt.Errorf("update cluster: %w", ErrAlreadyExists)
	}
	s.clusters[id] = cloneCluster(updated)
	return cloneCluster(previous), nil
}

func (s *MemoryStore) SaveClusterValidation(ctx context.Context, workspace Workspace, id uuid.UUID, expectedUpdate time.Time, result ValidationResult) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("save validation: %w", err)
	}
	if err := workspace.Validate(); err != nil {
		return fmt.Errorf("validate workspace: %w", err)
	}
	cluster, exists := s.clusters[id]
	if !exists || cluster.Workspace != workspace {
		return fmt.Errorf("get cluster: %w", ErrNotFound)
	}
	if !cluster.UpdatedAt.Equal(expectedUpdate) {
		return fmt.Errorf("compare validation revision: %w", ErrValidationConflict)
	}
	if err := cluster.applyValidation(result); err != nil {
		return fmt.Errorf("apply connection result: %w", err)
	}
	s.clusters[id] = cloneCluster(cluster)
	return nil
}

// clusterNameTaken requires the store lock to be held.
func (s *MemoryStore) clusterNameTaken(workspace Workspace, id uuid.UUID, name string) bool {
	for _, cluster := range s.clusters {
		if cluster.ID != id && cluster.Workspace == workspace && cluster.Name == name {
			return true
		}
	}
	return false
}

func cloneCluster(cluster Cluster) Cluster {
	// A struct copy still shares report pointers and slices with the stored value.
	if cluster.LastValidationAt != nil {
		cluster.LastValidationAt = new(*cluster.LastValidationAt)
	}
	if cluster.LastValidation != nil {
		result := *cluster.LastValidation
		result.Checks = append([]AccessCheck(nil), result.Checks...)
		cluster.LastValidation = &result
	}
	return cluster
}
