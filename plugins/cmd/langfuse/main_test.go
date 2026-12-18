package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/naira-project/naira/plugins/pkg/pluginapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testLogger() *log.Logger { return log.New(io.Discard, "", 0) }

// testClusterID stands in for the kube-system namespace UID the plugin would
// otherwise read from a cluster.
const testClusterID = "11111111-2222-3333-4444-555555555555"

// testObservedPath is the catalog's node path for the node observed in configFor.
var testObservedPath = testClusterID + "/naira-deps/rag-assistant"

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func newTestPlugin(t *testing.T, configPath string) *Plugin {
	t.Helper()
	p, err := New(config{ConfigPath: configPath, HTTPTimeout: time.Second}, testLogger())
	require.NoError(t, err)
	p.lookupClusterID = func(context.Context) (string, error) { return testClusterID, nil }
	return p
}

func nodesByID(response pluginapi.CollectResponse) map[pluginapi.NodeID]pluginapi.PropertyMap {
	result := make(map[pluginapi.NodeID]pluginapi.PropertyMap, len(response.Nodes))
	for _, node := range response.Nodes {
		result[node.ID] = node.Properties
	}
	return result
}

// configFor renders a one-project config pointed at a test server.
func configFor(host string) string {
	return fmt.Sprintf(`
schema_version: 1
projects:
  - id: demo
    api_base_url: %s
    project_id: cm0demo
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
    score_name: user_feedback
    observes:
      - kind: deployment
        path: "{cluster_id}/naira-deps/rag-assistant"
`, host)
}

func TestNewValidatesConfigPath(t *testing.T) {
	_, err := New(config{ConfigPath: ""}, testLogger())
	assert.ErrorContains(t, err, "LANGFUSE_CONFIG_PATH is empty")
}

func TestCollectFailsWhenConfigIsMissing(t *testing.T) {
	p := newTestPlugin(t, filepath.Join(t.TempDir(), "absent.yaml"))

	_, err := p.Collect(t.Context())
	assert.ErrorContains(t, err, "reading langfuse config")
}

// An invalid file must fail the collect so the catalog keeps the previous snapshot
// rather than pruning every node this plugin owns.
func TestCollectFailsWhenConfigIsInvalid(t *testing.T) {
	p := newTestPlugin(t, writeConfig(t, "schema_version: 99\nprojects: []\n"))

	_, err := p.Collect(t.Context())
	assert.ErrorContains(t, err, "loading langfuse config")
}

func TestCollectEmitsMetricsNodeAndRelation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server, _ := capturingServer(t, `{"data":[{"sum_totalCost":1.25,"avg_latency":842,"count_count":15204,"avg_value":0.82}]}`)
		p := newTestPlugin(t, writeConfig(t, configFor(server.URL)))

		response, err := p.Collect(t.Context())
		require.NoError(t, err)

		nodes := nodesByID(response)

		metricsID := pluginapi.NodeID{Kind: pluginapi.NodeKindLangfuseMetrics, Path: "demo"}
		require.Contains(t, nodes, metricsID)
		metrics := nodes[metricsID]
		assert.Subset(t, metrics, pluginapi.PropertyMap{
			"total_cost":        "1.25",
			"avg_latency":       "842",
			"observation_count": "15204",
			"score_name":        "user_feedback",
			"score_mean":        "0.82",
			"traces_url":        server.URL + "/project/cm0demo/traces",
			// Without the window and the collection time a metric cannot be interpreted.
			"window":       "24h0m0s",
			"window_start": "1999-12-31T00:00:00Z",
			"collected_at": "2000-01-01T00:00:00Z",
		})
		assert.NotContains(t, metrics, "stale")

		require.Len(t, response.Relations, 1)
		assert.Equal(t, pluginapi.RelationClaim{
			Kind: pluginapi.RelationKindObservedBy,
			From: pluginapi.NodeID{Kind: "deployment", Path: testObservedPath},
			To:   metricsID,
		}, response.Relations[0])
	})
}

// The catalog rejects a snapshot whose relations reach undeclared nodes, so
// every observed node must be claimed even though this plugin knows nothing else
// about it.
func TestCollectDeclaresObservedNodes(t *testing.T) {
	server, _ := capturingServer(t, `{"data":[]}`)
	p := newTestPlugin(t, writeConfig(t, configFor(server.URL)))

	response, err := p.Collect(t.Context())
	require.NoError(t, err)

	nodes := nodesByID(response)
	observedID := pluginapi.NodeID{Kind: "deployment", Path: testObservedPath}
	require.Contains(t, nodes, observedID)
	assert.Empty(t, nodes[observedID], "the observed node claim carries no properties of its own")

	declared := make(map[pluginapi.NodeID]bool, len(response.Nodes))
	for _, node := range response.Nodes {
		declared[node.ID] = true
	}
	for _, relation := range response.Relations {
		assert.True(t, declared[relation.From], "relation source %v must be declared", relation.From)
		assert.True(t, declared[relation.To], "relation target %v must be declared", relation.To)
	}
}

