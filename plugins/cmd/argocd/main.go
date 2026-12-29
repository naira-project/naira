// Plugin argocd collects ArgoCD Application objects and all the Kubernetes
// resources they manage, as reported in each Application's 'status'. The
// information is retrieved from the REST API of argocd-server
// ("/api/v1/applications").
//
// "Application.argocd" Nodes are emitted with a path:
// "<cluster-UUID>/<namespace>/<name>". Based on a match against the ArgoCD
// Application's 'spec.destination' subfields, the "<cluster-UUID>" is set to
// either $ARGOCD_DEFAULT_CLUSTER, or to an appropriate UUID from
// $ARGOCD_EXTRA_CLUSTERS (see: "Environment Variables" section below).
//
// Deployments and Services managed by an ArgoCD Application are emitted as
// "deployment" and "service" Nodes. Child Applications (app-of-apps ArgoCD
// pattern) are emitted as "Application.argocd" Nodes. Any other managed
// resources are emitted as "k8s_resource" Nodes, with a path:
// "<cluster>/<group>/<Kind>/<namespace>/<name>" (for core API resources, the
// "<group>" is emitted as "core"; for cluster-scoped resources, the
// "<namespace>" segment is skipped).
//
// For Applications using the Source Hydrator ("spec.sourceHydrator"), both the
// "drySource" and the "syncSource" are treated as sources of the Application.
//
// # Environment Variables
//
// Cluster UUIDs in ARGOCD_DEFAULT_CLUSTER and ARGOCD_EXTRA_CLUSTERS env
// variables should be set to the UUIDs of the "kube-system" namespaces of the
// clusters. To retrieve such a UUID, run the following command in a cluster:
//
//	kubectl get ns kube-system -o jsonpath='{.metadata.uid}'
//
// Variables:
//
//   - ARGOCD_BASE_URL - MANDATORY - base URL of ArgoCD API server.
//
//   - ARGOCD_DEFAULT_CLUSTER - MANDATORY - UUID of the cluster ArgoCD is
//     running in, formatted as: "UUID=name", or just: "UUID" (then the name
//     defaults to: "in-cluster"). ArgoCD 'Application' resources with
//     'spec.destination.name' equal to the "name", or with
//     'spec.destination.server' equal to: "https://kubernetes.default.svc",
//     will be emitted as Nodes with this UUID in their Path.
//
//   - ARGOCD_EXTRA_CLUSTERS (optional) - a list of cluster UUIDs and names (or
//     URLs) to be matched against 'Application.spec.destination.name' or
//     'Application.spec.destination.server'. To retrieve the names, see:
//     `argocd cluster list`; to retrieve the UUIDs, see: `kubectl get ns
//     kube-system -o jsonpath='{.metadata.uid}'`. Example:
//     "uuid1=prod,uuid1=https://prod.example.com:6443,uuid2=staging".
//
//   - ARGOCD_TOKEN (optional) - ArgoCD API token with read access. A token of a
//     a local ArgoCD account with an "applications, get" RBAC permission is
//     usually good enough. See: `argocd account generate-token`.
//
//   - ARGOCD_HTTP_TIMEOUT (optional, default 10s) - timeout for ArgoCD API
//     requests.
//
// # Known Limitations
//
// Applications deploying to clusters not listed in ARGOCD_DEFAULT_CLUSTER and
// ARGOCD_EXTRA_CLUSTERS are skipped.
//
// Currently, "git_repository" Nodes representing Application sources are only
// emitted for URLs recognized as GitHub repository URLs.
//
// TODO:
//   - add support for ApplicationSets and AppProjects.
//   - "git_repository" Nodes could support Git hosts other than GitHub.
//   - allow configuring custom regexps to recognize Git sources ("repoURL")
//     other than GitHub, and Helm chart sources, to emit Nodes for them.
//   - recognize oci:// "repoURL" sources and emit Nodes for them.
//
//go:generate bash -c "goreadme -use-stdlib-markdown -title 'argocd plugin' | sed 's/ {#hdr-[^}]*}//g' > README.md"
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/argoproj/argo-cd/v3/pkg/apis/application/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/naira-project/naira/plugins/internal/repositoryidentity"
	"github.com/naira-project/naira/plugins/internal/util"
	"github.com/naira-project/naira/plugins/pkg/httpjson"
	"github.com/naira-project/naira/plugins/pkg/pluginapi"
	"github.com/naira-project/naira/plugins/pkg/pluginmain"
)

