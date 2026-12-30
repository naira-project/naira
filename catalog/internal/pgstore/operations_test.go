package pgstore_test

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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

func TestOperations_CreateRejectsSecondActive(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	_, err := e.operations.Create(t.Context(), "op-1", "litellm")
	require.NoError(t, err)

	_, err = e.operations.Create(t.Context(), "op-2", "litellm")
	require.ErrorIs(t, err, operations.ErrActiveOperationExists, "while PENDING")

	require.NoError(t, e.operations.MarkRunning(t.Context(), "op-1"))
	_, err = e.operations.Create(t.Context(), "op-2", "litellm")
	require.ErrorIs(t, err, operations.ErrActiveOperationExists, "while RUNNING")

	_, err = e.operations.Create(t.Context(), "other-1", "other")
	require.NoError(t, err, "other plugins are not blocked")

	require.NoError(t, e.operations.MarkFailed(t.Context(), "op-1", nil))
	_, err = e.operations.Create(t.Context(), "op-2", "litellm")
	require.NoError(t, err, "allowed once the previous one finished")
}

func TestOperations_CreateConcurrentlyAllowsOneActive(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	errs := make([]error, 8)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() {
			_, errs[i] = e.operations.Create(t.Context(), fmt.Sprintf("op-%d", i), "litellm")
		})
	}
	wg.Wait()

	succeeded := 0
	for _, err := range errs {
		if err == nil {
			succeeded++
			continue
		}
		assert.ErrorIs(t, err, operations.ErrActiveOperationExists)
	}
	assert.Equal(t, 1, succeeded)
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
		name := fmt.Sprintf("a-%d", i)
		_, err := e.operations.Create(t.Context(), name, "a")
		require.NoError(t, err)
		// Finish it, so that the next Create is allowed.
		require.NoError(t, e.operations.MarkFailed(t.Context(), name, nil))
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
			VALUES ($1, 'plugin', 'FAILED', $2)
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
	require.NoError(t, e.operations.MarkFailed(t.Context(), "a-1", nil))
	_, err = e.operations.Create(t.Context(), "a-2", "a")
	require.NoError(t, err)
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
			want:   []string{"b-1", "a-2"},
		},
		{
			name: "by plugin and state",
			filter: operations.Filter{
				Plugin: "a",
				State:  operations.StatePending,
			},
			want: []string{"a-2"},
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
	_, err := e.operations.Create(t.Context(), "op-1", "litellm")
	require.NoError(t, err)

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

	t.Run("from PENDING", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		_, err := e.operations.Create(t.Context(), "op-1", "litellm")
		require.NoError(t, err)

		require.NoError(t, e.operations.MarkFailed(t.Context(), "op-1", &operations.StatusError{Message: "plugin exploded"}))

		got, err := e.operations.Get(t.Context(), "op-1")
		require.NoError(t, err)
		require.NotNil(t, got.EndTime)
		assert.WithinDuration(t, time.Now(), *got.EndTime, time.Minute)
		assert.Equal(t, operations.Operation{
			Name:      "op-1",
			Plugin:    "litellm",
			State:     operations.StateFailed,
			EndTime:   got.EndTime,
			Error:     &operations.StatusError{Message: "plugin exploded"},
			CreatedAt: got.CreatedAt,
		}, got)
	})

	t.Run("from RUNNING", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.createRunning(t, "op-1", "litellm")

		require.NoError(t, e.operations.MarkFailed(t.Context(), "op-1", &operations.StatusError{Message: "plugin exploded"}))

		got, err := e.operations.Get(t.Context(), "op-1")
		require.NoError(t, err)
		require.NotNil(t, got.StartTime)
		require.NotNil(t, got.EndTime)
		assert.WithinDuration(t, time.Now(), *got.EndTime, time.Minute)
		assert.False(t, got.EndTime.Before(*got.StartTime))
		assert.Equal(t, operations.Operation{
			Name:      "op-1",
			Plugin:    "litellm",
			State:     operations.StateFailed,
			StartTime: got.StartTime,
			EndTime:   got.EndTime,
			Error:     &operations.StatusError{Message: "plugin exploded"},
			CreatedAt: got.CreatedAt,
		}, got)
	})
}

