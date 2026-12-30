package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/argoproj/argo-cd/v3/pkg/apis/application/v1alpha1"
	"github.com/naira-project/naira/plugins/pkg/pluginapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go-simpler.org/env"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const mockClusterID = "mock-cluster"

// TestCollect runs the plugin on real Application objects scraped from the
// argocd-server API by the ./testdata/gen command, see testdata/.
func TestCollect(t *testing.T) {
	tests := []struct {
		name     string
		testdata []string // names of testdata/*.json files to load
		want     pluginapi.CollectResponse
	}{
		{
			name:     "Helm chart from a Git path",
			testdata: []string{"helm-guestbook"},
			want: pluginapi.CollectResponse{
				Nodes: []pluginapi.NodeClaim{
					{ID: nodeID("Application.argocd", "mock-cluster/argocd/helm-guestbook"), Properties: props{
						"project":                     "default",
						"sync.status":                 "Synced",
						"health.status":               "Healthy",
						"destination.namespace":       "helm-guestbook",
						"source_type":                 "Helm",
						"last_deployed_at":            "2000-01-01T00:00:00Z",
						"operation_present":           "false",
						"operation_state.finished_at": "2000-01-01T00:00:00Z",
						"operation_state.phase":       "Succeeded",
						"operation_state.started_at":  "2000-01-01T00:00:00Z"}},
					{ID: nodeID("deployment", "mock-cluster/helm-guestbook/helm-guestbook")},
					{ID: nodeID("git_repository", "github.com/argoproj/argocd-example-apps"), Properties: props{
						"url": "https://github.com/argoproj/argocd-example-apps"}},
					{ID: nodeID("service", "mock-cluster/helm-guestbook/helm-guestbook")},
				},
				Relations: []pluginapi.RelationClaim{
					{Kind: "deployed_from",
						From: nodeID("deployment", "mock-cluster/helm-guestbook/helm-guestbook"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["helm-guestbook"]`}},
					{Kind: "deployed_from",
						From: nodeID("service", "mock-cluster/helm-guestbook/helm-guestbook"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["helm-guestbook"]`}},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/helm-guestbook"),
						To:   nodeID("deployment", "mock-cluster/helm-guestbook/helm-guestbook")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/helm-guestbook"),
						To:   nodeID("service", "mock-cluster/helm-guestbook/helm-guestbook")},
					{Kind: "sourced_from",
						From: nodeID("Application.argocd", "mock-cluster/argocd/helm-guestbook"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["helm-guestbook"]`}},
				},
			},
		},
		{
			name:     "Kustomize from a Git path",
			testdata: []string{"kustomize-guestbook"},
			want: pluginapi.CollectResponse{
				Nodes: []pluginapi.NodeClaim{
					{ID: nodeID("Application.argocd", "mock-cluster/argocd/kustomize-guestbook"), Properties: props{
						"project":                     "default",
						"sync.status":                 "Synced",
						"health.status":               "Healthy",
						"destination.namespace":       "kustomize-guestbook",
						"source_type":                 "Kustomize",
						"last_deployed_at":            "2000-01-01T00:00:00Z",
						"operation_present":           "false",
						"operation_state.finished_at": "2000-01-01T00:00:00Z",
						"operation_state.phase":       "Succeeded",
						"operation_state.started_at":  "2000-01-01T00:00:00Z"}},
					{ID: nodeID("deployment", "mock-cluster/kustomize-guestbook/kustomize-guestbook-ui")},
					{ID: nodeID("git_repository", "github.com/argoproj/argocd-example-apps"), Properties: props{
						"url": "https://github.com/argoproj/argocd-example-apps"}},
					{ID: nodeID("service", "mock-cluster/kustomize-guestbook/kustomize-guestbook-ui")},
				},
				Relations: []pluginapi.RelationClaim{
					{Kind: "deployed_from",
						From: nodeID("deployment", "mock-cluster/kustomize-guestbook/kustomize-guestbook-ui"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["kustomize-guestbook"]`}},
					{Kind: "deployed_from",
						From: nodeID("service", "mock-cluster/kustomize-guestbook/kustomize-guestbook-ui"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["kustomize-guestbook"]`}},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/kustomize-guestbook"),
						To:   nodeID("deployment", "mock-cluster/kustomize-guestbook/kustomize-guestbook-ui")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/kustomize-guestbook"),
						To:   nodeID("service", "mock-cluster/kustomize-guestbook/kustomize-guestbook-ui")},
					{Kind: "sourced_from",
						From: nodeID("Application.argocd", "mock-cluster/argocd/kustomize-guestbook"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["kustomize-guestbook"]`}},
				},
			},
		},
		{
			name:     "multiple spec.sources with the same repoURL are emitted once",
			testdata: []string{"multi-source"},
			want: pluginapi.CollectResponse{
				Nodes: []pluginapi.NodeClaim{
					{ID: nodeID("Application.argocd", "mock-cluster/argocd/multi-source"), Properties: props{
						"project":                     "default",
						"sync.status":                 "Synced",
						"health.status":               "Healthy",
						"destination.namespace":       "multi-source",
						"source_type":                 "Helm,",
						"last_deployed_at":            "2000-01-01T00:00:00Z",
						"operation_present":           "false",
						"operation_state.finished_at": "2000-01-01T00:00:00Z",
						"operation_state.phase":       "Succeeded",
						"operation_state.started_at":  "2000-01-01T00:00:00Z"}},
					{ID: nodeID("deployment", "mock-cluster/multi-source/multi-source-helm-guestbook")},
					{ID: nodeID("git_repository", "github.com/argoproj/argocd-example-apps"), Properties: props{
						"url": "https://github.com/argoproj/argocd-example-apps"}},
					{ID: nodeID("service", "mock-cluster/multi-source/multi-source-helm-guestbook")},
				},
				Relations: []pluginapi.RelationClaim{
					{Kind: "deployed_from",
						From: nodeID("deployment", "mock-cluster/multi-source/multi-source-helm-guestbook"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["helm-guestbook"]`}},
					{Kind: "deployed_from",
						From: nodeID("service", "mock-cluster/multi-source/multi-source-helm-guestbook"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["helm-guestbook"]`}},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/multi-source"),
						To:   nodeID("deployment", "mock-cluster/multi-source/multi-source-helm-guestbook")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/multi-source"),
						To:   nodeID("service", "mock-cluster/multi-source/multi-source-helm-guestbook")},
					{Kind: "sourced_from",
						From: nodeID("Application.argocd", "mock-cluster/argocd/multi-source"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["helm-guestbook"]`}},
				},
			},
		},
		{
			name: "app-of-apps: child Application keeps its properties",
			testdata: []string{
				"app-of-apps/apps-parent",
				"app-of-apps/example.guestbook"},
			want: pluginapi.CollectResponse{
				Nodes: []pluginapi.NodeClaim{
					{ID: nodeID("Application.argocd", "mock-cluster/argocd/apps-parent"), Properties: props{
						"project":                     "default",
						"sync.status":                 "Synced",
						"health.status":               "Healthy",
						"destination.namespace":       "argocd",
						"source_type":                 "Helm",
						"last_deployed_at":            "2000-01-01T00:00:00Z",
						"operation_present":           "false",
						"operation_state.finished_at": "2000-01-01T00:00:00Z",
						"operation_state.phase":       "Succeeded",
						"operation_state.started_at":  "2000-01-01T00:00:00Z"}},
					{ID: nodeID("Application.argocd", "mock-cluster/argocd/example.guestbook"), Properties: props{
						"project":                     "default",
						"sync.status":                 "Synced",
						"health.status":               "Healthy",
						"destination.namespace":       "guestbook",
						"source_type":                 "Directory",
						"last_deployed_at":            "2000-01-01T00:00:00Z",
						"operation_present":           "false",
						"operation_state.finished_at": "2000-01-01T00:00:00Z",
						"operation_state.phase":       "Succeeded",
						"operation_state.started_at":  "2000-01-01T00:00:00Z"}},
					{ID: nodeID("deployment", "mock-cluster/guestbook/guestbook-ui")},
					{ID: nodeID("git_repository", "github.com/argoproj/argocd-example-apps"), Properties: props{
						"url": "https://github.com/argoproj/argocd-example-apps"}},
					{ID: nodeID("service", "mock-cluster/guestbook/guestbook-ui")},
				},
				Relations: []pluginapi.RelationClaim{
					{Kind: "deployed_from",
						From: nodeID("Application.argocd", "mock-cluster/argocd/example.guestbook"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["apps"]`}},
					{Kind: "deployed_from",
						From: nodeID("deployment", "mock-cluster/guestbook/guestbook-ui"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["guestbook"]`}},
					{Kind: "deployed_from",
						From: nodeID("service", "mock-cluster/guestbook/guestbook-ui"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["guestbook"]`}},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/apps-parent"),
						To:   nodeID("Application.argocd", "mock-cluster/argocd/example.guestbook")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/example.guestbook"),
						To:   nodeID("deployment", "mock-cluster/guestbook/guestbook-ui")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/example.guestbook"),
						To:   nodeID("service", "mock-cluster/guestbook/guestbook-ui")},
					{Kind: "sourced_from",
						From: nodeID("Application.argocd", "mock-cluster/argocd/apps-parent"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["apps"]`}},
					{Kind: "sourced_from",
						From: nodeID("Application.argocd", "mock-cluster/argocd/example.guestbook"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["guestbook"]`}},
				},
			},
		},
		{
			name:     "multiple sources from the same repository at different paths list all the paths",
			testdata: []string{"multi-path"},
			want: pluginapi.CollectResponse{
				Nodes: []pluginapi.NodeClaim{
					{ID: nodeID("Application.argocd", "mock-cluster/argocd/multi-path"), Properties: props{
						"project":                     "default",
						"sync.status":                 "Synced",
						"health.status":               "Healthy",
						"destination.namespace":       "multi-path",
						"source_type":                 "Directory,Kustomize",
						"last_deployed_at":            "2000-01-01T00:00:00Z",
						"operation_present":           "false",
						"operation_state.finished_at": "2000-01-01T00:00:00Z",
						"operation_state.phase":       "Succeeded",
						"operation_state.started_at":  "2000-01-01T00:00:00Z"}},
					{ID: nodeID("deployment", "mock-cluster/multi-path/guestbook-ui")},
					{ID: nodeID("deployment", "mock-cluster/multi-path/kustomize-guestbook-ui")},
					{ID: nodeID("git_repository", "github.com/argoproj/argocd-example-apps"), Properties: props{
						"url": "https://github.com/argoproj/argocd-example-apps"}},
					{ID: nodeID("service", "mock-cluster/multi-path/guestbook-ui")},
					{ID: nodeID("service", "mock-cluster/multi-path/kustomize-guestbook-ui")},
				},
				Relations: []pluginapi.RelationClaim{
					{Kind: "deployed_from",
						From: nodeID("deployment", "mock-cluster/multi-path/guestbook-ui"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["guestbook","kustomize-guestbook"]`}},
					{Kind: "deployed_from",
						From: nodeID("deployment", "mock-cluster/multi-path/kustomize-guestbook-ui"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["guestbook","kustomize-guestbook"]`}},
					{Kind: "deployed_from",
						From: nodeID("service", "mock-cluster/multi-path/guestbook-ui"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["guestbook","kustomize-guestbook"]`}},
					{Kind: "deployed_from",
						From: nodeID("service", "mock-cluster/multi-path/kustomize-guestbook-ui"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["guestbook","kustomize-guestbook"]`}},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/multi-path"),
						To:   nodeID("deployment", "mock-cluster/multi-path/guestbook-ui")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/multi-path"),
						To:   nodeID("deployment", "mock-cluster/multi-path/kustomize-guestbook-ui")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/multi-path"),
						To:   nodeID("service", "mock-cluster/multi-path/guestbook-ui")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/multi-path"),
						To:   nodeID("service", "mock-cluster/multi-path/kustomize-guestbook-ui")},
					{Kind: "sourced_from",
						From: nodeID("Application.argocd", "mock-cluster/argocd/multi-path"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["guestbook","kustomize-guestbook"]`}},
				},
			},
		},
		{
			name:     "resource other than Deployment and Service becomes a k8s_resource Node",
			testdata: []string{"k8s-resource"},
			want: pluginapi.CollectResponse{
				Nodes: []pluginapi.NodeClaim{
					{ID: nodeID("Application.argocd", "mock-cluster/argocd/k8s-resource"), Properties: props{
						"project":                     "default",
						"sync.status":                 "Synced",
						"health.status":               "Healthy",
						"destination.namespace":       "k8s-resource-test",
						"source_type":                 "Directory",
						"last_deployed_at":            "2000-01-01T00:00:00Z",
						"operation_present":           "false",
						"operation_state.finished_at": "2000-01-01T00:00:00Z",
						"operation_state.phase":       "Succeeded",
						"operation_state.started_at":  "2000-01-01T00:00:00Z"}},
					{ID: nodeID("git_repository", "github.com/argoproj/argocd-example-apps"), Properties: props{
						"url": "https://github.com/argoproj/argocd-example-apps"}},
					{ID: nodeID("k8s_resource", "mock-cluster/core/ConfigMap/k8s-resource-test/appset-demo")},
				},
				Relations: []pluginapi.RelationClaim{
					{Kind: "deployed_from",
						From: nodeID("k8s_resource", "mock-cluster/core/ConfigMap/k8s-resource-test/appset-demo"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["lightweight/app-a"]`}},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/k8s-resource"),
						To:   nodeID("k8s_resource", "mock-cluster/core/ConfigMap/k8s-resource-test/appset-demo")},
					{Kind: "sourced_from",
						From: nodeID("Application.argocd", "mock-cluster/argocd/k8s-resource"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["lightweight/app-a"]`}},
				},
			},
		},
		{
			name:     "Cluster-scoped resource + non-core group + helm chart source",
			testdata: []string{"cluster-scoped/cluster-rbac"},
			want: pluginapi.CollectResponse{
				Nodes: []pluginapi.NodeClaim{
					{ID: nodeID("Application.argocd", "mock-cluster/argocd/cluster-rbac"), Properties: props{
						"project":                     "default",
						"sync.status":                 "Synced",
						"health.status":               "Healthy",
						"destination.namespace":       "cluster-rbac",
						"source_type":                 "Helm",
						"last_deployed_at":            "2000-01-01T00:00:00Z",
						"operation_present":           "false",
						"operation_state.finished_at": "2000-01-01T00:00:00Z",
						"operation_state.phase":       "Succeeded",
						"operation_state.started_at":  "2000-01-01T00:00:00Z"}},
					{ID: nodeID("deployment", "mock-cluster/cluster-rbac/cluster-rbac-kube-state-metrics")},
					{ID: nodeID("k8s_resource", "mock-cluster/core/ServiceAccount/cluster-rbac/cluster-rbac-kube-state-metrics")},
					{ID: nodeID("k8s_resource", "mock-cluster/rbac.authorization.k8s.io/ClusterRole/cluster-rbac-kube-state-metrics")},
					{ID: nodeID("k8s_resource", "mock-cluster/rbac.authorization.k8s.io/ClusterRoleBinding/cluster-rbac-kube-state-metrics")},
					{ID: nodeID("service", "mock-cluster/cluster-rbac/cluster-rbac-kube-state-metrics")},
				},
				Relations: []pluginapi.RelationClaim{
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/cluster-rbac"),
						To:   nodeID("deployment", "mock-cluster/cluster-rbac/cluster-rbac-kube-state-metrics")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/cluster-rbac"),
						To:   nodeID("k8s_resource", "mock-cluster/core/ServiceAccount/cluster-rbac/cluster-rbac-kube-state-metrics")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/cluster-rbac"),
						To:   nodeID("k8s_resource", "mock-cluster/rbac.authorization.k8s.io/ClusterRole/cluster-rbac-kube-state-metrics")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/cluster-rbac"),
						To:   nodeID("k8s_resource", "mock-cluster/rbac.authorization.k8s.io/ClusterRoleBinding/cluster-rbac-kube-state-metrics")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/cluster-rbac"),
						To:   nodeID("service", "mock-cluster/cluster-rbac/cluster-rbac-kube-state-metrics")},
				},
			},
		},
		{
			name:     "namespaced resource of a non-core group has the group and namespace segments",
			testdata: []string{"namespaced-rbac"},
			want: pluginapi.CollectResponse{
				Nodes: []pluginapi.NodeClaim{
					{ID: nodeID("Application.argocd", "mock-cluster/argocd/namespaced-rbac"), Properties: props{
						"project":                     "default",
						"sync.status":                 "Synced",
						"health.status":               "Healthy",
						"destination.namespace":       "namespaced-rbac",
						"source_type":                 "Helm",
						"last_deployed_at":            "2000-01-01T00:00:00Z",
						"operation_present":           "false",
						"operation_state.finished_at": "2000-01-01T00:00:00Z",
						"operation_state.phase":       "Succeeded",
						"operation_state.started_at":  "2000-01-01T00:00:00Z"}},
					{ID: nodeID("deployment", "mock-cluster/namespaced-rbac/namespaced-rbac-kube-state-metrics")},
					{ID: nodeID("k8s_resource", "mock-cluster/core/ServiceAccount/namespaced-rbac/namespaced-rbac-kube-state-metrics")},
					{ID: nodeID("k8s_resource", "mock-cluster/rbac.authorization.k8s.io/Role/namespaced-rbac/namespaced-rbac-kube-state-metrics")},
					{ID: nodeID("k8s_resource", "mock-cluster/rbac.authorization.k8s.io/RoleBinding/namespaced-rbac/namespaced-rbac-kube-state-metrics")},
					{ID: nodeID("service", "mock-cluster/namespaced-rbac/namespaced-rbac-kube-state-metrics")},
				},
				Relations: []pluginapi.RelationClaim{
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/namespaced-rbac"),
						To:   nodeID("deployment", "mock-cluster/namespaced-rbac/namespaced-rbac-kube-state-metrics")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/namespaced-rbac"),
						To:   nodeID("k8s_resource", "mock-cluster/core/ServiceAccount/namespaced-rbac/namespaced-rbac-kube-state-metrics")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/namespaced-rbac"),
						To:   nodeID("k8s_resource", "mock-cluster/rbac.authorization.k8s.io/Role/namespaced-rbac/namespaced-rbac-kube-state-metrics")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/namespaced-rbac"),
						To:   nodeID("k8s_resource", "mock-cluster/rbac.authorization.k8s.io/RoleBinding/namespaced-rbac/namespaced-rbac-kube-state-metrics")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/namespaced-rbac"),
						To:   nodeID("service", "mock-cluster/namespaced-rbac/namespaced-rbac-kube-state-metrics")},
				},
			},
		},
		{
			name:     "Helm chart from an OCI registry (oci:// URL)",
			testdata: []string{"oci/oci-chart"},
			want: pluginapi.CollectResponse{
				Nodes: []pluginapi.NodeClaim{
					{ID: nodeID("Application.argocd", "mock-cluster/argocd/oci-chart"), Properties: props{
						"project":                     "default",
						"sync.status":                 "Synced",
						"health.status":               "Healthy",
						"destination.namespace":       "oci-chart",
						"source_type":                 "Helm",
						"last_deployed_at":            "2000-01-01T00:00:00Z",
						"operation_present":           "false",
						"operation_state.finished_at": "2000-01-01T00:00:00Z",
						"operation_state.phase":       "Succeeded",
						"operation_state.started_at":  "2000-01-01T00:00:00Z"}},
					{ID: nodeID("deployment", "mock-cluster/oci-chart/oci-chart-kube-state-metrics")},
					{ID: nodeID("k8s_resource", "mock-cluster/core/ServiceAccount/oci-chart/oci-chart-kube-state-metrics")},
					{ID: nodeID("k8s_resource", "mock-cluster/rbac.authorization.k8s.io/ClusterRole/oci-chart-kube-state-metrics")},
					{ID: nodeID("k8s_resource", "mock-cluster/rbac.authorization.k8s.io/ClusterRoleBinding/oci-chart-kube-state-metrics")},
					{ID: nodeID("service", "mock-cluster/oci-chart/oci-chart-kube-state-metrics")},
				},
				Relations: []pluginapi.RelationClaim{
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/oci-chart"),
						To:   nodeID("deployment", "mock-cluster/oci-chart/oci-chart-kube-state-metrics")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/oci-chart"),
						To:   nodeID("k8s_resource", "mock-cluster/core/ServiceAccount/oci-chart/oci-chart-kube-state-metrics")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/oci-chart"),
						To:   nodeID("k8s_resource", "mock-cluster/rbac.authorization.k8s.io/ClusterRole/oci-chart-kube-state-metrics")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/oci-chart"),
						To:   nodeID("k8s_resource", "mock-cluster/rbac.authorization.k8s.io/ClusterRoleBinding/oci-chart-kube-state-metrics")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/oci-chart"),
						To:   nodeID("service", "mock-cluster/oci-chart/oci-chart-kube-state-metrics")},
				},
			},
		},
		{
			name:     "sync in progress: operation_state is copied, and last_deployed_at is absent without history",
			testdata: []string{"mid-sync"},
			want: pluginapi.CollectResponse{
				Nodes: []pluginapi.NodeClaim{
					{ID: nodeID("Application.argocd", "mock-cluster/argocd/mid-sync"), Properties: props{
						"project":                     "default",
						"sync.status":                 "OutOfSync",
						"health.status":               "Missing",
						"destination.namespace":       "mid-sync",
						"source_type":                 "Kustomize",
						"operation_present":           "true",
						"operation_state.finished_at": "2000-01-01T00:00:00Z",
						"operation_state.phase":       "Running",
						"operation_state.started_at":  "2000-01-01T00:00:00Z"}},
					{ID: nodeID("deployment", "mock-cluster/mid-sync/pre-post-sync-kustomize-guestbook-ui")},
					{ID: nodeID("git_repository", "github.com/argoproj/argocd-example-apps"), Properties: props{
						"url": "https://github.com/argoproj/argocd-example-apps"}},
					{ID: nodeID("service", "mock-cluster/mid-sync/pre-post-sync-kustomize-guestbook-ui")},
				},
				Relations: []pluginapi.RelationClaim{
					{Kind: "deployed_from",
						From: nodeID("deployment", "mock-cluster/mid-sync/pre-post-sync-kustomize-guestbook-ui"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["pre-post-sync"]`}},
					{Kind: "deployed_from",
						From: nodeID("service", "mock-cluster/mid-sync/pre-post-sync-kustomize-guestbook-ui"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["pre-post-sync"]`}},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/mid-sync"),
						To:   nodeID("deployment", "mock-cluster/mid-sync/pre-post-sync-kustomize-guestbook-ui")},
					{Kind: "describes",
						From: nodeID("Application.argocd", "mock-cluster/argocd/mid-sync"),
						To:   nodeID("service", "mock-cluster/mid-sync/pre-post-sync-kustomize-guestbook-ui")},
					{Kind: "sourced_from",
						From: nodeID("Application.argocd", "mock-cluster/argocd/mid-sync"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["pre-post-sync"]`}},
				},
			},
		},
		{
			name:     "Source Hydrator: drySource and syncSource paths are both listed, even if hydration failed",
			testdata: []string{"hydrator/source-hydrator"},
			want: pluginapi.CollectResponse{
				Nodes: []pluginapi.NodeClaim{
					{ID: nodeID("Application.argocd", "mock-cluster/argocd/source-hydrator"), Properties: props{
						"project":               "default",
						"sync.status":           "Unknown",
						"health.status":         "Healthy",
						"destination.namespace": "source-hydrator",
						"source_type":           "",
						"operation_present":     "false"}},
					{ID: nodeID("git_repository", "github.com/argoproj/argocd-example-apps"), Properties: props{
						"url": "https://github.com/argoproj/argocd-example-apps"}},
				},
				Relations: []pluginapi.RelationClaim{
					{Kind: "sourced_from",
						From: nodeID("Application.argocd", "mock-cluster/argocd/source-hydrator"),
						To:   nodeID("git_repository", "github.com/argoproj/argocd-example-apps"),
						Properties: props{
							"paths": `["helm-guestbook","hydrated/helm-guestbook"]`}},
				},
			},
		},
		{
			name:     "Application targeting another cluster is skipped",
			testdata: []string{"remote-cluster"},
			want:     pluginapi.CollectResponse{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var items []string
			for _, name := range tt.testdata {
				data, err := os.ReadFile(filepath.Join("testdata", name+".json"))
				require.NoError(t, err)
				items = append(items, string(data))
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/api/v1/applications", r.URL.Path)
				assert.Equal(t, "Bearer test-token", r.Header.Get("Authorization"))
				fmt.Fprintf(w, `{"items":[%s]}`, strings.Join(items, ","))
			}))
			defer srv.Close()

			got, err := New(config{
				BaseURL: srv.URL + "/",
				Token:   "test-token",
				DefaultCluster: defaultCluster{
					UUID: mockClusterID,
					Name: "in-cluster",
				},
			}).Collect(t.Context())
			require.NoError(t, err)
			sort.Slice(got.Nodes, func(i, j int) bool {
				a, b := got.Nodes[i].ID, got.Nodes[j].ID
				return join(a.Kind, a.Path) < join(b.Kind, b.Path)
			})
			sort.Slice(got.Relations, func(i, j int) bool {
				a, b := got.Relations[i], got.Relations[j]
				return join(a.Kind, a.From.Kind, a.From.Path, a.To.Kind, a.To.Path) <
					join(b.Kind, b.From.Kind, b.From.Path, b.To.Kind, b.To.Path)
			})
			assert.Equal(t, tt.want, got)
		})
	}
}

