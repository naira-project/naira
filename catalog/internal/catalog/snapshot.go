package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

const snapshotVersion = 1

// Snapshot stores catalog API nodes and relations for local, read-only use.
type Snapshot struct {
	Version    int                `json:"version"`
	ExportedAt time.Time          `json:"exportedAt"`
	Source     string             `json:"source"`
	Nodes      []SnapshotNode     `json:"nodes"`
	Relations  []SnapshotRelation `json:"relations"`
}

// SnapshotNode is a node resource returned by the catalog API.
type SnapshotNode struct {
	Name         string                `json:"name"`
	Kind         string                `json:"kind"`
	Path         string                `json:"path"`
	PluginClaims []SnapshotPluginClaim `json:"pluginClaims"`
}

// SnapshotRelation is a relation resource returned by the catalog API.
type SnapshotRelation struct {
	Name         string                `json:"name"`
	Kind         string                `json:"kind"`
	FromNode     string                `json:"fromNode"`
	ToNode       string                `json:"toNode"`
	PluginClaims []SnapshotPluginClaim `json:"pluginClaims"`
}

// SnapshotPluginClaim stores a plugin's properties for one graph resource.
type SnapshotPluginClaim struct {
	Plugin string            `json:"plugin"`
	Props  map[string]string `json:"props"`
}

// ReadSnapshot loads a snapshot as a read-only catalog reader.
func ReadSnapshot(path string) (Reader, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open catalog snapshot %q: %w", path, err)
	}
	defer func() { _ = file.Close() }()

	var snapshot Snapshot
	decoder := json.NewDecoder(file)
	if err := decoder.Decode(&snapshot); err != nil {
		return nil, fmt.Errorf("decode catalog snapshot %q: %w", path, err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return nil, fmt.Errorf("validate catalog snapshot %q: %w", path, err)
	}
	if snapshot.Version != snapshotVersion {
		return nil, fmt.Errorf("unsupported catalog snapshot version %d (expected %d)", snapshot.Version, snapshotVersion)
	}

	reader := &snapshotReader{
		nodes:     make(map[NodeID]Node, len(snapshot.Nodes)),
		relations: make([]Relation, 0, len(snapshot.Relations)),
	}
	for _, item := range snapshot.Nodes {
		if item.Kind == "" || item.Path == "" {
			return nil, fmt.Errorf("snapshot contains node with empty kind or path")
		}
		id := NodeID{Kind: item.Kind, Path: item.Path}
		if _, exists := reader.nodes[id]; exists {
			return nil, fmt.Errorf("snapshot contains duplicate node %q/%q", id.Kind, id.Path)
		}
		reader.nodes[id] = Node{ID: id, PluginClaims: snapshotClaims(item.PluginClaims)}
	}

	seenRelations := make(map[RelationID]struct{}, len(snapshot.Relations))
	for _, item := range snapshot.Relations {
		from, err := parseSnapshotNodeName(item.FromNode)
		if err != nil {
			return nil, fmt.Errorf("parse relation source %q: %w", item.FromNode, err)
		}
		to, err := parseSnapshotNodeName(item.ToNode)
		if err != nil {
			return nil, fmt.Errorf("parse relation target %q: %w", item.ToNode, err)
		}
		if item.Kind == "" {
			return nil, fmt.Errorf("snapshot contains relation with empty kind")
		}
		if _, exists := reader.nodes[from]; !exists {
			return nil, fmt.Errorf("snapshot relation source node %q/%q is missing", from.Kind, from.Path)
		}
		if _, exists := reader.nodes[to]; !exists {
			return nil, fmt.Errorf("snapshot relation target node %q/%q is missing", to.Kind, to.Path)
		}
		relationID := RelationID{Kind: item.Kind, From: from, To: to}
		if _, exists := seenRelations[relationID]; exists {
			return nil, fmt.Errorf("snapshot contains duplicate relation %q", item.Name)
		}
		seenRelations[relationID] = struct{}{}
		reader.relations = append(reader.relations, Relation{
			Kind:         item.Kind,
			From:         from,
			To:           to,
			PluginClaims: snapshotClaims(item.PluginClaims),
		})
	}

	return reader, nil
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("multiple JSON values")
		}
		return fmt.Errorf("reading trailing data: %w", err)
	}
	return nil
}

func snapshotClaims(claims []SnapshotPluginClaim) map[string]PluginClaim {
	result := make(map[string]PluginClaim, len(claims))
	for _, claim := range claims {
		props := make(map[string]string, len(claim.Props))
		for key, value := range claim.Props {
			props[key] = value
		}
		result[claim.Plugin] = PluginClaim{SnapshotID: uuid.Nil, Properties: props}
	}
	return result
}

func parseSnapshotNodeName(name string) (NodeID, error) {
	if !strings.HasPrefix(name, "nodes/") {
		return NodeID{}, fmt.Errorf("invalid node resource name")
	}
	kind, path, found := strings.Cut(strings.TrimPrefix(name, "nodes/"), "/")
	if !found || kind == "" || path == "" {
		return NodeID{}, fmt.Errorf("invalid node resource name")
	}
	return NodeID{Kind: kind, Path: path}, nil
}

type snapshotReader struct {
	nodes     map[NodeID]Node
	relations []Relation
}

func (r *snapshotReader) GetNode(_ context.Context, id NodeID) (Node, error) {
	node, ok := r.nodes[id]
	if !ok {
		return Node{}, fmt.Errorf("node %q/%q: %w", id.Kind, id.Path, ErrNodeNotFound)
	}
	return node, nil
}

func (r *snapshotReader) ListNodes(_ context.Context) ([]Node, error) {
	result := make([]Node, 0, len(r.nodes))
	for _, node := range r.nodes {
		result = append(result, node)
	}
	sort.Slice(result, func(i, j int) bool { return lessNodeID(result[i].ID, result[j].ID) })
	return result, nil
}

func (r *snapshotReader) ListRelations(_ context.Context) ([]Relation, error) {
	result := append([]Relation(nil), r.relations...)
	sort.Slice(result, func(i, j int) bool { return lessRelation(result[i], result[j]) })
	return result, nil
}

func (r *snapshotReader) ListKinds(_ context.Context) ([]string, error) {
	kinds := make(map[string]struct{})
	for id := range r.nodes {
		kinds[id.Kind] = struct{}{}
	}
	result := make([]string, 0, len(kinds))
	for kind := range kinds {
		result = append(result, kind)
	}
	sort.Strings(result)
	return result, nil
}

var _ Reader = (*snapshotReader)(nil)
