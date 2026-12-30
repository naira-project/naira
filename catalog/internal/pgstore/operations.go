package pgstore

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/naira-project/naira/catalog/internal/operations"
)

const (
	// This limit avoids unbounded database growth; the current value wasn't
	// chosen with much deliberation.
	maxOperationsPerPlugin = 5
	operationColumns       = "name, plugin, state, start_time, end_time, error_message, nodes_upserted, relations_upserted, created_at"
)

const (
	// Defined in migrations/0001_init.sql.
	activeOperationIndex = "operations_one_active_per_plugin"
	// SQLSTATE unique_violation, see
	// https://www.postgresql.org/docs/current/errcodes-appendix.html
	uniqueViolationCode = "23505"
)

// Operations persists the lifecycle of plugin-run operations.
type Operations struct {
	pool *pgxpool.Pool
}

// NewOperations returns an Operations backed by pool.
func NewOperations(pool *pgxpool.Pool) *Operations {
	return &Operations{pool: pool}
}

// Create inserts a PENDING operation for plugin and returns it. Then it
// deletes the oldest operations of that plugin, keeping the newest
// [maxOperationsPerPlugin].
//
// It fails with [operations.ErrAlreadyExists] if name is taken, or with
// [operations.ErrActiveOperationExists] if plugin has an unfinished operation.
func (o *Operations) Create(ctx context.Context, name, plugin string) (operations.Operation, error) {
	var op operations.Operation
	err := pgx.BeginFunc(ctx, o.pool, func(tx pgx.Tx) error {
		row := tx.QueryRow(ctx, `
			INSERT INTO operations (name, plugin, state, created_at)
			VALUES ($1, $2, 'PENDING', now())
			ON CONFLICT (name)
			DO NOTHING
			RETURNING `+operationColumns+`
		`, name, plugin)

		var err error
		op, err = scanOperation(row)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("operation %q: %w", name, operations.ErrAlreadyExists)
		}
		if isUniqueViolation(err, activeOperationIndex) {
			return fmt.Errorf("plugin %q: %w", plugin, operations.ErrActiveOperationExists)
		}
		if err != nil {
			return fmt.Errorf("inserting operation %q: %w", name, err)
		}

		if _, err := tx.Exec(ctx, `
			DELETE FROM operations
			WHERE name IN (
				SELECT name
				FROM operations
				WHERE plugin = $1
				ORDER BY created_at DESC, name DESC
				OFFSET $2
			)
		`, plugin, maxOperationsPerPlugin); err != nil {
			return fmt.Errorf("deleting old operations for plugin %q: %w", plugin, err)
		}
		return nil
	})
	if err != nil {
		return operations.Operation{}, fmt.Errorf("creating operation %q: %w", name, err)
	}
	return op, nil
}

const selectOperationSQL = `
	SELECT ` + operationColumns + `
	FROM operations
`

// Get returns the operation with the given name, or an error if it does not exist.
func (o *Operations) Get(ctx context.Context, name string) (operations.Operation, error) {
	op, err := scanOperation(o.pool.QueryRow(ctx, selectOperationSQL+`
		WHERE name = $1
	`, name))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return operations.Operation{}, fmt.Errorf("operation %q: %w", name, operations.ErrNotFound)
		}
		return operations.Operation{}, fmt.Errorf("getting operation %q: %w", name, err)
	}
	return op, nil
}

// List returns operations matching filter, ordered by creation time descending.
func (o *Operations) List(ctx context.Context, filter operations.Filter) ([]operations.Operation, error) {
	query := selectOperationSQL + `
		WHERE 1 = 1
	`
	var args []any
	if filter.Plugin != "" {
		args = append(args, filter.Plugin)
		query += fmt.Sprintf(" AND plugin = $%d", len(args))
	}
	if filter.State != "" {
		args = append(args, filter.State)
		query += fmt.Sprintf(" AND state = $%d", len(args))
	}
	query += `
		ORDER BY created_at DESC, name DESC
	`

	rows, err := o.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing operations: %w", err)
	}

	result, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (operations.Operation, error) {
		return scanOperation(row)
	})
	if err != nil {
		return nil, fmt.Errorf("collecting operations: %w", err)
	}

	return result, nil
}