func join(parts ...string) string {
	return strings.Join(parts, "\x00")
}

func nodeID(kind, path string) pluginapi.NodeID {
	return pluginapi.NodeID{Kind: kind, Path: path}
}

type props = pluginapi.PropertyMap

func TestCollect_MergesRelationsAcrossApplications(t *testing.T) {
	app := func(name, repoPath string) v1alpha1.Application {
		return v1alpha1.Application{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: "argocd",
				Name:      name,
			},
			Spec: v1alpha1.ApplicationSpec{
				Destination: v1alpha1.ApplicationDestination{
					Name: "in-cluster",
				},
				Source: &v1alpha1.ApplicationSource{
					RepoURL: "https://github.com/shared-org/shared-repo",
					Path:    repoPath,
				},
			},
			Status: v1alpha1.ApplicationStatus{
				Resources: []v1alpha1.ResourceStatus{
					{
						Group:     "apps",
						Kind:      "Deployment",
						Namespace: "shared-ns",
						Name:      "shared-deployment",
					},
				},
			},
		}
	}

	apps := []v1alpha1.Application{
		app("app1", "path/z"),
		app("app2", "path/yyy"),
		app("app3", "path/z"),
	}

	got := New(config{
		DefaultCluster: defaultCluster{
			UUID: "cluster",
			Name: "in-cluster",
		},
	}).collect(apps)

	// We're only interested in the "deployed_from" relations.
	var testedRelations []pluginapi.RelationClaim
	for _, r := range got.Relations {
		if r.Kind == "deployed_from" {
			testedRelations = append(testedRelations, r)
		}
	}
	assert.Equal(t, []pluginapi.RelationClaim{
		{Kind: "deployed_from",
			From: nodeID("deployment", "cluster/shared-ns/shared-deployment"),
			To:   nodeID("git_repository", "github.com/shared-org/shared-repo"),
			Properties: props{
				"paths": `["path/yyy","path/z"]`}},
	}, testedRelations)
}

