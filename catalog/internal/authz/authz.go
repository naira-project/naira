// Package authz decides whether a user may act on an object, using the
// relations of the model in model/naira.fga.
package authz

import (
	"context"
	_ "embed"
)

//go:embed model/naira.fga
var modelDSL string

// Authorizer answers relation checks. user and object are OpenFGA object
// strings, e.g. "user:<sub>" and "platform:naira".
type Authorizer interface {
	Check(ctx context.Context, user, relation, object string) (bool, error)
	// CheckRelations returns the subset of relations user has on object.
	CheckRelations(ctx context.Context, user, object string, relations []string) ([]string, error)
}

// AllowAll grants every check. Use it only where authorization is switched off.
type AllowAll struct{}

func (AllowAll) Check(context.Context, string, string, string) (bool, error) {
	return true, nil
}

func (AllowAll) CheckRelations(_ context.Context, _, _ string, relations []string) ([]string, error) {
	return relations, nil
}