type config struct {
	BaseURL     string        `env:"ARGOCD_BASE_URL,required"`
	Token       string        `env:"ARGOCD_TOKEN"`
	HTTPTimeout time.Duration `env:"ARGOCD_HTTP_TIMEOUT" default:"10s"`

	DefaultCluster defaultCluster `env:"ARGOCD_DEFAULT_CLUSTER,required"`
	ExtraClusters  clusterToUUID  `env:"ARGOCD_EXTRA_CLUSTERS"`
}

// defaultCluster describes the cluster ArgoCD runs in.
type defaultCluster struct {
	UUID string
	Name string
}

// UnmarshalText parses "uuid=name", with "=name" being optional and
// defaulting to "in-cluster" if absent.
func (c *defaultCluster) UnmarshalText(text []byte) error {
	raw := strings.TrimSpace(string(text))
	if raw == "" {
		return errors.New("no cluster UUID found")
	}
	if !strings.Contains(raw, "=") {
		raw += "=" + v1alpha1.KubernetesInClusterName
	}
	entries, err := util.ParseNamedValues(raw, util.NamedValuesOptions{})
	if err != nil {
		return fmt.Errorf("parsing cluster description: %w", err)
	}
	if len(entries) != 1 {
		return fmt.Errorf(`parsing cluster description: expected a single 'uuid=name' entry, got: %q`, raw)
	}
	*c = defaultCluster{
		UUID: entries[0].Name,
		Name: entries[0].Value,
	}
	return nil
}

// clusterToUUID maps cluster names and URLs to cluster UUIDs.
type clusterToUUID map[string]string

// UnmarshalText parses comma-separated "uuid=name_or_url" entries.
func (c *clusterToUUID) UnmarshalText(text []byte) error {
	entries, err := util.ParseNamedValues(string(text), util.NamedValuesOptions{
		// The same cluster can have many names and URLs.
		AllowDuplicates: true,
	})
	if err != nil {
		return fmt.Errorf("parsing cluster entries: %w", err)
	}

	uuids := clusterToUUID{}
	for _, entry := range entries {
		var (
			uuid      = entry.Name
			nameOrURL = entry.Value
		)
		if prevUUID, found := uuids[nameOrURL]; found && prevUUID != uuid {
			return fmt.Errorf("conflicting UUIDs (%q vs. %q) found for cluster %q", prevUUID, uuid, nameOrURL)
		}
		uuids[nameOrURL] = uuid
	}
	*c = uuids
	return nil
}

// destinationClusterUUID searches [config.DefaultCluster] and
// [config.ExtraClusters] for an UUID of a cluster matching a server URL or
// name specified in dest.
func (c config) destinationClusterUUID(dest v1alpha1.ApplicationDestination) (string, error) {
	if dest.Server != "" {
		if dest.Server == v1alpha1.KubernetesInternalAPIServerAddr {
			return c.DefaultCluster.UUID, nil
		}
		if uuid, found := c.ExtraClusters[dest.Server]; found {
			return uuid, nil
		}
	}
	if dest.Name != "" {
		if dest.Name == c.DefaultCluster.Name {
			return c.DefaultCluster.UUID, nil
		}
		if uuid, found := c.ExtraClusters[dest.Name]; found {
			return uuid, nil
		}
	}
	return "", fmt.Errorf("cluster UUID not found in configuration (server %q, name %q)", dest.Server, dest.Name)
}