// A config with no "observes" entries never needs the cluster, so a bare
// deployment can run the plugin without granting it any RBAC.
func TestCollectSkipsClusterLookupWithoutObserves(t *testing.T) {
	server, _ := capturingServer(t, `{"data":[{"sum_totalCost":1}]}`)
	p := newTestPlugin(t, writeConfig(t, fmt.Sprintf(`
schema_version: 1
projects:
  - id: demo
    api_base_url: %s
    project_id: cm0demo
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
`, server.URL)))
	p.lookupClusterID = func(context.Context) (string, error) {
		t.Error("cluster id resolved for a config with no observes entries")
		return "", nil
	}

	response, err := p.Collect(t.Context())
	require.NoError(t, err)
	assert.Empty(t, response.Relations)
}

// A literal path, without {cluster_id}, must land on that node and need no
// cluster access.
func TestCollectObservesLiteralPathWithoutClusterLookup(t *testing.T) {
	server, _ := capturingServer(t, `{"data":[]}`)
	p := newTestPlugin(t, writeConfig(t, fmt.Sprintf(`
schema_version: 1
projects:
  - id: demo
    api_base_url: %s
    project_id: cm0demo
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
    observes:
      - kind: application
        path: litellm/naira-deps/rag-assistant
`, server.URL)))
	p.lookupClusterID = func(context.Context) (string, error) {
		t.Error("cluster id resolved though no path starts with {cluster_id}")
		return "", nil
	}

	response, err := p.Collect(t.Context())
	require.NoError(t, err)

	observedID := pluginapi.NodeID{Kind: "application", Path: "litellm/naira-deps/rag-assistant"}
	assert.Contains(t, nodesByID(response), observedID)
	assert.Equal(t, []pluginapi.RelationClaim{{
		Kind: pluginapi.RelationKindObservedBy,
		From: observedID,
		To:   pluginapi.NodeID{Kind: pluginapi.NodeKindLangfuseMetrics, Path: "demo"},
	}}, response.Relations)
}

// Without the cluster id no "observes" entry can name its node, so the
// collect must fail and leave the previous snapshot standing.
func TestCollectFailsWhenClusterIDIsUnresolvable(t *testing.T) {
	server, _ := capturingServer(t, `{"data":[]}`)
	p := newTestPlugin(t, writeConfig(t, configFor(server.URL)))
	p.lookupClusterID = func(context.Context) (string, error) {
		return "", errors.New("api server unreachable")
	}

	_, err := p.Collect(t.Context())
	assert.ErrorContains(t, err, "resolving cluster id")
}

// The kube-system UID cannot change under a live cluster, so one success is
// enough for every later collect.
func TestCollectResolvesClusterIDOnce(t *testing.T) {
	server, _ := capturingServer(t, `{"data":[]}`)
	p := newTestPlugin(t, writeConfig(t, configFor(server.URL)))

	calls := 0
	p.lookupClusterID = func(context.Context) (string, error) {
		calls++
		return testClusterID, nil
	}

	for range 2 {
		_, err := p.Collect(t.Context())
		require.NoError(t, err)
	}
	assert.Equal(t, 1, calls)
}

