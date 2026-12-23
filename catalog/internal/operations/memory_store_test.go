package operations

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestStore returns a store whose clock advances one minute per call, so
// that creation order is deterministic.
func newTestStore() *MemoryStore {
	store := NewMemoryStore()
	now := time.Now()
	store.now = func() time.Time {
		now = now.Add(time.Minute)
		return now
	}
	return store
}

func mustCreate(t *testing.T, store *MemoryStore, name, plugin string) Operation {
	t.Helper()

	op, err := store.Create(t.Context(), name, plugin)
	require.NoError(t, err)
	return op
}

func TestMemoryStoreCreateAndGet(t *testing.T) {
	store := NewMemoryStore()

	op := mustCreate(t, store, "plugin-run-1", "mlflow")

	got, err := store.Get(t.Context(), op.Name)
	require.NoError(t, err)

	want := Operation{
		Name:      "plugin-run-1",
		Plugin:    "mlflow",
		State:     StatePending,
		CreatedAt: op.CreatedAt,
	}
	assert.Equal(t, want, op)
	assert.Equal(t, want, got)
}

func TestMemoryStoreGetNotFound(t *testing.T) {
	store := NewMemoryStore()

	_, err := store.Get(t.Context(), "plugin-run-missing")
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrNotFound))
}

func TestMemoryStoreCreateDuplicateName(t *testing.T) {
	store := NewMemoryStore()
	mustCreate(t, store, "plugin-run-1", "mlflow")

	_, err := store.Create(t.Context(), "plugin-run-1", "mlflow")
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrAlreadyExists))
}

func TestMemoryStoreMarkRunningSetsStartTime(t *testing.T) {
	store := NewMemoryStore()
	op := mustCreate(t, store, "plugin-run-1", "mlflow")

	require.NoError(t, store.MarkRunning(t.Context(), op.Name))

	got, err := store.Get(t.Context(), op.Name)
	require.NoError(t, err)
	require.NotNil(t, got.StartTime, "start time should be set on RUNNING")
	assert.False(t, got.StartTime.Before(got.CreatedAt), "start time is not before creation")

	want := Operation{
		Name:      op.Name,
		Plugin:    op.Plugin,
		State:     StateRunning,
		StartTime: got.StartTime,
		CreatedAt: op.CreatedAt,
	}
	assert.Equal(t, want, got)
}

func TestMemoryStoreMarkSucceededSetsResult(t *testing.T) {
	store := NewMemoryStore()
	op := mustCreate(t, store, "plugin-run-1", "mlflow")

	require.NoError(t, store.MarkRunning(t.Context(), op.Name))
	require.NoError(t, store.MarkSucceeded(t.Context(), op.Name, 3, 5))

	got, err := store.Get(t.Context(), op.Name)
	require.NoError(t, err)
	require.NotNil(t, got.StartTime)
	require.NotNil(t, got.EndTime, "end time should be set on SUCCEEDED")
	assert.False(t, got.EndTime.Before(*got.StartTime))

	want := Operation{
		Name:              op.Name,
		Plugin:            op.Plugin,
		State:             StateSucceeded,
		StartTime:         got.StartTime,
		EndTime:           got.EndTime,
		NodesUpserted:     3,
		RelationsUpserted: 5,
		CreatedAt:         op.CreatedAt,
	}
	assert.Equal(t, want, got)
}

func TestMemoryStoreMarkFailedSetsError(t *testing.T) {
	store := NewMemoryStore()
	op := mustCreate(t, store, "plugin-run-1", "mlflow")

	statusErr := &StatusError{Message: "boom"}
	require.NoError(t, store.MarkFailed(t.Context(), op.Name, statusErr))

	got, err := store.Get(t.Context(), op.Name)
	require.NoError(t, err)
	require.NotNil(t, got.EndTime)

	want := Operation{
		Name:      op.Name,
		Plugin:    op.Plugin,
		State:     StateFailed,
		EndTime:   got.EndTime,
		Error:     statusErr,
		CreatedAt: op.CreatedAt,
	}
	assert.Equal(t, want, got)
}

func TestMemoryStoreTransitionsNotFound(t *testing.T) {
	store := NewMemoryStore()

	assert.ErrorIs(t, store.MarkRunning(t.Context(), "missing"), ErrNotFound)
	assert.ErrorIs(t, store.MarkSucceeded(t.Context(), "missing", 0, 0), ErrNotFound)
	assert.ErrorIs(t, store.MarkFailed(t.Context(), "missing", nil), ErrNotFound)
}

func TestMemoryStoreListFiltersByPlugin(t *testing.T) {
	store := newTestStore()

	mustCreate(t, store, "plugin-run-1", "mlflow")
	mustCreate(t, store, "plugin-run-2", "litellm")

	ops, err := store.List(t.Context(), Filter{Plugin: "mlflow"})
	require.NoError(t, err)
	require.Len(t, ops, 1)
	assert.Equal(t, "mlflow", ops[0].Plugin)
}

func TestMemoryStoreListFiltersByState(t *testing.T) {
	store := newTestStore()

	op1 := mustCreate(t, store, "plugin-run-1", "mlflow")
	require.NoError(t, store.MarkFailed(t.Context(), op1.Name, nil))
	mustCreate(t, store, "plugin-run-2", "litellm")

	ops, err := store.List(t.Context(), Filter{State: StateFailed})
	require.NoError(t, err)
	require.Len(t, ops, 1)
	assert.Equal(t, "mlflow", ops[0].Plugin)
}

func TestMemoryStoreListOrdersMostRecentFirst(t *testing.T) {
	store := newTestStore()

	oldOp := mustCreate(t, store, "plugin-run-old", "mlflow")
	newOp := mustCreate(t, store, "plugin-run-new", "mlflow")

	ops, err := store.List(t.Context(), Filter{})
	require.NoError(t, err)
	require.Len(t, ops, 2)
	assert.Equal(t, newOp.Name, ops[0].Name)
	assert.Equal(t, oldOp.Name, ops[1].Name)
}

func TestMemoryStoreEvictsOldestPerPlugin(t *testing.T) {
	store := newTestStore()

	// Insert more than the per-plugin cap for the same plugin.
	for i := range maxPerPlugin + 1 {
		mustCreate(t, store, "plugin-run-"+string(rune('a'+i)), "mlflow")
	}

	ops, err := store.List(t.Context(), Filter{Plugin: "mlflow"})
	require.NoError(t, err)
	require.Len(t, ops, maxPerPlugin)

	// The oldest operation ("plugin-run-a") must have been evicted.
	_, err = store.Get(t.Context(), "plugin-run-a")
	assert.True(t, errors.Is(err, ErrNotFound))
}
