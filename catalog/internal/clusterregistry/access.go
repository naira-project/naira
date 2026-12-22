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

// CheckWorkspaceAccess hides both missing and foreign workspaces behind ErrWorkspaceNotFound.
func (s *Service) CheckWorkspaceAccess(ctx context.Context, caller Caller, workspace Workspace) error {
	if _, err := s.GetWorkspace(ctx, caller, workspace); err != nil {
		return fmt.Errorf("get owned workspace: %w", err)
	}
	return nil
}

func checkCaller(ctx context.Context, caller Caller) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("check workspace access: %w", err)
	}
	if strings.TrimSpace(caller.Issuer) == "" || strings.TrimSpace(caller.Subject) == "" {
		return fmt.Errorf("check caller identity: %w", ErrUnauthenticated)
	}
	return nil
}
