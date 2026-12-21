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

// PrepareKubeconfig validates without network access and retains only the selected context.
// Returned errors contain no input values. Clear the returned bytes after use.
func PrepareKubeconfig(data []byte, contextName string) ([]byte, string, string, error) {
	if len(data) == 0 || len(data) > MaxKubeconfigBytes {
		return nil, "", "", fmt.Errorf("check kubeconfig size: %w", ErrInvalidKubeconfig)
	}
	config, err := clientcmd.Load(data)
	if err != nil {
		return nil, "", "", fmt.Errorf("parse kubeconfig: %w", ErrInvalidKubeconfig)
	}
	if contextName == "" {
		contextName = config.CurrentContext
	}
	selected := config.Contexts[contextName]
	if selected == nil || config.Clusters[selected.Cluster] == nil || config.AuthInfos[selected.AuthInfo] == nil {
		return nil, "", "", fmt.Errorf("select kubeconfig context: %w", ErrInvalidKubeconfig)
	}
	endpoint := config.Clusters[selected.Cluster].Server
	if _, check := newTargetClient(data, endpoint, contextName, nil); !check.Passed {
		return nil, "", "", fmt.Errorf("validate kubeconfig connection: %w", ErrInvalidKubeconfig)
	}
	// Other contexts may contain unrelated credentials; an upload must not retain them.
	selectedConfig := clientcmdapi.NewConfig()
	selectedConfig.CurrentContext = contextName
	selectedConfig.Contexts[contextName] = selected.DeepCopy()
	selectedConfig.Clusters[selected.Cluster] = config.Clusters[selected.Cluster].DeepCopy()
	selectedConfig.AuthInfos[selected.AuthInfo] = config.AuthInfos[selected.AuthInfo].DeepCopy()
	prepared, err := clientcmd.Write(*selectedConfig)
	if err != nil || len(prepared) > MaxKubeconfigBytes {
		return nil, "", "", fmt.Errorf("encode selected kubeconfig: %w", ErrInvalidKubeconfig)
	}
	return prepared, endpoint, contextName, nil
}
