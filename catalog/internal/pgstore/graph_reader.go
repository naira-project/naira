package pgstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/naira-project/naira/catalog/internal/catalog"
)

// GraphReader provides methods for reading the catalog graph.
type GraphReader struct {
	pool *pgxpool.Pool
}

// NewGraphReader returns a GraphReader backed by pool.
func NewGraphReader(pool *pgxpool.Pool) *GraphReader {
	return &GraphReader{pool: pool}
}

// ListKinds returns the distinct node kinds in sorted order.
func (g *GraphReader) ListKinds(ctx context.Context) ([]string, error) {
	rows, err := g.pool.Query(ctx, `
		SELECT DISTINCT kind
		FROM nodes
		ORDER BY kind
	`)
	if err != nil {
		return nil, fmt.Errorf("querying node kinds: %w", err)
	}

	kinds, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("reading node kinds: %w", err)
	}

	return kinds, nil
}

// ListNodes returns all nodes with their plugin claims.
//
// FIXME: it returns all nodes at once; add pagination.
// See https://github.com/naira-project/naira/issues/377.
func (g *GraphReader) ListNodes(ctx context.Context) ([]catalog.Node, error) {
	rows, err := g.pool.Query(ctx, `
		SELECT
			n.kind, n.path, c.plugin_name, c.snapshot_id, c.properties
		FROM nodes n
		LEFT JOIN node_plugin_claims c
			ON c.node_id = n.id
		ORDER BY n.kind, n.path
	`)
	if err != nil {
		return nil, fmt.Errorf("querying nodes: %w", err)
	}

	result := make([]catalog.Node, 0)

	var id catalog.NodeID
	var pluginName *string
	var snapshotID *uuid.UUID
	var propsRaw []byte

	// Rows are ordered by the full node key, so one node's rows are adjacent.
	_, err = pgx.ForEachRow(rows, []any{&id.Kind, &id.Path, &pluginName, &snapshotID, &propsRaw}, func() error {
		if isNewNode(result, id) {
			result = append(result, catalog.Node{
				ID:           id,
				PluginClaims: make(map[string]catalog.PluginClaim),
			})
		}
		node := &result[len(result)-1]

		// LEFT JOIN yields NULL claim columns for a node without claims.
		if pluginName == nil {
			return nil
		}
		if err := decodeAndAddClaim(node.PluginClaims, *pluginName, *snapshotID, propsRaw); err != nil {
			return fmt.Errorf("node %q/%q: %w", id.Kind, id.Path, err)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("reading nodes: %w", err)
	}

	return result, nil
}

// GetNode returns the node identified by id, or an error if it does not exist.
func (g *GraphReader) GetNode(ctx context.Context, id catalog.NodeID) (catalog.Node, error) {
	rows, err := g.pool.Query(ctx, `
		SELECT
			c.plugin_name, c.snapshot_id, c.properties
		FROM nodes n
		LEFT JOIN node_plugin_claims c
			ON c.node_id = n.id
		WHERE n.kind = $1
		  AND n.path = $2
	`, id.Kind, id.Path)
	if err != nil {
		return catalog.Node{}, fmt.Errorf("querying node %q/%q: %w", id.Kind, id.Path, err)
	}

	node := catalog.Node{
		ID:           id,
		PluginClaims: make(map[string]catalog.PluginClaim),
	}
	found := false

	var pluginName *string
	var snapshotID *uuid.UUID
	var propsRaw []byte

	_, err = pgx.ForEachRow(rows, []any{&pluginName, &snapshotID, &propsRaw}, func() error {
		found = true

		// LEFT JOIN yields NULL claim columns for a node without claims.
		if pluginName == nil {
			return nil
		}
		return decodeAndAddClaim(node.PluginClaims, *pluginName, *snapshotID, propsRaw)
	})
	if err != nil {
		return catalog.Node{}, fmt.Errorf("reading node %q/%q: %w", id.Kind, id.Path, err)
	}
	if !found {
		return catalog.Node{}, fmt.Errorf("node %q/%q: %w", id.Kind, id.Path, catalog.ErrNodeNotFound)
	}

	return node, nil
}

// ListRelations returns all relations with their plugin claims.
//
// FIXME: it returns all relations at once; add pagination.
// See https://github.com/naira-project/naira/issues/377.
func (g *GraphReader) ListRelations(ctx context.Context) ([]catalog.Relation, error) {
	rows, err := g.pool.Query(ctx, `
		SELECT
			r.kind,
			f.kind, f.path,
			t.kind, t.path,
			c.plugin_name, c.snapshot_id, c.properties
		FROM relations r
		JOIN nodes f
			ON f.id = r.from_node_id
		JOIN nodes t
			ON t.id = r.to_node_id
		LEFT JOIN relation_plugin_claims c
			ON c.relation_id = r.id
		ORDER BY r.kind, f.kind, f.path, t.kind, t.path
	`)
	if err != nil {
		return nil, fmt.Errorf("querying relations: %w", err)
	}

	result := make([]catalog.Relation, 0)

	var id catalog.RelationID
	var pluginName *string
	var snapshotID *uuid.UUID
	var propsRaw []byte

	// Rows are ordered by the full relation key, so one relation's rows are adjacent.
	_, err = pgx.ForEachRow(rows, []any{
		&id.Kind, &id.From.Kind, &id.From.Path, &id.To.Kind, &id.To.Path,
		&pluginName, &snapshotID, &propsRaw,
	}, func() error {
		if isNewRelation(result, id) {
			result = append(result, catalog.Relation{
				Kind:         id.Kind,
				From:         id.From,
				To:           id.To,
				PluginClaims: make(map[string]catalog.PluginClaim),
			})
		}
		relation := &result[len(result)-1]

		// LEFT JOIN yields NULL claim columns for a relation without claims.
		if pluginName == nil {
			return nil
		}
		if err := decodeAndAddClaim(relation.PluginClaims, *pluginName, *snapshotID, propsRaw); err != nil {
			return fmt.Errorf("relation %q: %w", id.Kind, err)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("reading relations: %w", err)
	}

	return result, nil
}

func isNewNode(nodes []catalog.Node, id catalog.NodeID) bool {
	return len(nodes) == 0 || nodes[len(nodes)-1].ID != id
}

func isNewRelation(relations []catalog.Relation, id catalog.RelationID) bool {
	if len(relations) == 0 {
		return true
	}

	last := relations[len(relations)-1]
	return last.Kind != id.Kind || last.From != id.From || last.To != id.To
}

// decodeAndAddClaim decodes rawProps and stores the claim in claims under name.
func decodeAndAddClaim(claims map[string]catalog.PluginClaim, name string, snapshotID uuid.UUID, rawProps []byte) error {
	props, err := decodeProperties(rawProps)
	if err != nil {
		return fmt.Errorf("decoding properties for plugin %q: %w", name, err)
	}
	claims[name] = catalog.PluginClaim{
		SnapshotID: snapshotID,
		Properties: props,
	}
	return nil
}
