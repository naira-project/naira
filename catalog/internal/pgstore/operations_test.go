package pgstore_test

import (
	"fmt"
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

func TestOperations_Transitions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		method  string
		from    operations.State
		wantErr bool
	}{
		{method: "MarkRunning", from: operations.StatePending},
		{method: "MarkRunning", from: operations.StateRunning, wantErr: true},
		{method: "MarkRunning", from: operations.StateSucceeded, wantErr: true},
		{method: "MarkRunning", from: operations.StateFailed, wantErr: true},
		{method: "MarkFailed", from: operations.StatePending},
		{method: "MarkFailed", from: operations.StateRunning},
		{method: "MarkFailed", from: operations.StateSucceeded, wantErr: true},
		{method: "MarkFailed", from: operations.StateFailed, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s from %s", tt.method, tt.from), func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			e := newEnv(t)
			_, err := e.pool.Exec(ctx, `
				INSERT INTO operations (
					name, plugin, state, start_time, end_time, error_message, created_at
				)
				VALUES (
					'op-1', 'litellm', $1::operation_state,
					CASE WHEN $2::text IN ('RUNNING', 'SUCCEEDED', 'FAILED') THEN now() END,
					CASE WHEN $2::text IN ('SUCCEEDED', 'FAILED') THEN now() END,
					CASE WHEN $2::text = 'FAILED' THEN 'previous failure' END,
					now()
				)
			`, tt.from, tt.from)
			require.NoError(t, err)

			before, err := e.operations.Get(ctx, "op-1")
			require.NoError(t, err)

			if tt.method == "MarkRunning" {
				err = e.operations.MarkRunning(ctx, "op-1")
			} else {
				err = e.operations.MarkFailed(ctx, "op-1", &operations.StatusError{Message: "unexpected"})
			}

			after, getErr := e.operations.Get(ctx, "op-1")
			require.NoError(t, getErr)
			if tt.wantErr {
				require.ErrorIs(t, err, operations.ErrInvalidTransition)
				assert.Equal(t, before, after, "rejected transition must not change the operation")
				return
			}
			require.NoError(t, err)
			if !tt.wantErr {
				wantState := operations.StateFailed
				if tt.method == "MarkRunning" {
					wantState = operations.StateRunning
				}
				assert.Equal(t, wantState, after.State)
			}
		})
	}
}

func TestOperations_TransitionsNotFound(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	assert.ErrorIs(t, e.operations.MarkRunning(t.Context(), "missing"), operations.ErrNotFound)
	assert.ErrorIs(t, e.operations.MarkFailed(t.Context(), "missing", nil), operations.ErrNotFound)
}
