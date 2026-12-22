package clusters

import (
	"testing"

	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/rest"
)

func TestNewWithoutUploadStorage(t *testing.T) {
	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	t.Setenv("KUBERNETES_SERVICE_PORT", "")
	registry, err := New("")
	require.NoError(t, err)
	assert.Nil(t, registry.Uploads)
	require.NotNil(t, registry.ConnectionTests)
	caller := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
	workspace := newOwnedWorkspace(t, registry.Registrations, caller)
	fresh, err := New("")
	require.NoError(t, err)
	_, err = fresh.Registrations.GetWorkspace(t.Context(), caller, workspace)
	require.ErrorIs(t, err, clusterregistry.ErrWorkspaceNotFound)
}

func TestNewRequiresInClusterConfigForUploads(t *testing.T) {
	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	t.Setenv("KUBERNETES_SERVICE_PORT", "")
	registry, err := New("credentials")
	require.ErrorIs(t, err, rest.ErrNotInCluster)
	assert.ErrorContains(t, err, "load in-cluster configuration")
	assert.Nil(t, registry)
}