func TestCollectMeasuresTraceNamesApart(t *testing.T) {
	server, queries := capturingServer(t, `{"data":[{"sum_totalCost":2}]}`)
	p := newTestPlugin(t, writeConfig(t, fmt.Sprintf(`
schema_version: 1
projects:
  - id: support
    api_base_url: %s
    project_id: cm0support
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
    observes:
      - kind: deployment
        path: "{cluster_id}/ns/triage"
        trace_name: triage-agent
      - kind: deployment
        path: "{cluster_id}/ns/escalation"
        trace_name: escalation-agent
`, server.URL)))

	response, err := p.Collect(t.Context())
	require.NoError(t, err)

	nodes := nodesByID(response)
	assert.Contains(t, nodes, pluginapi.NodeID{Kind: pluginapi.NodeKindLangfuseMetrics, Path: "support/triage-agent"})
	assert.Contains(t, nodes, pluginapi.NodeID{Kind: pluginapi.NodeKindLangfuseMetrics, Path: "support/escalation-agent"})
	assert.ElementsMatch(t, []pluginapi.RelationClaim{
		{
			Kind: pluginapi.RelationKindObservedBy,
			From: pluginapi.NodeID{Kind: "deployment", Path: testClusterID + "/ns/triage"},
			To:   pluginapi.NodeID{Kind: pluginapi.NodeKindLangfuseMetrics, Path: "support/triage-agent"},
		},
		{
			Kind: pluginapi.RelationKindObservedBy,
			From: pluginapi.NodeID{Kind: "deployment", Path: testClusterID + "/ns/escalation"},
			To:   pluginapi.NodeID{Kind: pluginapi.NodeKindLangfuseMetrics, Path: "support/escalation-agent"},
		},
	}, response.Relations)

	// No "score_name" is configured, so only the observation query runs.
	assert.Len(t, *queries, 2)
}

// One unreachable project must not fail the collect: a returned error discards
// the whole snapshot, dropping every other project's metrics too.
func TestCollectDegradesFailingProjectWithoutFailingCollect(t *testing.T) {
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(failing.Close)
	healthy, _ := capturingServer(t, `{"data":[{"sum_totalCost":3}]}`)

	p := newTestPlugin(t, writeConfig(t, fmt.Sprintf(`
schema_version: 1
projects:
  - id: broken
    api_base_url: %s
    project_id: cm0broken
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
    observes:
      - kind: deployment
        path: "{cluster_id}/ns/broken-app"
  - id: healthy
    api_base_url: %s
    project_id: cm0healthy
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
    observes:
      - kind: deployment
        path: "{cluster_id}/ns/healthy-app"
`, failing.URL, healthy.URL)))

	response, err := p.Collect(t.Context())
	require.NoError(t, err, "a failing project must not discard the snapshot")

	nodes := nodesByID(response)
	broken := nodes[pluginapi.NodeID{Kind: pluginapi.NodeKindLangfuseMetrics, Path: "broken"}]
	assert.Subset(t, broken, pluginapi.PropertyMap{
		"stale":      "true",
		"traces_url": failing.URL + "/project/cm0broken/traces", // a stale node keeps its link
	})
	assert.Contains(t, broken["last_error"], "500")

	assert.Equal(t, "3", nodes[pluginapi.NodeID{Kind: pluginapi.NodeKindLangfuseMetrics, Path: "healthy"}]["total_cost"])

	assert.ElementsMatch(t, []pluginapi.RelationClaim{
		{
			Kind: pluginapi.RelationKindObservedBy,
			From: pluginapi.NodeID{Kind: "deployment", Path: testClusterID + "/ns/broken-app"},
			To:   pluginapi.NodeID{Kind: pluginapi.NodeKindLangfuseMetrics, Path: "broken"},
		},
		{
			Kind: pluginapi.RelationKindObservedBy,
			From: pluginapi.NodeID{Kind: "deployment", Path: testClusterID + "/ns/healthy-app"},
			To:   pluginapi.NodeID{Kind: pluginapi.NodeKindLangfuseMetrics, Path: "healthy"},
		},
	}, response.Relations)
}

// When a project's query fails after an earlier successful collect, the metrics
// node is emitted again with the last good metrics, marked stale. The catalog
// replaces the plugin's whole claim per snapshot, so a metrics node missing from
// a snapshot loses its metrics.
func TestCollectRetainsLastGoodMetricsWhenAProjectFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fail := false
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if fail {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			_, _ = w.Write([]byte(`{"data":[{"sum_totalCost":4.5}]}`))
		}))
		t.Cleanup(server.Close)

		p := newTestPlugin(t, writeConfig(t, configFor(server.URL)))

		first, err := p.Collect(t.Context())
		require.NoError(t, err)
		metricsID := pluginapi.NodeID{Kind: pluginapi.NodeKindLangfuseMetrics, Path: "demo"}
		fresh := nodesByID(first)[metricsID]
		require.Equal(t, "4.5", fresh["total_cost"])
		require.NotContains(t, fresh, "stale")

		fail = true
		second, err := p.Collect(t.Context())
		require.NoError(t, err)

		degraded := nodesByID(second)[metricsID]
		assert.Subset(t, degraded, pluginapi.PropertyMap{
			"total_cost":  "4.5", // the last good cost survives a failed collect
			"stale":       "true",
			"stale_since": "2000-01-01T00:00:00Z",
		})
	})
}