type Plugin struct {
	config     config
	httpClient *http.Client
}

func New(config config) *Plugin {
	return &Plugin{
		config:     config,
		httpClient: &http.Client{Timeout: config.HTTPTimeout},
	}
}

func main() {
	app := pluginmain.New[config]()
	app.Serve(New(app.PluginConfig))
}

func (p *Plugin) Collect(ctx context.Context) (pluginapi.CollectResponse, error) {
	apps, err := p.listApplications(ctx)
	if err != nil {
		return pluginapi.CollectResponse{}, fmt.Errorf("listing Applications: %w", err)
	}
	return p.collect(apps), nil
}

func (p *Plugin) listApplications(ctx context.Context) ([]v1alpha1.Application, error) {
	var list v1alpha1.ApplicationList
	err := httpjson.Get(ctx, p.httpClient,
		strings.TrimRight(p.config.BaseURL, "/")+"/api/v1/applications",
		&list,
		httpjson.WithAuthorizationBearer(p.config.Token))
	if err != nil {
		return nil, fmt.Errorf("calling argocd-server API: %w", err)
	}
	return list.Items, nil
}

func (p *Plugin) collect(apps []v1alpha1.Application) pluginapi.CollectResponse {
	var (
		nodes     []pluginapi.NodeClaim
		seenNodes = map[pluginapi.NodeID]bool{}

		// A relation is identified by its kind and ends. Different
		// Applications can yield the same relation with different paths, so
		// we merge the paths and emit each relation once.
		relPaths = map[relationKey][]string{}
	)
	addNode := func(claim pluginapi.NodeClaim) {
		if seenNodes[claim.ID] {
			return
		}
		seenNodes[claim.ID] = true
		nodes = append(nodes, claim)
	}
	addRelation := func(kind string, from, to pluginapi.NodeID, paths ...string) {
		key := relationKey{kind, from, to}
		relPaths[key] = append(relPaths[key], paths...)
	}
	appNodeID := func(app v1alpha1.Application) pluginapi.NodeID {
		return applicationID(p.config.DefaultCluster.UUID, app.Namespace, app.Name)
	}

	type appWithDestCluster struct {
		app           v1alpha1.Application
		destClusterID string
	}
	var knownApps []appWithDestCluster
	for _, app := range apps {
		destClusterID, err := p.config.destinationClusterUUID(app.Spec.Destination)
		if err != nil {
			log.Printf("argocd: skipping Application %s/%s: %v", app.Namespace, app.Name, err)
			continue
		}
		knownApps = append(knownApps, appWithDestCluster{
			app:           app,
			destClusterID: destClusterID,
		})

		props := pluginapi.PropertyMap{
			"project":               app.Spec.Project,
			"sync.status":           string(app.Status.Sync.Status),
			"health.status":         string(app.Status.Health.Status),
			"destination.namespace": app.Spec.Destination.Namespace,
			"source_type":           sourceType(app),
			"operation_present":     strconv.FormatBool(app.Operation != nil),
		}
		setIfNotEmpty(props, "last_deployed_at", lastDeployedAt(app))
		if op := app.Status.OperationState; op != nil {
			setIfNotEmpty(props, "operation_state.phase", string(op.Phase))
			setIfNotEmpty(props, "operation_state.started_at", formatTime(&op.StartedAt))
			setIfNotEmpty(props, "operation_state.finished_at", formatTime(op.FinishedAt))
		}

		addNode(pluginapi.NodeClaim{
			ID:         appNodeID(app),
			Properties: props,
		})
	}

	// Note: we don't create NodeClaims for managed resources immediately in
	// the earlier loop, so that in case of "App of Apps" pattern, the first
	// loop (with more details) takes priority creating NodeClaim for the child
	// App.
	for _, known := range knownApps {
		app := known.app
		appID := appNodeID(app)

		// Multiple sources from a single Application can point to the same
		// repository, at different paths.
		pathsByRepo := map[pluginapi.NodeID][]string{}
		for _, src := range sources(app) {
			repoPath := repositoryidentity.GitHubRepositoryNodePathFromURL(src.RepoURL)
			if repoPath == "" {
				// As described in the README of the plugin, we currently only
				// recognize GitHub repository URLs, as for other URLs it's
				// difficult to know if they're a Git repo, Helm chart, OCI
				// image, tarball, etc.
				continue
			}
			repoID := pluginapi.NodeID{
				Kind: pluginapi.NodeKindGitRepository,
				Path: repoPath,
			}
			if _, found := pathsByRepo[repoID]; !found {
				addNode(pluginapi.NodeClaim{
					ID: repoID,
					Properties: pluginapi.PropertyMap{
						"url": src.RepoURL,
					},
				})
				pathsByRepo[repoID] = nil
			}
			if src.Path != "" && !slices.Contains(pathsByRepo[repoID], src.Path) {
				pathsByRepo[repoID] = append(pathsByRepo[repoID], src.Path)
			}
		}
		for repoID, paths := range pathsByRepo {
			addRelation(pluginapi.RelationKindSourcedFrom, appID, repoID, paths...)
		}

		// Find all resources managed by the Application, as listed in its
		// status.resources.
		for _, res := range app.Status.Resources {
			if res.Kind == "" || res.Name == "" {
				log.Printf("argocd: WARN: skipping resource with missing kind (%q) or name (%q) in Application %s/%s", res.Kind, res.Name, app.Namespace, app.Name)
				continue
			}

			resID := resourceNodeID(res, p.config.DefaultCluster.UUID, known.destClusterID)
			if resID == appID {
				continue
			}
			addNode(pluginapi.NodeClaim{
				ID: resID,
			})
			addRelation(pluginapi.RelationKindDescribes, appID, resID)
			for repoID, paths := range pathsByRepo {
				addRelation(pluginapi.RelationKindDeployedFrom, resID, repoID, paths...)
			}
		}
	}

	var relations []pluginapi.RelationClaim
	for key, paths := range relPaths {
		sort.Strings(paths)
		relations = append(relations, pluginapi.RelationClaim{
			Kind:       key.kind,
			From:       key.from,
			To:         key.to,
			Properties: pathsProperties(slices.Compact(paths)),
		})
	}
	// Map iteration order is random; keep the output deterministic.
	slices.SortFunc(relations, func(a, b pluginapi.RelationClaim) int {
		return cmp.Or(
			cmp.Compare(a.Kind, b.Kind),
			cmp.Compare(a.From.Kind, b.From.Kind),
			cmp.Compare(a.From.Path, b.From.Path),
			cmp.Compare(a.To.Kind, b.To.Kind),
			cmp.Compare(a.To.Path, b.To.Path),
		)
	})

	return pluginapi.CollectResponse{Nodes: nodes, Relations: relations}
}

