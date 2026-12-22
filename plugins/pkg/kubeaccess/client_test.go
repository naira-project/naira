package kubeaccess

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewTargetClientDoesNotContactAPI(t *testing.T) {
	// Given a valid kubeconfig, we can create the client without contacting the cluster.
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("client initialization must not contact Kubernetes")
	}))
	defer server.Close()
	for _, contextName := range []string{"", "test"} {
		t.Run("context="+contextName, func(t *testing.T) {
			targetClient, check := newTargetClient(kubeconfig(t, server, nil), server.URL, contextName, nil)
			require.NotNil(t, targetClient)
			assert.Equal(t, Check{
				Name:    "configuration",
				Passed:  true,
				Code:    "OK",
				Message: "Selected kubeconfig and endpoint accepted.",
			}, check)
		})
	}
}

func TestNewTargetClientDoesNotFallBackToLocalOrInClusterConfiguration(t *testing.T) {
	// When the kubeconfig is incomplete, the client must not use other credentials.
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("invalid target credentials must not trigger fallback requests")
	}))
	defer server.Close()
	localKubeconfig := filepath.Join(t.TempDir(), "config")
	require.NoError(t, os.WriteFile(localKubeconfig, kubeconfig(t, server, nil), 0o600))
	t.Setenv("KUBECONFIG", localKubeconfig)
	t.Setenv("KUBERNETES_SERVICE_HOST", "127.0.0.1")
	t.Setenv("KUBERNETES_SERVICE_PORT", "443")

	for _, tt := range []struct {
		name       string
		kubeconfig []byte
		wantCode   string
	}{
		{
			name:     "missing kubeconfig",
			wantCode: "INVALID_CONTEXT",
		},
		{
			name:       "empty configuration",
			kubeconfig: []byte(`{"apiVersion":"v1","kind":"Config"}`),
			wantCode:   "INVALID_CONTEXT",
		},
		{
			name: "missing target credential",
			kubeconfig: kubeconfig(t, server, func(_, user map[string]any) {
				delete(user, "token")
			}),
			wantCode: "MISSING_CREDENTIAL",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			targetClient, check := newTargetClient(tt.kubeconfig, server.URL, "", nil)
			assert.Nil(t, targetClient)
			assert.False(t, check.Passed)
			assert.Equal(t, tt.wantCode, check.Code)
		})
	}
}