// A score query failing must not throw away the cost and latency already read.
func TestCollectKeepsObservationsWhenScoreQueryFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Query().Get("query"), `"view":"scores-numeric"`) {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"sum_totalCost":5.5}]}`))
	}))
	t.Cleanup(server.Close)

	p := newTestPlugin(t, writeConfig(t, configFor(server.URL)))

	response, err := p.Collect(t.Context())
	require.NoError(t, err)

	metrics := nodesByID(response)[pluginapi.NodeID{Kind: pluginapi.NodeKindLangfuseMetrics, Path: "demo"}]
	assert.Equal(t, "5.5", metrics["total_cost"])
	assert.NotContains(t, metrics, "stale", "the metrics node is not stale, only its score is missing")
	assert.NotContains(t, metrics, "score_mean")
}

func TestDedupeNodes(t *testing.T) {
	tests := []struct {
		name  string
		nodes []pluginapi.NodeClaim
		want  []pluginapi.NodeClaim
	}{
		{
			name: "nodes are sorted by kind then path",
			nodes: []pluginapi.NodeClaim{
				{ID: pluginapi.NodeID{Kind: "langfuse_metrics", Path: "demo"}},
				{ID: pluginapi.NodeID{Kind: "deployment", Path: "c/ns/b"}},
				{ID: pluginapi.NodeID{Kind: "deployment", Path: "c/ns/a"}},
			},
			want: []pluginapi.NodeClaim{
				{ID: pluginapi.NodeID{Kind: "deployment", Path: "c/ns/a"}},
				{ID: pluginapi.NodeID{Kind: "deployment", Path: "c/ns/b"}},
				{ID: pluginapi.NodeID{Kind: "langfuse_metrics", Path: "demo"}},
			},
		},
		{
			name: "same bare claim twice",
			nodes: []pluginapi.NodeClaim{
				{ID: pluginapi.NodeID{Kind: "deployment", Path: "c/ns/a"}},
				{ID: pluginapi.NodeID{Kind: "deployment", Path: "c/ns/a"}},
			},
			want: []pluginapi.NodeClaim{
				{ID: pluginapi.NodeID{Kind: "deployment", Path: "c/ns/a"}},
			},
		},
		{
			name: "same path with different kinds are both kept",
			nodes: []pluginapi.NodeClaim{
				{ID: pluginapi.NodeID{Kind: "langfuse_metrics", Path: "demo"}},
				{ID: pluginapi.NodeID{Kind: "application", Path: "demo"}},
			},
			want: []pluginapi.NodeClaim{
				{ID: pluginapi.NodeID{Kind: "application", Path: "demo"}},
				{ID: pluginapi.NodeID{Kind: "langfuse_metrics", Path: "demo"}},
			},
		},
		{
			name: "claim with properties wins over bare claim before it",
			nodes: []pluginapi.NodeClaim{
				{ID: pluginapi.NodeID{Kind: "langfuse_metrics", Path: "demo"}},
				{
					ID:         pluginapi.NodeID{Kind: "langfuse_metrics", Path: "demo"},
					Properties: pluginapi.PropertyMap{"total_cost": "1.25"},
				},
			},
			want: []pluginapi.NodeClaim{
				{
					ID:         pluginapi.NodeID{Kind: "langfuse_metrics", Path: "demo"},
					Properties: pluginapi.PropertyMap{"total_cost": "1.25"},
				},
			},
		},
		{
			name: "claim with properties wins over bare claim after it",
			nodes: []pluginapi.NodeClaim{
				{
					ID:         pluginapi.NodeID{Kind: "langfuse_metrics", Path: "demo"},
					Properties: pluginapi.PropertyMap{"total_cost": "1.25"},
				},
				{ID: pluginapi.NodeID{Kind: "langfuse_metrics", Path: "demo"}},
			},
			want: []pluginapi.NodeClaim{
				{
					ID:         pluginapi.NodeID{Kind: "langfuse_metrics", Path: "demo"},
					Properties: pluginapi.PropertyMap{"total_cost": "1.25"},
				},
			},
		},
		{
			name:  "empty",
			nodes: nil,
			want:  nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, dedupeNodes(tt.nodes))
		})
	}
}

func TestCollectWithoutProjectsEmitsNothing(t *testing.T) {
	p := newTestPlugin(t, writeConfig(t, "schema_version: 1\nprojects: []\n"))

	response, err := p.Collect(t.Context())
	require.NoError(t, err)
	assert.Empty(t, response.Nodes)
	assert.Empty(t, response.Relations)
}
