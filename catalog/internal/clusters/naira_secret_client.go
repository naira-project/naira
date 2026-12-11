package clusters

import (
	"fmt"
	"time"

	corev1 "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
)

// newNairaSecretClient uses Naira's ServiceAccount to manage Secrets in its own cluster.
// It does not authenticate to registered target clusters.
func newNairaSecretClient() (corev1.SecretsGetter, error) {
	config, err := rest.InClusterConfig()
	if err != nil {
		return nil, fmt.Errorf("load in-cluster configuration: %w", err)
	}
	config.Timeout = 8 * time.Second
	nairaSecrets, err := corev1.NewForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("initialize Kubernetes client: %w", err)
	}
	return nairaSecrets, nil
}
