package clusters

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/naira-project/naira/catalog/internal/clusterregistry/connectiontest"
	"github.com/naira-project/naira/plugins/pkg/kubeaccess"
)

// UploadService stores uploaded kubeconfigs separately from cluster metadata.
type UploadService struct {
	registrations *clusterregistry.Service
	store         clusterregistry.Store
	kubeconfigs   *connectiontest.ManagedKubeconfigStore
	probe         connectiontest.ProbeFunc
}

// NewUploadService requires the registration service and its backing store.
func NewUploadService(registrations *clusterregistry.Service, store clusterregistry.Store, kubeconfigs *connectiontest.ManagedKubeconfigStore, probe connectiontest.ProbeFunc) *UploadService {
	return &UploadService{
		registrations: registrations,
		store:         store,
		kubeconfigs:   kubeconfigs,
		probe:         probe,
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

// ReplaceKubeconfig validates verified installations before swapping credentials.
// A failed candidate leaves the current registration and validation untouched.
// An unverified installation is saved as pending for a post-save test.
func (s *UploadService) ReplaceKubeconfig(ctx context.Context, caller clusterregistry.Caller, workspace clusterregistry.Workspace, id uuid.UUID, name string, data []byte, contextName string) (clusterregistry.Cluster, error) {
	cluster, err := s.registrations.GetCluster(ctx, caller, workspace, id)
	if err != nil {
		return clusterregistry.Cluster{}, fmt.Errorf("get registration for upload: %w", err)
	}
	prepared, endpoint, selectedContext, err := kubeaccess.PrepareKubeconfig(data, contextName)
	if err != nil {
		return clusterregistry.Cluster{}, fmt.Errorf("prepare replacement kubeconfig: %w", err)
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
		return clusterregistry.Cluster{}, fmt.Errorf("validate replacement registration: %w", err)
	}
	// Keep the old Secret until the registration points to the new one.
	params.CredentialRef, err = s.kubeconfigs.CreateKubeconfig(ctx, workspace, id, prepared)
	if err != nil {
		return clusterregistry.Cluster{}, fmt.Errorf("store replacement kubeconfig: %w", err)
	}
	// The new Secret is reachable only through this candidate until the revision check succeeds.
	candidate.CredentialRef = params.CredentialRef
	report, err := connectiontest.ValidateReplacement(ctx, candidate, s.probe)
	if err != nil {
		return clusterregistry.Cluster{}, s.rollbackKubeconfig(ctx, workspace, params.CredentialRef, err)
	}
	updated, err := s.registrations.UpdateClusterConnection(ctx, caller, cluster, params, report)
	if err != nil {
		return clusterregistry.Cluster{}, s.rollbackKubeconfig(ctx, workspace, params.CredentialRef, err)
	}
	s.cleanupManagedCredentials(ctx, cluster)
	return updated, nil
}

// DeleteCluster removes a registration and attempts to remove its uploaded Secret, if any.
func (s *UploadService) DeleteCluster(ctx context.Context, caller clusterregistry.Caller, workspace clusterregistry.Workspace, id uuid.UUID) error {
	cluster, err := s.registrations.DeleteCluster(ctx, caller, workspace, id)
	if err != nil {
		return fmt.Errorf("delete registration: %w", err)
	}
	s.cleanupManagedCredentials(ctx, cluster)
	return nil
}

// DeleteWorkspace removes an owned workspace and attempts to clean up all its uploaded Secrets.
func (s *UploadService) DeleteWorkspace(ctx context.Context, caller clusterregistry.Caller, workspace clusterregistry.Workspace) error {
	// Take the cleanup list from the deletion itself, not an earlier snapshot:
	// a concurrent upload may have registered another cluster in the meantime.
	deleted, err := s.registrations.DeleteWorkspace(ctx, caller, workspace)
	if err != nil {
		return fmt.Errorf("delete workspace: %w", err)
	}
	s.cleanupManagedCredentials(ctx, deleted...)
	return nil
}

func (s *UploadService) cleanupManagedCredentials(ctx context.Context, clusters ...clusterregistry.Cluster) {
	// Each retired reference is unique and cannot become active again.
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
