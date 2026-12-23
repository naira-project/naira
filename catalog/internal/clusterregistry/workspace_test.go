package clusterregistry

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWorkspaceValidate(t *testing.T) {
	for _, id := range []string{"workspace-a", "af3a70f0-6abc-4e2c-a467-9ba0dd84a77c"} {
		require.NoError(t, (Workspace{ID: id}).Validate())
	}
	for _, id := range []string{"", " ", " workspace-a", "workspace-a ", "workspace\na", "workspace\ra", "workspace\ta"} {
		assert.ErrorIs(t, (Workspace{ID: id}).Validate(), ErrInvalidWorkspace, "ID: %q", id)
	}
}
