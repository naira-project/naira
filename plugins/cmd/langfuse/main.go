// langfuse plugin reads aggregate LLM metrics — cost, latency and a score —
// from Langfuse projects into "langfuse_metrics" nodes, and links each such
// metrics node to the catalog nodes named in the plugin's config (in
// "observes" entries). Each metrics node's "traces_url" property holds the URL
// of the project's traces in the Langfuse UI.
//
// # Configuration
//
// The plugin reads a YAML config file (re-reading on every collect), which
// must list Langfuse projects. Langfuse (https://langfuse.com/docs) records
// each run of an LLM application, e.g. one request, as a trace, and groups
// traces into projects, and each project has its own API key pair; the file
// must hold that pair for every project the plugin is expected to read.
//
// Under each "projects" entry, the file may list "observes" entries. Each
// names a catalog node (the observed node) by kind and catalog path, and the
// plugin links that node to a metrics node of the project. A path may start
// with {cluster_id}, which the plugin replaces with the id of the cluster it
// runs in.
//
// The file holds API secrets, so mount it from a Secret. See
// sample_config.yaml for the schema.
//
// # Metrics
//
// For each "projects" entry, the plugin emits one or more metrics nodes:
//
//   - one metrics node per distinct "trace_name" value among the project's
//     "observes" entries. Its metric properties are computed only from the
//     project's traces with that name.
//   - one metrics node for the whole project, if at least one of the project's
//     "observes" entries has no "trace_name", or if the project has no
//     "observes" entries at all. Its metric properties are computed from all of
//     the project's traces.
//
// For example, a project with "observes" entries for the trace names "a", "a"
// and "b", plus one entry without a "trace_name", gets three metrics nodes:
// one for "a", one for "b" and one for the whole project.
//
// Each "observes" entry relates its observed node to exactly one of these
// metrics nodes: the one for the entry's "trace_name", or the whole-project
// one if the entry has no "trace_name".
//
// Each collect queries GET /api/public/v2/metrics once per metrics node for
// cost and latency. If the project sets "score_name", the collect queries once
// more, for the mean and count of the Langfuse score with that name (see
// "score_name" in sample_config.yaml).
//
// If reading a metrics node's metrics from Langfuse fails, the plugin does not
// fail the collect, since that would discard every other project's metrics
// too. Instead, it emits the node with the metrics it last read successfully
// for it, and with these properties added: "stale" ("true"), "stale_since" (when
// reading first failed) and "last_error" (the error). The catalog replaces all of
// a plugin's claims on every collect, so without this the node would have no
// metrics until a read succeeds again. If no read has succeeded yet, the node
// gets the added properties but no metrics.
//
// # Environment Variables
//
//   - LANGFUSE_CONFIG_PATH (optional) - path to the YAML file described above;
//     defaults to /etc/naira/langfuse/config.yaml.
//
//   - LANGFUSE_HTTP_TIMEOUT (optional) - per-request timeout for Langfuse API
//     calls; defaults to 10s.
//
//   - LANGFUSE_KUBECONFIG (optional) - path to a kubeconfig used to resolve the
//     cluster id that {cluster_id} in "observes" paths stands for; defaults to
//     the in-cluster config.
//
//go:generate bash -c "goreadme -use-stdlib-markdown -title 'langfuse plugin' | sed 's/ {#hdr-[^}]*}//g' > README.md"
package main

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"os"
	"slices"
	"sync"
	"time"

	"k8s.io/client-go/dynamic"

	"github.com/naira-project/naira/plugins/internal/kubeutil"
	"github.com/naira-project/naira/plugins/pkg/pluginapi"
	"github.com/naira-project/naira/plugins/pkg/pluginmain"
)

type config struct {
	ConfigPath  string        `env:"LANGFUSE_CONFIG_PATH" default:"/etc/naira/langfuse/config.yaml" usage:"path to the Langfuse YAML config, re-read on every collect"`
	HTTPTimeout time.Duration `env:"LANGFUSE_HTTP_TIMEOUT" default:"10s" usage:"per-request timeout for Langfuse API calls"`
	Kubeconfig  string        `env:"LANGFUSE_KUBECONFIG" usage:"kubeconfig used to resolve the cluster id; empty means in-cluster"`
}

type Plugin struct {
	config   config
	client   *client
	logger   *log.Logger
	lastGood *lastGood

	// lookupClusterID is overridden in tests to avoid needing a cluster.
	lookupClusterID func(context.Context) (string, error)

	clusterMu sync.Mutex
	clusterID string
}

func New(config config, logger *log.Logger) (*Plugin, error) {
	if config.ConfigPath == "" {
		return nil, fmt.Errorf("no config file configured: LANGFUSE_CONFIG_PATH is empty")
	}

	return &Plugin{
		config:          config,
		client:          newClient(config.HTTPTimeout),
		logger:          logger,
		lastGood:        newLastGood(),
		lookupClusterID: clusterIDFromCluster(config.Kubeconfig),
	}, nil
}

