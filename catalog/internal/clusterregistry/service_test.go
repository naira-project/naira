package clusterregistry

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Any store call panics through the nil embedded interface.
type inaccessibleStore struct{ Store }

func (inaccessibleStore) GetWorkspace(context.Context, Workspace) (OwnedWorkspace, error) {
	return OwnedWorkspace{}, ErrWorkspaceNotFound // The cluster store must not be reached.
}

func TestServiceDeniesBeforeClusterAccess(t *testing.T) {
	// Given no usable caller or workspace, service calls must stop before touching registrations.
	caller := Caller{
		Issuer:  "https://issuer.example",
		Subject: "alice",
	}
	service := NewService(inaccessibleStore{})
	for _, tt := range []struct {
		name      string
		caller    Caller
		workspace Workspace
		want      error
	}{
		{
			name:      "unauthenticated",
			workspace: Workspace{ID: "private-workspace"},
			want:      ErrUnauthenticated,
		},
		{
			name:      "missing issuer",
			caller:    Caller{Subject: "alice"},
			workspace: Workspace{ID: "private-workspace"},
			want:      ErrUnauthenticated,
		},
		{
			name:      "missing subject",
			caller:    Caller{Issuer: caller.Issuer},
			workspace: Workspace{ID: "private-workspace"},
			want:      ErrUnauthenticated,
		},
		{
			name:      "unknown workspace",
			caller:    caller,
			workspace: Workspace{ID: "other-workspace"},
			want:      ErrWorkspaceNotFound,
		},
		{
			name:      "empty workspace",
			caller:    caller,
			workspace: Workspace{},
			want:      ErrWorkspaceNotFound,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cluster, err := service.CreateCluster(t.Context(), tt.caller, CreateParams{Workspace: tt.workspace})
			require.ErrorIs(t, err, tt.want)
			assert.Equal(t, Cluster{}, cluster)
			cluster, err = service.GetCluster(t.Context(), tt.caller, tt.workspace, uuid.New())
			require.ErrorIs(t, err, tt.want)
			assert.Equal(t, Cluster{}, cluster)
			list, err := service.ListClusters(t.Context(), tt.caller, tt.workspace)
			require.ErrorIs(t, err, tt.want)
			assert.Nil(t, list)
			require.ErrorIs(t, service.RenameCluster(t.Context(), tt.caller, tt.workspace, uuid.New(), "renamed"), tt.want)
			_, err = service.UpdateClusterConnection(t.Context(), tt.caller, Cluster{Workspace: tt.workspace}, UpdateParams{}, nil)
			require.ErrorIs(t, err, tt.want)
			_, err = service.DeleteCluster(t.Context(), tt.caller, tt.workspace, uuid.New())
			require.ErrorIs(t, err, tt.want)
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	workspace := Workspace{ID: "private-workspace"}
	_, err := service.CreateCluster(ctx, caller, CreateParams{Workspace: workspace})
	require.ErrorIs(t, err, context.Canceled)
	_, err = service.GetCluster(ctx, caller, workspace, uuid.New())
	require.ErrorIs(t, err, context.Canceled)
	_, err = service.ListClusters(ctx, caller, workspace)
	require.ErrorIs(t, err, context.Canceled)
	require.ErrorIs(t, service.RenameCluster(ctx, caller, workspace, uuid.New(), "renamed"), context.Canceled)
	_, err = service.UpdateClusterConnection(ctx, caller, Cluster{Workspace: workspace}, UpdateParams{}, nil)
	require.ErrorIs(t, err, context.Canceled)
}

func TestServicePrivateWorkspaces(t *testing.T) {
	// Given two owners, workspace and cluster display names do not establish identity or access.
	alice := Caller{
		Issuer:  "https://issuer.example",
		Subject: "alice",
	}
	bob := Caller{
		Issuer:  alice.Issuer,
		Subject: "bob",
	}
	service := NewService(NewMemoryStore())
	aliceWorkspace, err := service.CreateWorkspace(t.Context(), alice, "Production")
	require.NoError(t, err)
	bobWorkspace, err := service.CreateWorkspace(t.Context(), bob, "Production")
	require.NoError(t, err)
	assert.NotEqual(t, aliceWorkspace.ID, bobWorkspace.ID)
	for owner, workspace := range map[Caller]OwnedWorkspace{alice: aliceWorkspace, bob: bobWorkspace} {
		list, err := service.ListWorkspaces(t.Context(), owner)
		require.NoError(t, err)
		assert.Equal(t, []OwnedWorkspace{workspace}, list)
	}
	// When the subject matches but the issuer differs, it is a different owner.
	sameSubject := Caller{Issuer: "https://other-issuer.example", Subject: alice.Subject}
	_, err = service.GetWorkspace(t.Context(), sameSubject, aliceWorkspace.Workspace)
	require.ErrorIs(t, err, ErrWorkspaceNotFound)
	workspace := aliceWorkspace.Workspace
	params := CreateParams{
		Name:          "cluster-a",
		Workspace:     workspace,
		CredentialRef: "secret:production",
		Kubernetes:    KubernetesConnection{APIEndpoint: "https://production.example.com"},
	}
	first, err := service.CreateCluster(t.Context(), alice, params)
	require.NoError(t, err)
	_, err = service.CreateCluster(t.Context(), bob, params)
	require.ErrorIs(t, err, ErrWorkspaceNotFound)
	_, err = service.CreateCluster(t.Context(), alice, params)
	require.ErrorIs(t, err, ErrAlreadyExists)
	params.Workspace = bobWorkspace.Workspace
	second, err := service.CreateCluster(t.Context(), bob, params)
	require.NoError(t, err)
	list, err := service.ListClusters(t.Context(), bob, bobWorkspace.Workspace)
	require.NoError(t, err)
	assert.Equal(t, []Cluster{second}, list)
	_, err = service.GetCluster(t.Context(), bob, workspace, first.ID)
	require.ErrorIs(t, err, ErrWorkspaceNotFound)
	_, err = service.DeleteCluster(t.Context(), bob, workspace, first.ID)
	require.ErrorIs(t, err, ErrWorkspaceNotFound)
	_, err = service.GetCluster(t.Context(), bob, bobWorkspace.Workspace, first.ID)
	require.ErrorIs(t, err, ErrNotFound)
	require.ErrorIs(t, service.RenameCluster(t.Context(), bob, workspace, first.ID, "renamed"), ErrWorkspaceNotFound)
	_, err = service.UpdateClusterConnection(t.Context(), bob, first, UpdateParams{}, nil)
	require.ErrorIs(t, err, ErrWorkspaceNotFound)
	updated, err := service.UpdateClusterConnection(t.Context(), alice, first, UpdateParams{
		Name:          "renamed",
		CredentialRef: "secret:replacement",
		Kubernetes:    params.Kubernetes,
	}, nil)
	require.NoError(t, err)
	got, err := service.GetCluster(t.Context(), alice, workspace, first.ID)
	require.NoError(t, err)
	first.Name = "renamed"
	first.CredentialRef = "secret:replacement"
	first.UpdatedAt = got.UpdatedAt
	assert.Equal(t, first, got)
	assert.Equal(t, got, updated)
	deleted, err := service.DeleteCluster(t.Context(), alice, workspace, first.ID)
	require.NoError(t, err)
	assert.Equal(t, first, deleted)
	params.Workspace, params.Name = workspace, ""
	_, err = service.CreateCluster(t.Context(), alice, params)
	require.ErrorIs(t, err, ErrInvalidCluster)
	workspaces, err := NewService(NewMemoryStore()).ListWorkspaces(t.Context(), alice)
	require.NoError(t, err)
	assert.Empty(t, workspaces, "a fresh process starts with no workspaces")
}
