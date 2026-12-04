package catalog

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	require.NoError(t, os.WriteFile(path, []byte(`{
  "version": 1,
  "exportedAt": "2026-12-04T08:00:00Z",
  "source": "https://demo.example/naira/v1",
  "nodes": [
    {"name":"nodes/service/api","kind":"service","path":"api","pluginClaims":[{"plugin":"demo","props":{"label":"API"}}]},
    {"name":"nodes/team/platform","kind":"team","path":"platform","pluginClaims":[]}
  ],
  "relations": [
    {"name":"relations/owns/nodes%2Fteam%2Fplatform|nodes%2Fservice%2Fapi","kind":"owns","fromNode":"nodes/team/platform","toNode":"nodes/service/api","pluginClaims":[]}
  ]
}`), 0o600))

	reader, err := ReadSnapshot(path)
	require.NoError(t, err)
	nodes, err := reader.ListNodes(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []Node{
		{ID: NodeID{Kind: "service", Path: "api"}, PluginClaims: map[string]PluginClaim{"demo": {Properties: map[string]string{"label": "API"}}}},
		{ID: NodeID{Kind: "team", Path: "platform"}, PluginClaims: map[string]PluginClaim{}},
	}, nodes)
	relations, err := reader.ListRelations(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []Relation{{Kind: "owns", From: NodeID{Kind: "team", Path: "platform"}, To: NodeID{Kind: "service", Path: "api"}, PluginClaims: map[string]PluginClaim{}}}, relations)
	kinds, err := reader.ListKinds(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []string{"service", "team"}, kinds)
	_, err = reader.GetNode(t.Context(), NodeID{Kind: "missing", Path: "node"})
	assert.ErrorIs(t, err, ErrNodeNotFound)
}

func TestReadSnapshotRejectsInvalidGraphs(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{name: "unsupported version", data: `{"version":2,"nodes":[],"relations":[]}`, want: "unsupported catalog snapshot version"},
		{name: "relation endpoint missing", data: `{"version":1,"nodes":[{"kind":"service","path":"api"}],"relations":[{"kind":"uses","fromNode":"nodes/service/api","toNode":"nodes/team/platform"}]}`, want: "target node"},
		{name: "trailing JSON value", data: `{"version":1,"nodes":[],"relations":[]} {}`, want: "multiple JSON values"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "snapshot.json")
			require.NoError(t, os.WriteFile(path, []byte(test.data), 0o600))
			_, err := ReadSnapshot(path)
			assert.ErrorContains(t, err, test.want)
		})
	}
}
