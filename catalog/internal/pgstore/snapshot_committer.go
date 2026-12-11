package pgstore

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/naira-project/naira/catalog/internal/catalog"
)

// ErrInvariantViolated is returned when the database does not match what this
// package expects after a write, for example when an upsert affects fewer rows
// than were sent. It points to a bug in this package or to inconsistent data
// in the database, not to a problem with the caller's input.
var ErrInvariantViolated = errors.New("pgstore invariant violated")

type SnapshotCommitter struct {
	pool *pgxpool.Pool
}

// NewSnapshotCommitter returns a SnapshotCommitter backed by pool.
func NewSnapshotCommitter(pool *pgxpool.Pool) *SnapshotCommitter {
	return &SnapshotCommitter{pool: pool}
}

// SnapshotResult reports the number of graph objects upserted by a snapshot.
type SnapshotResult struct {
	NodesUpserted     int
	RelationsUpserted int
}

// CompleteSnapshotOperation writes a plugin snapshot into the graph and moves
// the operation operationName from RUNNING to SUCCEEDED, in one transaction.
//
// The operation must exist and be RUNNING. Otherwise the call fails with
// [operations.ErrNotFound] or [operations.ErrInvalidTransition].
//
// A snapshot is validated before being committed. If it fails validation, or
// if anything else fails, it is rejected and no changes are made to the
// contents of the database.
func (c *SnapshotCommitter) CompleteSnapshotOperation(
	ctx context.Context,
	operationName, pluginName string,
	snapshotID uuid.UUID,
	nodes []catalog.NodeClaim,
	relations []catalog.RelationClaim,
) (SnapshotResult, error) {
	if err := catalog.ValidateSnapshotInput(pluginName, snapshotID, nodes, relations); err != nil {
		return SnapshotResult{}, fmt.Errorf("validate snapshot input: %w", err)
	}

	var result SnapshotResult
	err := pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		var err error
		result, err = applySnapshot(ctx, tx, pluginName, snapshotID, nodes, relations)
		if err != nil {
			return fmt.Errorf("applying snapshot: %w", err)
		}

		if err := markSucceeded(ctx, tx, operationName, result.NodesUpserted, result.RelationsUpserted); err != nil {
			return fmt.Errorf("marking operation %q succeeded: %w", operationName, err)
		}
		return nil
	})
	if err != nil {
		return SnapshotResult{}, fmt.Errorf("completing snapshot operation %q: %w", operationName, err)
	}
	return result, nil
}

// snapshotLockKey is the advisory lock key held while applying a
// snapshot. The lock is global: snapshots of all plugins are serialized, which
// trades throughput for race-free orphan cleanup.
const snapshotLockKey int64 = 0x636174616c6f67 // ASCII codes of characters in: "catalog"

