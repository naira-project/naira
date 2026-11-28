package clusters

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/naira-project/naira/catalog/internal/clusterregistry/connectiontest"
	"github.com/naira-project/naira/plugins/pkg/kubeaccess"
)

// UploadService stores uploaded kubeconfigs separately from cluster metadata.
type UploadService struct {
	mu            sync.Mutex
	registrations *clusterregistry.Service
	store         clusterregistry.Store
	kubeconfigs   *connectiontest.ManagedKubeconfigStore
}

// NewUploadService requires the registration service and its backing store.
func NewUploadService(registrations *clusterregistry.Service, store clusterregistry.Store, kubeconfigs *connectiontest.ManagedKubeconfigStore) *UploadService {
	return &UploadService{
		registrations: registrations,
		store:         store,
		kubeconfigs:   kubeconfigs,
	}
}

// CreateClusterWithKubeconfig validates offline, stores credentials and creates a pending registration.
func (s *UploadService) CreateClusterWithKubeconfig(ctx context.Context, caller clusterregistry.Caller, workspace clusterregistry.Workspace, name string, data []byte, contextName string) (clusterregistry.Cluster, error) {
	if err := s.registrations.CheckWorkspaceAccess(ctx, caller, workspace); err != nil {
		return clusterregistry.Cluster{}, fmt.Errorf("authorize credential upload: %w", err)
	}
	prepared, endpoint, selectedContext, err := kubeaccess.PrepareKubeconfig(data, contextName)
	if err != nil {
		return clusterregistry.Cluster{}, fmt.Errorf("prepare uploaded kubeconfig: %w", err)
	}
	defer clear(prepared)
	// Validate the registration before writing the Secret, which needs its ID.
	// The placeholder reference is never persisted.
	cluster, err := clusterregistry.NewCluster(clusterregistry.CreateParams{
		Name:          name,
		Workspace:     workspace,
		CredentialRef: "pending-upload",
		Kubernetes: clusterregistry.KubernetesConnection{
			APIEndpoint: endpoint,
			Context:     selectedContext,
		},
	})
	if err != nil {
		return clusterregistry.Cluster{}, fmt.Errorf("validate registration: %w", err)
	}
	// Secret storage and registration storage have no shared transaction; failures need cleanup.
	reference, err := s.kubeconfigs.CreateKubeconfig(ctx, workspace, cluster.ID, prepared)
	if err != nil {
		return clusterregistry.Cluster{}, fmt.Errorf("store uploaded kubeconfig: %w", err)
	}
	cluster.CredentialRef = reference
	if err := s.store.CreateCluster(ctx, cluster); err != nil {
		return clusterregistry.Cluster{}, s.rollbackKubeconfig(ctx, workspace, reference, err)
	}
	return cluster, nil
}

func (s *UploadService) rollbackKubeconfig(ctx context.Context, workspace clusterregistry.Workspace, reference string, cause error) error {
	// Client disconnects must not cancel cleanup of credentials already written.
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	if err := s.kubeconfigs.DeleteKubeconfig(cleanupCtx, workspace, reference); err != nil {
		return fmt.Errorf("save registration and clean credentials: %w", errors.Join(cause, err))
	}
	return fmt.Errorf("save registration: %w", cause)
}

// ReplaceKubeconfig swaps credentials and invalidates validation. Failure to remove
// the old Secret after the swap is logged without failing the replacement.
func (s *UploadService) ReplaceKubeconfig(ctx context.Context, caller clusterregistry.Caller, workspace clusterregistry.Workspace, id uuid.UUID, name string, data []byte, contextName string) error {
	previous, rejectedRef, err := s.swapKubeconfig(ctx, caller, workspace, id, name, data, contextName)
	if err != nil {
		if rejectedRef != "" {
			return s.rollbackKubeconfig(ctx, workspace, rejectedRef, err)
		}
		return fmt.Errorf("swap kubeconfig: %w", err)
	}
	s.cleanupManagedCredentials(ctx, previous)
	return nil
}