type relationKey struct {
	kind     string
	from, to pluginapi.NodeID
}

// applicationID returns a NodeID for an Application resource found in cluster
// clusterID.
func applicationID(clusterID, ns, name string) pluginapi.NodeID {
	return pluginapi.NodeID{
		Kind: pluginapi.NodeKindArgocdApplication,
		Path: clusterID + "/" + ns + "/" + name,
	}
}

// resourceNodeID returns a NodeID for res, a resource in the cluster clusterID.
// For cluster-scoped resources, res.Namespace can be empty.
func resourceNodeID(res v1alpha1.ResourceStatus, argoClusterID, clusterID string) pluginapi.NodeID {
	// TODO(akavel-reply): should we just use a single naming scheme for all
	// k8s resources, without special-casing Deployments and Services? Should we
	// use custom NodeID.Kind for every resource kind, e.g.
	// NodeID.Kind="Deployment.apps.k8s"? Would need to be also updated in
	// other plugins.
	type gk struct{ Group, Kind string }
	switch (gk{res.Group, res.Kind}) {
	case gk{"apps", "Deployment"}:
		return pluginapi.NodeID{
			Kind: pluginapi.NodeKindDeployment,
			Path: clusterID + "/" + res.Namespace + "/" + res.Name,
		}
	case gk{"", "Service"}:
		return pluginapi.NodeID{
			Kind: pluginapi.NodeKindService,
			Path: clusterID + "/" + res.Namespace + "/" + res.Name,
		}
	case gk{"argoproj.io", "Application"}:
		return applicationID(argoClusterID, res.Namespace, res.Name)
	default:
		return pluginapi.NodeID{
			Kind: pluginapi.NodeKindK8sResource,
			Path: clusterID +
				slashedOr(res.Group, "/core") +
				"/" + res.Kind +
				slashedOr(res.Namespace, "") +
				"/" + res.Name,
		}
	}
}

