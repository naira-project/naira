// Integration test for the github plugin.
// See the godoc of TestGithub_Integration for more details.
//
// For an overview on integration tests philosophy in the project,
// see: docs/integration-tests.md.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/k3s"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/naira-project/naira/plugins/pkg/oidctest"
)

const (
	integrationTestTimeout = 5 * time.Minute
	readinessTimeout       = 30 * time.Second
	dialAttemptTimeout     = time.Second
	pollInterval           = 200 * time.Millisecond

	pluginConnectionTimeout = 20 * time.Second
	pluginRunTimeout        = 30 * time.Second

	k3sImage = "rancher/k3s:v1.28.2-k3s1"
)

// TestGithub_Integration tests a real binary of the GitHub plugin
// against its "neighbor" components:
//
//   - the real GitHub API (api.github.com),
//   - a real "gh" CLI, performing real "gh attestation verify" calls,
//   - a real binary of the catalog,
//   - a real kubernetes cluster (k3s).
//
// It requires:
//
//   - a "gh" binary available on PATH,
//   - a GITHUB_TOKEN environment variable with a valid GitHub token (a
//     classic token with no selected scopes is sufficient); the test
//     fails if either of these is missing
//   - github.com/naira-project/naira to be a real, public repository with
//     a top-level CODEOWNERS "*" rule, and one attested image
//     published to ghcr.io/naira-project/naira.
//
// The plugin & catalog binaries are built as part of the test (should be
// mostly cached on repeated runs).
//
// Test input: the k3s cluster is seeded with four Deployments:
//   - one running the attested image (single container),
//   - one running an unattested image (single container),
//   - one running an image on ghcr.io under a different, made-up org
//   - one running two containers.
//
// Test output assertion: only the attested Deployment should end up linked to the
// git_repository node via the catalog API. That repository node should also be linked
// to its two CODEOWNERS-derived owners
func TestGithub_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	githubToken := os.Getenv("GITHUB_TOKEN")
	if githubToken == "" {
		t.Fatal("GITHUB_TOKEN is not set. Either set GITHUB_TOKEN " +
			"(a classic token with no scopes is enough), or disable this test: " +
			"go test ./... -skip 'TestGithub_Integration'")
	}

	ghPath, err := exec.LookPath("gh")
	if err != nil {
		t.Fatal("gh CLI not found on PATH. Install project tools with mise " +
			"(see the mise instructions in README.md), or disable this test: " +
			"go test ./... -skip 'TestGithub_Integration'")
	}

	ctx, cancel := context.WithTimeout(t.Context(), integrationTestTimeout)
	defer cancel()

	const (
		// naira... are our real GitHub repository data used
		// to exercise attestation verification, repo metadata and CODEOWNERS
		// lookup against the real GitHub API
		nairaOrg         = "naira-project"
		nairaRepo        = "naira"
		nairaImagePrefix = "ghcr.io/" + nairaOrg + "/naira-catalog:"

		// attestedImage identifies an image published from a main branch commit, on 25 Aug 2026.
		// The image has a GitHub artifact attestation created by Naira's
		// "Dev Publish" workflow.
		// See: https://github.com/naira-project/naira/attestations/49777757
		attestedImage = nairaImagePrefix + "sha-e6093a9"
		// unattestedImage identifies an older image published before the
		// attestation provenance action was enabled.
		unattestedImage = nairaImagePrefix + "sha-c8b0666"

		// otherOrgImage doesn't need to exist for real
		otherOrgImage = "ghcr.io/other-org/service:v1"
	)

	// Start kubernetes (k3s), seeded with four Deployments.
	kubeconfigPath, clusterID := startK3s(ctx, t,
		newDeploymentWithImages("app-attested", attestedImage),
		newDeploymentWithImages("app-unattested", unattestedImage),
		newDeploymentWithImages("app-other-org", otherOrgImage),
		newDeploymentWithImages("app-multi-container", attestedImage, unattestedImage),
	)

	// Start a mock OIDC (i.e. Keycloak-like) server.
	oidc := oidctest.New(t, "test-realm")

	postgresContainer, err := postgres.Run(ctx, "postgres:18.6",
		postgres.WithDatabase("catalog"),
		postgres.WithUsername("catalog"),
		postgres.WithPassword("catalog"),
		postgres.BasicWaitStrategies(),
	)
	require.NoError(t, err, "starting postgres container")
	t.Cleanup(func() { _ = postgresContainer.Terminate(context.Background()) })
	postgresURL, err := postgresContainer.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err, "getting postgres connection string")

	// Build and start the plugin.
	pluginPort := findFreePort(t)
	buildAndStart(ctx, t, "github.com/naira-project/naira/plugins/cmd/github", []string{
		"PORT=" + fmt.Sprint(pluginPort),
		"KUBECONFIG=" + kubeconfigPath,
		"GITHUB_ORG=" + nairaOrg,
		"GITHUB_TOKEN=" + githubToken,
		"GH_CLI_PATH=" + ghPath,
	})
	pluginAddr := fmt.Sprintf("127.0.0.1:%d", pluginPort)
	require.Eventually(t, func() bool {
		return checkTCPReady(ctx, pluginAddr)
	}, readinessTimeout, pollInterval, "plugin at %s didn't start accepting connections", pluginAddr)

	// Build and start catalog.
	catalogPort := findFreePort(t)
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(configPath, []byte(fmt.Sprintf(`
plugins:
  github:
    address: "%s"
`, pluginAddr)), 0o600), "writing config.yaml")
	buildAndStart(ctx, t, "github.com/naira-project/naira/catalog/cmd/catalog", []string{
		"PORT=" + fmt.Sprint(catalogPort),
		"POSTGRES_URL=" + postgresURL,
		"PLUGIN_CONFIG_FILE=" + configPath,
		"PLUGIN_CONNECTION_TIMEOUT=" + pluginConnectionTimeout.String(),
		"PLUGIN_TIMEOUT=" + pluginRunTimeout.String(),
		"KEYCLOAK_BASE_URL=" + oidc.BaseURL,
		"KEYCLOAK_REALM=test-realm",
		"KEYCLOAK_ISSUER=" + oidc.Issuer,
	})
	catalogBaseURL := fmt.Sprintf("http://127.0.0.1:%d", catalogPort)
	require.Eventually(t, func() bool {
		return checkHTTPReady(ctx, catalogBaseURL+"/healthz")
	}, readinessTimeout, pollInterval, "catalog didn't become ready")

	// Generate an access token for authenticating to catalog's HTTP API.
	token := oidc.SignAccessToken(t, "test-user")

	// Trigger a run of the plugin through the catalog, and wait for the
	// operation to succeed.
	operationID := requestPluginRun(ctx, t, catalogBaseURL, token)
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		op, status := doJSON[apiOperation](ctx, c, http.MethodGet, catalogBaseURL+"/v1/operations/"+operationID, token)
		assert.Equal(c, http.StatusOK, status, "GET /v1/operations/%s", operationID)
		assert.True(c, op.Done, operationErrorMessage(op))
		assert.NotNil(c, op.Response, operationErrorMessage(op))
	}, readinessTimeout, pollInterval, "operation %q didn't succeed", operationID)

	//
	// Verify nodes & relations in the catalog API.
	//

	var (
		wantRepoPath            = "github.com/" + nairaOrg + "/" + nairaRepo
		wantDeplPath            = clusterID + "/default/app-attested"
		wantOwnerDevPath        = "github.com/@naira-project/dev"
		wantOwnerMaintainerPath = "github.com/@naira-project/maintainer"
	)

	type node struct {
		Kind string `json:"kind"`
		Path string `json:"path"`
	}
	nodes, status := doJSON[struct {
		Nodes []node `json:"nodes"`
	}](ctx, t, http.MethodGet, catalogBaseURL+"/v1/nodes", token)
	assert.Equal(t, http.StatusOK, status, "GET /v1/nodes")
	// TODO: when catalog API allows filtering by path prefix, switch to assert.ElementsMatch
	// (Currently, there are extra namespaces and nodes from k8s in the response.)
	assert.Subset(t, nodes.Nodes, []node{
		{Kind: "git_repository", Path: wantRepoPath},
		{Kind: "deployment", Path: wantDeplPath},
		{Kind: "owner", Path: wantOwnerDevPath},
		{Kind: "owner", Path: wantOwnerMaintainerPath},
	})

	type relation struct {
		Kind     string `json:"kind"`
		FromNode string `json:"fromNode"`
		ToNode   string `json:"toNode"`
	}
	relations, status := doJSON[struct {
		Relations []relation `json:"relations"`
	}](ctx, t, http.MethodGet, catalogBaseURL+"/v1/relations", token)
	assert.Equal(t, http.StatusOK, status, "GET /v1/relations")
	assert.ElementsMatch(t, relations.Relations, []relation{
		{
			Kind:     "built_from",
			FromNode: "nodes/deployment/" + wantDeplPath,
			ToNode:   "nodes/git_repository/" + wantRepoPath,
		},
		{
			Kind:     "owned_by",
			FromNode: "nodes/git_repository/" + wantRepoPath,
			ToNode:   "nodes/owner/" + wantOwnerDevPath,
		},
		{
			Kind:     "owned_by",
			FromNode: "nodes/git_repository/" + wantRepoPath,
			ToNode:   "nodes/owner/" + wantOwnerMaintainerPath,
		},
	})
}