// resolveClusterID returns the cluster id, looking it up at most once. A live
// cluster cannot change its kube-system UID, but a failed lookup is not cached
// or the plugin would never recover from a transient API error.
func (p *Plugin) resolveClusterID(ctx context.Context) (string, error) {
	p.clusterMu.Lock()
	defer p.clusterMu.Unlock()

	if p.clusterID != "" {
		return p.clusterID, nil
	}

	id, err := p.lookupClusterID(ctx)
	if err != nil {
		return "", err //nolint // the lookup wraps; Collect names the operation
	}
	p.clusterID = id
	return id, nil
}

func clusterIDFromCluster(kubeconfig string) func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		cfg, err := kubeutil.RestConfig(kubeconfig)
		if err != nil {
			return "", fmt.Errorf("loading k8s config: %w", err)
		}
		dyn, err := dynamic.NewForConfig(cfg)
		if err != nil {
			return "", fmt.Errorf("creating k8s dynamic client: %w", err)
		}
		_, clusterID, err := kubeutil.NamespacesAndClusterIDFromDynamic(ctx, dyn)
		if err != nil {
			return "", err //nolint // kubeutil names the failing call; Collect names the operation
		}
		return clusterID, nil
	}
}

func main() {
	app := pluginmain.New[config]()
	p, err := New(app.PluginConfig, app.Logger)
	if err != nil {
		log.Fatalf("failed to initialize plugin: %v", err)
	}
	app.Serve(p)
}

func (p *Plugin) Collect(ctx context.Context) (pluginapi.CollectResponse, error) {
	data, err := os.ReadFile(p.config.ConfigPath)
	if err != nil {
		return pluginapi.CollectResponse{}, fmt.Errorf("reading langfuse config %q: %w", p.config.ConfigPath, err)
	}

	cfg, err := parseConfig(data)
	if err != nil {
		return pluginapi.CollectResponse{}, fmt.Errorf("loading langfuse config %q: %w", p.config.ConfigPath, err)
	}

	now := time.Now().UTC()

	// Only paths starting with {cluster_id} need the cluster id, so other
	// configs collect without cluster access at all.
	var clusterID string
	if cfg.needsClusterID() {
		clusterID, err = p.resolveClusterID(ctx)
		if err != nil {
			return pluginapi.CollectResponse{}, fmt.Errorf("resolving cluster id: %w", err)
		}
	}

	var (
		nodes     []pluginapi.NodeClaim
		relations []pluginapi.RelationClaim
	)

	for _, project := range cfg.Projects {
		from := now.Add(-project.window)

		for _, traceName := range project.traceNames() {
			nodes = append(nodes, pluginapi.NodeClaim{
				ID:         metricsNodeID(project, traceName),
				Properties: p.collectMetrics(ctx, project, traceName, from, now),
			})
		}

		for _, observed := range project.Observes {
			nodeID := observedNodeID(clusterID, observed)
			// NodeClaim for the relation below. The catalog requires both ends
			// of a relation to be in the same response's Nodes.
			nodes = append(nodes, pluginapi.NodeClaim{
				ID: nodeID,
			})
			relations = append(relations, pluginapi.RelationClaim{
				Kind: pluginapi.RelationKindObservedBy,
				From: nodeID,
				To:   metricsNodeID(project, observed.TraceName),
			})
		}
	}

	// An observed node is claimed once per "observes" entry, and several entries
	// may name the same node.
	return pluginapi.CollectResponse{Nodes: dedupeNodes(nodes), Relations: relations}, nil
}

// collectMetrics returns the properties of one metrics node. If Langfuse
// cannot be read, it returns the last good metrics marked stale instead of
// failing. See the package comment.
func (p *Plugin) collectMetrics(
	ctx context.Context,
	project projectConfig,
	traceName string,
	from, to time.Time,
) pluginapi.PropertyMap {
	observations, err := p.client.fetchObservations(ctx, project, traceName, from, to)
	if err != nil {
		err = fmt.Errorf("reading metrics for project %q trace name %q: %w", project.ID, traceName, err)
		p.logf("WARN: %v", err)
		return p.lastGood.degrade(project, traceName, err, to)
	}

	var scores scoreMetrics
	if project.ScoreName != "" {
		scores, err = p.client.fetchScores(ctx, project, traceName, from, to)
		if err != nil {
			// Cost and latency were read; marking the metrics node stale
			// would discard them. Leave the score unset instead.
			p.logf("WARN: reading score %q for project %q trace name %q: %v", project.ScoreName, project.ID, traceName, err)
			scores = scoreMetrics{}
		}
	}

	properties := measuredProperties(project, traceName, observations, scores, from, to)
	p.lastGood.record(project, traceName, properties)
	return properties
}

// dedupeNodes sorts nodes by id and keeps one claim per id: the one with the
// most properties. It reorders and reuses nodes' backing array.
func dedupeNodes(nodes []pluginapi.NodeClaim) []pluginapi.NodeClaim {
	slices.SortFunc(nodes, func(a, b pluginapi.NodeClaim) int {
		return cmp.Or(
			cmp.Compare(a.ID.Kind, b.ID.Kind),
			cmp.Compare(a.ID.Path, b.ID.Path),
			cmp.Compare(len(b.Properties), len(a.Properties)),
		)
	})
	return slices.CompactFunc(nodes, func(a, b pluginapi.NodeClaim) bool {
		return a.ID == b.ID
	})
}

func (p *Plugin) logf(format string, v ...any) {
	if p.logger != nil {
		p.logger.Printf(format, v...)
	}
}
