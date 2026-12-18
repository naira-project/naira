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

const testPluginTimeout = 5 * time.Minute

type stubPlugin struct {
	response catalog.CollectResponse
	err      error
}

func (p stubPlugin) Collect(context.Context) (catalog.CollectResponse, error) {
	return p.response, p.err
}

// newOperationsMock returns a store that has no operations and accepts every update.
func newOperationsMock() *mocks.OperationsMock {
	return &mocks.OperationsMock{
		CreateFunc: func(_ context.Context, name, plugin string) (operations.Operation, error) {
			return operations.Operation{Name: name, Plugin: plugin, State: operations.StatePending}, nil
		},
		ListFunc:        func(context.Context, operations.Filter) ([]operations.Operation, error) { return nil, nil },
		MarkRunningFunc: func(context.Context, string) error { return nil },
		MarkFailedFunc:  func(context.Context, string, *operations.StatusError) error { return nil },
	}
}

// noopCommit is a catalog.SnapshotCommitFunc that always succeeds.
func noopCommit(context.Context, string, string, uuid.UUID, []catalog.NodeClaim, []catalog.RelationClaim) (catalog.SnapshotResult, error) {
	return catalog.SnapshotResult{}, nil
}

type commitCall struct {
	operationName string
	pluginName    string
	nodes         []catalog.NodeClaim
	relations     []catalog.RelationClaim
}

// commitRecorder is a catalog.SnapshotCommitFunc that records its calls and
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
	ops := newOperationsMock()
	committer := &commitRecorder{}
	nodes := []catalog.NodeClaim{{
		ID: catalog.NodeID{
			Kind: "model",
			Path: "mlflow/demo-model",
		},
		Properties: catalog.PropertyMap{"source": "mlflow"},
	}}
	runner := NewRunner(t.Context(), committer.commit, ops, map[string]Plugin{
		"mlflow": stubPlugin{response: catalog.CollectResponse{Nodes: nodes}},
	}, testPluginTimeout, nil)

	op, err := runner.RunPluginAsync(t.Context(), "mlflow")
	require.NoError(t, err)
	runner.Wait()

	assert.Equal(t, "mlflow", op.Plugin)
	assert.Empty(t, ops.MarkFailedCalls())
	require.Len(t, ops.MarkRunningCalls(), 1)
	assert.Equal(t, op.Name, ops.MarkRunningCalls()[0].Name)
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
			ops := newOperationsMock()
			committer := &commitRecorder{err: tt.commitErr}
			runner := NewRunner(t.Context(), committer.commit, ops, map[string]Plugin{
				"mlflow": stubPlugin{err: tt.collectErr},
			}, testPluginTimeout, nil)

			op, err := runner.RunPluginAsync(t.Context(), "mlflow")
			require.NoError(t, err)
			runner.Wait()

			failed := ops.MarkFailedCalls()
			require.Len(t, failed, 1)
			assert.Equal(t, op.Name, failed[0].Name)
			assert.Equal(t, &operations.StatusError{Message: tt.wantMessage}, failed[0].StatusErr)
			assert.Len(t, committer.calls, tt.wantCommits)
		})
	}
}

func TestRunPluginAsyncRejectsUnknownPlugin(t *testing.T) {
	runner := NewRunner(t.Context(), nil, &mocks.OperationsMock{}, nil, testPluginTimeout, nil)

	_, err := runner.RunPluginAsync(t.Context(), "missing")
	require.ErrorIs(t, err, ErrPluginNotFound)
}

func TestRunPluginAsyncRejectsParallelRun(t *testing.T) {
	ops := newOperationsMock()
	ops.ListFunc = func(_ context.Context, filter operations.Filter) ([]operations.Operation, error) {
		return []operations.Operation{{
			Name:   "plugin-run-active",
			Plugin: filter.Plugin,
			State:  operations.StateRunning,
		}}, nil
	}
	runner := NewRunner(t.Context(), nil, ops, map[string]Plugin{
		"mlflow": stubPlugin{},
	}, testPluginTimeout, nil)

	_, err := runner.RunPluginAsync(t.Context(), "mlflow")
	require.ErrorIs(t, err, ErrPluginAlreadyRunning)
	assert.Empty(t, ops.CreateCalls())
}

func TestRunAllPluginsAsyncReturnsOperations(t *testing.T) {
	runner := NewRunner(t.Context(), noopCommit, newOperationsMock(), map[string]Plugin{
		"mlflow":  stubPlugin{},
		"litellm": stubPlugin{},
	}, testPluginTimeout, nil)

	ops := runner.RunAllPluginsAsync(t.Context())
	runner.Wait()

	require.Len(t, ops, 2)
	assert.Equal(t, []string{"litellm", "mlflow"}, []string{ops[0].Plugin, ops[1].Plugin})
}

func TestListPluginsReturnsSortedNames(t *testing.T) {
	runner := NewRunner(t.Context(), nil, &mocks.OperationsMock{}, map[string]Plugin{
		"mlflow":  stubPlugin{},
		"litellm": stubPlugin{},
		"fluxcd":  stubPlugin{},
	}, testPluginTimeout, nil)

	assert.Equal(t, []string{"fluxcd", "litellm", "mlflow"}, runner.ListPlugins())
}

func TestGetOperationNotFound(t *testing.T) {
	ops := &mocks.OperationsMock{
		GetFunc: func(context.Context, string) (operations.Operation, error) {
			return operations.Operation{}, operations.ErrNotFound
		},
	}
	runner := NewRunner(t.Context(), nil, ops, nil, testPluginTimeout, nil)

	_, err := runner.GetOperation(t.Context(), "operations/missing")
	require.ErrorIs(t, err, operations.ErrNotFound)
}
