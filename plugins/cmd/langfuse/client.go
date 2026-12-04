package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/naira-project/naira/plugins/pkg/httpjson"
)

// metricsPath is the Langfuse metrics endpoint. The unversioned
// /api/public/metrics is deprecated and differs in query shape, so the version
// is pinned rather than configurable.
const metricsPath = "/api/public/v2/metrics"

// Metrics API names used by more than one query. A stale name decodes to an
// absent metric rather than a failed collect; the dev stack's seeder replays
// these queries against a real Langfuse and reports any key that has moved.
const (
	measureCount     = "count"
	aggregationAvg   = "avg"
	aggregationCount = "count"
)

// metricsQuery is the JSON object the metrics endpoint accepts in its `query`
// parameter.
type metricsQuery struct {
	View          string          `json:"view"`
	Metrics       []metricSpec    `json:"metrics"`
	Dimensions    []dimensionSpec `json:"dimensions"`
	Filters       []filterSpec    `json:"filters"`
	FromTimestamp string          `json:"fromTimestamp"`
	ToTimestamp   string          `json:"toTimestamp"`
}

type metricSpec struct {
	Measure     string `json:"measure"`
	Aggregation string `json:"aggregation"`
}

// resultKey is the column name the API gives this metric in a result row.
func (m metricSpec) resultKey() string { return m.Aggregation + "_" + m.Measure }

type dimensionSpec struct {
	Field string `json:"field"`
}

type filterSpec struct {
	Column   string `json:"column"`
	Operator string `json:"operator"`
	Value    any    `json:"value"`
	Type     string `json:"type"`
}

func newEqualStringFilter(column, value string) filterSpec {
	return filterSpec{
		Column:   column,
		Operator: "=",
		Value:    value,
		Type:     "string",
	}
}

type client struct {
	httpClient *http.Client
}

func newClient(timeout time.Duration) *client {
	return &client{httpClient: &http.Client{Timeout: timeout}}
}

// query runs one metrics query against a project and returns its result rows.
// Queries carry no dimensions in this plugin, so a successful call returns at
// most one row; an empty result means the window held no matching data.
func (c *client) query(ctx context.Context, project projectConfig, q metricsQuery) ([]map[string]any, error) {
	body, err := json.Marshal(q)
	if err != nil {
		return nil, fmt.Errorf("encoding metrics query: %w", err)
	}

	endpoint, err := url.Parse(project.APIBaseURL)
	if err != nil {
		return nil, fmt.Errorf("building metrics URL: %w", err)
	}
	endpoint = endpoint.JoinPath(metricsPath)
	endpoint.RawQuery = url.Values{"query": {string(body)}}.Encode()

	// Basic auth keeps the secret out of the URL, and so out of request logs.
	credentials := base64.StdEncoding.EncodeToString([]byte(project.PublicKey + ":" + project.SecretKey))

	var payload struct {
		Data []map[string]any `json:"data"`
	}
	// UseNumber keeps large counts and small costs exact; the values are
	// re-emitted as strings, so float64 would round them for no gain.
	err = httpjson.Get(ctx, c.httpClient, endpoint.String(), &payload,
		httpjson.WithHeaders{"Authorization": "Basic " + credentials},
		httpjson.WithUseNumber())
	if err != nil {
		return nil, fmt.Errorf("calling langfuse %s: %w", metricsPath, err)
	}

	return payload.Data, nil
}

// observationMetrics are the cost, latency and observation count metrics over
// one window.
type observationMetrics struct {
	TotalCost  string
	AvgLatency string
	Count      string
}

// scoreMetrics are the mean and count of one score over one window.
type scoreMetrics struct {
	Name  string
	Mean  string
	Count string
}

var (
	specTotalCost  = metricSpec{Measure: "totalCost", Aggregation: "sum"}
	specAvgLatency = metricSpec{Measure: "latency", Aggregation: aggregationAvg}
	specCount      = metricSpec{Measure: measureCount, Aggregation: aggregationCount}
	specScoreMean  = metricSpec{Measure: "value", Aggregation: aggregationAvg}
	specScoreCount = metricSpec{Measure: measureCount, Aggregation: aggregationCount}
)

