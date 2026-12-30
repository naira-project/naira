// Package pgstore persists the catalog graph and plugin-run operations in
// Postgres.
//
// # Model
//
// The graph consists of nodes and relations. Each plugin contributes claims
// about them. A snapshot is the complete set of claims a plugin makes in one
// run: claims the plugin made earlier but left out of the new snapshot are
// removed, and nodes and relations left with no claims from any plugin are
// deleted.
//
// An operation tracks one plugin run. Its state moves only as follows:
//
//	PENDING -> RUNNING -> SUCCEEDED
//	   |          |
//	   +----------+--+-> FAILED
//	                 |
//	                 +-> INTERRUPTED
//
// SUCCEEDED, FAILED and INTERRUPTED are final.
//
// # Types
//
// The types in this package are loose groupings of methods operating on
// Postgres data. It is safe to share the same [*pgxpool.Pool], obtained from
// [Connect], between them.
//
//   - [GraphReader] reads nodes, relations and their claims.
//   - [Operations] creates operations and marks them RUNNING, FAILED or
//     INTERRUPTED.
//   - [SnapshotCommitter] writes a snapshot into the graph and moves the
//     operation from RUNNING to SUCCEEDED, in one transaction. It is the only
//     type that modifies the graph. It is a separate group because it
//     modifies BOTH the graph and the operations.
//
// See the package example for a complete plugin run.
package pgstore
