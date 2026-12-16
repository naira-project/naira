package main

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/naira-project/naira/plugins/pkg/pluginapi"
)

// maxErrorLength is the maximum length, in runes, of the error message
// clipError returns, not counting the trailing ellipsis it adds.
const maxErrorLength = 300

// metricsNodeID is the catalog identity of a "langfuse_metrics" node for
// project and traceName: its path is project's ID, followed by "/" and
// traceName if traceName is not empty.
func metricsNodeID(project projectConfig, traceName string) pluginapi.NodeID {
	path := project.ID
	if traceName != "" {
		path += "/" + traceName
	}
	return pluginapi.NodeID{Kind: pluginapi.NodeKindLangfuseMetrics, Path: path}
}

// observedNodeID is the catalog identity of the node entry observes: its Path,
// with a leading [clusterIDPlaceholder] replaced by clusterID. entry must come
// from a config returned by parseConfig, which allows the placeholder only as
// the whole first segment.
func observedNodeID(clusterID string, entry observesEntry) pluginapi.NodeID {
	path, hadPlaceholder := strings.CutPrefix(entry.Path, clusterIDPlaceholder)
	if hadPlaceholder {
		path = clusterID + path
	}
	return pluginapi.NodeID{Kind: entry.Kind, Path: path}
}

// identityProperties returns the properties that identify what a metrics node
// measures: "project_id", "api_base_url", "trace_name", and "traces_url", the
// URL of the project's traces in the Langfuse UI. They are built from config
// alone, without calling Langfuse.
func identityProperties(project projectConfig, traceName string) pluginapi.PropertyMap {
	return pluginapi.PropertyMap{
		"project_id":   project.ProjectID,
		"api_base_url": project.APIBaseURL,
		"trace_name":   traceName,
		"traces_url":   tracesURL(project),
	}
}

// measuredProperties returns the properties of a metrics node whose metrics
// were read: identityProperties plus the metrics, the window they cover and
// the collection time.
func measuredProperties(
	project projectConfig,
	traceName string,
	observations observationMetrics,
	score scoreMetrics,
	from, to time.Time,
) pluginapi.PropertyMap {
	properties := identityProperties(project, traceName)

	properties["total_cost"] = observations.TotalCost
	properties["avg_latency"] = observations.AvgLatency
	properties["observation_count"] = observations.Count

	properties["window"] = project.window.String()
	properties["window_start"] = formatTimestamp(from)
	properties["window_end"] = formatTimestamp(to)
	properties["collected_at"] = formatTimestamp(to)

	if score.Name != "" {
		properties["score_name"] = score.Name
		properties["score_mean"] = score.Mean
		properties["score_count"] = score.Count
	}

	return properties
}

// lastGood remembers the most recent measured properties per metrics node. The
// catalog replaces a plugin's whole claim each snapshot, so without this a
// single failed collect would drop a metrics node's metrics until the next
// successful one.
//
// TODO(langfuse): entries are never removed, so if project ids or trace names
// in the config change often, the cache keeps growing until the plugin
// restarts.
type lastGood struct {
	mu    sync.Mutex
	cache map[string]cachedProps
}

// cachedProps is lastGood's entry for one metrics node. apiBaseURL and
// projectID are the source props were read from; props is nil if no read has
// succeeded yet.
type cachedProps struct {
	staleSince time.Time
	apiBaseURL string
	projectID  string
	props      pluginapi.PropertyMap
}

func newLastGood() *lastGood {
	return &lastGood{cache: make(map[string]cachedProps)}
}

func (l *lastGood) record(project projectConfig, traceName string, props pluginapi.PropertyMap) {
	path := metricsNodeID(project, traceName).Path
	stored := make(pluginapi.PropertyMap, len(props))
	for key, value := range props {
		stored[key] = value
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.cache[path] = cachedProps{
		apiBaseURL: project.APIBaseURL,
		projectID:  project.ProjectID,
		props:      stored,
	}
}

// degrade returns the properties of a metrics node whose metrics could not be
// read, marked stale. They are built from:
//   - the metrics last recorded for this node, unless those were read from a
//     different "api_base_url" or "project_id" than project has now;
//   - [identityProperties] for project and traceName, overwriting the recorded
//     ones, so config changes such as a new "ui_base_url" still show;
//   - "stale" ("true"), "stale_since" and "last_error".
//
// "stale_since" is the time of the first degrade since the last record, or since
// the node's "api_base_url" or "project_id" changed.
func (l *lastGood) degrade(
	project projectConfig,
	traceName string,
	collectErr error,
	now time.Time,
) pluginapi.PropertyMap {
	entry := l.markStale(metricsNodeID(project, traceName).Path, project, now)

	// Read without the lock: record stores a new map each time, and nothing
	// modifies a stored one.
	properties := make(pluginapi.PropertyMap)
	for key, value := range entry.props {
		properties[key] = value
	}
	for key, value := range identityProperties(project, traceName) {
		properties[key] = value
	}

	properties["stale"] = strconv.FormatBool(true)
	properties["stale_since"] = formatTimestamp(entry.staleSince)
	properties["last_error"] = clipError(collectErr)

	return properties
}

// markStale returns the entry for path, after resetting it if it was recorded
// for a different "api_base_url" or "project_id" than project's, and setting its
// staleSince to now if unset.
func (l *lastGood) markStale(path string, project projectConfig, now time.Time) cachedProps {
	l.mu.Lock()
	defer l.mu.Unlock()

	entry := l.cache[path]
	if entry.apiBaseURL != project.APIBaseURL || entry.projectID != project.ProjectID {
		entry = cachedProps{
			apiBaseURL: project.APIBaseURL,
			projectID:  project.ProjectID,
		}
	}
	if entry.staleSince.IsZero() {
		entry.staleSince = now
	}
	l.cache[path] = entry
	return entry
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
