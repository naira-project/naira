package pgstore_test

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/google/uuid"

	"github.com/naira-project/naira/catalog/internal/catalog"
	"github.com/naira-project/naira/catalog/internal/operations"
	"github.com/naira-project/naira/catalog/internal/pgstore"
)

// A plugin run: create an operation, mark it running, commit the plugin's
// snapshot, and read the resulting graph and operation.
//
// The example needs a running database, so it is compiled but not executed.
func Example() {
	ctx := context.Background()

	pool, err := pgstore.Connect(ctx, "postgres://catalog:catalog@localhost:5432/catalog")
	if err != nil {
		log.Fatal(err)
	}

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
		log.Fatal(err)
	}

	err = ops.UpdateState(ctx, "op-1", operations.StateRunning, nil, 0, 0)
	if err != nil {
		log.Fatal(err)
	}

	_, err = committer.CompleteSnapshotOperation(
		ctx, "op-1", "k8s", uuid.New(),
		[]catalog.NodeClaim{
			{ID: catalog.NodeID{Kind: "service", Path: "default/api"}},
		},
		nil,
	)
	if err != nil {
		log.Fatal(err)
	}

	nodes, err := graph.ListNodes(ctx)
	if err != nil {
		log.Fatal(err)
	}
	op, err := ops.Get(ctx, "op-1")
	if err != nil {
		log.Fatal(err)
	}
	for _, n := range nodes {
		fmt.Printf("node %s/%s\n", n.ID.Kind, n.ID.Path)
	}
	fmt.Println("operation", op.State)

	pool.Close()
}
