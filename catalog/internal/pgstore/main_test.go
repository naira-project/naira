package pgstore_test

import (
	"context"
	"flag"
	"fmt"
	"net/url"
	"os"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/naira-project/naira/catalog/internal/catalog"
	"github.com/naira-project/naira/catalog/internal/pgstore"
)

// One Postgres container serves the whole package. Each test gets an isolated
// database, and pgstore.Connect applies the production migrations to it.
var (
	// serverURL is the URL of the Postgres container, without a database
	// selected.
	serverURL *url.URL
	// adminPool is connected to the "postgres" maintenance database and is
	// used to create and drop per-test databases.
	adminPool *pgxpool.Pool
	dbCounter atomic.Int64
)

var (
	snap1 = uuid.MustParse("00000000-0000-0000-0000-000000000001")
	snap2 = uuid.MustParse("00000000-0000-0000-0000-000000000002")
	snap3 = uuid.MustParse("00000000-0000-0000-0000-000000000003")
	snap4 = uuid.MustParse("00000000-0000-0000-0000-000000000004")
)

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	flag.Parse()
	if testing.Short() {
		return m.Run()
	}

	ctx := context.Background()

	container, err := postgres.Run(ctx, "postgres:18.6",
		postgres.WithDatabase("catalog"),
		postgres.WithUsername("catalog"),
		postgres.WithPassword("catalog"),
		postgres.BasicWaitStrategies(),
	)
	defer func() {
		if err := testcontainers.TerminateContainer(container); err != nil {
			fmt.Fprintf(os.Stderr, "terminating postgres container: %v\n", err)
		}
	}()
	if err != nil {
		fmt.Fprintf(os.Stderr, "starting postgres container: %v\n", err)
		return 1
	}

	connString, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		fmt.Fprintf(os.Stderr, "getting postgres connection string: %v\n", err)
		return 1
	}
	serverURL, err = url.Parse(connString)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parsing postgres connection string: %v\n", err)
		return 1
	}

	adminPool, err = pgxpool.New(ctx, databaseDSN("postgres"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "connecting to maintenance database: %v\n", err)
		return 1
	}
	defer adminPool.Close()

	return m.Run()
}

func databaseDSN(database string) string {
	u := *serverURL
	u.Path = "/" + database
	return u.String()
}

// newDatabase creates a fresh database that is dropped when the test finishes,
// and returns its DSN.
func newDatabase(t *testing.T) string {
	t.Helper()

	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	name := fmt.Sprintf("test_%d", dbCounter.Add(1))
	_, err := adminPool.Exec(t.Context(), fmt.Sprintf("CREATE DATABASE %s", name))
	require.NoError(t, err)

	t.Cleanup(func() {
		// t.Context() is already cancelled when cleanups run.
		_, err := adminPool.Exec(context.Background(), fmt.Sprintf("DROP DATABASE %s WITH (FORCE)", name))
		assert.NoError(t, err)
	})

	return databaseDSN(name)
}

// env is a test fixture: an isolated, migrated database together with the
// pgstore types operating on it.
type env struct {
	pool       *pgxpool.Pool
	graph      *pgstore.GraphReader
	operations *pgstore.Operations
	committer  *pgstore.SnapshotCommitter
	opSeq      atomic.Int64
}

// newEnv creates an isolated database and applies the migrations.
func newEnv(t *testing.T) *env {
	t.Helper()

	pool, err := pgstore.Connect(t.Context(), newDatabase(t))
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	return &env{
		pool:       pool,
		graph:      pgstore.NewGraphReader(pool),
		operations: pgstore.NewOperations(pool),
		committer:  pgstore.NewSnapshotCommitter(pool),
	}
}

// simulatePluginRun creates an operation for plugin, marks it running and
// completes it with the given snapshot.
func (e *env) simulatePluginRun(
	ctx context.Context,
	plugin string,
	snapshotID uuid.UUID,
	nodes []catalog.NodeClaim,
	relations []catalog.RelationClaim,
) (catalog.SnapshotResult, error) {
	name := fmt.Sprintf("op-%d", e.opSeq.Add(1))
	if _, err := e.operations.Create(ctx, name, plugin); err != nil {
		return catalog.SnapshotResult{}, fmt.Errorf("creating operation %q: %w", name, err)
	}
	if err := e.operations.MarkRunning(ctx, name); err != nil {
		return catalog.SnapshotResult{}, fmt.Errorf("marking operation %q running: %w", name, err)
	}

	result, err := e.committer.CompleteSnapshotOperation(
		ctx, name, plugin, snapshotID, nodes, relations,
	)
	if err != nil {
		return catalog.SnapshotResult{}, fmt.Errorf("completing snapshot operation %q: %w", name, err)
	}
	return result, nil
}

// mustSimulatePluginRun is [env.simulatePluginRun] that fails the test on error.
func (e *env) mustSimulatePluginRun(
	t *testing.T,
	plugin string,
	snapshotID uuid.UUID,
	nodes []catalog.NodeClaim,
	relations []catalog.RelationClaim,
) {
	t.Helper()

	_, err := e.simulatePluginRun(t.Context(), plugin, snapshotID, nodes, relations)
	require.NoError(t, err)
}

func (e *env) countRows(t *testing.T, table string) int {
	t.Helper()

	var count int
	err := e.pool.QueryRow(t.Context(), `
		SELECT count(*)
		FROM `+table).Scan(&count)
	require.NoError(t, err)
	return count
}

func (e *env) nodeRowID(t *testing.T, id catalog.NodeID) uuid.UUID {
	t.Helper()

	var rowID uuid.UUID
	err := e.pool.QueryRow(t.Context(), `
		SELECT id
		FROM nodes
		WHERE kind = $1
		  AND path = $2
	`, id.Kind, id.Path).Scan(&rowID)
	require.NoError(t, err)
	return rowID
}

// createRunning creates an operation and moves it to RUNNING.
func (e *env) createRunning(t *testing.T, name, plugin string) {
	t.Helper()

	_, err := e.operations.Create(t.Context(), name, plugin)
	require.NoError(t, err)
	require.NoError(t, e.operations.MarkRunning(t.Context(), name))
}

func nodeID(kind, path string) catalog.NodeID {
	return catalog.NodeID{
		Kind: kind,
		Path: path,
	}
}

func nodeClaim(id catalog.NodeID, properties map[string]string) catalog.NodeClaim {
	return catalog.NodeClaim{
		ID:         id,
		Properties: properties,
	}
}

func relationClaim(kind string, from, to catalog.NodeID, properties map[string]string) catalog.RelationClaim {
	return catalog.RelationClaim{
		Kind:       kind,
		From:       from,
		To:         to,
		Properties: properties,
	}
}

func pluginClaim(snapshotID uuid.UUID, properties map[string]string) catalog.PluginClaim {
	return catalog.PluginClaim{
		SnapshotID: snapshotID,
		Properties: properties,
	}
}
