package connectiontest

import (
	"testing"

	"github.com/google/uuid"
	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestManagedKubeconfigsEnforceWorkspaceAndReturnIndependentCopies(t *testing.T) {
	// Given an uploaded Secret in workspace A, its reference alone does not grant access.
	client := fake.NewClientset()
	store := NewManagedKubeconfigStore(client.CoreV1().Secrets("credentials"))
	workspace := clusterregistry.Workspace{ID: "workspace-a"}
	reference, err := store.CreateKubeconfig(t.Context(), workspace, uuid.New(), []byte("private-config"))
	require.NoError(t, err)
	data, err := store.LoadKubeconfig(t.Context(), workspace, reference)
	require.NoError(t, err)
	assert.Equal(t, "private-config", string(data))
	// When the consumer clears its copy, the next load still returns the saved bytes.
	clear(data)
	data, err = store.LoadKubeconfig(t.Context(), workspace, reference)
	require.NoError(t, err)
	assert.Equal(t, "private-config", string(data))
	_, err = store.LoadKubeconfig(t.Context(), clusterregistry.Workspace{ID: "workspace-b"}, reference)
	require.ErrorIs(t, err, errCredentialUnavailable)
	require.ErrorIs(t, store.DeleteKubeconfig(t.Context(), clusterregistry.Workspace{ID: "workspace-b"}, reference), errCredentialUnavailable)
	client.ClearActions()
	for _, reference := range []string{"", "managed-kubeconfig:../../other", "kubernetes-secret:other/secret#key"} {
		_, err := store.LoadKubeconfig(t.Context(), workspace, reference)
		require.ErrorIs(t, err, errCredentialUnavailable)
	}
	assert.Empty(t, client.Actions())
	require.NoError(t, store.DeleteKubeconfig(t.Context(), workspace, reference))
	secrets, err := client.CoreV1().Secrets("credentials").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	assert.Empty(t, secrets.Items)
}
