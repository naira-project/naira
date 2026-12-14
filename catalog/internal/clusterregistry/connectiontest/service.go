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
var ErrRotationRejected = errors.New("replacement connection did not pass validation")

// RotationError describes a rejected candidate without changing the saved report.
type RotationError struct {
	Report clusterregistry.ValidationResult
}

func (e *RotationError) Error() string { return ErrRotationRejected.Error() }
func (e *RotationError) Unwrap() error { return ErrRotationRejected }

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

// ValidateReplacement verifies a candidate only when the existing installation
// has a known UID. A nil report leaves an unverified registration pending.
func ValidateReplacement(ctx context.Context, candidate clusterregistry.Cluster, probe ProbeFunc) (*clusterregistry.ValidationResult, error) {
	if candidate.Kubernetes.KubeSystemUID == "" {
		return nil, nil
	}
	if probe == nil {
		return nil, fmt.Errorf("initialize replacement validation: %w", ErrUnavailable)
	}
	probeCtx, cancel := context.WithTimeout(ctx, connectionTestTimeout)
	defer cancel()
	result := completeResult(probe(probeCtx, candidate), candidate.Kubernetes.KubeSystemUID, time.Now().UTC())
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("probe replacement: %w", err)
	}
	if result.Status != clusterregistry.ValidationReady {
		// Return only sanitized checks, not the candidate's observed installation UID.
		result.KubeSystemUID = ""
		return nil, fmt.Errorf("validate candidate: %w", &RotationError{Report: result})
	}
	return &result, nil
}

// ReplaceOperatorConnection validates a changed operator-managed connection
// before saving it. Both references must be operator-managed. An unverified
// installation is saved as pending for a post-save test.
func (s *Service) ReplaceOperatorConnection(ctx context.Context, caller clusterregistry.Caller, workspace clusterregistry.Workspace, id uuid.UUID, params clusterregistry.UpdateParams) (clusterregistry.Cluster, error) {
	current, err := s.registry.GetCluster(ctx, caller, workspace, id)
	if err != nil {
		return clusterregistry.Cluster{}, fmt.Errorf("get cluster for connection update: %w", err)
	}
	if IsManagedReference(current.CredentialRef) || IsManagedReference(params.CredentialRef) {
		return clusterregistry.Cluster{}, fmt.Errorf("uploaded credentials require kubeconfig replacement: %w", clusterregistry.ErrInvalidCluster)
	}
	candidate := current
	if err := candidate.ApplyUpdate(params); err != nil {
		return clusterregistry.Cluster{}, fmt.Errorf("validate connection update: %w", err)
	}
	var report *clusterregistry.ValidationResult
	if current.CredentialRef != params.CredentialRef || current.Kubernetes.Connection != params.Kubernetes {
		report, err = ValidateReplacement(ctx, candidate, s.probe)
		if err != nil {
			return clusterregistry.Cluster{}, fmt.Errorf("check replacement connection: %w", err)
		}
	}
	updated, err := s.registry.UpdateClusterConnection(ctx, caller, current, params, report)
	if err != nil {
		return clusterregistry.Cluster{}, fmt.Errorf("save operator connection: %w", err)
	}
	return updated, nil
}

// TestConnection checks access before loading the cluster and never imports resources.
func (s *Service) TestConnection(ctx context.Context, caller clusterregistry.Caller, workspace clusterregistry.Workspace, id uuid.UUID) (clusterregistry.ValidationResult, error) {
	cluster, err := s.registry.GetCluster(ctx, caller, workspace, id)
	if err != nil {
		return clusterregistry.ValidationResult{}, fmt.Errorf("get cluster for validation: %w", err)
	}
	return s.testSavedConnection(ctx, cluster)
}

// TestSavedRevision tests an authorized registration snapshot returned by a
// successful write. It must not receive request data.
func (s *Service) TestSavedRevision(ctx context.Context, cluster clusterregistry.Cluster) error {
	if _, err := s.testSavedConnection(ctx, cluster); err != nil {
		return fmt.Errorf("test saved revision: %w", err)
	}
	return nil
}

func (s *Service) testSavedConnection(ctx context.Context, cluster clusterregistry.Cluster) (clusterregistry.ValidationResult, error) {
	if s.probe == nil {
		return clusterregistry.ValidationResult{}, fmt.Errorf("initialize validation: %w", ErrUnavailable)
	}
	testCtx, cancel := context.WithTimeout(ctx, connectionTestTimeout)
	defer cancel()
	// Let edits proceed while the probe runs. Save only if the tested revision is still current.
	result := s.probe(testCtx, cluster)
	result = completeResult(result, cluster.Kubernetes.KubeSystemUID, time.Now().UTC())
	// A probe timeout is reportable; it does not cancel the caller's context used to save the result.
	if err := s.store.SaveClusterValidation(ctx, cluster.Workspace, cluster.ID, cluster.UpdatedAt, result); err != nil {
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
