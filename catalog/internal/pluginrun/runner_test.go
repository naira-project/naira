package pluginrun

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/naira-project/naira/catalog/internal/catalog"
	"github.com/naira-project/naira/catalog/internal/operations"
	"github.com/naira-project/naira/catalog/internal/pluginrun/mocks"
)

// foreverTimeout is a plugin timeout that tests never expect to be reached.
const foreverTimeout = 1000 * 24 * time.Hour

type stubPlugin struct {
	response catalog.CollectResponse
	err      error
}

func (p stubPlugin) Collect(context.Context) (catalog.CollectResponse, error) {
	return p.response, p.err
}

// funcPlugin is a Plugin backed by a function.
type funcPlugin func(ctx context.Context) (catalog.CollectResponse, error)

func (f funcPlugin) Collect(ctx context.Context) (catalog.CollectResponse, error) {
	return f(ctx)
}

// newOperationsStoreMock returns a store that has no operations and accepts every update.
func newOperationsStoreMock() *mocks.OperationsStoreMock {
	return &mocks.OperationsStoreMock{
		CreateFunc: func(_ context.Context, name, plugin string) (operations.Operation, error) {
			return operations.Operation{Name: name, Plugin: plugin, State: operations.StatePending}, nil
		},
		ListFunc:        func(context.Context, operations.Filter) ([]operations.Operation, error) { return nil, nil },
		MarkRunningFunc: func(context.Context, string) error { return nil },
		MarkFailedFunc:  func(context.Context, string, *operations.StatusError) error { return nil },
	}
}

type createCall struct {
	Name   string
	Plugin string
}

type markFailedCall struct {
	Name      string
	StatusErr *operations.StatusError
}

// createCalls returns the recorded Create calls without their context.
func createCalls(store *mocks.OperationsStoreMock) []createCall {
	var calls []createCall
	for _, c := range store.CreateCalls() {
		calls = append(calls, createCall{Name: c.Name, Plugin: c.Plugin})
	}
	return calls
}

// markRunningCalls returns the operation names passed to MarkRunning.
func markRunningCalls(store *mocks.OperationsStoreMock) []string {
	var names []string
	for _, c := range store.MarkRunningCalls() {
		names = append(names, c.Name)
	}
	return names
}

// markFailedCalls returns the recorded MarkFailed calls without their context.
func markFailedCalls(store *mocks.OperationsStoreMock) []markFailedCall {
	var calls []markFailedCall
	for _, c := range store.MarkFailedCalls() {
		calls = append(calls, markFailedCall{Name: c.Name, StatusErr: c.StatusErr})
	}
	return calls
}

// noopCommit is a SnapshotCommitFunc that always succeeds.
func noopCommit(context.Context, string, string, uuid.UUID, []catalog.NodeClaim, []catalog.RelationClaim) (catalog.SnapshotResult, error) {
	return catalog.SnapshotResult{}, nil
}

type commitCall struct {
	operationName string
	pluginName    string
	nodes         []catalog.NodeClaim
	relations     []catalog.RelationClaim
}

// commitRecorder is a SnapshotCommitFunc that records its calls and
// returns err. It is not safe for concurrent use: run a single plugin and
// read calls only after Runner.Wait.
type commitRecorder struct {
	calls []commitCall
	err   error
}

func (c *commitRecorder) commit(
	_ context.Context,
	operationName, pluginName string,
	_ uuid.UUID,
	nodes []catalog.NodeClaim,
	relations []catalog.RelationClaim,
) (catalog.SnapshotResult, error) {
	c.calls = append(c.calls, commitCall{
		operationName: operationName,
		pluginName:    pluginName,
		nodes:         nodes,
		relations:     relations,
	})
	return catalog.SnapshotResult{}, c.err
}

func TestRunPluginAsyncSucceeds(t *testing.T) {
	opStore := newOperationsStoreMock()
	committer := &commitRecorder{}
	nodes := []catalog.NodeClaim{{
		ID: catalog.NodeID{
			Kind: "model",
			Path: "mlflow/demo-model",
		},
		Properties: catalog.PropertyMap{"source": "mlflow"},
	}}
	runner := NewRunner(t.Context(), committer.commit, opStore, map[string]Plugin{
		"mlflow": stubPlugin{response: catalog.CollectResponse{Nodes: nodes}},
	}, foreverTimeout, nil)

	op, err := runner.RunPluginAsync(t.Context(), "mlflow")
	require.NoError(t, err)
	runner.Wait()

	assert.Equal(t, "mlflow", op.Plugin)
	assert.Equal(t, []createCall{{Name: op.Name, Plugin: "mlflow"}}, createCalls(opStore))
	assert.Equal(t, []string{op.Name}, markRunningCalls(opStore))
	assert.Empty(t, markFailedCalls(opStore))
	assert.Equal(t, []commitCall{{
		operationName: op.Name,
		pluginName:    "mlflow",
		nodes:         nodes,
	}}, committer.calls)
}

