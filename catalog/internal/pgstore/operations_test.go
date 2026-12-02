package pgstore_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/naira-project/naira/catalog/internal/catalog"
	"github.com/naira-project/naira/catalog/internal/operations"
)

var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func operationNames(ops []operations.Operation) []string {
	names := make([]string, 0, len(ops))
	for _, op := range ops {
		names = append(names, op.Name)
	}
	return names
}

// operationInState creates operation name and drives it to state.
func (e *env) operationInState(t *testing.T, name string, state operations.State) {
	t.Helper()

	_, err := e.operations.Create(t.Context(), name, "litellm")
	require.NoError(t, err)

	switch state {
	case operations.StatePending:
	case operations.StateRunning:
		require.NoError(t, e.operations.MarkRunning(t.Context(), name))
	case operations.StateSucceeded:
		require.NoError(t, e.operations.MarkRunning(t.Context(), name))
		_, err := e.committer.CompleteSnapshotOperation(t.Context(), name, "litellm", snap1, nil, nil)
		require.NoError(t, err)
	case operations.StateFailed:
		require.NoError(t, e.operations.MarkFailed(t.Context(), name, &operations.StatusError{Message: "boom"}))
	default:
		t.Fatalf("unsupported state %q", state)
	}
}

func TestOperations_CreateAndGet(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	created, err := e.operations.Create(t.Context(), "op-1", "litellm")
	require.NoError(t, err)

	got, err := e.operations.Get(t.Context(), "op-1")
	require.NoError(t, err)

	want := operations.Operation{
		Name:      "op-1",
		Plugin:    "litellm",
		State:     operations.StatePending,
		CreatedAt: got.CreatedAt,
	}
	assert.Equal(t, want, got)
	assert.Equal(t, want, created, "Create returns the stored operation")
	assert.WithinDuration(t, time.Now(), got.CreatedAt, time.Minute, "created_at comes from the database clock")
}

func TestOperations_CreateDuplicate(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	created, err := e.operations.Create(t.Context(), "op-1", "litellm")
	require.NoError(t, err)

	_, err = e.operations.Create(t.Context(), "op-1", "other")

	assert.ErrorIs(t, err, operations.ErrAlreadyExists)

	// The original row is untouched.
	got, err := e.operations.Get(t.Context(), "op-1")
	require.NoError(t, err)
	assert.Equal(t, created, got)
}

func TestOperations_GetNotFound(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	_, err := e.operations.Get(t.Context(), "missing")

	assert.ErrorIs(t, err, operations.ErrNotFound)
}

func TestOperations_CreateDeletesOldestPerPlugin(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	// maxOperationsPerPlugin is 5: after 7 creates only the newest 5 remain.
	// Operations are created one after another, so names sort like creation order.
	for i := range 7 {
		_, err := e.operations.Create(t.Context(), fmt.Sprintf("a-%d", i), "a")
		require.NoError(t, err)
	}
	_, err := e.operations.Create(t.Context(), "b-0", "b")
	require.NoError(t, err)

	gotA, err := e.operations.List(t.Context(), operations.Filter{Plugin: "a"})
	require.NoError(t, err)
	gotB, err := e.operations.List(t.Context(), operations.Filter{Plugin: "b"})
	require.NoError(t, err)

	assert.Equal(t, []string{"a-6", "a-5", "a-4", "a-3", "a-2"}, operationNames(gotA))
	assert.Equal(t, []string{"b-0"}, operationNames(gotB))
}

func TestOperations_ListUsesNameAsTieBreakerWhenCreatedAtIsEqual(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	// Create can't produce equal timestamps on demand, so insert directly.
	for _, name := range []string{"op-a", "op-c", "op-b"} {
		_, err := e.pool.Exec(t.Context(), `
			INSERT INTO operations (name, plugin, state, created_at)
			VALUES ($1, 'plugin', 'PENDING', $2)
		`, name, t0)
		require.NoError(t, err)
	}

	got, err := e.operations.List(t.Context(), operations.Filter{})
	require.NoError(t, err)
	assert.Equal(t, []string{"op-c", "op-b", "op-a"}, operationNames(got))
}

func TestOperations_List(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	// Created in this order, so the newest is b-1.
	_, err := e.operations.Create(t.Context(), "a-1", "a")
	require.NoError(t, err)
	_, err = e.operations.Create(t.Context(), "a-2", "a")
	require.NoError(t, err)
	require.NoError(t, e.operations.MarkFailed(t.Context(), "a-2", nil))
	_, err = e.operations.Create(t.Context(), "b-1", "b")
	require.NoError(t, err)

	tests := []struct {
		name   string
		filter operations.Filter
		want   []string
	}{
		{
			name:   "no filter returns newest first",
			filter: operations.Filter{},
			want:   []string{"b-1", "a-2", "a-1"},
		},
		{
			name:   "by plugin",
			filter: operations.Filter{Plugin: "a"},
			want:   []string{"a-2", "a-1"},
		},
		{
			name:   "by state",
			filter: operations.Filter{State: operations.StatePending},
			want:   []string{"b-1", "a-1"},
		},
		{
			name: "by plugin and state",
			filter: operations.Filter{
				Plugin: "a",
				State:  operations.StatePending,
			},
			want: []string{"a-1"},
		},
		{
			name:   "no match",
			filter: operations.Filter{Plugin: "zzz"},
			want:   []string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := e.operations.List(t.Context(), tt.filter)
			require.NoError(t, err)

			assert.Equal(t, tt.want, operationNames(got))
		})
	}
}

