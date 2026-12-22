package kubeaccess

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

func TestPrepareKubeconfigSelectsOnlyRequestedContextWithoutNetwork(t *testing.T) {
	// Given a kubeconfig with two contexts:
	//
	//   test   -> cluster: target, user: reader  (requested)
	//   unused -> cluster: unused, user: unused  (current-context)
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("preparing an upload must not contact the target")
	}))
	defer server.Close()
	config, err := clientcmd.Load(kubeconfig(t, server, nil))
	require.NoError(t, err)
	config.Contexts["unused"] = &clientcmdapi.Context{Cluster: "unused", AuthInfo: "unused"}
	config.Clusters["unused"] = &clientcmdapi.Cluster{Server: "https://unused.example.com"}
	config.AuthInfos["unused"] = &clientcmdapi.AuthInfo{Token: "unused-private-token"}
	config.CurrentContext = "unused"
	data, err := clientcmd.Write(*config)
	require.NoError(t, err)
	// A missing context must not fall back to the current one.
	_, _, _, err = PrepareKubeconfig(data, "missing")
	require.ErrorIs(t, err, ErrInvalidKubeconfig)

	// When the user selects "test", we keep only that context, its cluster and its user.
	prepared, endpoint, selected, err := PrepareKubeconfig(data, "test")
	require.NoError(t, err)
	assert.Equal(t, server.URL, endpoint)
	assert.Equal(t, "test", selected)
	assert.NotContains(t, string(prepared), "unused")
	parsed, err := clientcmd.Load(prepared)
	require.NoError(t, err)
	assert.Equal(t, "test", parsed.CurrentContext)
	assert.Equal(t, map[string]*clientcmdapi.Context{
		"test": config.Contexts["test"],
	}, parsed.Contexts)
	assert.Equal(t, map[string]*clientcmdapi.Cluster{
		"target": config.Clusters["target"],
	}, parsed.Clusters)
	assert.Equal(t, map[string]*clientcmdapi.AuthInfo{
		"reader": config.AuthInfos["reader"],
	}, parsed.AuthInfos)
}

func TestPrepareKubeconfigRejectsUnsafeAndOversizedInput(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("invalid upload must not contact the target")
	}))
	defer server.Close()
	for _, data := range [][]byte{
		nil,
		[]byte("private-invalid-input"),
		make([]byte, MaxKubeconfigBytes+1),
		kubeconfig(t, server, func(cluster, _ map[string]any) { cluster["insecure-skip-tls-verify"] = true }),
		kubeconfig(t, server, func(_, user map[string]any) { user["exec"] = map[string]any{"command": "private-command"} }),
	} {
		prepared, endpoint, selected, err := PrepareKubeconfig(data, "")
		require.ErrorIs(t, err, ErrInvalidKubeconfig)
		assert.NotContains(t, err.Error(), "private-")
		assert.Nil(t, prepared)
		assert.Empty(t, endpoint)
		assert.Empty(t, selected)
	}
}
