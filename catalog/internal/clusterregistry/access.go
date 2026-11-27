package clusterregistry

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

var ErrUnauthenticated = errors.New("authenticated identity required")

// Caller identifies a verified OIDC subject, not a Kubernetes identity.
// Supply it from trusted authentication, never from request bodies.
type Caller struct {
	Issuer  string
	Subject string
}

// CheckAccess requires an authenticated caller and the fixed test workspace.
func (s *Service) CheckAccess(ctx context.Context, caller Caller, workspace Workspace) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("check workspace access: %w", err)
	}
	if strings.TrimSpace(caller.Issuer) == "" || strings.TrimSpace(caller.Subject) == "" {
		return fmt.Errorf("check caller identity: %w", ErrUnauthenticated)
	}
	if workspace.ID != TestWorkspaceID {
		return fmt.Errorf("check workspace: %w", ErrWorkspaceNotFound)
	}
	return nil
}