// slashedOr returns "/" + segment if segment is non-empty, or alternate
// otherwise.
func slashedOr(segment, alternate string) string {
	if segment == "" {
		return alternate
	}
	return "/" + segment
}

// sources returns the sources of the Application, with non-empty repoURL.
func sources(app v1alpha1.Application) []v1alpha1.ApplicationSource {

	specs := app.Spec.Sources

	// According to the ArgoCD documentation as of Oct 2026, "When you
	// specify the sources field, Argo CD will ignore the source (singular) field."
	// (https://argo-cd.readthedocs.io/en/stable/user-guide/multiple_sources/)
	if len(specs) == 0 && app.Spec.Source != nil {
		specs = []v1alpha1.ApplicationSource{*app.Spec.Source}
	}

	// As of Nov 2026, there's no official documentation for whether the
	// "sourceHydrator" field takes priority over "sources"/"source". The
	// implementation at this time seems to treat them as taking priority, but
	// until it's officially documented, let's be greedy and "play it safe" by
	// listing all of the fields. This seems a grey area, it's not super clear
	// what was the user's intent if they specified both.
	if h := app.Spec.SourceHydrator; h != nil {
		specs = append(specs, h.GetDrySource(), h.GetSyncSource())
	}

	return slices.DeleteFunc(slices.Clone(specs), func(s v1alpha1.ApplicationSource) bool {
		return s.RepoURL == ""
	})
}

// pathsProperties returns the "paths" property: a JSON list of paths within a
// repository, or no properties if there are none.
func pathsProperties(paths []string) pluginapi.PropertyMap {
	if len(paths) == 0 {
		return nil
	}
	encoded, err := json.Marshal(paths)
	if err != nil {
		// should never happen for simple []string!
		log.Printf("argocd: WARN: marshaling []string paths %v to JSON: %v", paths, err)
		return nil
	}
	return pluginapi.PropertyMap{
		"paths": string(encoded),
	}
}

// sourceType returns the tool(s) ArgoCD detected for the Application's source(s).
func sourceType(app v1alpha1.Application) string {
	if len(app.Status.SourceTypes) == 0 {
		return string(app.Status.SourceType)
	}
	types := make([]string, len(app.Status.SourceTypes))
	for i, t := range app.Status.SourceTypes {
		types[i] = string(t)
	}
	return strings.Join(types, ",")
}

// lastDeployedAt returns deployedAt of the newest entry of the Application's
// status.history, or empty string if there is none.
func lastDeployedAt(app v1alpha1.Application) string {
	history := app.Status.History
	if len(history) == 0 {
		return ""
	}
	return formatTime(&history[len(history)-1].DeployedAt)
}

// formatTime formats t as RFC 3339, or returns empty string for nil or zero t.
func formatTime(t *metav1.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.In(time.UTC).Format(time.RFC3339)
}

// setIfNotEmpty sets props[key] unless value is empty.
func setIfNotEmpty(props pluginapi.PropertyMap, key, value string) {
	if value != "" {
		props[key] = value
	}
}