func TestCollect_Sources(t *testing.T) {
	appID := pluginapi.NodeID{
		Kind: "Application.argocd",
		Path: "cluster-id/app-ns/app-name",
	}

	tests := []struct {
		name string
		spec v1alpha1.ApplicationSpec
		want []pluginapi.RelationClaim
	}{
		{
			name: "sourceHydrator support: dry and sync sources in different repositories",
			spec: v1alpha1.ApplicationSpec{
				SourceHydrator: &v1alpha1.SourceHydrator{
					DrySource: v1alpha1.DrySource{
						RepoURL: "https://github.com/org/dry-repo",
					},
					SyncSource: v1alpha1.SyncSource{
						RepoURL: "https://github.com/org/sync-repo",
					},
				},
			},
			want: []pluginapi.RelationClaim{
				{Kind: "sourced_from",
					From: appID,
					To:   nodeID("git_repository", "github.com/org/dry-repo")},
				{Kind: "sourced_from",
					From: appID,
					To:   nodeID("git_repository", "github.com/org/sync-repo")},
			},
		},
		{
			name: "sourceHydrator support: same repository explicitly in both dry and sync sources: paths are merged",
			spec: v1alpha1.ApplicationSpec{
				SourceHydrator: &v1alpha1.SourceHydrator{
					DrySource: v1alpha1.DrySource{
						RepoURL: "https://github.com/org/repo",
						Path:    "path1/dry",
					},
					SyncSource: v1alpha1.SyncSource{
						RepoURL: "https://github.com/org/repo",
						Path:    "path2/sync",
					},
				},
			},
			want: []pluginapi.RelationClaim{
				{Kind: "sourced_from",
					From: appID,
					To:   nodeID("git_repository", "github.com/org/repo"),
					Properties: props{
						"paths": `["path1/dry","path2/sync"]`}},
			},
		},
		{
			name: "sourceHydrator support: when syncSource path is empty, path from drySource is assumed",
			spec: v1alpha1.ApplicationSpec{
				SourceHydrator: &v1alpha1.SourceHydrator{
					DrySource: v1alpha1.DrySource{
						RepoURL: "https://github.com/org/repo",
						Path:    "path1/dry",
					},
					SyncSource: v1alpha1.SyncSource{
						Path: "path2/sync",
					},
				},
			},
			want: []pluginapi.RelationClaim{
				{Kind: "sourced_from",
					From: appID,
					To:   nodeID("git_repository", "github.com/org/repo"),
					Properties: props{
						"paths": `["path1/dry","path2/sync"]`}},
			},
		},
		{
			name: "sourceHydrator support: empty paths: relation without the paths property",
			spec: v1alpha1.ApplicationSpec{
				SourceHydrator: &v1alpha1.SourceHydrator{
					DrySource: v1alpha1.DrySource{
						RepoURL: "https://github.com/org/repo",
					},
					SyncSource: v1alpha1.SyncSource{
						TargetBranch: "env/dev",
					},
				},
			},
			want: []pluginapi.RelationClaim{
				{Kind: "sourced_from",
					From: appID,
					To:   nodeID("git_repository", "github.com/org/repo")},
			},
		},
		{
			name: "sourceHydrator together with source: all are scanned",
			spec: v1alpha1.ApplicationSpec{
				Source: &v1alpha1.ApplicationSource{
					RepoURL: "https://github.com/org/plain-repo",
					Path:    "plain",
				},
				SourceHydrator: &v1alpha1.SourceHydrator{
					DrySource: v1alpha1.DrySource{
						RepoURL: "https://github.com/org/dry-repo",
						Path:    "path1/dry",
					},
					SyncSource: v1alpha1.SyncSource{
						Path: "path2/sync",
					},
				},
			},
			want: []pluginapi.RelationClaim{
				{Kind: "sourced_from",
					From: appID,
					To:   nodeID("git_repository", "github.com/org/dry-repo"),
					Properties: props{
						"paths": `["path1/dry","path2/sync"]`}},
				{Kind: "sourced_from",
					From: appID,
					To:   nodeID("git_repository", "github.com/org/plain-repo"),
					Properties: props{
						"paths": `["plain"]`}},
			},
		},
		{
			name: "sourceHydrator together with sources: all are scanned",
			spec: v1alpha1.ApplicationSpec{
				Sources: v1alpha1.ApplicationSources{
					{
						RepoURL: "https://github.com/org/plain-repo",
						Path:    "plain",
					},
					{
						RepoURL: "https://github.com/org/other-repo",
						Path:    "other",
					},
				},
				SourceHydrator: &v1alpha1.SourceHydrator{
					DrySource: v1alpha1.DrySource{
						RepoURL: "https://github.com/org/plain-repo",
						Path:    "path1/dry",
					},
					SyncSource: v1alpha1.SyncSource{
						Path: "path2/sync",
					},
				},
			},
			want: []pluginapi.RelationClaim{
				{Kind: "sourced_from",
					From: appID,
					To:   nodeID("git_repository", "github.com/org/other-repo"),
					Properties: props{
						"paths": `["other"]`}},
				{Kind: "sourced_from",
					From: appID,
					To:   nodeID("git_repository", "github.com/org/plain-repo"),
					Properties: props{
						"paths": `["path1/dry","path2/sync","plain"]`}},
			},
		},
		{
			name: "no repoURL in any source: no relations",
			spec: v1alpha1.ApplicationSpec{
				SourceHydrator: &v1alpha1.SourceHydrator{
					SyncSource: v1alpha1.SyncSource{
						TargetBranch: "env/dev",
						Path:         "path2/sync",
					},
				},
			},
			want: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec := tt.spec
			spec.Destination = v1alpha1.ApplicationDestination{Name: "in-cluster"}

			got := New(config{
				DefaultCluster: defaultCluster{
					UUID: "cluster-id",
					Name: "in-cluster",
				},
			}).collect([]v1alpha1.Application{{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "app-ns",
					Name:      "app-name",
				},
				Spec: spec,
			}})

			assert.Equal(t, tt.want, got.Relations)
		})
	}
}

