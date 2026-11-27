package clusters

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/naira-project/naira/catalog/internal/clusterregistry/connectiontest"
	"github.com/naira-project/naira/plugins/pkg/kubeaccess"
)

// UploadService stores uploaded kubeconfigs separately from cluster metadata.
// All authenticated callers share credentials in the temporary test workspace.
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

// Create validates offline, stores credentials and creates a pending registration.
func (s *UploadService) Create(ctx context.Context, caller clusterregistry.Caller, workspace clusterregistry.Workspace, name string, data []byte, contextName string) (clusterregistry.Cluster, error) {
	if err := s.registrations.CheckAccess(ctx, caller, workspace); err != nil {
		return clusterregistry.Cluster{}, fmt.Errorf("authorize credential upload: %w", err)
	}
	prepared, endpoint, selectedContext, err := kubeaccess.PrepareKubeconfig(data, contextName)
	if err != nil {
		return clusterregistry.Cluster{}, fmt.Errorf("prepare uploaded kubeconfig: %w", err)
	}
	defer clear(prepared)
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
	reference, err := s.kubeconfigs.Create(ctx, workspace, cluster.ID, prepared)
	if err != nil {
		return clusterregistry.Cluster{}, fmt.Errorf("store uploaded kubeconfig: %w", err)
	}
	cluster.CredentialRef = reference
	if err := s.store.Create(ctx, cluster); err != nil {
		return clusterregistry.Cluster{}, s.rollback(ctx, workspace, reference, err)
	}
	return cluster, nil
}

func (s *UploadService) rollback(ctx context.Context, workspace clusterregistry.Workspace, reference string, cause error) error {
	// Client disconnects must not cancel cleanup of credentials already written.
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	if err := s.kubeconfigs.Delete(cleanupCtx, workspace, reference); err != nil {
		return fmt.Errorf("save registration and clean credentials: %w", errors.Join(cause, err))
	}
	return fmt.Errorf("save registration: %w", cause)
}

// Update preserves credentials when data is empty; replacements invalidate validation.
// A cleanup error can follow a successful update; the new credentials remain selected.
func (s *UploadService) Update(ctx context.Context, caller clusterregistry.Caller, workspace clusterregistry.Workspace, id uuid.UUID, name string, data []byte, contextName string) error {
	// Serialize replacements so cleanup cannot delete credentials selected by another update.
	s.mu.Lock()
	defer s.mu.Unlock()
	cluster, err := s.registrations.Get(ctx, caller, workspace, id)
	if err != nil {
		return fmt.Errorf("get registration for upload: %w", err)
	}
	params := clusterregistry.UpdateParams{
		Name:          name,
		CredentialRef: cluster.CredentialRef,
		Kubernetes:    cluster.Kubernetes.Connection,
	}
	if len(data) != 0 {
		prepared, endpoint, selectedContext, err := kubeaccess.PrepareKubeconfig(data, contextName)
		if err != nil {
			return fmt.Errorf("prepare replacement kubeconfig: %w", err)
		}
		defer clear(prepared)
		params.Kubernetes = clusterregistry.KubernetesConnection{
			APIEndpoint: endpoint,
			Context:     selectedContext,
		}
		candidate := cluster
		if err := candidate.ApplyUpdate(params); err != nil {
			return fmt.Errorf("validate replacement registration: %w", err)
		}
		params.CredentialRef, err = s.kubeconfigs.Create(ctx, workspace, id, prepared)
		if err != nil {
			return fmt.Errorf("store replacement kubeconfig: %w", err)
		}
	}
	if err := s.registrations.Update(ctx, caller, workspace, id, params); err != nil {
		if params.CredentialRef != cluster.CredentialRef {
			return s.rollback(ctx, workspace, params.CredentialRef, err)
		}
		return fmt.Errorf("update registration: %w", err)
	}
	if params.CredentialRef != cluster.CredentialRef && connectiontest.IsManagedReference(cluster.CredentialRef) {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
		defer cancel()
		if err := s.kubeconfigs.Delete(cleanupCtx, workspace, cluster.CredentialRef); err != nil {
			return fmt.Errorf("registration updated but old credential cleanup failed: %w", err)
		}
	}
	return nil
}