// applySnapshot upserts pluginName's claims for nodes/relations, prunes
// everything previously claimed by pluginName that isn't part of this
// snapshot, and finally removes nodes/relations left with no claims from any
// plugin.
func applySnapshot(
	ctx context.Context,
	tx pgx.Tx,
	pluginName string,
	snapshotID uuid.UUID,
	nodes []catalog.NodeClaim,
	relations []catalog.RelationClaim,
) (SnapshotResult, error) {
	if _, err := tx.Exec(ctx, `
		SELECT pg_advisory_xact_lock($1)
	`, snapshotLockKey); err != nil {
		return SnapshotResult{}, fmt.Errorf("acquiring snapshot lock: %w", err)
	}

	if err := upsertNodes(ctx, tx, pluginName, snapshotID, nodes); err != nil {
		return SnapshotResult{}, fmt.Errorf("upserting snapshot nodes: %w", err)
	}

	if err := upsertRelations(ctx, tx, pluginName, snapshotID, relations); err != nil {
		return SnapshotResult{}, fmt.Errorf("upserting snapshot relations: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		DELETE FROM relation_plugin_claims
		WHERE plugin_name = $1
		  AND snapshot_id <> $2
	`, pluginName, snapshotID); err != nil {
		return SnapshotResult{}, fmt.Errorf("pruning stale relation claims for plugin %q: %w", pluginName, err)
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM node_plugin_claims
		WHERE plugin_name = $1
		  AND snapshot_id <> $2
	`, pluginName, snapshotID); err != nil {
		return SnapshotResult{}, fmt.Errorf("pruning stale node claims for plugin %q: %w", pluginName, err)
	}

	// Relations must go before nodes: they reference nodes.
	if _, err := tx.Exec(ctx, `
		DELETE FROM relations r
		WHERE NOT EXISTS (
			SELECT 1
			FROM relation_plugin_claims c
			WHERE c.relation_id = r.id
		)
	`); err != nil {
		return SnapshotResult{}, fmt.Errorf("pruning orphaned relations: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM nodes n
		WHERE NOT EXISTS (
			SELECT 1
			FROM node_plugin_claims c
			WHERE c.node_id = n.id
		)
	`); err != nil {
		return SnapshotResult{}, fmt.Errorf("pruning orphaned nodes: %w", err)
	}

	return SnapshotResult{
		NodesUpserted:     len(nodes),
		RelationsUpserted: len(relations),
	}, nil
}

// upsertNodes makes sure every node exists (new rows get a fresh UUIDv7),
// then writes pluginName's claim for each.
// nodes must have no duplicate IDs.
func upsertNodes(
	ctx context.Context,
	tx pgx.Tx,
	pluginName string,
	snapshotID uuid.UUID,
	nodes []catalog.NodeClaim,
) error {
	if len(nodes) == 0 {
		return nil
	}

	var (
		newIDs = make([]uuid.UUID, len(nodes))
		kinds  = make([]string, len(nodes))
		paths  = make([]string, len(nodes))
		props  = make([]string, len(nodes))
	)
	for i, n := range nodes {
		id, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("generating id for node %q/%q: %w", n.ID.Kind, n.ID.Path, err)
		}
		raw, err := encodeProperties(n.Properties)
		if err != nil {
			return fmt.Errorf("encoding properties for node %q/%q: %w", n.ID.Kind, n.ID.Path, err)
		}
		newIDs[i], kinds[i], paths[i], props[i] = id, n.ID.Kind, n.ID.Path, string(raw)
	}

	// Existing nodes keep their id; generated IDs are only used for inserts.
	if _, err := tx.Exec(ctx, `
		INSERT INTO nodes (id, kind, path)
		SELECT t.id, t.kind, t.path
		FROM unnest($1::uuid[], $2::text[], $3::text[]) AS t(id, kind, path)
		ON CONFLICT (kind, path)
		DO NOTHING
	`, newIDs, kinds, paths); err != nil {
		return fmt.Errorf("upserting nodes: %w", err)
	}

	tag, err := tx.Exec(ctx, `
		INSERT INTO node_plugin_claims (
			node_id, plugin_name, snapshot_id, properties
		)
		SELECT n.id, $4::text, $5::uuid, t.props::jsonb
		FROM unnest($1::text[], $2::text[], $3::text[]) AS t(kind, path, props)
		JOIN nodes n
		  ON n.kind = t.kind
		 AND n.path = t.path
		ON CONFLICT (node_id, plugin_name)
		DO UPDATE SET
			snapshot_id = EXCLUDED.snapshot_id,
			properties = EXCLUDED.properties
	`, kinds, paths, props, pluginName, snapshotID)
	if err != nil {
		return fmt.Errorf("upserting node claims: %w", err)
	}
	return checkAffected(tag.RowsAffected(), len(nodes), "node claims")
}

// upsertRelations makes sure every relation exists (new rows get a fresh
// UUIDv7), then writes pluginName's claim for each. Both endpoints of every
// relation must already exist, and relations must have no duplicate IDs.
func upsertRelations(
	ctx context.Context,
	tx pgx.Tx,
	pluginName string,
	snapshotID uuid.UUID,
	relations []catalog.RelationClaim,
) error {
	if len(relations) == 0 {
		return nil
	}

	var (
		newIDs    = make([]uuid.UUID, len(relations))
		kinds     = make([]string, len(relations))
		fromKinds = make([]string, len(relations))
		fromPaths = make([]string, len(relations))
		toKinds   = make([]string, len(relations))
		toPaths   = make([]string, len(relations))
		props     = make([]string, len(relations))
	)
	for i, r := range relations {
		id, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("generating id for relation %q: %w", r.Kind, err)
		}
		raw, err := encodeProperties(r.Properties)
		if err != nil {
			return fmt.Errorf("encoding properties for relation %q: %w", r.Kind, err)
		}
		newIDs[i], kinds[i] = id, r.Kind
		fromKinds[i], fromPaths[i] = r.From.Kind, r.From.Path
		toKinds[i], toPaths[i] = r.To.Kind, r.To.Path
		props[i] = string(raw)
	}

	// Existing relations keep their id; generated IDs are only used for inserts.
	if _, err := tx.Exec(ctx, `
		INSERT INTO relations (id, kind, from_node_id, to_node_id)
		SELECT t.id, t.kind, f.id, tn.id
		FROM unnest(
			$1::uuid[], $2::text[], $3::text[], $4::text[], $5::text[], $6::text[]
		) AS t(id, kind, from_kind, from_path, to_kind, to_path)
		JOIN nodes f
		  ON f.kind = t.from_kind
		 AND f.path = t.from_path
		JOIN nodes tn
		  ON tn.kind = t.to_kind
		 AND tn.path = t.to_path
		ON CONFLICT (kind, from_node_id, to_node_id)
		DO NOTHING
	`, newIDs, kinds, fromKinds, fromPaths, toKinds, toPaths); err != nil {
		return fmt.Errorf("upserting relations: %w", err)
	}

	tag, err := tx.Exec(ctx, `
		INSERT INTO relation_plugin_claims (
			relation_id, plugin_name, snapshot_id, properties
		)
		SELECT r.id, $7::text, $8::uuid, t.props::jsonb
		FROM unnest(
			$1::text[], $2::text[], $3::text[], $4::text[], $5::text[], $6::text[]
		) AS t(kind, from_kind, from_path, to_kind, to_path, props)
		JOIN nodes f
		  ON f.kind = t.from_kind
		 AND f.path = t.from_path
		JOIN nodes tn
		  ON tn.kind = t.to_kind
		 AND tn.path = t.to_path
		JOIN relations r
		  ON r.kind = t.kind
		 AND r.from_node_id = f.id
		 AND r.to_node_id = tn.id
		ON CONFLICT (relation_id, plugin_name)
		DO UPDATE SET
			snapshot_id = EXCLUDED.snapshot_id,
			properties = EXCLUDED.properties
	`, kinds, fromKinds, fromPaths, toKinds, toPaths, props, pluginName, snapshotID)
	if err != nil {
		return fmt.Errorf("upserting relation claims: %w", err)
	}
	return checkAffected(tag.RowsAffected(), len(relations), "relation claims")
}

// checkAffected returns an [ErrInvariantViolated] error if got differs from
// want. what names the affected rows for the error message.
func checkAffected(got int64, want int, what string) error {
	if got != int64(want) {
		return fmt.Errorf("upserted %d %s, want %d: %w", got, what, want, ErrInvariantViolated)
	}
	return nil
}
