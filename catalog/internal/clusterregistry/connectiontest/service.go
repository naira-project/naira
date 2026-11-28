// Package connectiontest tests saved cluster connections without running discovery.
package connectiontest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/naira-project/naira/catalog/internal/clusterregistry"
)

var ErrUnavailable = errors.New("connection validation is not configured")

const connectionTestTimeout = 30 * time.Second

// ProbeFunc checks a saved connection without authorizing the caller, persisting or collecting resources.
// Return safe, non-secret messages. Status and CheckedAt are ignored.
type ProbeFunc func(context.Context, clusterregistry.Cluster) clusterregistry.ValidationResult

// Service runs connection tests and saves results only for the tested revision.
type Service struct {
	registry *clusterregistry.Service
	store    clusterregistry.Store
	probe    ProbeFunc
}

// NewService requires the registry and its backing store. A nil probe disables tests.
func NewService(registry *clusterregistry.Service, store clusterregistry.Store, probe ProbeFunc) *Service {
	return &Service{
		registry: registry,
		store:    store,
		probe:    probe,
	}
}

// TestConnection checks access before loading the cluster and never imports resources.
func (s *Service) TestConnection(ctx context.Context, caller clusterregistry.Caller, workspace clusterregistry.Workspace, id uuid.UUID) (clusterregistry.ValidationResult, error) {
	cluster, err := s.registry.GetCluster(ctx, caller, workspace, id)
	if err != nil {
		return clusterregistry.ValidationResult{}, fmt.Errorf("get cluster for validation: %w", err)
	}
	if s.probe == nil {
		return clusterregistry.ValidationResult{}, fmt.Errorf("initialize validation: %w", ErrUnavailable)
	}
	testCtx, cancel := context.WithTimeout(ctx, connectionTestTimeout)
	defer cancel()
	// Let edits proceed while the probe runs. Save only if the tested revision is still current.
	result := s.probe(testCtx, cluster)
	result = completeResult(result, cluster.Kubernetes.KubeSystemUID, time.Now().UTC())
	// A probe timeout is reportable; it does not cancel the caller's context used to save the result.
	if err := s.store.SaveClusterValidation(ctx, workspace, id, cluster.UpdatedAt, result); err != nil {
		return clusterregistry.ValidationResult{}, fmt.Errorf("save validation result: %w", err)
	}
	return result, nil
}

func completeResult(result clusterregistry.ValidationResult, knownUID string, checkedAt time.Time) clusterregistry.ValidationResult {
	if len(result.Checks) == 0 {
		result.Checks = []clusterregistry.AccessCheck{{
			Name:    "validation",
			Code:    "NO_RESULT",
			Message: "The validator did not return any access checks.",
		}}
	}
	if knownUID != "" && result.KubeSystemUID != "" && knownUID != result.KubeSystemUID {
		result.Checks = append(result.Checks, clusterregistry.AccessCheck{
			Name:    "continuity",
			Code:    "CLUSTER_CHANGED",
			Message: "The installation fingerprint differs from the registered cluster; it was not replaced.",
		})
	}
	// Compute status from evidence, not from the adapter's claimed status.
	result.CheckedAt = checkedAt
	result.Status = clusterregistry.ValidationFailed
	if result.Successful() {
		result.Status = clusterregistry.ValidationReady
	}
	return result
}
