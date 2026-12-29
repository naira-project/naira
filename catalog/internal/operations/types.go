// Package operations implements a small, domain-agnostic tracker for
// long-running asynchronous work (AIP-151).
package operations

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound              = errors.New("operation not found")
	ErrAlreadyExists         = errors.New("operation already exists")
	ErrInvalidTransition     = errors.New("invalid operation state transition")
	ErrActiveOperationExists = errors.New("plugin already has an unfinished operation")
)

type State string

const (
	StatePending     State = "PENDING"
	StateRunning     State = "RUNNING"
	StateSucceeded   State = "SUCCEEDED"
	StateFailed      State = "FAILED"
	StateInterrupted State = "INTERRUPTED"
)

// StatusError carries an error message for a failed operation.
type StatusError struct {
	Message string
}

// Operation represents a single asynchronous unit of work.
type Operation struct {
	Name      string
	Plugin    string
	State     State
	StartTime *time.Time
	EndTime   *time.Time

	Error *StatusError

	NodesUpserted     int
	RelationsUpserted int

	CreatedAt time.Time
}

// Filter narrows List results by plugin name and/or state. Zero values are
// treated as "don't filter on this field".
type Filter struct {
	Plugin string
	State  State
}

type Store interface {
	// Create stores a new PENDING operation and returns it. It fails with
	// ErrActiveOperationExists if the plugin has a PENDING or RUNNING operation.
	Create(ctx context.Context, name, plugin string) (Operation, error)
	Get(ctx context.Context, name string) (Operation, error)
	List(ctx context.Context, filter Filter) ([]Operation, error)
	// MarkRunning moves a PENDING operation to RUNNING.
	MarkRunning(ctx context.Context, name string) error
	// MarkFailed moves a PENDING or RUNNING operation to FAILED.
	MarkFailed(ctx context.Context, name string, statusErr *StatusError) error
	// MarkInterrupted moves all PENDING and RUNNING operations to INTERRUPTED
	// and returns how many it moved.
	MarkInterrupted(ctx context.Context) (int, error)
}
