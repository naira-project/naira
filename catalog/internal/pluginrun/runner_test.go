package pluginrun

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/naira-project/naira/catalog/internal/catalog"
	"github.com/naira-project/naira/catalog/internal/operations"
	"github.com/naira-project/naira/catalog/internal/pluginrun/mocks"
)

type stubPlugin struct {
	response catalog.CollectResponse
	err      error
}

func (p stubPlugin) Collect(context.Context) (catalog.CollectResponse, error) {
	return p.response, p.err
}

// blockingStubPlugin blocks Collect until the block channel is closed.
type blockingStubPlugin struct {
	block    chan struct{}
	started  chan struct{}
	response catalog.CollectResponse
	err      error
}

func (p blockingStubPlugin) Collect(ctx context.Context) (catalog.CollectResponse, error) {
	close(p.started)
	select {
	case <-p.block:
	case <-ctx.Done():
		return catalog.CollectResponse{}, ctx.Err()
	}
	return p.response, p.err
}

func newSnapshotCommitterMock() *mocks.SnapshotCommitterMock {
	return &mocks.SnapshotCommitterMock{CompleteSnapshotOperationFunc: func(context.Context, string, string, uuid.UUID, []catalog.NodeClaim, []catalog.RelationClaim) (catalog.SnapshotResult, error) {
		return catalog.SnapshotResult{}, nil
	}}
}

func TestRunPluginAsyncCreatesPendingOperation(t *testing.T) {
	store := &mocks.OperationsMock{
		CreateFunc: func(_ context.Context, name, plugin string) (operations.Operation, error) {
			return operations.Operation{Name: name, Plugin: plugin, State: operations.StatePending}, nil
		},
		ListFunc:        func(context.Context, operations.Filter) ([]operations.Operation, error) { return nil, nil },
		MarkRunningFunc: func(context.Context, string) error { return nil },
		MarkFailedFunc:  func(context.Context, string, *operations.StatusError) error { return nil },
	}
	snapshot := &mocks.SnapshotCommitterMock{
		CompleteSnapshotOperationFunc: func(context.Context, string, string, uuid.UUID, []catalog.NodeClaim, []catalog.RelationClaim) (catalog.SnapshotResult, error) {
			return catalog.SnapshotResult{}, nil
		},
	}
	block := make(chan struct{})
	started := make(chan struct{})
	runner := NewRunner(t.Context(), snapshot, store, map[string]Plugin{
		"mlflow": blockingStubPlugin{block: block, started: started},
	}, 5*time.Minute, nil)

	op, err := runner.RunPluginAsync(t.Context(), "mlflow")
	require.NoError(t, err)
	assert.Equal(t, operations.StatePending, op.State)
	assert.Equal(t, "mlflow", op.Plugin)
	assert.NotEmpty(t, op.Name)

	<-started
	close(block)
	runner.Wait()
}

func TestRunPluginAsyncSucceeds(t *testing.T) {
	operation := operations.Operation{Name: "plugin-run-test", Plugin: "mlflow", State: operations.StatePending}
	store := &mocks.OperationsMock{
		CreateFunc:      func(context.Context, string, string) (operations.Operation, error) { return operation, nil },
		ListFunc:        func(context.Context, operations.Filter) ([]operations.Operation, error) { return nil, nil },
		MarkRunningFunc: func(context.Context, string) error { return nil },
		MarkFailedFunc:  func(context.Context, string, *operations.StatusError) error { return nil },
	}
	complete := make(chan struct{})
	snapshot := &mocks.SnapshotCommitterMock{
		CompleteSnapshotOperationFunc: func(_ context.Context, name, plugin string, _ uuid.UUID, nodes []catalog.NodeClaim, relations []catalog.RelationClaim) (catalog.SnapshotResult, error) {
			assert.Equal(t, operation.Name, name)
			assert.Equal(t, operation.Plugin, plugin)
			assert.Len(t, nodes, 1)
			assert.Empty(t, relations)
			close(complete)
			return catalog.SnapshotResult{NodesUpserted: 1}, nil
		},
	}
	runner := NewRunner(t.Context(), snapshot, store, map[string]Plugin{
		"mlflow": stubPlugin{response: catalog.CollectResponse{
			Nodes: []catalog.NodeClaim{{
				ID:         catalog.NodeID{Kind: "model", Path: "mlflow/demo-model"},
				Properties: catalog.PropertyMap{"source": "mlflow"},
			}},
		}},
	}, 5*time.Minute, nil)

	op, err := runner.RunPluginAsync(t.Context(), "mlflow")
	require.NoError(t, err)
	assert.Equal(t, operation, op)
	<-complete
	runner.Wait()
	assert.Len(t, snapshot.CompleteSnapshotOperationCalls(), 1)
}