// swapKubeconfig returns the previous registration on success or the new reference
// to roll back if it was written but not selected.
func (s *UploadService) swapKubeconfig(ctx context.Context, caller clusterregistry.Caller, workspace clusterregistry.Workspace, id uuid.UUID, name string, data []byte, contextName string) (clusterregistry.Cluster, string, error) {
	// Serialize replacements with each other and with deletion.
	s.mu.Lock()
	defer s.mu.Unlock()
	cluster, err := s.registrations.GetCluster(ctx, caller, workspace, id)
	if err != nil {
		return clusterregistry.Cluster{}, "", fmt.Errorf("get registration for upload: %w", err)
	}
	prepared, endpoint, selectedContext, err := kubeaccess.PrepareKubeconfig(data, contextName)
	if err != nil {
		return clusterregistry.Cluster{}, "", fmt.Errorf("prepare replacement kubeconfig: %w", err)
	}
	defer clear(prepared)
	params := clusterregistry.UpdateParams{
		Name:          name,
		CredentialRef: cluster.CredentialRef,
		Kubernetes: clusterregistry.KubernetesConnection{
			APIEndpoint: endpoint,
			Context:     selectedContext,
		},
	}
	candidate := cluster
	if err := candidate.ApplyUpdate(params); err != nil {
		return clusterregistry.Cluster{}, "", fmt.Errorf("validate replacement registration: %w", err)
	}
	// Keep the old Secret until the registration points to the new one.
	params.CredentialRef, err = s.kubeconfigs.CreateKubeconfig(ctx, workspace, id, prepared)
	if err != nil {
		return clusterregistry.Cluster{}, "", fmt.Errorf("store replacement kubeconfig: %w", err)
	}
	if err := s.registrations.UpdateCluster(ctx, caller, workspace, id, params); err != nil {
		return clusterregistry.Cluster{}, params.CredentialRef, fmt.Errorf("update registration: %w", err)
	}
	return cluster, "", nil
}

// DeleteCluster removes a registration and attempts to remove its uploaded Secret, if any.
func (s *UploadService) DeleteCluster(ctx context.Context, caller clusterregistry.Caller, workspace clusterregistry.Workspace, id uuid.UUID) error {
	// Keep deletion and replacement in order so cleanup uses the last selected reference.
	s.mu.Lock()
	cluster, err := s.registrations.DeleteCluster(ctx, caller, workspace, id)
	s.mu.Unlock()
	if err != nil {
		return fmt.Errorf("delete registration: %w", err)
	}
	s.cleanupManagedCredentials(ctx, cluster)
	return nil
}

// DeleteWorkspace removes an owned workspace and attempts to clean up all its uploaded Secrets.
func (s *UploadService) DeleteWorkspace(ctx context.Context, caller clusterregistry.Caller, workspace clusterregistry.Workspace) error {
	// Wait for replacements before collecting the references to clean up.
	s.mu.Lock()
	// Take the cleanup list from the deletion itself, not an earlier snapshot:
	// a concurrent upload may have registered another cluster in the meantime.
	deleted, err := s.registrations.DeleteWorkspace(ctx, caller, workspace)
	s.mu.Unlock()
	if err != nil {
		return fmt.Errorf("delete workspace: %w", err)
	}
	s.cleanupManagedCredentials(ctx, deleted...)
	return nil
}

func (s *UploadService) cleanupManagedCredentials(ctx context.Context, clusters ...clusterregistry.Cluster) {
	// Each retired reference is unique and cannot become active again, so no lock is needed.
	// Bound the whole batch independently of the request that committed the deletion.
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	for _, cluster := range clusters {
		if !connectiontest.IsManagedReference(cluster.CredentialRef) {
			continue
		}
		if err := s.kubeconfigs.DeleteKubeconfig(cleanupCtx, cluster.Workspace, cluster.CredentialRef); err != nil {
			log.Printf("old credential cleanup failed for cluster %s in workspace %q: %v", cluster.ID, cluster.Workspace.ID, err)
		}
	}
}