func TestConfig_FromEnv(t *testing.T) {
	envsToClear := []string{
		"ARGOCD_BASE_URL",
		"ARGOCD_TOKEN",
		"ARGOCD_HTTP_TIMEOUT",
		"ARGOCD_DEFAULT_CLUSTER",
		"ARGOCD_EXTRA_CLUSTERS",
	}

	tests := []struct {
		name    string
		env     map[string]string
		want    config
		wantErr string
	}{
		{
			name: "default cluster without a name is called in-cluster",
			env: map[string]string{
				"ARGOCD_BASE_URL":        "http://argocd",
				"ARGOCD_DEFAULT_CLUSTER": "uuid-default",
			},
			want: config{
				BaseURL:     "http://argocd",
				HTTPTimeout: 10 * time.Second,
				DefaultCluster: defaultCluster{
					UUID: "uuid-default",
					Name: "in-cluster",
				},
			},
		},
		{
			name: "named default cluster and extra clusters",
			env: map[string]string{
				"ARGOCD_BASE_URL":        "http://argocd",
				"ARGOCD_DEFAULT_CLUSTER": "uuid-default=mgmt",
				"ARGOCD_EXTRA_CLUSTERS":  "uuid-prod=prod, uuid-prod=https://a.example.com:6443,uuid-b=https://b.example.com/?x=y",
			},
			want: config{
				BaseURL:     "http://argocd",
				HTTPTimeout: 10 * time.Second,
				DefaultCluster: defaultCluster{
					UUID: "uuid-default",
					Name: "mgmt",
				},
				ExtraClusters: clusterToUUID{
					"prod":                       "uuid-prod",
					"https://a.example.com:6443": "uuid-prod",
					"https://b.example.com/?x=y": "uuid-b",
				},
			},
		},
		{
			name: "extra clusters can add names of the default cluster",
			env: map[string]string{
				"ARGOCD_BASE_URL":        "http://argocd",
				"ARGOCD_DEFAULT_CLUSTER": "uuid-default",
				"ARGOCD_EXTRA_CLUSTERS":  "uuid-default=https://a.example.com:6443",
			},
			want: config{
				BaseURL:     "http://argocd",
				HTTPTimeout: 10 * time.Second,
				DefaultCluster: defaultCluster{
					UUID: "uuid-default",
					Name: "in-cluster",
				},
				ExtraClusters: clusterToUUID{
					"https://a.example.com:6443": "uuid-default",
				},
			},
		},
		{
			name: "default cluster is mandatory",
			env: map[string]string{
				"ARGOCD_BASE_URL": "http://argocd",
			},
			wantErr: "ARGOCD_DEFAULT_CLUSTER",
		},
		{
			name: "default cluster with an empty name",
			env: map[string]string{
				"ARGOCD_BASE_URL":        "http://argocd",
				"ARGOCD_DEFAULT_CLUSTER": "uuid-default=",
			},
			wantErr: `invalid entry "uuid-default=": name and value must not be empty`,
		},
		{
			name: "default cluster with an empty uuid",
			env: map[string]string{
				"ARGOCD_BASE_URL":        "http://argocd",
				"ARGOCD_DEFAULT_CLUSTER": "=mgmt",
			},
			wantErr: `invalid entry "=mgmt": name and value must not be empty`,
		},
		{
			name: "only one default cluster",
			env: map[string]string{
				"ARGOCD_BASE_URL":        "http://argocd",
				"ARGOCD_DEFAULT_CLUSTER": "uuid-1=mgmt,uuid-2=other",
			},
			wantErr: "expected a single 'uuid=name' entry",
		},
		{
			name: "extra cluster entry without a name",
			env: map[string]string{
				"ARGOCD_BASE_URL":        "http://argocd",
				"ARGOCD_DEFAULT_CLUSTER": "uuid-default",
				"ARGOCD_EXTRA_CLUSTERS":  "uuid-prod",
			},
			wantErr: `invalid entry "uuid-prod": must be in name=value format`,
		},
		{
			name: "one name for two different clusters",
			env: map[string]string{
				"ARGOCD_BASE_URL":        "http://argocd",
				"ARGOCD_DEFAULT_CLUSTER": "uuid-default",
				"ARGOCD_EXTRA_CLUSTERS":  "uuid-1=prod,uuid-2=prod",
			},
			wantErr: `conflicting UUIDs ("uuid-1" vs. "uuid-2") found for cluster "prod"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Start from an environment without any of the variables, even if
			// the machine running the test has some of them set.
			for _, e := range envsToClear {
				t.Setenv(e, "")
				require.NoError(t, os.Unsetenv(e))
			}
			for name, value := range tt.env {
				t.Setenv(name, value)
			}

			var got config
			err := env.Load(&got, nil)

			if tt.wantErr != "" {
				assert.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestCollect_DestinationClusters(t *testing.T) {
	appID := nodeID("Application.argocd", "default-uuid/argocd/test-app")

	tests := []struct {
		name string
		dest v1alpha1.ApplicationDestination
		want []pluginapi.RelationClaim
	}{
		{
			name: "in-cluster API server's URL resolves to the default cluster",
			dest: v1alpha1.ApplicationDestination{
				Server: "https://kubernetes.default.svc",
			},
			want: []pluginapi.RelationClaim{
				{Kind: "describes",
					From: appID,
					To:   nodeID("deployment", "default-uuid/test-ns/test-depl")},
			},
		},
		{
			name: "Application uses the name of the default cluster",
			dest: v1alpha1.ApplicationDestination{
				Name: "test-cluster",
			},
			want: []pluginapi.RelationClaim{
				{Kind: "describes",
					From: appID,
					To:   nodeID("deployment", "default-uuid/test-ns/test-depl")},
			},
		},
		{
			name: "Application uses an extra URL of the default cluster",
			dest: v1alpha1.ApplicationDestination{
				Server: "https://mgmt.example.com:6443",
			},
			want: []pluginapi.RelationClaim{
				{Kind: "describes",
					From: appID,
					To:   nodeID("deployment", "default-uuid/test-ns/test-depl")},
			},
		},
		{
			name: "Application uses the name of an extra cluster",
			dest: v1alpha1.ApplicationDestination{
				Name: "prod",
			},
			want: []pluginapi.RelationClaim{
				{Kind: "describes",
					From: appID,
					To:   nodeID("deployment", "prod-uuid/test-ns/test-depl")},
			},
		},
		{
			name: "Application uses the URL of an extra cluster",
			dest: v1alpha1.ApplicationDestination{
				Server: "https://prod.example.com:6443",
			},
			want: []pluginapi.RelationClaim{
				{Kind: "describes",
					From: appID,
					To:   nodeID("deployment", "prod-uuid/test-ns/test-depl")},
			},
		},
		{
			name: "in-cluster name is skipped if the default cluster has another name",
			dest: v1alpha1.ApplicationDestination{
				Name: "in-cluster",
			},
			want: nil,
		},
		{
			name: "unknown cluster name is skipped",
			dest: v1alpha1.ApplicationDestination{
				Name: "unknown",
			},
			want: nil,
		},
		{
			name: "unknown cluster URL is skipped",
			dest: v1alpha1.ApplicationDestination{
				Server: "https://unknown.example.com",
			},
			want: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := New(config{
				DefaultCluster: defaultCluster{
					UUID: "default-uuid",
					Name: "test-cluster",
				},
				ExtraClusters: clusterToUUID{
					"https://mgmt.example.com:6443": "default-uuid",
					"prod":                          "prod-uuid",
					"https://prod.example.com:6443": "prod-uuid",
				},
			}).collect([]v1alpha1.Application{{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "argocd",
					Name:      "test-app",
				},
				Spec: v1alpha1.ApplicationSpec{
					Destination: tt.dest,
				},
				Status: v1alpha1.ApplicationStatus{
					Resources: []v1alpha1.ResourceStatus{
						{
							Group:     "apps",
							Kind:      "Deployment",
							Namespace: "test-ns",
							Name:      "test-depl",
						},
					},
				},
			}})

			assert.Equal(t, tt.want, got.Relations)
		})
	}
}
