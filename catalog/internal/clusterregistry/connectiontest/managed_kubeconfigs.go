package connectiontest

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/naira-project/naira/plugins/pkg/kubeaccess"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	typedcorev1 "k8s.io/client-go/kubernetes/typed/core/v1"
)

const managedPrefix = "managed-kubeconfig:"

var ErrManagedUnavailable = errors.New("managed kubeconfig storage is not configured")

// ManagedKubeconfigStore stores uploaded credentials in a dedicated namespace.
// The namespace must contain only Naira-managed credentials.
type ManagedKubeconfigStore struct {
	nairaSecrets typedcorev1.SecretInterface
}

func NewManagedKubeconfigStore(nairaSecrets typedcorev1.SecretInterface) *ManagedKubeconfigStore {
	return &ManagedKubeconfigStore{nairaSecrets: nairaSecrets}
}

// IsManagedReference reports whether a reference addresses uploaded credentials.
func IsManagedReference(reference string) bool {
	return strings.HasPrefix(reference, managedPrefix)
}

// CreateKubeconfig writes an immutable Secret with a generated name. It never overwrites existing credentials.
func (s *ManagedKubeconfigStore) CreateKubeconfig(ctx context.Context, workspace clusterregistry.Workspace, clusterID uuid.UUID, data []byte) (string, error) {
	if s == nil || s.nairaSecrets == nil {
		return "", fmt.Errorf("initialize credential storage: %w", ErrManagedUnavailable)
	}
	if err := workspace.Validate(); err != nil {
		return "", fmt.Errorf("validate credential workspace: %w", err)
	}
	if clusterID == uuid.Nil || len(data) == 0 || len(data) > kubeaccess.MaxKubeconfigBytes {
		return "", fmt.Errorf("validate uploaded credential: %w", kubeaccess.ErrInvalidKubeconfig)
	}
	// A fresh immutable Secret gives every credential replacement a new reference.
	id := uuid.NewString()
	_, err := s.nairaSecrets.Create(ctx, &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:   "cluster-" + id,
			Labels: map[string]string{"app.kubernetes.io/managed-by": "naira"},
			Annotations: map[string]string{
				"naira.io/workspace":    workspace.ID,
				"naira.io/registration": clusterID.String(),
			},
		},
		Immutable: new(true),
		Type:      corev1.SecretTypeOpaque,
		Data:      map[string][]byte{"kubeconfig": data},
	}, metav1.CreateOptions{})
	if err != nil {
		return "", fmt.Errorf("create credential Secret: %w", errCredentialUnavailable)
	}
	return managedPrefix + id, nil
}

func managedSecretName(reference string) (string, error) {
	id, err := uuid.Parse(strings.TrimPrefix(reference, managedPrefix))
	if err != nil || reference != managedPrefix+id.String() {
		return "", fmt.Errorf("parse managed reference: %w", errCredentialUnavailable)
	}
	return "cluster-" + id.String(), nil
}

// LoadKubeconfig returns credentials only when their stored workspace matches.
func (s *ManagedKubeconfigStore) LoadKubeconfig(ctx context.Context, workspace clusterregistry.Workspace, reference string) ([]byte, error) {
	secret, err := s.getManagedSecret(ctx, workspace, reference)
	if err != nil {
		return nil, fmt.Errorf("get managed credential: %w", err)
	}
	data := secret.Data["kubeconfig"]
	if len(data) == 0 || len(data) > kubeaccess.MaxKubeconfigBytes {
		return nil, fmt.Errorf("read managed kubeconfig: %w", errCredentialUnavailable)
	}
	return append([]byte(nil), data...), nil
}

func (s *ManagedKubeconfigStore) getManagedSecret(ctx context.Context, workspace clusterregistry.Workspace, reference string) (*corev1.Secret, error) {
	if s == nil || s.nairaSecrets == nil {
		return nil, fmt.Errorf("initialize credential storage: %w", ErrManagedUnavailable)
	}
	if err := workspace.Validate(); err != nil {
		return nil, fmt.Errorf("validate credential workspace: %w", err)
	}
	name, err := managedSecretName(reference)
	if err != nil {
		return nil, fmt.Errorf("resolve credential Secret: %w", err)
	}
	secret, err := s.nairaSecrets.Get(ctx, name, metav1.GetOptions{})
	if err != nil || secret.Labels["app.kubernetes.io/managed-by"] != "naira" || secret.Annotations["naira.io/workspace"] != workspace.ID {
		return nil, fmt.Errorf("read credential Secret: %w", errCredentialUnavailable)
	}
	return secret, nil
}

// DeleteKubeconfig removes only a managed Secret in the supplied workspace.
func (s *ManagedKubeconfigStore) DeleteKubeconfig(ctx context.Context, workspace clusterregistry.Workspace, reference string) error {
	secret, err := s.getManagedSecret(ctx, workspace, reference)
	if err != nil {
		return fmt.Errorf("get credential for deletion: %w", err)
	}
	err = s.nairaSecrets.Delete(ctx, secret.Name, metav1.DeleteOptions{
		// Do not delete a different Secret recreated under the same name after the read.
		Preconditions: &metav1.Preconditions{UID: &secret.UID},
	})
	if err != nil {
		return fmt.Errorf("delete credential Secret: %w", errCredentialUnavailable)
	}
	return nil
}
