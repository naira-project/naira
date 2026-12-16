package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	testFrom = time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	testTo   = time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC)
)

// capturingServer serves a fixed body and records the decoded query of every
// request it receives.
func capturingServer(t *testing.T, body string) (*httptest.Server, *[]metricsQuery) {
	t.Helper()

	var seen []metricsQuery
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q metricsQuery
		require.NoError(t, json.Unmarshal([]byte(r.URL.Query().Get("query")), &q))
		seen = append(seen, q)

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)

	return server, &seen
}

func testProject(host string) projectConfig {
	return projectConfig{
		ID:         "demo",
		APIBaseURL: host,
		UIBaseURL:  host,
		ProjectID:  "cm0demo",
		PublicKey:  "pk-lf-demo",
		SecretKey:  "sk-lf-demo",
		ScoreName:  "user_feedback",
		window:     24 * time.Hour,
	}
}

func TestFetchObservationsQuery(t *testing.T) {
	tests := []struct {
		name        string
		traceName   string
		wantFilters []filterSpec
	}{
		{
			name:        "without trace name, no filters",
			traceName:   "",
			wantFilters: []filterSpec{},
		},
		{
			name:      "with trace name, filters by it",
			traceName: "triage-agent",
			wantFilters: []filterSpec{{
				Column:   "traceName",
				Operator: "=",
				Value:    "triage-agent",
				Type:     "string",
			}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server, queries := capturingServer(t, `{"data":[]}`)

			_, err := newClient(time.Second).fetchObservations(t.Context(), testProject(server.URL), tt.traceName, testFrom, testTo)
			require.NoError(t, err)

			assert.Equal(t, []metricsQuery{{
				View: "observations",
				Metrics: []metricSpec{
					{Measure: "totalCost", Aggregation: "sum"},
					{Measure: "latency", Aggregation: "avg"},
					{Measure: "count", Aggregation: "count"},
				},
				Dimensions:    []dimensionSpec{},
				Filters:       tt.wantFilters,
				FromTimestamp: "2026-09-23T12:00:00Z",
				ToTimestamp:   "2026-09-24T12:00:00Z",
			}}, *queries)
		})
	}
}

func TestFetchObservationsMetrics(t *testing.T) {
	tests := []struct {
		name string
		body string
		want observationMetrics
	}{
		{
			name: "all values",
			body: `{"data":[{"sum_totalCost":1.2345,"avg_latency":842.5,"count_count":15204}]}`,
			want: observationMetrics{
				TotalCost:  "1.2345",
				AvgLatency: "842.5",
				Count:      "15204",
			},
		},
		{
			name: "no rows gives empty values, not zero",
			body: `{"data":[]}`,
			want: observationMetrics{},
		},
		{
			name: "null and missing keys give empty values",
			body: `{"data":[{"sum_totalCost":null}]}`,
			want: observationMetrics{},
		},
		{
			name: "large count and small cost keep full precision",
			// Both values break if decoded as float64:
			// - 9007199254740993 is 2^53+1, the first integer float64 can't
			//   represent; it would silently become 9007199254740992.
			// - 0.000000123456789 is below 1e-6, where float64 formatting
			//   switches to exponent notation ("1.23456789e-07").
			// Neither happens: query decodes with UseNumber, so numbers stay
			// [json.Number], and numericValue returns their original text.
			// See the UseNumber comment in client.query function for details.
			body: `{"data":[{"sum_totalCost":0.000000123456789,"count_count":9007199254740993}]}`,
			want: observationMetrics{
				TotalCost: "0.000000123456789",
				Count:     "9007199254740993",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server, _ := capturingServer(t, tt.body)

			metrics, err := newClient(time.Second).fetchObservations(t.Context(), testProject(server.URL), "", testFrom, testTo)
			require.NoError(t, err)
			assert.Equal(t, tt.want, metrics)
		})
	}
}

func TestFetchScoresFiltersByScoreName(t *testing.T) {
	server, queries := capturingServer(t, `{"data":[{"avg_value":0.82,"count_count":311}]}`)

	metrics, err := newClient(time.Second).fetchScores(t.Context(), testProject(server.URL), "triage-agent", testFrom, testTo)
	require.NoError(t, err)

	assert.Equal(t, scoreMetrics{
		Name:  "user_feedback",
		Mean:  "0.82",
		Count: "311",
	}, metrics)

	require.Len(t, *queries, 1)
	query := (*queries)[0]
	assert.Equal(t, "scores-numeric", query.View)
	assert.Equal(t, []filterSpec{
		{
			Column:   "traceName",
			Operator: "=",
			Value:    "triage-agent",
			Type:     "string",
		},
		{
			Column:   "name",
			Operator: "=",
			Value:    "user_feedback",
			Type:     "string",
		},
	}, query.Filters)
}

// The secret must travel in the Authorization header, never the URL, so it
// stays out of access logs and proxy traces.
func TestQueryAuthenticatesWithBasicAuthOnly(t *testing.T) {
	type seenRequest struct {
		User, Pass string
		HasAuth    bool
		RawQuery   string
	}
	var (
		mu   sync.Mutex
		seen []seenRequest
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		mu.Lock()
		seen = append(seen, seenRequest{User: user, Pass: pass, HasAuth: ok, RawQuery: r.URL.RawQuery})
		mu.Unlock()
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	t.Cleanup(server.Close)

	_, err := newClient(time.Second).fetchObservations(t.Context(), testProject(server.URL), "", testFrom, testTo)
	require.NoError(t, err)

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, seen, 1)
	assert.Equal(t, "pk-lf-demo", seen[0].User)
	assert.Equal(t, "sk-lf-demo", seen[0].Pass)
	assert.True(t, seen[0].HasAuth)
	assert.NotContains(t, seen[0].RawQuery, "sk-lf-demo")
}

func TestQueryReportsErrors(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{
			name:    "non-2xx status",
			status:  http.StatusUnauthorized,
			wantErr: "401",
		},
		{
			name:    "malformed body",
			status:  http.StatusOK,
			body:    `{"data":`,
			wantErr: "decoding response",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			t.Cleanup(server.Close)

			_, err := newClient(time.Second).fetchObservations(t.Context(), testProject(server.URL), "", testFrom, testTo)
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestTracesURL(t *testing.T) {
	tests := []struct {
		name      string
		uiBaseURL string
		want      string
	}{
		{
			name:      "joins base URL and project",
			uiBaseURL: "https://langfuse.example.com",
			want:      "https://langfuse.example.com/project/cm0demo/traces",
		},
		{
			name:      "keeps base path",
			uiBaseURL: "https://example.com/langfuse",
			want:      "https://example.com/langfuse/project/cm0demo/traces",
		},
		{
			name:      "keeps base path with trailing slash",
			uiBaseURL: "https://example.com/langfuse/",
			want:      "https://example.com/langfuse/project/cm0demo/traces",
		},
		{
			name:      "falls back to the bare route on an unparseable base URL",
			uiBaseURL: "://nonsense",
			want:      "/project/cm0demo/traces",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			project := testProject(tt.uiBaseURL)
			// Differs from UIBaseURL: the link must not be built from it.
			project.APIBaseURL = "http://langfuse-web.langfuse.svc.cluster.local:3000"

			assert.Equal(t, tt.want, tracesURL(project))
		})
	}
}

func TestResultKeyMatchesAPINaming(t *testing.T) {
	got := []string{
		specTotalCost.resultKey(),
		specAvgLatency.resultKey(),
		specCount.resultKey(),
		specAvgValue.resultKey(),
	}

	assert.Equal(t, []string{"sum_totalCost", "avg_latency", "count_count", "avg_value"}, got)
}