// MarkRunning moves a PENDING operation to RUNNING and records its start time.
//
// It fails with [operations.ErrNotFound] if the operation does not exist, or
// with [operations.ErrInvalidTransition] if it is not PENDING.
func (o *Operations) MarkRunning(ctx context.Context, name string) error {
	return transition(ctx, o.pool, name, operations.StateRunning, `
		UPDATE operations
		SET state = 'RUNNING',
		    start_time = now()
		WHERE name = $1
		  AND state = 'PENDING'
	`, name)
}

// MarkFailed moves a PENDING or RUNNING operation to FAILED and records its
// end time and statusErr.
//
// It fails with [operations.ErrNotFound] if the operation does not exist, or
// with [operations.ErrInvalidTransition] if it already finished.
func (o *Operations) MarkFailed(ctx context.Context, name string, statusErr *operations.StatusError) error {
	var errorMessage *string
	if statusErr != nil {
		errorMessage = &statusErr.Message
	}
	return transition(ctx, o.pool, name, operations.StateFailed, `
		UPDATE operations
		SET state = 'FAILED',
		    end_time = now(),
		    error_message = $2
		WHERE name = $1
		  AND state IN ('PENDING', 'RUNNING')
	`, name, errorMessage)
}

// MarkInterrupted moves all PENDING and RUNNING operations to INTERRUPTED,
// records their end time and returns how many it moved.
//
// It also moves operations that another live process might still be executing. Call
// it only when there is no such process.
func (o *Operations) MarkInterrupted(ctx context.Context) (int, error) {
	tag, err := o.pool.Exec(ctx, `
		UPDATE operations
		SET state = 'INTERRUPTED',
		    end_time = now(),
		    error_message = 'catalog restarted before the run finished'
		WHERE state IN ('PENDING', 'RUNNING')
	`)
	if err != nil {
		return 0, fmt.Errorf("updating unfinished operations: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

// markSucceeded moves a RUNNING operation to SUCCEEDED and records its end
// time and the upserted counts.
func markSucceeded(ctx context.Context, q querier, name string, nodesUpserted, relationsUpserted int) error {
	return transition(ctx, q, name, operations.StateSucceeded, `
		UPDATE operations
		SET state = 'SUCCEEDED',
		    end_time = now(),
		    nodes_upserted = $2,
		    relations_upserted = $3
		WHERE name = $1
		  AND state = 'RUNNING'
	`, name, nodesUpserted, relationsUpserted)
}

type querier interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// transition runs an UPDATE that moves operation name to state to, or
// reports any error encountered (including when the update did not match any row).
func transition(ctx context.Context, q querier, name string, to operations.State, update string, args ...any) error {
	tag, err := q.Exec(ctx, update, args...)
	if err != nil {
		return fmt.Errorf("updating operation %q: %w", name, err)
	}
	if tag.RowsAffected() > 0 {
		return nil
	}

	var current operations.State
	err = q.QueryRow(ctx, `
		SELECT state
		FROM operations
		WHERE name = $1
	`, name).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("operation %q: %w", name, operations.ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("reading state of operation %q: %w", name, err)
	}
	return fmt.Errorf("operation %q is %s, cannot move to %s: %w", name, current, to, operations.ErrInvalidTransition)
}

// isUniqueViolation reports whether err is a violation of the given unique
// constraint or index.
func isUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) &&
		pgErr.Code == uniqueViolationCode &&
		pgErr.ConstraintName == constraint
}

func scanOperation(row pgx.Row) (operations.Operation, error) {
	var op operations.Operation
	var errorMessage *string

	if err := row.Scan(
		&op.Name, &op.Plugin, &op.State, &op.StartTime, &op.EndTime, &errorMessage,
		&op.NodesUpserted, &op.RelationsUpserted, &op.CreatedAt,
	); err != nil {
		return operations.Operation{}, fmt.Errorf("scanning operation row: %w", err)
	}
	if errorMessage != nil {
		op.Error = &operations.StatusError{Message: *errorMessage}
	}
	return op, nil
}