func TestRunPluginAsyncFails(t *testing.T) {
	failed := make(chan struct{})
	store := &mocks.OperationsMock{
		CreateFunc: func(_ context.Context, name, plugin string) (operations.Operation, error) {
			return operations.Operation{Name: name, Plugin: plugin, State: operations.StatePending}, nil
		},
		ListFunc:        func(context.Context, operations.Filter) ([]operations.Operation, error) { return nil, nil },
		MarkRunningFunc: func(context.Context, string) error { return nil },
		MarkFailedFunc: func(_ context.Context, name string, statusErr *operations.StatusError) error {
			assert.NotEmpty(t, name)
			assert.Contains(t, statusErr.Message, "connection refused")
			close(failed)
			return nil
		},
	}
	snapshot := &mocks.SnapshotCommitterMock{CompleteSnapshotOperationFunc: func(context.Context, string, string, uuid.UUID, []catalog.NodeClaim, []catalog.RelationClaim) (catalog.SnapshotResult, error) {
		t.Error("snapshot committer called after collection failure")
		return catalog.SnapshotResult{}, nil
	}}
	runner := NewRunner(t.Context(), snapshot, store, map[string]Plugin{
		"mlflow": stubPlugin{err: errors.New("connection refused")},
	}, 5*time.Minute, nil)

	op, err := runner.RunPluginAsync(t.Context(), "mlflow")
	require.NoError(t, err)
	<-failed
	runner.Wait()
	assert.NotEmpty(t, op.Name)
	assert.Len(t, store.MarkFailedCalls(), 1)
}

func TestRunPluginAsyncRejectsUnknownPlugin(t *testing.T) {
	runner := NewRunner(t.Context(), &mocks.SnapshotCommitterMock{}, &mocks.OperationsMock{}, nil, 5*time.Minute, nil)

	_, err := runner.RunPluginAsync(t.Context(), "missing")
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrPluginNotFound))
}

func TestRunPluginAsyncRejectsParallelRun(t *testing.T) {
	var listCalls atomic.Int32
	store := &mocks.OperationsMock{
		CreateFunc: func(_ context.Context, name, plugin string) (operations.Operation, error) {
			return operations.Operation{Name: name, Plugin: plugin, State: operations.StatePending}, nil
		},
		ListFunc: func(_ context.Context, filter operations.Filter) ([]operations.Operation, error) {
			if listCalls.Add(1) == 1 {
				return nil, nil
			}
			return []operations.Operation{{State: operations.StateRunning, Plugin: filter.Plugin}}, nil
		},
		MarkRunningFunc: func(context.Context, string) error { return nil },
		MarkFailedFunc:  func(context.Context, string, *operations.StatusError) error { return nil },
	}
	block := make(chan struct{})
	started := make(chan struct{})
	snapshot := &mocks.SnapshotCommitterMock{
		CompleteSnapshotOperationFunc: func(context.Context, string, string, uuid.UUID, []catalog.NodeClaim, []catalog.RelationClaim) (catalog.SnapshotResult, error) {
			return catalog.SnapshotResult{}, nil
		},
	}
	runner := NewRunner(t.Context(), snapshot, store, map[string]Plugin{
		"mlflow": blockingStubPlugin{block: block, started: started},
	}, 5*time.Minute, nil)

	first, err := runner.RunPluginAsync(t.Context(), "mlflow")
	require.NoError(t, err)
	<-started
	_, err = runner.RunPluginAsync(t.Context(), "mlflow")
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrPluginAlreadyRunning))
	close(block)
	runner.Wait()
	assert.Equal(t, "mlflow", first.Plugin)
}

func TestRunAllPluginsAsyncReturnsOperations(t *testing.T) {
	store := &mocks.OperationsMock{
		CreateFunc: func(_ context.Context, name, plugin string) (operations.Operation, error) {
			return operations.Operation{Name: name, Plugin: plugin}, nil
		},
		ListFunc:        func(context.Context, operations.Filter) ([]operations.Operation, error) { return nil, nil },
		MarkRunningFunc: func(context.Context, string) error { return nil },
		MarkFailedFunc:  func(context.Context, string, *operations.StatusError) error { return nil },
	}
	snapshot := &mocks.SnapshotCommitterMock{CompleteSnapshotOperationFunc: func(context.Context, string, string, uuid.UUID, []catalog.NodeClaim, []catalog.RelationClaim) (catalog.SnapshotResult, error) {
		return catalog.SnapshotResult{}, nil
	}}
	runner := NewRunner(t.Context(), snapshot, store, map[string]Plugin{
		"mlflow":  stubPlugin{},
		"litellm": stubPlugin{},
	}, 5*time.Minute, nil)

	ops := runner.RunAllPluginsAsync(t.Context())
	require.Len(t, ops, 2)
	assert.Equal(t, []string{"litellm", "mlflow"}, []string{ops[0].Plugin, ops[1].Plugin})

	runner.Wait()
}

func TestListPluginsReturnsSortedNames(t *testing.T) {
	runner := NewRunner(t.Context(), newSnapshotCommitterMock(), &mocks.OperationsMock{}, map[string]Plugin{
		"mlflow":  stubPlugin{},
		"litellm": stubPlugin{},
		"fluxcd":  stubPlugin{},
	}, 5*time.Minute, nil)

	assert.Equal(t, []string{"fluxcd", "litellm", "mlflow"}, runner.ListPlugins())
}

func TestGetOperationNotFound(t *testing.T) {
	store := &mocks.OperationsMock{
		GetFunc: func(context.Context, string) (operations.Operation, error) {
			return operations.Operation{}, operations.ErrNotFound
		},
	}
	runner := NewRunner(t.Context(), &mocks.SnapshotCommitterMock{}, store, nil, 5*time.Minute, nil)

	_, err := runner.GetOperation(t.Context(), "operations/missing")
	require.Error(t, err)
	assert.True(t, errors.Is(err, operations.ErrNotFound))
}
