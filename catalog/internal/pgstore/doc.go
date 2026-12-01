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
// An operation tracks one plugin run through the states PENDING, RUNNING and
// SUCCEEDED or FAILED. The last two are final.
//
// # Types
//
// All types share one connection pool, obtained from [Connect]:
//
//   - [Graph] reads nodes, relations and their claims.
//   - [Operations] creates operations and moves them between states.
//   - [SnapshotCommitter] writes a snapshot into the graph and marks its
//     operation as succeeded, in one transaction. It is the only way to
//     modify the graph.
//
// [SnapshotCommitter.CompleteSnapshotOperation] requires an existing,
// non-final operation, created with [Operations.Create]. A snapshot that fails
// validation changes neither the graph nor the operation.
package pgstore
