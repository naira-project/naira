// Package clusters manages uploaded cluster credentials and configures the registry.
package clusters

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/naira-project/naira/catalog/internal/clusterregistry/connectiontest"
	"github.com/naira-project/naira/plugins/pkg/kubeaccess"
	corev1 "k8s.io/client-go/kubernetes/typed/core/v1"
)

// Registry groups registration, validation and credential management.
// Registrations and ConnectionTests are required and must share a store.
// A nil Uploads disables kubeconfig uploads.
type Registry struct {
	Registrations   *clusterregistry.Service
	ConnectionTests *connectiontest.Service
	Uploads         *UploadService
}

// ValidatePendingRegistration checks a pending revision after an authorized write.
// Supply the saved registration, never request data. Failure to record the result
// does not invalidate the write.
func (r *Registry) ValidatePendingRegistration(
	ctx context.Context,
	registration clusterregistry.Cluster,
	logger *log.Logger,
) {
	if registration.ValidationStatus != clusterregistry.ValidationPending {
		return
	}
	// Allow the probe and its result to finish even if the client disconnects.
	testCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 35*time.Second)
	defer cancel()
	err := r.ConnectionTests.TestSavedRevision(testCtx, registration)
	if err != nil && !errors.Is(err, connectiontest.ErrUnavailable) && logger != nil {
		logger.Printf("connection test not recorded for registration %s: %v", registration.ID, err)
	}
}

// DeleteCluster removes the registration and attempts to clean up its uploaded kubeconfig.
func (r *Registry) DeleteCluster(
	ctx context.Context,
	caller clusterregistry.Caller,
	workspace clusterregistry.Workspace,
	id uuid.UUID,
) error {
	deleted, err := r.Registrations.DeleteCluster(ctx, caller, workspace, id)
	if err != nil {
		return fmt.Errorf("delete registration: %w", err)
	}
	if r.Uploads != nil {
		r.Uploads.cleanupManagedCredentials(ctx, deleted)
	}
	return nil
}

// DeleteWorkspace removes an owned workspace and all its cluster registrations.
// Uploaded credentials are cleaned up on a best-effort basis.
func (r *Registry) DeleteWorkspace(
	ctx context.Context,
	caller clusterregistry.Caller,
	workspace clusterregistry.Workspace,
) error {
	// Use the committed deletion, not an earlier snapshot that might miss concurrent uploads.
	deleted, err := r.Registrations.DeleteWorkspace(ctx, caller, workspace)
	if err != nil {
		return fmt.Errorf("delete workspace: %w", err)
	}
	if r.Uploads != nil {
		r.Uploads.cleanupManagedCredentials(ctx, deleted...)
	}
	return nil
}

// New creates an in-memory registry. An empty upload namespace disables uploads
// and connection tests; otherwise it requires in-cluster configuration and a
// namespace dedicated to Naira-managed credentials.
// Restarts lose registrations, not the uploaded Secrets stored in Kubernetes.
func New(uploadNamespace string) (*Registry, error) {
	var secrets corev1.SecretInterface
	if uploadNamespace != "" {
		client, err := newNairaSecretClient()
		if err != nil {
			return nil, fmt.Errorf("create Naira's Secret client: %w", err)
		}
		secrets = client.Secrets(uploadNamespace)
	}
	return newRegistry(secrets), nil
}

func newRegistry(secrets corev1.SecretInterface) *Registry {
	store := clusterregistry.NewMemoryStore()
	registrations := clusterregistry.NewService(store)
	var probe connectiontest.ProbeFunc
	var uploads *UploadService
	if secrets != nil {
		managed := NewManagedKubeconfigStore(secrets)
		policy := &kubeaccess.TargetPolicy{BlockedEndpoints: []string{"https://kubernetes.default.svc"}}
		if host := os.Getenv("KUBERNETES_SERVICE_HOST"); host != "" {
			policy.BlockedEndpoints = append(policy.BlockedEndpoints, "https://"+net.JoinHostPort(host, "443"))
		}
		probe = connectiontest.NewKubernetesTester(managed.LoadKubeconfig, policy).ProbeConnection
		uploads = NewUploadService(registrations, store.CreateCluster, managed, probe)
	}
	return &Registry{
		Registrations:   registrations,
		ConnectionTests: connectiontest.NewService(registrations, store.SaveClusterValidation, probe),
		Uploads:         uploads,
	}
}