func (e *env) insertOperation(t *testing.T, name string, state operations.State) {
	t.Helper()

	_, err := e.pool.Exec(t.Context(), `
		INSERT INTO operations (name, plugin, state, created_at)
		VALUES ($1, 'litellm', $2, now())
	`, name, state)
	require.NoError(t, err)
}

func TestOperations_MarkRunningRejectedTransitions(t *testing.T) {
	t.Parallel()

	for _, state := range []operations.State{
		operations.StateRunning,
		operations.StateSucceeded,
		operations.StateFailed,
	} {
		t.Run(string(state), func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.insertOperation(t, "op-1", state)

			before, err := e.operations.Get(t.Context(), "op-1")
			require.NoError(t, err)

			err = e.operations.MarkRunning(t.Context(), "op-1")
			after, getErr := e.operations.Get(t.Context(), "op-1")
			require.NoError(t, getErr)

			require.ErrorIs(t, err, operations.ErrInvalidTransition)
			assert.Equal(t, before, after, "rejected transition must not change the operation")
		})
	}
}

func TestOperations_MarkFailedRejectedTransitions(t *testing.T) {
	t.Parallel()

	for _, state := range []operations.State{
		operations.StateSucceeded,
		operations.StateFailed,
	} {
		t.Run(string(state), func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.insertOperation(t, "op-1", state)

			before, err := e.operations.Get(t.Context(), "op-1")
			require.NoError(t, err)

			err = e.operations.MarkFailed(t.Context(), "op-1", &operations.StatusError{Message: "unexpected"})
			after, getErr := e.operations.Get(t.Context(), "op-1")
			require.NoError(t, getErr)

			require.ErrorIs(t, err, operations.ErrInvalidTransition)
			assert.Equal(t, before, after, "rejected transition must not change the operation")
		})
	}
}

func TestOperations_TransitionsNotFound(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	assert.ErrorIs(t, e.operations.MarkRunning(t.Context(), "missing"), operations.ErrNotFound)
	assert.ErrorIs(t, e.operations.MarkFailed(t.Context(), "missing", nil), operations.ErrNotFound)
}

func TestOperations_MarkInterrupted(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	_, err := e.operations.Create(t.Context(), "pending", "a")
	require.NoError(t, err)
	e.createRunning(t, "running", "b")

	_, err = e.operations.Create(t.Context(), "failed", "c")
	require.NoError(t, err)
	require.NoError(t, e.operations.MarkFailed(t.Context(), "failed", nil))
	failedBefore, err := e.operations.Get(t.Context(), "failed")
	require.NoError(t, err)

	_, err = e.operations.Create(t.Context(), "blocked", "a")
	require.ErrorIs(t, err, operations.ErrActiveOperationExists)

	count, err := e.operations.MarkInterrupted(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 2, count)

	for _, name := range []string{"pending", "running"} {
		got, err := e.operations.Get(t.Context(), name)
		require.NoError(t, err)
		assert.Equal(t, operations.StateInterrupted, got.State, name)
		assert.Equal(t, &operations.StatusError{Message: "catalog restarted before the run finished"}, got.Error, name)
		assert.NotNil(t, got.EndTime, name)
	}

	failedAfter, err := e.operations.Get(t.Context(), "failed")
	require.NoError(t, err)
	assert.Equal(t, failedBefore, failedAfter, "finished operations are not touched")

	_, err = e.operations.Create(t.Context(), "next", "a")
	assert.NoError(t, err, "the plugin is no longer blocked")

	err = e.operations.MarkFailed(t.Context(), "running", nil)
	assert.ErrorIs(t, err, operations.ErrInvalidTransition, "INTERRUPTED is final")
}