// fetchObservations reads the observation metrics over the window from
// project's traces named traceName, or from all of them if traceName is empty.
func (c *client) fetchObservations(ctx context.Context, project projectConfig, traceName string, from, to time.Time) (observationMetrics, error) {
	rows, err := c.query(ctx, project, metricsQuery{
		View:          "observations",
		Metrics:       []metricSpec{specTotalCost, specAvgLatency, specCount},
		Dimensions:    []dimensionSpec{},
		Filters:       traceNameFilters(traceName),
		FromTimestamp: formatTimestamp(from),
		ToTimestamp:   formatTimestamp(to),
	})
	if err != nil {
		return observationMetrics{}, fmt.Errorf("querying observation metrics: %w", err)
	}

	row := firstRow(rows)
	return observationMetrics{
		TotalCost:  numericValue(row, specTotalCost.resultKey()),
		AvgLatency: numericValue(row, specAvgLatency.resultKey()),
		Count:      numericValue(row, specCount.resultKey()),
	}, nil
}

// fetchScores reads the score metrics of project's ScoreName over the window,
// from traces named traceName, or from all of them if traceName is empty.
// project.ScoreName must not be empty.
func (c *client) fetchScores(ctx context.Context, project projectConfig, traceName string, from, to time.Time) (scoreMetrics, error) {
	filters := append(traceNameFilters(traceName), newEqualStringFilter("name", project.ScoreName))

	rows, err := c.query(ctx, project, metricsQuery{
		View:          "scores-numeric",
		Metrics:       []metricSpec{specScoreMean, specScoreCount},
		Dimensions:    []dimensionSpec{},
		Filters:       filters,
		FromTimestamp: formatTimestamp(from),
		ToTimestamp:   formatTimestamp(to),
	})
	if err != nil {
		return scoreMetrics{}, fmt.Errorf("querying score metrics: %w", err)
	}

	row := firstRow(rows)
	return scoreMetrics{
		Name:  project.ScoreName,
		Mean:  numericValue(row, specScoreMean.resultKey()),
		Count: numericValue(row, specScoreCount.resultKey()),
	}, nil
}

func traceNameFilters(traceName string) []filterSpec {
	if traceName == "" {
		return []filterSpec{}
	}
	return []filterSpec{newEqualStringFilter("traceName", traceName)}
}

func firstRow(rows []map[string]any) map[string]any {
	if len(rows) == 0 {
		return nil
	}
	return rows[0]
}

// formatTimestamp renders an instant the way the metrics API expects it.
func formatTimestamp(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// numericValue returns row[key] as a decimal number string, e.g. "0.25". It
// returns "", not "0", when row is nil, key is missing, or the value is null
// or not a number, so callers can tell a missing value from zero. row must be
// decoded with [json.Decoder.UseNumber], so that numbers are [json.Number].
func numericValue(row map[string]any, key string) string {
	value, ok := row[key].(json.Number)
	if !ok {
		return ""
	}
	return value.String()
}

// tracesURL is the URL of project's trace list in the Langfuse UI. Built from
// UIBaseURL, not APIBaseURL: a browser follows it and may not reach the
// address the plugin calls the API on.
//
// TODO(langfuse): the trace-list filter encoding is version-specific, so the
// URL is not filtered by trace name. Add the traceName filter here once
// pinned.
func tracesURL(project projectConfig) string {
	// "/" so the fallback stays absolute: JoinPath on a relative URL stays relative.
	host := &url.URL{Path: "/"}
	if parsed, err := url.Parse(project.UIBaseURL); err == nil {
		host = parsed
	}
	// JoinPath, not ResolveReference: keeps any path prefix in UIBaseURL.
	return host.JoinPath("project", project.ProjectID, "traces").String()
}
