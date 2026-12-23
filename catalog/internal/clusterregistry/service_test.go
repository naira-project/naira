package clusterregistry

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServicePrivateWorkspaces(t *testing.T) {
	alice := Caller{
		Issuer:  "https://issuer.example",
		Subject: "alice",
	}
	bob := Caller{
		Issuer:  alice.Issuer,
		Subject: "bob",
	}
	service := NewService(NewMemoryStore())
	aliceWorkspace, err := service.CreateWorkspace(t.Context(), alice, " Production ")
	require.NoError(t, err)
	bobWorkspace, err := service.CreateWorkspace(t.Context(), bob, "Production")
	require.NoError(t, err)
	assert.Equal(t, "Production", aliceWorkspace.Name)
	assert.NotEqual(t, aliceWorkspace.ID, bobWorkspace.ID)
	for owner, workspace := range map[Caller]OwnedWorkspace{alice: aliceWorkspace, bob: bobWorkspace} {
		list, err := service.ListWorkspaces(t.Context(), owner)
		require.NoError(t, err)
		assert.Equal(t, []OwnedWorkspace{workspace}, list)
	}

	// The same subject at another issuer is a different user.
	sameSubject := Caller{
		Issuer:  "https://other-issuer.example",
		Subject: alice.Subject,
	}
	for _, other := range []Caller{bob, sameSubject} {
		_, err := service.GetWorkspace(t.Context(), other, aliceWorkspace.Workspace)
		require.ErrorIs(t, err, ErrWorkspaceNotFound)
		require.ErrorIs(t, service.DeleteWorkspace(t.Context(), other, aliceWorkspace.Workspace), ErrWorkspaceNotFound)
	}
	list, err := service.ListWorkspaces(t.Context(), sameSubject)
	require.NoError(t, err)
	assert.Empty(t, list)
	require.NoError(t, service.DeleteWorkspace(t.Context(), alice, aliceWorkspace.Workspace))
	require.ErrorIs(t, service.DeleteWorkspace(t.Context(), alice, aliceWorkspace.Workspace), ErrWorkspaceNotFound)
	got, err := service.GetWorkspace(t.Context(), bob, bobWorkspace.Workspace)
	require.NoError(t, err)
	assert.Equal(t, bobWorkspace, got)
}

func TestWorkspaceNameLengthInBytes(t *testing.T) {
	service := NewService(NewMemoryStore())
	caller := Caller{
		Issuer:  "https://issuer.example",
		Subject: "alice",
	}
	name := strings.Repeat("ą", 64)
	_, err := service.CreateWorkspace(t.Context(), caller, name)
	require.NoError(t, err)
	_, err = service.CreateWorkspace(t.Context(), caller, name+"a")
	require.ErrorIs(t, err, ErrInvalidWorkspace)
}

func TestWorkspaceServiceRejectsInvalidCallerBeforeStorage(t *testing.T) {
	// Any store access would panic.
	service := NewService(nil)
	workspace := Workspace{ID: "private"}
	for _, caller := range []Caller{{}, {Issuer: "https://issuer.example"}, {Subject: "alice"}} {
		_, err := service.CreateWorkspace(t.Context(), caller, "Test")
		require.ErrorIs(t, err, ErrUnauthenticated)
		_, err = service.GetWorkspace(t.Context(), caller, workspace)
		require.ErrorIs(t, err, ErrUnauthenticated)
		_, err = service.ListWorkspaces(t.Context(), caller)
		require.ErrorIs(t, err, ErrUnauthenticated)
		require.ErrorIs(t, service.DeleteWorkspace(t.Context(), caller, workspace), ErrUnauthenticated)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := service.ListWorkspaces(ctx, Caller{
		Issuer:  "https://issuer.example",
		Subject: "alice",
	})
	require.ErrorIs(t, err, context.Canceled)
}

func TestWorkspaceListOrdersNamesThenIDs(t *testing.T) {
	owner := Caller{
		Issuer:  "https://issuer.example",
		Subject: "alice",
	}
	store := NewMemoryStore()
	want := []OwnedWorkspace{
		{
			Workspace: Workspace{ID: "b"},
			Name:      "Development",
			Owner:     owner,
		},
		{
			Workspace: Workspace{ID: "c"},
			Name:      "Development",
			Owner:     owner,
		},
		{
			Workspace: Workspace{ID: "a"},
			Name:      "Production",
			Owner:     owner,
		},
	}
	for _, workspace := range slices.Backward(want) {
		require.NoError(t, store.CreateWorkspace(t.Context(), workspace))
	}
	require.ErrorIs(t, store.CreateWorkspace(t.Context(), want[0]), ErrAlreadyExists)
	got, err := store.ListWorkspaces(t.Context(), owner)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}
