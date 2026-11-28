package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Nerzal/gocloak/v13"
	"github.com/naira-project/naira/catalog/internal/auth/keycloak"
	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/naira-project/naira/catalog/internal/clusterregistry/connectiontest"
	"github.com/naira-project/naira/catalog/internal/clusters"
	"github.com/naira-project/naira/plugins/pkg/oidctest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/kubernetes/fake"
)

// TestLiveClusterConnection checks two disposable clusters. See docs/workspaces.md for setup.
func TestLiveClusterConnection(t *testing.T) {
	directory := os.Getenv("NAIRA_LIVE_KUBECONFIG_DIR")
	if testing.Short() || directory == "" {
		t.Skip("run scripts/test-workspace-clusters.sh for live checks")
	}
	// Given real target APIs, use in-memory metadata and a fake Secret store for Naira itself.
	client := fake.NewClientset()
	kubeconfigs := connectiontest.NewManagedKubeconfigStore(client.CoreV1().Secrets("credentials"))
	store := clusterregistry.NewMemoryStore()
	service := clusterregistry.NewService(store)
	// The host-side harness connects to kind's loopback ports; production upload policy is unchanged.
	tester := connectiontest.NewKubernetesTester(kubeconfigs.LoadKubeconfig)
	connectionTests := connectiontest.NewService(service, store, tester.ProbeConnection)
	oidc := oidctest.New(t, "live-cluster")
	router, err := NewRouter(nil, nil, nil, nil, keycloak.Config{
		Client: gocloak.NewClient(oidc.BaseURL),
		Realm:  "live-cluster",
		Issuer: oidc.Issuer,
	}, &clusters.Registry{
		Registrations:   service,
		ConnectionTests: connectionTests,
		Uploads:         clusters.NewUploadService(service, store, kubeconfigs, tester.ProbeConnection),
	})
	require.NoError(t, err)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	alice := oidc.SignAccessToken(t, "alice")
	bob := oidc.SignAccessToken(t, "bob")
	call := func(token, method, path, body string, wantStatus int, result any) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+token)
		response, err := server.Client().Do(req)
		require.NoError(t, err)
		defer response.Body.Close()
		require.Equal(t, wantStatus, response.StatusCode, "%s %s", method, path)
		if result != nil {
			require.NoError(t, json.NewDecoder(response.Body).Decode(result))
			return
		}
		_, err = io.Copy(io.Discard, response.Body)
		require.NoError(t, err)
	}
	fixture := func(name, file string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(directory, file+".kubeconfig"))
		require.NoError(t, err)
		defer clear(data)
		body, err := json.Marshal(registrationRequest{Name: name, Kubeconfig: string(data)})
		require.NoError(t, err)
		defer clear(body)
		return string(body)
	}

	const workspaces = "/v1/workspaces"
	var workspaceA, workspaceB workspaceResource
	call(alice, http.MethodPost, workspaces, `{"name":"A"}`, http.StatusCreated, &workspaceA)
	call(bob, http.MethodPost, workspaces, `{"name":"B"}`, http.StatusCreated, &workspaceB)
	baseA := workspaces + "/" + workspaceA.ID + "/registrations"
	baseB := workspaces + "/" + workspaceB.ID + "/registrations"
	var first, second registrationResource
	call(alice, http.MethodPost, baseA, fixture("first", "a-reader"), http.StatusCreated, &first)
	call(bob, http.MethodPost, baseB, fixture("second", "b-reader"), http.StatusCreated, &second)
	firstPath, secondPath := baseA+"/"+first.ID.String(), baseB+"/"+second.ID.String()
	assert.Equal(t, clusterregistry.ValidationPending, first.ValidationStatus)
	assert.Equal(t, clusterregistry.ValidationPending, second.ValidationStatus)
	var firstReport, secondReport clusterregistry.ValidationResult
	call(alice, http.MethodPost, firstPath+":test", "", http.StatusOK, &firstReport)
	call(bob, http.MethodPost, secondPath+":test", "", http.StatusOK, &secondReport)
	require.Equal(t, clusterregistry.ValidationReady, firstReport.Status)
	require.Equal(t, clusterregistry.ValidationReady, secondReport.Status)
	require.NotEqual(t, firstReport.KubeSystemUID, secondReport.KubeSystemUID)
	call(bob, http.MethodGet, firstPath, "", http.StatusNotFound, nil)
	call(bob, http.MethodPut, firstPath, `{}`, http.StatusNotFound, nil)

	// When the owner rotates to another reader on A, the same registration remains ready.
	call(alice, http.MethodPut, firstPath, fixture("first", "a-rotated"), http.StatusNoContent, nil)
	var rotated registrationResource
	call(alice, http.MethodGet, firstPath, "", http.StatusOK, &rotated)
	assert.Equal(t, first.ID, rotated.ID)
	assert.Equal(t, first.WorkspaceID, rotated.WorkspaceID)
	assert.Equal(t, firstReport.KubeSystemUID, rotated.KubeSystemUID)
	require.Equal(t, clusterregistry.ValidationReady, rotated.ValidationStatus)
	require.NotNil(t, rotated.LastValidation)

	// Then neither a different installation nor missing permissions can displace the active credential.
	for _, tt := range []struct{ file, code string }{
		{file: "b-reader", code: "CLUSTER_CHANGED"},
		{file: "a-no-services", code: "FORBIDDEN"},
	} {
		var rejected struct {
			Validation clusterregistry.ValidationResult `json:"validation"`
		}
		call(alice, http.MethodPut, firstPath, fixture("rejected", tt.file), http.StatusUnprocessableEntity, &rejected)
		require.NotEmpty(t, rejected.Validation.Checks)
		assert.Equal(t, tt.code, rejected.Validation.Checks[len(rejected.Validation.Checks)-1].Code)
		var current registrationResource
		call(alice, http.MethodGet, firstPath, "", http.StatusOK, &current)
		assert.Equal(t, rotated, current)
	}
	call(alice, http.MethodPost, firstPath+":test", "", http.StatusOK, &firstReport)
	assert.Equal(t, clusterregistry.ValidationReady, firstReport.Status)
}
