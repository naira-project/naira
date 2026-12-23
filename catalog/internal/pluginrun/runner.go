// Package pluginrun orchestrates asynchronous plugin runs: it invokes
// plugins, tracks their progress as operations, and writes their results
// into the catalog graph.
package pluginrun

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/naira-project/naira/catalog/internal/catalog"
	"github.com/naira-project/naira/catalog/internal/operations"
	"github.com/naira-project/naira/plugins/pkg/pluginapi"
)

type PluginRunner interface {
	RunPluginAsync(ctx context.Context, plugin string) (operations.Operation, error)
	RunAllPluginsAsync(ctx context.Context) []operations.Operation
	ListOperations(ctx context.Context, filter operations.Filter) ([]operations.Operation, error)
	GetOperation(ctx context.Context, name string) (operations.Operation, error)
}

type Plugin = pluginapi.Plugin

// SnapshotCommitFunc atomically writes a plugin snapshot into the graph and
// moves the operation tracking the run from RUNNING to SUCCEEDED.
//
// operationName is the name of the operation (as returned in
// [operations.Operation].Name) that was created for this plugin run.
type SnapshotCommitFunc func(
	ctx context.Context,
	operationName, pluginName string,
	snapshotID uuid.UUID,
	nodes []catalog.NodeClaim,
	relations []catalog.RelationClaim,
) (catalog.SnapshotResult, error)

const (
	operationUpdateTimeout = 5 * time.Second
	// snapshotCommitTimeout is separate from the plugin timeout. It leaves room
	// for waiting on the global snapshot advisory lock held by other commits.
	snapshotCommitTimeout = time.Minute
)

var (
	ErrInvalidPluginName    = errors.New("invalid plugin name")
	ErrPluginNotFound       = errors.New("plugin not found")
	ErrPluginAlreadyRunning = errors.New("plugin already has a running operation")
)

type Runner struct {
	commitSnapshot SnapshotCommitFunc
	operations     operations.Store
	plugins        map[string]Plugin
	logger         *log.Logger
	wg             sync.WaitGroup
	appCtx         context.Context
	pluginTimeout  time.Duration
}

func NewRunner(
	// appCtx is used as the parent context for asynchronous plugin runs; it
	// should be cancelled on application shutdown.
	appCtx context.Context,
	commitSnapshot SnapshotCommitFunc,
	operationStore operations.Store,
	plugins map[string]Plugin,
	pluginTimeout time.Duration,
	logger *log.Logger,
) *Runner {
	registeredPlugins := make(map[string]Plugin, len(plugins))
	for name, plugin := range plugins {
		if plugin == nil {
			continue
		}
		registeredPlugins[normalizePluginName(name)] = plugin
	}

	return &Runner{
		appCtx:         appCtx,
		commitSnapshot: commitSnapshot,
		operations:     operationStore,
		plugins:        registeredPlugins,
		pluginTimeout:  pluginTimeout,
		logger:         logger,
	}
}

// RunPluginAsync starts an asynchronous plugin run and returns the operation
// that tracks its progress.
//
// NOTE: The check for active operations (hasActiveOperation) and operation creation
// are not atomic. This creates a possible race where two concurrent requests for
// the same plugin could both pass the check before either creates the operation.
// The ErrPluginAlreadyRunning error is therefore "best effort" rather than a strict guarantee.
func (r *Runner) RunPluginAsync(ctx context.Context, pluginName string) (operations.Operation, error) {
	pluginName = normalizePluginName(pluginName)
	if pluginName == "" {
		return operations.Operation{}, fmt.Errorf("normalize plugin name: %w", ErrInvalidPluginName)
	}

	if _, ok := r.plugins[pluginName]; !ok {
		return operations.Operation{}, fmt.Errorf("looking up plugin %q: %w", pluginName, ErrPluginNotFound)
	}

	if r.hasActiveOperation(ctx, pluginName) {
		return operations.Operation{}, fmt.Errorf("plugin %q: %w", pluginName, ErrPluginAlreadyRunning)
	}

	op, err := r.operations.Create(ctx, "plugin-run-"+uuid.NewString(), pluginName)
	if err != nil {
		return operations.Operation{}, fmt.Errorf("creating operation for plugin %q: %w", pluginName, err)
	}

	r.wg.Go(func() {
		r.executePluginRun(op.Name, pluginName)
	})

	return op, nil
}

