package main

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/naira-project/naira/plugins/pkg/pluginapi"
)

const (
	propertyKeyProjectID = "project_id"
	propertyKeyHost      = "host"
)

// maxErrorLength is the maximum length, in runes, of the error message
// clipError returns, not counting the trailing ellipsis it adds.
const maxErrorLength = 300

// metricsNodeID is the catalog identity of the metrics node for project and
// traceName. An empty traceName means the metrics node covers all of the
// project's traces. Observes entries with the same trace_name share this node,
// and so share its metrics.
func metricsNodeID(project projectConfig, traceName string) pluginapi.NodeID {
	path := project.ID
	if traceName != "" {
		path += "/" + traceName
	}
	return pluginapi.NodeID{Kind: pluginapi.NodeKindLangfuseProject, Path: path}
}

// observedNodeID is the catalog identity of the node entry observes: its Path,
// with a leading clusterIDPlaceholder replaced by clusterID.
func observedNodeID(clusterID string, entry observesEntry) pluginapi.NodeID {
	path := entry.Path
	if startsWithClusterID(path) {
		path = clusterID + strings.TrimPrefix(path, clusterIDPlaceholder)
	}
	return pluginapi.NodeID{Kind: entry.Kind, Path: path}
}

// identityProperties returns the properties that identify what a metrics node
// measures: the Langfuse project id, API base URL, trace name, and the URL of
// the project's traces in the Langfuse UI. They are built from config alone,
// without calling Langfuse.
func identityProperties(project projectConfig, traceName string) pluginapi.PropertyMap {
	return pluginapi.PropertyMap{
		propertyKeyProjectID: project.ProjectID,
		propertyKeyHost:      project.APIBaseURL,
		"scope":              traceName,
		"traces_url":         tracesURL(project),
	}
}

// measuredProperties returns the properties of a metrics node whose metrics
// were read: identityProperties plus the metrics, the window they cover and
// the collection time. The catalog keeps no history, so a metric without its
// window could not be interpreted.
func measuredProperties(
	project projectConfig,
	traceName string,
	observations observationMetrics,
	scores scoreMetrics,
	from, to time.Time,
) pluginapi.PropertyMap {
	properties := identityProperties(project, traceName)

	properties["total_cost_usd"] = observations.TotalCost
	properties["avg_latency"] = observations.AvgLatency
	// A property, not part of the metric name: the unit is the likeliest part
	// of this schema to change between Langfuse versions.
	properties["latency_unit"] = "ms"
	properties["observation_count"] = observations.Count

	properties["window"] = project.window.String()
	properties["window_start"] = formatTimestamp(from)
	properties["window_end"] = formatTimestamp(to)
	properties["collected_at"] = formatTimestamp(to)

	if scores.Name != "" {
		properties["score_name"] = scores.Name
		properties["score_mean"] = scores.Mean
		properties["score_count"] = scores.Count
	}

	return properties
}

// lastGood remembers the most recent measured properties per metrics node. The
// catalog replaces a plugin's whole claim each snapshot, so without this a
// single failed collect would drop a metrics node's metrics until the next
// successful one.
type lastGood struct {
	mu         sync.Mutex
	properties map[string]pluginapi.PropertyMap
	staleSince map[string]time.Time
}

func newLastGood() *lastGood {
	return &lastGood{
		properties: make(map[string]pluginapi.PropertyMap),
		staleSince: make(map[string]time.Time),
	}
}

func (l *lastGood) record(path string, properties pluginapi.PropertyMap) {
	l.mu.Lock()
	defer l.mu.Unlock()

	stored := make(pluginapi.PropertyMap, len(properties))
	for key, value := range properties {
		stored[key] = value
	}
	l.properties[path] = stored
	delete(l.staleSince, path)
}

// degrade returns the properties of a metrics node whose metrics could not be
// read: the last good metrics marked stale, or identityProperties alone if
// there are none. Identity properties always reflect the current config, and
// metrics cached for another API base URL or project_id are dropped. The first
// failure after a success sets stale_since; later ones preserve it.
func (l *lastGood) degrade(
	project projectConfig,
	traceName string,
	collectErr error,
	now time.Time,
) pluginapi.PropertyMap {
	path := metricsNodeID(project, traceName).Path

	l.mu.Lock()
	defer l.mu.Unlock()

	cached := l.properties[path]
	if cached != nil && (cached[propertyKeyHost] != project.APIBaseURL || cached[propertyKeyProjectID] != project.ProjectID) {
		delete(l.properties, path)
		delete(l.staleSince, path)
		cached = nil
	}
	properties := make(pluginapi.PropertyMap)
	for key, value := range cached {
		properties[key] = value
	}
	for key, value := range identityProperties(project, traceName) {
		properties[key] = value
	}

	since, ok := l.staleSince[path]
	if !ok {
		since = now
		l.staleSince[path] = since
	}

	properties["stale"] = strconv.FormatBool(true)
	properties["stale_since"] = formatTimestamp(since)
	properties["last_error"] = clipError(collectErr)

	return properties
}

func clipError(err error) string {
	if err == nil {
		return ""
	}

	message := []rune(err.Error())
	if len(message) <= maxErrorLength {
		return string(message)
	}
	return string(message[:maxErrorLength]) + "…"
}
