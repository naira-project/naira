package kubeaccess

import (
	"errors"
	"fmt"

	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// MaxKubeconfigBytes bounds credentials before parsing and storage.
const MaxKubeconfigBytes = 512 << 10

var ErrInvalidKubeconfig = errors.New("invalid or unsupported kubeconfig")

// loadKubeconfig keeps only the selected context, cluster and user.
// If it returns nil, the check describes the failure.
func loadKubeconfig(data []byte, contextName string) (*clientcmdapi.Config, Check) {
	config, err := clientcmd.Load(data)
	if err != nil {
		return nil, failed("configuration", "INVALID_CONFIG", "Cannot parse kubeconfig.")
	}
	if contextName == "" {
		contextName = config.CurrentContext
	}
	selected := config.Contexts[contextName]
	if selected == nil || config.Clusters[selected.Cluster] == nil || config.AuthInfos[selected.AuthInfo] == nil {
		return nil, failed("configuration", "INVALID_CONTEXT", "The selected context, cluster or user is missing.")
	}
	target := clientcmdapi.NewConfig()
	target.CurrentContext = contextName
	target.Contexts[contextName] = selected
	target.Clusters[selected.Cluster] = config.Clusters[selected.Cluster]
	target.AuthInfos[selected.AuthInfo] = config.AuthInfos[selected.AuthInfo]
	return target, Check{}
}

// PrepareKubeconfig validates without network access and retains only the selected context.
// Returned errors contain no input values. Clear the returned bytes after use.
func PrepareKubeconfig(data []byte, contextName string) ([]byte, string, string, error) {
	if len(data) == 0 || len(data) > MaxKubeconfigBytes {
		return nil, "", "", fmt.Errorf("check kubeconfig size: %w", ErrInvalidKubeconfig)
	}
	config, _ := loadKubeconfig(data, contextName)
	if config == nil {
		return nil, "", "", fmt.Errorf("load kubeconfig: %w", ErrInvalidKubeconfig)
	}
	selected := config.Contexts[config.CurrentContext]
	endpoint := config.Clusters[selected.Cluster].Server
	if _, check := clientForConfig(config, endpoint, nil); !check.Passed {
		return nil, "", "", fmt.Errorf("validate kubeconfig connection: %w", ErrInvalidKubeconfig)
	}
	prepared, err := clientcmd.Write(*config)
	if err != nil || len(prepared) > MaxKubeconfigBytes {
		return nil, "", "", fmt.Errorf("encode selected kubeconfig: %w", ErrInvalidKubeconfig)
	}
	return prepared, endpoint, config.CurrentContext, nil
}
