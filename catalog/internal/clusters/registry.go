// Package clusters configures cluster registrations and connection testing.
package clusters

import (
	"context"
	"fmt"
	"net"
	"os"

	"github.com/google/uuid"
	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/naira-project/naira/catalog/internal/clusterregistry/connectiontest"
	"github.com/naira-project/naira/plugins/pkg/kubeaccess"
	corev1 "k8s.io/client-go/kubernetes/typed/core/v1"
)

// Registry groups cluster management and connection tests sharing one store.
// Both services must be non-nil and use the same backing store.
type Registry struct {
	Registrations   *clusterregistry.Service
	ConnectionTests *connectiontest.Service
	Uploads         *UploadService
}

// DeleteCluster removes the registration and attempts to clean up its uploaded kubeconfig.
func (r *Registry) DeleteCluster(ctx context.Context, caller clusterregistry.Caller, workspace clusterregistry.Workspace, id uuid.UUID) error {
	if r.Uploads != nil {
		if err := r.Uploads.DeleteCluster(ctx, caller, workspace, id); err != nil {
			return fmt.Errorf("delete registration and managed credentials: %w", err)
		}
		return nil
	}
	if _, err := r.Registrations.DeleteCluster(ctx, caller, workspace, id); err != nil {
		return fmt.Errorf("delete registration: %w", err)
	}
	return nil
}

// DeleteWorkspace removes an owned workspace and all its cluster registrations.
// Uploaded credentials are cleaned up on a best-effort basis.
func (r *Registry) DeleteWorkspace(ctx context.Context, caller clusterregistry.Caller, workspace clusterregistry.Workspace) error {
	if r.Uploads != nil {
		if err := r.Uploads.DeleteWorkspace(ctx, caller, workspace); err != nil {
			return fmt.Errorf("delete workspace and managed credentials: %w", err)
		}
		return nil
	}
	if _, err := r.Registrations.DeleteWorkspace(ctx, caller, workspace); err != nil {
		return fmt.Errorf("delete workspace: %w", err)
	}
	return nil
}

// New creates an in-memory registry with workspace-scoped credential allowlists.
// Nonempty allowlists or an upload namespace require in-cluster configuration.
// The upload namespace must be dedicated to Naira-managed credentials.
// Restarts lose registrations, not the uploaded Secrets stored in Kubernetes.
func New(credentialSecrets map[string][]string, uploadNamespace ...string) (*Registry, error) {
	var nairaSecrets corev1.SecretsGetter
	if len(uploadNamespace) != 0 && uploadNamespace[0] != "" {
		var err error
		nairaSecrets, err = newNairaSecretClient()
		if err != nil {
			return nil, fmt.Errorf("create managed Secret client: %w", err)
		}
	}
	for _, references := range credentialSecrets {
		if len(references) == 0 || nairaSecrets != nil {
			continue
		}
		var err error
		nairaSecrets, err = newNairaSecretClient()
		if err != nil {
			return nil, fmt.Errorf("create Naira's Secret client: %w", err)
		}
		break
	}
	registry, err := newRegistry(credentialSecrets, nairaSecrets, uploadNamespace...)
	if err != nil {
		return nil, fmt.Errorf("initialize cluster services: %w", err)
	}
	return registry, nil
}

func newRegistry(credentialSecrets map[string][]string, nairaSecrets corev1.SecretsGetter, uploadNamespace ...string) (*Registry, error) {
	registry, err := registryWithStore(clusterregistry.NewMemoryStore(), credentialSecrets, nairaSecrets, uploadNamespace...)
	if err != nil {
		return nil, fmt.Errorf("configure in-memory registry: %w", err)
	}
	return registry, nil
}

func registryWithStore(store clusterregistry.Store, credentialSecrets map[string][]string, nairaSecrets corev1.SecretsGetter, uploadNamespace ...string) (*Registry, error) {
	kubeconfigs, err := connectiontest.NewSecretKubeconfigSource(nairaSecrets, credentialSecrets)
	if err != nil {
		return nil, fmt.Errorf("configure cluster credentials: %w", err)
	}
	registrations := clusterregistry.NewService(store)
	tester := connectiontest.NewKubernetesTester(kubeconfigs.LoadKubeconfig)
	probe := tester.ProbeConnection
	var uploads *UploadService
	if len(uploadNamespace) != 0 && uploadNamespace[0] != "" {
		if nairaSecrets == nil {
			return nil, fmt.Errorf("initialize uploaded credentials: %w", connectiontest.ErrManagedUnavailable)
		}
		managed := connectiontest.NewManagedKubeconfigStore(nairaSecrets.Secrets(uploadNamespace[0]))
		uploads = NewUploadService(registrations, store, managed)
		policy := kubeaccess.TargetPolicy{BlockedEndpoints: []string{"https://kubernetes.default.svc"}}
		if host := os.Getenv("KUBERNETES_SERVICE_HOST"); host != "" {
			policy.BlockedEndpoints = append(policy.BlockedEndpoints, "https://"+net.JoinHostPort(host, "443"))
		}
		managedTester := connectiontest.NewKubernetesTester(managed.LoadKubeconfig, policy)
		// Operator-approved targets are trusted; uploads require extra network restrictions.
		probe = func(ctx context.Context, cluster clusterregistry.Cluster) clusterregistry.ValidationResult {
			if connectiontest.IsManagedReference(cluster.CredentialRef) {
				return managedTester.ProbeConnection(ctx, cluster)
			}
			return tester.ProbeConnection(ctx, cluster)
		}
	}
	return &Registry{
		Registrations:   registrations,
		ConnectionTests: connectiontest.NewService(registrations, store, probe),
		Uploads:         uploads,
	}, nil
}