// RunAllPluginsAsync starts an asynchronous run for every registered plugin
// and returns the operations that track their progress.
//
// NOTE: The ctx parameter is accepted for signature consistency but is not used.
// Plugin runs use the runner's appCtx and live beyond the lifetime of individual
// HTTP requests. Canceling ctx will not interrupt in-progress plugin executions.
func (r *Runner) RunAllPluginsAsync(ctx context.Context) []operations.Operation {
	pluginNames := make([]string, 0, len(r.plugins))
	for name := range r.plugins {
		pluginNames = append(pluginNames, name)
	}
	sort.Strings(pluginNames)

	result := make([]operations.Operation, 0, len(pluginNames))
	for _, pluginName := range pluginNames {
		op, err := r.RunPluginAsync(ctx, pluginName)
		if err != nil {
			r.logf("skipping async run for plugin %q: %v", pluginName, err)
			continue
		}
		result = append(result, op)
	}

	return result
}

func (r *Runner) GetOperation(ctx context.Context, name string) (operations.Operation, error) {
	op, err := r.operations.Get(ctx, name)
	if err != nil {
		return operations.Operation{}, fmt.Errorf("getting operation %q: %w", name, err)
	}
	return op, nil
}

func (r *Runner) ListPlugins() []string {
	names := make([]string, 0, len(r.plugins))
	for name := range r.plugins {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// ListOperations returns all operations, optionally filtered by plugin and
// state, ordered by creation time descending.
func (r *Runner) ListOperations(ctx context.Context, filter operations.Filter) ([]operations.Operation, error) {
	result, err := r.operations.List(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("listing operations: %w", err)
	}
	return result, nil
}

// Wait blocks until all in-flight plugin runs have finished.
func (r *Runner) Wait() {
	r.wg.Wait()
}

// executePluginRun runs a single plugin and updates the operation outcome.
func (r *Runner) executePluginRun(operationName, pluginName string) {
	updateCtx, cancel := r.updateContext()
	defer cancel()
	if err := r.operations.MarkRunning(updateCtx, operationName); err != nil {
		r.logf("marking operation %q as running: %v", operationName, err)
		return
	}

	plugin, ok := r.plugins[pluginName]
	if !ok {
		r.failOperation(operationName, pluginName, fmt.Errorf("looking up plugin %q: %w", pluginName, ErrPluginNotFound))
		return
	}

	collectCtx, cancelCollect := context.WithTimeout(r.appCtx, r.pluginTimeout)
	defer cancelCollect()

	response, err := plugin.Collect(collectCtx)
	if err != nil {
		r.failOperation(operationName, pluginName, fmt.Errorf("collecting response from plugin %q: %w", pluginName, err))
		return
	}

	commitCtx, cancelCommit := context.WithTimeout(r.appCtx, snapshotCommitTimeout)
	defer cancelCommit()

	snapshotID := uuid.New()
	result, err := r.commitSnapshot(commitCtx, operationName, pluginName, snapshotID, response.Nodes, response.Relations)
	if err != nil {
		r.failOperation(operationName, pluginName, fmt.Errorf("upserting graph from plugin %q: %w", pluginName, err))
		return
	}

	r.logf("plugin %q upserted %d nodes and %d relations", pluginName, result.NodesUpserted, result.RelationsUpserted)
}

func (r *Runner) failOperation(operationName, pluginName string, err error) {
	statusErr := &operations.StatusError{Message: err.Error()}

	r.logf("plugin %q run failed: %v", pluginName, err)

	updateCtx, updateCancel := r.updateContext()
	defer updateCancel()
	if updateErr := r.operations.MarkFailed(updateCtx, operationName, statusErr); updateErr != nil {
		r.logf("marking operation %q as failed: %v", operationName, updateErr)
	}
}

// updateContext returns a context for operation state updates.
func (r *Runner) updateContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.appCtx, operationUpdateTimeout)
}

func (r *Runner) hasActiveOperation(ctx context.Context, pluginName string) bool {
	ops, err := r.operations.List(ctx, operations.Filter{Plugin: pluginName})
	if err != nil {
		r.logf("listing operations for plugin %q: %v", pluginName, err)
		return false
	}

	for _, op := range ops {
		if op.State == operations.StatePending || op.State == operations.StateRunning {
			return true
		}
	}
	return false
}

func normalizePluginName(pluginName string) string {
	return strings.TrimSpace(strings.ToLower(pluginName))
}

func (r *Runner) logf(format string, v ...any) {
	if r.logger != nil {
		r.logger.Printf(format, v...)
	}
}
