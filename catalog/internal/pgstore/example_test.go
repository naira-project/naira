package pgstore_test

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/naira-project/naira/catalog/internal/catalog"
	"github.com/naira-project/naira/catalog/internal/operations"
	"github.com/naira-project/naira/catalog/internal/pgstore"
)

// A plugin run: create an operation, commit the plugin's snapshot, and read
// the resulting graph.
//
// The example needs a running database, so it is compiled but not executed.
func ExampleSnapshotCommitter_CompleteSnapshotOperation() {
	ctx := context.Background()

	pool, err := pgstore.Connect(ctx, "postgres://catalog:catalog@localhost:5432/catalog")
	if err != nil {
		panic(err)
	}
	defer pool.Close()

	graph := pgstore.NewGraph(pool)
	ops := pgstore.NewOperations(pool)
	committer := pgstore.NewSnapshotCommitter(pool)

	err = ops.Create(ctx, operations.Operation{
		Name:      "op-1",
		Plugin:    "k8s",
		State:     operations.StatePending,
		CreatedAt: time.Now(),
	})
	if err != nil {
		panic(err)
	}

	_, err = committer.CompleteSnapshotOperation(
		ctx, "op-1", "k8s", uuid.New(),
		[]catalog.NodeClaim{
			{ID: catalog.NodeID{Kind: "service", Path: "default/api"}},
		},
		nil,
	)
	if err != nil {
		panic(err)
	}

	nodes, err := graph.ListNodes(ctx)
	if err != nil {
		panic(err)
	}
	fmt.Println(len(nodes), "nodes")
}
