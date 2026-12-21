package connectiontest

import (
	"context"

	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/naira-project/naira/plugins/pkg/kubeaccess"
)

// LoadKubeconfigFunc returns an independent copy of credentials scoped to a workspace.
type LoadKubeconfigFunc func(
	ctx context.Context,
	workspace clusterregistry.Workspace,
	reference string,
) ([]byte, error)

// KubernetesTester checks external clusters with workspace-scoped kubeconfigs.
type KubernetesTester struct {
	loadKubeconfig LoadKubeconfigFunc
	policies       []kubeaccess.TargetPolicy
}

// NewKubernetesTester requires a configured loader. Policies restrict target network access.
func NewKubernetesTester(
	loadKubeconfig LoadKubeconfigFunc,
	policies ...kubeaccess.TargetPolicy,
) *KubernetesTester {
	return &KubernetesTester{
		loadKubeconfig: loadKubeconfig,
		policies:       policies,
	}
}

// ProbeConnection loads the credential and checks access without persisting or collecting resources.
func (t *KubernetesTester) ProbeConnection(
	ctx context.Context,
	cluster clusterregistry.Cluster,
) clusterregistry.ValidationResult {
	kubeconfig, err := t.loadKubeconfig(ctx, cluster.Workspace, cluster.CredentialRef)
	if err != nil {
		return clusterregistry.ValidationResult{Checks: []clusterregistry.AccessCheck{{
			Name:    "credential",
			Code:    "CREDENTIAL_UNAVAILABLE",
			Message: "Cannot read the saved kubeconfig. Check credential storage and Secret permissions.",
		}}}
	}
	defer clear(kubeconfig)
	connection := cluster.Kubernetes.Connection
	result := kubeaccess.CheckAccess(ctx, kubeconfig, connection.APIEndpoint, connection.Context, t.policies...)
	checks := make([]clusterregistry.AccessCheck, 0, len(result.Checks)+1)
	checks = append(checks, clusterregistry.AccessCheck{
		Name:    "credential",
		Passed:  true,
		Code:    "OK",
		Message: "Saved kubeconfig loaded.",
	})
	for _, check := range result.Checks {
		checks = append(checks, clusterregistry.AccessCheck{
			Name:    check.Name,
			Passed:  check.Passed,
			Code:    check.Code,
			Message: check.Message,
		})
	}
	return clusterregistry.ValidationResult{
		Checks:        checks,
		KubeSystemUID: result.KubeSystemUID,
	}
}
