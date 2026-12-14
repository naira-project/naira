package pluginrun

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/naira-project/naira/catalog/internal/catalog"
	"github.com/naira-project/naira/catalog/internal/operations"
)

type memorySnapshotStore struct {
	mu  sync.Mutex
	ops map[string]operations.Operation
}

func newMemorySnapshotStore() *memorySnapshotStore {
	return &memorySnapshotStore{ops: make(map[string]operations.Operation)}
}

func (s *memorySnapshotStore) Create(_ context.Context, name, plugin string) (operations.Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	op := operations.Operation{Name: name, Plugin: plugin, State: operations.StatePending, CreatedAt: time.Now()}
	s.ops[name] = op
	return op, nil
}

func (s *memorySnapshotStore) Get(_ context.Context, name string) (operations.Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	op, ok := s.ops[name]
	if !ok {
		return operations.Operation{}, operations.ErrNotFound
	}
	return op, nil
}

func (s *memorySnapshotStore) List(_ context.Context, filter operations.Filter) ([]operations.Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result []operations.Operation
	for _, op := range s.ops {
		if filter.Plugin != "" && op.Plugin != filter.Plugin {
			continue
		}
		if filter.State != "" && op.State != filter.State {
			continue
		}
		result = append(result, op)
	}
	return result, nil
}

func (s *memorySnapshotStore) MarkRunning(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	op, ok := s.ops[name]
	if !ok {
		return operations.ErrNotFound
	}
	now := time.Now()
	op.State = operations.StateRunning
	op.StartTime = &now
	s.ops[name] = op
	return nil
}

func (s *memorySnapshotStore) MarkFailed(_ context.Context, name string, statusErr *operations.StatusError) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	op, ok := s.ops[name]
	if !ok {
		return operations.ErrNotFound
	}
	now := time.Now()
	op.State = operations.StateFailed
	op.EndTime = &now
	op.Error = statusErr
	s.ops[name] = op
	return nil
}

func (s *memorySnapshotStore) CompleteSnapshotOperation(
	_ context.Context,
	operationName, _ string,
	_ uuid.UUID,
	nodes []catalog.NodeClaim,
	relations []catalog.RelationClaim,
) (catalog.SnapshotResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	op, ok := s.ops[operationName]
	if !ok {
		return catalog.SnapshotResult{}, operations.ErrNotFound
	}
	now := time.Now()
	op.State = operations.StateSucceeded
	op.EndTime = &now
	op.NodesUpserted = len(nodes)
	op.RelationsUpserted = len(relations)
	s.ops[operationName] = op
	return catalog.SnapshotResult{NodesUpserted: len(nodes), RelationsUpserted: len(relations)}, nil
}