// -----------------------------------------------------------------------------
// Test Helpers (Specific to github plugin test)
// -----------------------------------------------------------------------------

func newDeploymentWithImages(name string, images ...string) *appsv1.Deployment {
	containers := make([]corev1.Container, 0, len(images))
	for i, image := range images {
		containers = append(containers, corev1.Container{
			Name:  fmt.Sprintf("container-%d", i),
			Image: image,
		})
	}
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: appsv1.DeploymentSpec{
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{"app": name},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{"app": name},
				},
				Spec: corev1.PodSpec{Containers: containers},
			},
		},
	}
}

// -----------------------------------------------------------------------------
// Test Helpers (Copied from depl_calls_svc integration test with small adjustments)
// -----------------------------------------------------------------------------

// startK3s starts a k3s container seeded with deployments, and returns a
// kubeconfig file path for that cluster plus its cluster ID (the
// kube-system namespace UID).
func startK3s(ctx context.Context, t *testing.T, deployments ...*appsv1.Deployment) (kubeconfigPath, clusterID string) {
	t.Helper()

	k3sContainer, err := k3s.Run(ctx, k3sImage,
		// Trim optional components we don't need, to reduce the container's
		// resource footprint.
		testcontainers.WithCmdArgs(
			"--disable=metrics-server",
			"--disable=servicelb",
			"--disable=local-storage",
		),
	)
	require.NoError(t, err, "starting k3s container")
	t.Cleanup(func() { _ = k3sContainer.Terminate(context.Background()) })

	kubeconfig, err := k3sContainer.GetKubeConfig(ctx)
	require.NoError(t, err, "getting k3s kubeconfig")

	kubeconfigPath = filepath.Join(t.TempDir(), "kubeconfig.yaml")
	require.NoError(t, os.WriteFile(kubeconfigPath, kubeconfig, 0o600))

	restConfig, err := clientcmd.RESTConfigFromKubeConfig(kubeconfig)
	require.NoError(t, err)
	clientset, err := kubernetes.NewForConfig(restConfig)
	require.NoError(t, err)

	ns, err := clientset.CoreV1().Namespaces().Get(ctx, "kube-system", metav1.GetOptions{})
	require.NoError(t, err, "getting kube-system namespace")
	clusterID = string(ns.UID)

	for _, d := range deployments {
		_, err = clientset.AppsV1().Deployments(d.Namespace).Create(ctx, d, metav1.CreateOptions{})
		require.NoError(t, err, "creating deployment %s", d.Name)
	}

	return kubeconfigPath, clusterID
}

