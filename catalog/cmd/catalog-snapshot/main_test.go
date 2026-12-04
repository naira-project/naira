package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/naira-project/naira/catalog/internal/catalog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunExportsAllPagesOfNodesAndRelations(t *testing.T) {
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.Path+"?"+r.URL.RawQuery)
		assert.Equal(t, "Bearer secret-token", r.Header.Get("Authorization"))
		assert.Equal(t, "1000", r.URL.Query().Get("pageSize"))
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/naira/v1/nodes":
			if r.URL.Query().Get("pageToken") == "next page" {
				_, _ = w.Write([]byte(`{"nodes":[{"name":"nodes/service/b","kind":"service","path":"b","pluginClaims":[]}],"totalSize":2}`))
				return
			}
			_, _ = w.Write([]byte(`{"nodes":[{"name":"nodes/service/a","kind":"service","path":"a","pluginClaims":[{"plugin":"demo","props":{"label":"A"}}]}],"nextPageToken":"next page","totalSize":2}`))
		case "/naira/v1/relations":
			_, _ = w.Write([]byte(`{"relations":[{"name":"relations/uses/nodes%2Fservice%2Fa|nodes%2Fservice%2Fb","kind":"uses","fromNode":"nodes/service/a","toNode":"nodes/service/b","pluginClaims":[]}],"totalSize":1}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	outputPath := filepath.Join(t.TempDir(), "fixture", "snapshot.json")
	err := run(context.Background(), []string{"--base-url", server.URL + "/naira/v1", "--output", outputPath}, func(key string) string {
		if key == "CATALOG_EXPORT_TOKEN" {
			return "secret-token"
		}
		return ""
	}, server.Client())
	require.NoError(t, err)

	contents, err := os.ReadFile(outputPath)
	require.NoError(t, err)
	var snapshot catalog.Snapshot
	require.NoError(t, json.Unmarshal(contents, &snapshot))
	assert.Equal(t, 1, snapshot.Version)
	assert.Equal(t, server.URL+"/naira/v1", snapshot.Source)
	assert.Len(t, snapshot.Nodes, 2)
	assert.Len(t, snapshot.Relations, 1)
	assert.Equal(t, "A", snapshot.Nodes[0].PluginClaims[0].Props["label"])
	assert.Equal(t, []string{
		"/naira/v1/nodes?pageSize=1000",
		"/naira/v1/nodes?pageSize=1000&pageToken=next+page",
		"/naira/v1/relations?pageSize=1000",
	}, requests)
}

func TestRunRequiresToken(t *testing.T) {
	err := run(context.Background(), []string{"--base-url", "https://demo.example/naira/v1"}, func(string) string { return "" }, http.DefaultClient)
	assert.ErrorContains(t, err, "CATALOG_EXPORT_TOKEN")
}

func TestNormalizeBaseURL(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr string
	}{
		{name: "valid with ingress path", input: " https://demo.example/naira/v1/ ", want: "https://demo.example/naira/v1"},
		{name: "missing API version path", input: "https://demo.example/naira", wantErr: "must end in /v1"},
		{name: "query is not allowed", input: "https://demo.example/v1?token=x", wantErr: "must not contain a query"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := normalizeBaseURL(test.input)
			if test.wantErr != "" {
				assert.ErrorContains(t, err, test.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.want, got)
		})
	}
}