func TestOperations_MarkRunning(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.operationInState(t, "op-1", operations.StatePending)

	require.NoError(t, e.operations.MarkRunning(t.Context(), "op-1"))

	got, err := e.operations.Get(t.Context(), "op-1")
	require.NoError(t, err)
	require.NotNil(t, got.StartTime)
	assert.WithinDuration(t, time.Now(), *got.StartTime, time.Minute)
	assert.False(t, got.StartTime.Before(got.CreatedAt), "start time is not before creation")

	want := operations.Operation{
		Name:      "op-1",
		Plugin:    "litellm",
		State:     operations.StateRunning,
		StartTime: got.StartTime,
		CreatedAt: got.CreatedAt,
	}
	assert.Equal(t, want, got)
}

func TestOperations_MarkFailed(t *testing.T) {
	t.Parallel()

	for _, from := range []operations.State{operations.StatePending, operations.StateRunning} {
		t.Run("from "+string(from), func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.operationInState(t, "op-1", from)

			require.NoError(t, e.operations.MarkFailed(t.Context(), "op-1", &operations.StatusError{Message: "plugin exploded"}))

			got, err := e.operations.Get(t.Context(), "op-1")
			require.NoError(t, err)
			require.NotNil(t, got.EndTime)
			assert.WithinDuration(t, time.Now(), *got.EndTime, time.Minute)

			want := operations.Operation{
				Name:      "op-1",
				Plugin:    "litellm",
				State:     operations.StateFailed,
				EndTime:   got.EndTime,
				Error:     &operations.StatusError{Message: "plugin exploded"},
				CreatedAt: got.CreatedAt,
			}
			if from == operations.StateRunning {
				want.StartTime = got.StartTime
			}
			assert.Equal(t, want, got)
		})
	}
}

// Every transition not in the state diagram is rejected and changes nothing.
func TestOperations_InvalidTransitions(t *testing.T) {
	t.Parallel()

	all := []operations.State{
		operations.StatePending,
		operations.StateRunning,
		operations.StateSucceeded,
		operations.StateFailed,
	}
	methods := []struct {
		name    string
		call    func(e *env, name string) error
		allowed []operations.State
	}{
		{
			name: "MarkRunning",
			call: func(e *env, name string) error {
				return e.operations.MarkRunning(t.Context(), name)
			},
			allowed: []operations.State{operations.StatePending},
		},
		{
			name: "MarkFailed",
			call: func(e *env, name string) error {
				return e.operations.MarkFailed(t.Context(), name, &operations.StatusError{Message: "x"})
			},
			allowed: []operations.State{operations.StatePending, operations.StateRunning},
		},
	}

	for _, m := range methods {
		for _, from := range all {
			t.Run(fmt.Sprintf("%s from %s", m.name, from), func(t *testing.T) {
				t.Parallel()
				e := newEnv(t)
				e.operationInState(t, "op-1", from)
				before, err := e.operations.Get(t.Context(), "op-1")
				require.NoError(t, err)

				err = m.call(e, "op-1")

				after, getErr := e.operations.Get(t.Context(), "op-1")
				require.NoError(t, getErr)
				if slices.Contains(m.allowed, from) {
					require.NoError(t, err)
					return
				}
				require.ErrorIs(t, err, operations.ErrInvalidTransition)
				assert.Equal(t, before, after, "rejected transition must not change the operation")
			})
		}
	}
}

func TestOperations_TransitionsNotFound(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	assert.ErrorIs(t, e.operations.MarkRunning(t.Context(), "missing"), operations.ErrNotFound)
	assert.ErrorIs(t, e.operations.MarkFailed(t.Context(), "missing", nil), operations.ErrNotFound)
}

// Only the snapshot committer may succeed an operation, and only a RUNNING one.
func TestSnapshotCommitter_CompleteRequiresRunningOperation(t *testing.T) {
	t.Parallel()

	for _, from := range []operations.State{operations.StatePending, operations.StateFailed} {
		t.Run("from "+string(from), func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.operationInState(t, "op-1", from)

			_, err := e.committer.CompleteSnapshotOperation(
				t.Context(), "op-1", "litellm", snap1,
				[]catalog.NodeClaim{nodeClaim(nodeID("service", "a"), nil)}, nil,
			)

			require.ErrorIs(t, err, operations.ErrInvalidTransition)
			assert.Equal(t, 0, e.countRows(t, "nodes"), "graph must stay unchanged")
		})
	}
}