func requestPluginRun(ctx context.Context, t *testing.T, catalogBaseURL, token string) string {
	t.Helper()

	op, status := doJSON[apiOperation](ctx, t, http.MethodPost, catalogBaseURL+"/v1/plugins/github:run", token)
	require.Equal(t, http.StatusAccepted, status, "POST /v1/plugins/github:run")
	require.NotEmpty(t, op.Name)
	return op.Name
}

// -----------------------------------------------------------------------------
// Test Helpers (Copied from depl_calls_svc integration test)
// -----------------------------------------------------------------------------

// buildAndStart builds pkg, trying to use the same command line used in our
// Dockerfiles, then starts the resulting binary as a background process with
// extraEnv appended to the current environment. The process is killed if ctx
// is done or on test cleanup.
func buildAndStart(ctx context.Context, t *testing.T, pkg string, extraEnv []string) {
	t.Helper()

	binary := filepath.Join(t.TempDir(), filepath.Base(pkg))

	build := exec.CommandContext(ctx, "go", "build", "-trimpath", "-o", binary, pkg)
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	output, err := build.CombinedOutput()
	require.NoError(t, err, "building %s:\n%s", pkg, output)

	run := exec.CommandContext(ctx, binary)
	run.Env = append(os.Environ(), extraEnv...)
	run.Stdout = os.Stdout
	run.Stderr = os.Stderr
	require.NoError(t, run.Start(), "starting %s", binary)
	t.Cleanup(func() {
		_ = run.Process.Kill()
		_ = run.Wait()
	})
}

func findFreePort(t *testing.T) int {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// checkTCPReady reports whether addr accepts a connection within
// dialAttemptTimeout.
func checkTCPReady(ctx context.Context, addr string) bool {
	ctx, cancel := context.WithTimeout(ctx, dialAttemptTimeout)
	defer cancel()

	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// checkHTTPReady reports whether a GET to url succeeds with a 200 within
// dialAttemptTimeout.
func checkHTTPReady(ctx context.Context, url string) bool {
	ctx, cancel := context.WithTimeout(ctx, dialAttemptTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

type apiOperation struct {
	Name     string `json:"name"`
	Done     bool   `json:"done"`
	Response *struct {
		NodesUpserted     int `json:"nodesUpserted"`
		RelationsUpserted int `json:"relationsUpserted"`
	} `json:"response,omitempty"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func operationErrorMessage(op apiOperation) string {
	if op.Error == nil {
		return ""
	}
	return op.Error.Message
}

func doJSON[T any](ctx context.Context, t require.TestingT, method, url, token string) (T, int) {
	if h, ok := t.(interface{ Helper() }); ok {
		h.Helper()
	}

	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	var v T
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err, "reading response body: %s", string(body))
	require.NoError(t, json.Unmarshal(body, &v), "unmarshaling response body: %s", string(body))
	return v, resp.StatusCode
}