func TestRunPluginAsyncMarksOperationFailed(t *testing.T) {
	tests := []struct {
		name        string
		collectErr  error
		commitErr   error
		wantMessage string
		wantCommits int
	}{
		{
			name:        "collect fails",
			collectErr:  errors.New("connection refused"),
			wantMessage: `collecting response from plugin "mlflow": connection refused`,
			wantCommits: 0,
		},
		{
			name:        "commit fails",
			commitErr:   errors.New("tx aborted"),
			wantMessage: `upserting graph from plugin "mlflow": tx aborted`,
			wantCommits: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opStore := newOperationsStoreMock()
			committer := &commitRecorder{err: tt.commitErr}
			runner := NewRunner(t.Context(), committer.commit, opStore, map[string]Plugin{
				"mlflow": stubPlugin{err: tt.collectErr},
			}, foreverTimeout, nil)

			op, err := runner.RunPluginAsync(t.Context(), "mlflow")
			require.NoError(t, err)
			runner.Wait()

			assert.Equal(t, []markFailedCall{{
				Name:      op.Name,
				StatusErr: &operations.StatusError{Message: tt.wantMessage},
			}}, markFailedCalls(opStore))
			assert.Len(t, committer.calls, tt.wantCommits)
		})
	}
}

func TestRunPluginAsyncRejectsUnknownPlugin(t *testing.T) {
	runner := NewRunner(t.Context(), nil, &mocks.OperationsStoreMock{}, nil, foreverTimeout, nil)

	_, err := runner.RunPluginAsync(t.Context(), "missing")
	require.ErrorIs(t, err, ErrPluginNotFound)
}

func TestRunPluginAsyncRejectsParallelRun(t *testing.T) {
	opStore := newOperationsStoreMock()
	opStore.ListFunc = func(_ context.Context, filter operations.Filter) ([]operations.Operation, error) {
		return []operations.Operation{{
			Name:   "plugin-run-active",
			Plugin: filter.Plugin,
			State:  operations.StateRunning,
		}}, nil
	}
	runner := NewRunner(t.Context(), nil, opStore, map[string]Plugin{
		"mlflow": stubPlugin{},
	}, foreverTimeout, nil)

	_, err := runner.RunPluginAsync(t.Context(), "mlflow")
	require.ErrorIs(t, err, ErrPluginAlreadyRunning)
	assert.Empty(t, opStore.CreateCalls())
}

func TestRunPluginAsyncReturnsWhilePluginRunsAndRejectsSecondRun(t *testing.T) {
	release := make(chan struct{})
	plugin := funcPlugin(func(ctx context.Context) (catalog.CollectResponse, error) {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return catalog.CollectResponse{}, nil
	})

	opStore := newOperationsStoreMock()
	// Report every created operation as still pending.
	opStore.ListFunc = func(_ context.Context, filter operations.Filter) ([]operations.Operation, error) {
		var ops []operations.Operation
		for _, c := range createCalls(opStore) {
			if c.Plugin == filter.Plugin {
				ops = append(ops, operations.Operation{Name: c.Name, Plugin: c.Plugin, State: operations.StatePending})
			}
		}
		return ops, nil
	}
	runner := NewRunner(t.Context(), noopCommit, opStore, map[string]Plugin{"mlflow": plugin}, foreverTimeout, nil)

	op, err := runner.RunPluginAsync(t.Context(), "mlflow")
	require.NoError(t, err)
	assert.Equal(t, "mlflow", op.Plugin)
	assert.Equal(t, operations.StatePending, op.State)
	assert.Equal(t, []createCall{{Name: op.Name, Plugin: "mlflow"}}, createCalls(opStore))

	_, err = runner.RunPluginAsync(t.Context(), "mlflow")
	require.ErrorIs(t, err, ErrPluginAlreadyRunning)
	assert.Len(t, createCalls(opStore), 1)

	close(release)
	runner.Wait()
}

func TestRunAllPluginsAsyncReturnsOperations(t *testing.T) {
	runner := NewRunner(t.Context(), noopCommit, newOperationsStoreMock(), map[string]Plugin{
		"mlflow":  stubPlugin{},
		"litellm": stubPlugin{},
	}, foreverTimeout, nil)

	ops := runner.RunAllPluginsAsync(t.Context())
	runner.Wait()

	require.Len(t, ops, 2)
	assert.Equal(t, []string{"litellm", "mlflow"}, []string{ops[0].Plugin, ops[1].Plugin})
}

func TestListPluginsReturnsSortedNames(t *testing.T) {
	runner := NewRunner(t.Context(), nil, &mocks.OperationsStoreMock{}, map[string]Plugin{
		"mlflow":  stubPlugin{},
		"litellm": stubPlugin{},
		"fluxcd":  stubPlugin{},
	}, foreverTimeout, nil)

	assert.Equal(t, []string{"fluxcd", "litellm", "mlflow"}, runner.ListPlugins())
}

func TestGetOperationNotFound(t *testing.T) {
	opStore := &mocks.OperationsStoreMock{
		GetFunc: func(context.Context, string) (operations.Operation, error) {
			return operations.Operation{}, operations.ErrNotFound
		},
	}
	runner := NewRunner(t.Context(), nil, opStore, nil, foreverTimeout, nil)

	_, err := runner.GetOperation(t.Context(), "operations/missing")
	require.ErrorIs(t, err, operations.ErrNotFound)
}
