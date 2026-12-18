package operations

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"
)

const (
	// maxPerPlugin is the maximum number of operations kept in memory for a
	// single plugin. When this limit is reached the oldest operation for
	// that plugin is evicted on insert.
	maxPerPlugin = 5

	// ttl is the maximum age of an operation before it is eligible for lazy
	// eviction during List or Get calls.
	ttl = 3 * 24 * time.Hour
)

// MemoryStore is a Store implementation backed by a map, keyed by operation
// name and protected by a read-write mutex.
type MemoryStore struct {
	mu         sync.RWMutex
	operations map[string]Operation
	now        func() time.Time
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		operations: make(map[string]Operation),
		now:        time.Now,
	}
}

func (s *MemoryStore) Create(_ context.Context, name, plugin string) (Operation, error) {
	op := Operation{
		Name:      name,
		Plugin:    plugin,
		State:     StatePending,
		CreatedAt: s.now(),
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.operations[name]; exists {
		return Operation{}, fmt.Errorf("operation %q: %w", name, ErrAlreadyExists)
	}
	s.evictOldestForPlugin(plugin)
	s.operations[name] = op
	return op, nil
}

func (s *MemoryStore) Get(_ context.Context, name string) (Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	op, ok := s.operations[name]
	if !ok {
		return Operation{}, fmt.Errorf("operation %q: %w", name, ErrNotFound)
	}

	if s.isExpired(op) {
		delete(s.operations, name)
		return Operation{}, fmt.Errorf("operation %q: %w", name, ErrNotFound)
	}

	return op, nil
}

// List returns all non-expired operations ordered by creation time
// descending (most recent first). The optional filter narrows the result
// set by plugin name and/or operation state.
func (s *MemoryStore) List(_ context.Context, filter Filter) ([]Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.pruneExpired()

	result := make([]Operation, 0, len(s.operations))
	for _, op := range s.operations {
		if filter.Plugin != "" && op.Plugin != filter.Plugin {
			continue
		}
		if filter.State != "" && op.State != filter.State {
			continue
		}
		result = append(result, op)
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].CreatedAt.After(result[j].CreatedAt)
	})

	return result, nil
}

func (s *MemoryStore) MarkRunning(_ context.Context, name string) error {
	return s.transition(name, StateRunning, []State{StatePending}, func(op *Operation) {
		op.StartTime = new(s.now())
	})
}

func (s *MemoryStore) MarkFailed(_ context.Context, name string, statusErr *StatusError) error {
	return s.transition(name, StateFailed, []State{StatePending, StateRunning}, func(op *Operation) {
		op.EndTime = new(s.now())
		op.Error = statusErr
	})
}

func (s *MemoryStore) MarkSucceeded(_ context.Context, name string, nodesUpserted, relationsUpserted int) error {
	return s.transition(name, StateSucceeded, []State{StateRunning}, func(op *Operation) {
		op.EndTime = new(s.now())
		op.NodesUpserted = nodesUpserted
		op.RelationsUpserted = relationsUpserted
	})
}

// transition moves the named operation to state to and applies update, if the
// operation is currently in one of the from states. The update runs under the
// store lock.
func (s *MemoryStore) transition(name string, to State, from []State, update func(*Operation)) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	op, ok := s.operations[name]
	if !ok {
		return fmt.Errorf("operation %q: %w", name, ErrNotFound)
	}
	if !slices.Contains(from, op.State) {
		return fmt.Errorf("operation %q is %s, cannot move to %s: %w", name, op.State, to, ErrInvalidTransition)
	}

	op.State = to
	update(&op)
	s.operations[name] = op
	return nil
}

// evictOldestForPlugin removes the oldest operation for the given plugin if
// the per-plugin cap has been reached.
func (s *MemoryStore) evictOldestForPlugin(plugin string) {
	var oldestOp Operation
	var oldestName string
	count := 0

	for name, op := range s.operations {
		if op.Plugin != plugin {
			continue
		}
		count++
		if oldestName == "" || op.CreatedAt.Before(oldestOp.CreatedAt) {
			oldestOp = op
			oldestName = name
		}
	}

	if count >= maxPerPlugin && oldestName != "" {
		delete(s.operations, oldestName)
	}
}

func (s *MemoryStore) isExpired(op Operation) bool {
	return s.now().Sub(op.CreatedAt) > ttl
}

func (s *MemoryStore) pruneExpired() {
	for name, op := range s.operations {
		if s.isExpired(op) {
			delete(s.operations, name)
		}
	}
}
