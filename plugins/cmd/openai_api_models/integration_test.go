// Integration test for the openai_api_models plugin.
// See the godoc of TestOpenAIAPIModels_Integration for more details.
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
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/naira-project/naira/plugins/pkg/oidctest"
)

const (
	integrationTestTimeout = 5 * time.Minute
	readinessTimeout       = 30 * time.Second
	dialAttemptTimeout     = time.Second
	pollInterval           = 200 * time.Millisecond

	pluginConnectionTimeout = 20 * time.Second
	pluginRunTimeout        = 30 * time.Second

	llamaCppAPIKey = "test-llamacpp-apikey"
)

// TestOpenAIAPIModels_Integration_LlamaCpp tests a real binary of the
// openai_api_models plugin against its "neighbor" components:
//
//   - a real binary of the catalog,
//   - a real llama.cpp server (chosen as another widely used, real
//     implementation of an OpenAI API-compatible /v1/models endpoint, distinct
//     from LiteLLM in how it reports models: through --alias, and with a
//     fixed "llamacpp" owned_by).
//
// The plugin & catalog binaries are built as part of the test (should be
// mostly cached on repeated runs).
//
// Test input: llama.cpp is started with the tiny "stories260K" placeholder
// model (llama.cpp's own CI test model) and a predefined API key.
//
// Test output assertion: the catalog API should show 1 Model node, with an
// "owned_by" property of "llamacpp".
func TestOpenAIAPIModels_Integration_LlamaCpp(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	ctx, cancel := context.WithTimeout(t.Context(), integrationTestTimeout)
	defer cancel()

	// Start a real llama.cpp server, seeded with a tiny dummy model. The
	// model is baked into the image via llamaCppDockerfile rather than
	// mounted from the host: Docker then caches the download as an image
	// layer (keyed on the Dockerfile content), so repeated test runs don't
	// re-download it, without leaving anything in a host-side cache
	// directory.
	dockerfileDir := t.TempDir()
	const llamaCppPort = "8080/tcp"
	require.NoError(t, os.WriteFile(filepath.Join(dockerfileDir, "Dockerfile"), []byte(`
FROM ghcr.io/ggml-org/llama.cpp:server-b11096

# Download a tiny ~1.2MB model (used in llama.cpp's own CI).
RUN mkdir -p /models && \
  curl -fsSL -o /models/test-model.gguf \
    https://huggingface.co/ggml-org/models/resolve/499bc8821c6b12b4e53c5bffcb21ec206f212d81/tinyllamas/stories260K.gguf
`), 0o600), "writing llama.cpp Dockerfile")
	llamaCppCtr, err := testcontainers.Run(ctx, "",
		testcontainers.WithDockerfile(testcontainers.FromDockerfile{
			Context: dockerfileDir,
		}),
		testcontainers.WithExposedPorts(llamaCppPort),
		testcontainers.WithCmd(
			"-m", "/models/test-model.gguf",
			"--host", "0.0.0.0",
			"--port", "8080",
			"--alias", "test-model-name",
			"--api-key", llamaCppAPIKey,
			"--no-webui",
			// Flags below ported from "tinyllama2" in https://github.com/ggml-org/llama.cpp/blob/806eee9841de5f2c20f9d43914117f157d2baacc/tools/server/tests/utils.py#L543
			// (Small values to keep memory usage low.)
			"--ctx-size", "512",
			"--batch-size", "32",
			"--parallel", "1", // smaller than in ggml-org tests as we don't even need to access the model
			"--n-predict", "64",
		),
		testcontainers.WithWaitStrategy(wait.ForHTTP("/health").WithPort(llamaCppPort)),
	)
	require.NoError(t, err, "starting llama.cpp container")
	t.Cleanup(func() { _ = llamaCppCtr.Terminate(context.Background()) })
	llamaCppBaseURL, err := llamaCppCtr.PortEndpoint(ctx, llamaCppPort, "http")
	require.NoError(t, err, "getting llama.cpp endpoint")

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
	buildAndStart(ctx, t, "github.com/naira-project/naira/plugins/cmd/openai_api_models", []string{
		"PORT=" + fmt.Sprint(pluginPort),
		"PATH_PREFIX=llamacpp1",
		"OPENAI_API_MODELS_BASE_URL=" + llamaCppBaseURL,
		"OPENAI_API_MODELS_API_KEY=" + llamaCppAPIKey,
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
  openai_api_models:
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
	// Verify nodes in the catalog API.
	//

	type node struct {
		Kind         string        `json:"kind"`
		Path         string        `json:"path"`
		PluginClaims []pluginClaim `json:"pluginClaims"`
	}
	nodes, status := doJSON[struct {
		Nodes []node `json:"nodes"`
	}](ctx, t, http.MethodGet, catalogBaseURL+"/v1/nodes", token)
	assert.Equal(t, http.StatusOK, status, "GET /v1/nodes")
	require.Len(t, nodes.Nodes, 1)
	n := nodes.Nodes[0]
	assert.Equal(t, "model", n.Kind)
	assert.Equal(t, "llamacpp1/test-model-name", n.Path)
	require.Len(t, n.PluginClaims, 1)
	props := n.PluginClaims[0].Props

	// llama.cpp's /v1/models response carries fields beyond the well-known
	// ones (see openaiutil's TestGetModels_LlamacppResponseWithComplexExtras):
	// an "aliases" array, and a "meta" object with model file details. Verify
	// those extras made it through to node properties as well, with the
	// "meta" object flattened into dotted-path properties.
	assert.Subset(t, props, map[string]string{
		"owned_by":      "llamacpp",
		"aliases":       `["test-model-name"]`,
		"meta.n_params": "292800",
		"meta.size":     "1171200",
		"meta.ftype":    "(guessed) all F32",
	})
}

type pluginClaim struct {
	Plugin string            `json:"plugin"`
	Props  map[string]string `json:"props"`
}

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

func requestPluginRun(ctx context.Context, t *testing.T, catalogBaseURL, token string) string {
	t.Helper()

	op, status := doJSON[apiOperation](ctx, t, http.MethodPost, catalogBaseURL+"/v1/plugins/openai_api_models:run", token)
	require.Equal(t, http.StatusAccepted, status, "POST /v1/plugins/openai_api_models:run")
	require.NotEmpty(t, op.Name)
	return op.Name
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
