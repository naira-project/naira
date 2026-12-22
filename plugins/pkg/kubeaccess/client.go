package kubeaccess

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// newTargetClient authenticates only with the supplied kubeconfig, without local or in-cluster fallback.
func newTargetClient(
	kubeconfig []byte,
	endpoint, contextName string,
	policy *TargetPolicy,
) (*kubernetes.Clientset, Check) {
	config, failure := loadKubeconfig(kubeconfig, contextName)
	if config == nil {
		return nil, failure
	}
	return clientForConfig(config, endpoint, policy)
}

// clientForConfig requires a kubeconfig with a selected context, cluster and user.
func clientForConfig(
	config *clientcmdapi.Config,
	endpoint string,
	policy *TargetPolicy,
) (*kubernetes.Clientset, Check) {
	selected := config.Contexts[config.CurrentContext]
	cluster, user := config.Clusters[selected.Cluster], config.AuthInfos[selected.AuthInfo]
	server, parseErr := url.Parse(cluster.Server)
	if parseErr != nil || server.Scheme != "https" || server.Hostname() == "" || server.User != nil || server.RawQuery != "" || server.Fragment != "" ||
		strings.TrimRight(cluster.Server, "/") != strings.TrimRight(endpoint, "/") {
		return nil, failed("configuration", "ENDPOINT_MISMATCH", "The registered HTTPS endpoint must match the selected kubeconfig server.")
	}
	// A kubeconfig can execute programs or read backend files; accept only embedded credentials.
	if cluster.InsecureSkipTLSVerify || cluster.ProxyURL != "" || cluster.CertificateAuthority != "" ||
		user.Exec != nil || user.AuthProvider != nil || user.TokenFile != "" || user.ClientCertificate != "" || user.ClientKey != "" ||
		user.Impersonate != "" || len(user.ImpersonateGroups) != 0 || len(user.ImpersonateUserExtra) != 0 || user.ImpersonateUID != "" {
		return nil, failed("configuration", "UNSAFE_CONFIG", "Use embedded credentials and verified TLS; exec, auth providers, impersonation, file references and proxies are not supported.")
	}
	hasCertificate := len(user.ClientCertificateData) != 0
	hasKey := len(user.ClientKeyData) != 0
	if user.Username != "" || user.Password != "" || user.Token != "" && (hasCertificate || hasKey) {
		return nil, failed("configuration", "UNSAFE_CONFIG", "Use either an embedded token or a client certificate and key; mixed methods and basic authentication are not supported.")
	}
	if hasCertificate != hasKey {
		return nil, failed("configuration", "INVALID_CONFIG", "Client certificate authentication requires both an embedded certificate and private key.")
	}
	if strings.TrimSpace(user.Token) == "" && !hasCertificate {
		return nil, failed("configuration", "MISSING_CREDENTIAL", "Kubeconfig must contain an embedded token or a client certificate and private key.")
	}
	clientConfig := clientcmd.NewNonInteractiveClientConfig(*config, config.CurrentContext, &clientcmd.ConfigOverrides{}, nil)
	targetConfig, err := clientConfig.ClientConfig()
	if err != nil {
		return nil, failed("configuration", "INVALID_CONFIG", "Cannot build the selected Kubernetes connection.")
	}
	targetConfig.Timeout = 8 * time.Second
	// Environment proxies could bypass direct-target checks or forward credentials elsewhere.
	targetConfig.Proxy = func(*http.Request) (*url.URL, error) { return nil, nil }
	if policy != nil {
		policy.apply(targetConfig)
	}
	targetClient, err := kubernetes.NewForConfig(targetConfig)
	if err != nil {
		return nil, failed("configuration", "INVALID_CONFIG", "Cannot initialize the Kubernetes client.")
	}
	return targetClient, Check{
		Name:    "configuration",
		Passed:  true,
		Code:    "OK",
		Message: "Selected kubeconfig and endpoint accepted.",
	}
}
