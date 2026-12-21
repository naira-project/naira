//go:build e2e

// Package e2e asserts against a live environment created by
// e2e/scripts/create-environment.sh --scenario handbook_sites. Excluded from the
// default `go test ./...` build via the e2e build tag — run explicitly with
// `go test -tags e2e ./e2e/handbook_sites/assert/...`.
//
// The scenario installs two handbooks, `starter` and `starter-two`, behind the
// chart's handbook gateway. The checks run at HTTP level: the test connects to the
// gateway through a port-forward and sets the Host header of the handbook it wants,
// as a browser would reach it by name. Deep links, anchors and search need a
// browser and stay manual.
package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	keycloakClientID     = "naira-portal"
	keycloakClientSecret = "naira-e2e-test-secret"
	keycloakUsername     = "testuser"
	keycloakPassword     = "testpass"
	keycloakRealm        = "naira"

	// Keep in sync with e2e/components/handbook-sites-values.yaml.
	handbookDomain = "handbook.localhost"
	handbookPort   = "3003"
	portalOrigin   = "http://localhost:3000"

	starterTitle = "Naira Handbook Starter"
)

var handbookIDs = []string{"starter", "starter-two"}

// TestMain waits until every handbook answers behind the gateway. The gateway is
// ready when it listens, but its health checks need a first round before it routes
// to a handbook, and it fetches Keycloak's keys on the first token.
func TestMain(m *testing.M) {
	if err := waitForHandbooks(context.Background(), 3*time.Minute); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func waitForHandbooks(ctx context.Context, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for _, id := range handbookIDs {
		for {
			err := handbookAnswers(ctx, id)
			if err == nil {
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("handbook %s did not answer behind the gateway in %s: %w", id, timeout, err)
			}
			time.Sleep(3 * time.Second)
		}
	}
	return nil
}

// handbookAnswers opens a session for the handbook and reads its metadata with it.
func handbookAnswers(ctx context.Context, id string) error {
	token, err := fetchToken(ctx)
	if err != nil {
		return err
	}
	status, header, _, err := sendGatewayRequest(ctx, http.MethodPost, id, "/_naira/session", map[string]string{"x-naira-token": token})
	if err != nil {
		return err
	}
	if status != http.StatusNoContent {
		return fmt.Errorf("opening a session: status %d", status)
	}
	cookie := strings.SplitN(header.Get("Set-Cookie"), ";", 2)[0]
	status, _, _, err = sendGatewayRequest(ctx, http.MethodGet, id, "/naira-handbook.json", map[string]string{"Cookie": cookie})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("reading the handbook metadata: status %d", status)
	}
	return nil
}

// ctx is t.Context() without its cancellation: that context is canceled before
// cleanup functions run, and the requests below are also made from one.
func ctx(t *testing.T) context.Context {
	return context.WithoutCancel(t.Context())
}

func httpClient() *http.Client {
	return &http.Client{Timeout: 10 * time.Second}
}

// fetchToken fetches an OAuth2 password-grant token from the realm keycloak.yaml
// imports. Its issuer is the in-cluster Keycloak address, which is also what the
// gateway is told to expect.
func fetchToken(ctx context.Context) (string, error) {
	form := url.Values{
		"grant_type":    {"password"},
		"client_id":     {keycloakClientID},
		"client_secret": {keycloakClientSecret},
		"username":      {keycloakUsername},
		"password":      {keycloakPassword},
	}
	tokenURL := fmt.Sprintf("%s/realms/%s/protocol/openid-connect/token", os.Getenv("KEYCLOAK_URL"), keycloakRealm)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("building the Keycloak token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("requesting a Keycloak token: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("requesting a Keycloak token: status %d", resp.StatusCode)
	}
	var body struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", fmt.Errorf("decoding the Keycloak token response: %w", err)
	}
	if body.AccessToken == "" {
		return "", errors.New("keycloak token response has no access_token")
	}
	return body.AccessToken, nil
}

func authToken(t *testing.T) string {
	t.Helper()
	token, err := fetchToken(ctx(t))
	require.NoError(t, err)
	return token
}

// sendGatewayRequest sends a request to the gateway for the handbook with the given
// id and returns the status, the headers and the body. headers are added as given.
func sendGatewayRequest(ctx context.Context, method, id, path string, headers map[string]string) (int, http.Header, string, error) {
	req, err := http.NewRequestWithContext(ctx, method, os.Getenv("HANDBOOK_GATEWAY_URL")+path, nil)
	if err != nil {
		return 0, nil, "", fmt.Errorf("building the gateway request: %w", err)
	}
	req.Host = fmt.Sprintf("%s.%s:%s", id, handbookDomain, handbookPort)
	for name, value := range headers {
		req.Header.Set(name, value)
	}

	resp, err := httpClient().Do(req)
	if err != nil {
		return 0, nil, "", fmt.Errorf("sending %s %s to the gateway: %w", method, path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, "", fmt.Errorf("reading the gateway response: %w", err)
	}
	return resp.StatusCode, resp.Header, string(body), nil
}

// gatewayRequest is sendGatewayRequest that fails the test on a transport error.
// It calls require, so it must not run inside an Eventually condition.
func gatewayRequest(t *testing.T, method, id, path string, headers map[string]string) (int, http.Header, string) {
	t.Helper()
	status, header, body, err := sendGatewayRequest(ctx(t), method, id, path, headers)
	require.NoError(t, err)
	return status, header, body
}

// sessionCookie returns the Cookie header for the session a Set-Cookie value opens.
func sessionCookie(t *testing.T, header http.Header) map[string]string {
	t.Helper()
	cookie := strings.SplitN(header.Get("Set-Cookie"), ";", 2)[0]
	require.True(t, strings.HasPrefix(cookie, "naira_handbook="), "Set-Cookie = %q", header.Get("Set-Cookie"))
	return map[string]string{"Cookie": cookie}
}

// signedIn opens a session for the handbook and returns its Cookie header.
func signedIn(t *testing.T, id string) map[string]string {
	t.Helper()
	status, header, _ := gatewayRequest(t, http.MethodPost, id, "/_naira/session", map[string]string{"x-naira-token": authToken(t)})
	require.Equal(t, http.StatusNoContent, status)
	return sessionCookie(t, header)
}

// Without a session the gateway sends the browser to the handbook's own sign-in page
// and shows none of the handbook.
func TestWithoutSessionTheHandbookAsksToSignIn(t *testing.T) {
	for _, id := range handbookIDs {
		t.Run(id, func(t *testing.T) {
			status, header, body := gatewayRequest(t, http.MethodGet, id, "/guide/getting-started", nil)

			assert.Equal(t, http.StatusUnauthorized, status)
			assert.Contains(t, body, "/_naira/bootstrap.html?return=")
			assert.NotContains(t, body, starterTitle)
			assert.Equal(t, "no-store", header.Get("Cache-Control"))
		})
	}
}

// The sign-in page and its scripts are open, or a signed-out frame could not sign in.
// The handbook's metadata is not.
func TestOnlyTheSignInPageIsOpen(t *testing.T) {
	status, _, body := gatewayRequest(t, http.MethodGet, "starter", "/_naira/bootstrap.html", nil)
	assert.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, "/_naira/assets/bootstrap.js")

	status, _, _ = gatewayRequest(t, http.MethodGet, "starter", "/naira-handbook.json", nil)
	assert.Equal(t, http.StatusUnauthorized, status)
}

// A real Keycloak token opens a session, and the cookie it sets opens the handbook.
func TestSessionOpensTheHandbook(t *testing.T) {
	for _, id := range handbookIDs {
		t.Run(id, func(t *testing.T) {
			token := authToken(t)
			status, header, _ := gatewayRequest(t, http.MethodPost, id, "/_naira/session", map[string]string{"x-naira-token": token})
			require.Equal(t, http.StatusNoContent, status)
			// No Domain attribute: the browser keeps the cookie for this handbook's address only.
			assert.Equal(t, "naira_handbook="+token+"; HttpOnly; SameSite=Lax; Path=/", header.Get("Set-Cookie"))

			cookie := sessionCookie(t, header)
			status, header, body := gatewayRequest(t, http.MethodGet, id, "/", cookie)
			assert.Equal(t, http.StatusOK, status)
			assert.Contains(t, body, starterTitle)
			assert.Equal(t, "frame-ancestors "+portalOrigin, header.Get("Content-Security-Policy"))
			assert.Empty(t, header.Get("Server"))

			status, _, body = gatewayRequest(t, http.MethodGet, id, "/naira-handbook.json", cookie)
			require.Equal(t, http.StatusOK, status)
			var metadata struct {
				Contract string `json:"contract"`
			}
			require.NoError(t, json.Unmarshal([]byte(body), &metadata))
			assert.Equal(t, "naira.handbook/v1alpha1", metadata.Contract)
		})
	}
}

// A token is not a way in anywhere but the session path.
func TestTokenIsAcceptedOnlyAsSessionCookie(t *testing.T) {
	token := authToken(t)
	for name, headers := range map[string]map[string]string{
		"Authorization":  {"Authorization": "Bearer " + token},
		"x-naira-token":  {"x-naira-token": token},
		"a broken token": {"Cookie": "naira_handbook=" + token[:len(token)-4] + "AAAA"},
	} {
		t.Run(name, func(t *testing.T) {
			status, _, _ := gatewayRequest(t, http.MethodGet, "starter", "/", headers)
			assert.Equal(t, http.StatusUnauthorized, status)
		})
	}
}

// A host that is no handbook's address gets nothing, with or without a session.
func TestUnknownHostIsNotFound(t *testing.T) {
	for name, headers := range map[string]map[string]string{
		"without a session": nil,
		"with a session":    {"Cookie": "naira_handbook=" + authToken(t)},
	} {
		t.Run(name, func(t *testing.T) {
			status, _, _ := gatewayRequest(t, http.MethodGet, "nope", "/", headers)
			assert.Equal(t, http.StatusNotFound, status)
		})
	}
}

func scaleHandbook(t *testing.T, id string, replicas int) {
	t.Helper()
	out, err := exec.CommandContext(ctx(t), "kubectl", "-n", os.Getenv("E2E_NAMESPACE"),
		"scale", "deploy/handbook-"+id, fmt.Sprintf("--replicas=%d", replicas)).CombinedOutput()
	require.NoErrorf(t, err, "kubectl scale: %s", out)
}

// assertHandbookStatus asserts the status of the handbook's start page. It reports a
// failed request to c instead of stopping, so it can run inside EventuallyWithT.
func assertHandbookStatus(ctx context.Context, c assert.TestingT, id string, cookie map[string]string, want int) {
	status, _, _, err := sendGatewayRequest(ctx, http.MethodGet, id, "/", cookie)
	if assert.NoError(c, err) {
		assert.Equal(c, want, status)
	}
}

// A handbook that is down shows its own degraded page on its own address and takes
// no other handbook with it.
func TestStoppedHandbookShowsDegradedPageAndOthersKeepWorking(t *testing.T) {
	cookies := map[string]map[string]string{
		"starter":     signedIn(t, "starter"),
		"starter-two": signedIn(t, "starter-two"),
	}
	status, _, _ := gatewayRequest(t, http.MethodGet, "starter-two", "/", cookies["starter-two"])
	require.Equal(t, http.StatusOK, status)

	scaleHandbook(t, "starter-two", 0)
	t.Cleanup(func() {
		scaleHandbook(t, "starter-two", 1)
		assert.EventuallyWithT(t, func(c *assert.CollectT) {
			assertHandbookStatus(ctx(t), c, "starter-two", cookies["starter-two"], http.StatusOK)
		}, 2*time.Minute, time.Second, "starter-two did not come back")
	})

	require.EventuallyWithT(t, func(c *assert.CollectT) {
		assertHandbookStatus(ctx(t), c, "starter-two", cookies["starter-two"], http.StatusServiceUnavailable)
	}, 2*time.Minute, time.Second, "starter-two did not show the degraded page")

	status, header, body := gatewayRequest(t, http.MethodGet, "starter-two", "/", cookies["starter-two"])
	assert.Equal(t, http.StatusServiceUnavailable, status)
	assert.Contains(t, body, "<h1>Handbook Starter Two is unavailable</h1>")
	assert.NotContains(t, body, starterTitle)
	assert.Equal(t, "no-store", header.Get("Cache-Control"))

	status, _, _ = gatewayRequest(t, http.MethodGet, "starter", "/", cookies["starter"])
	assert.Equal(t, http.StatusOK, status)
}

// The portal links every installed handbook at its own address.
func TestPortalListsTheHandbooks(t *testing.T) {
	resp, err := httpClient().Get(os.Getenv("PORTAL_URL") + "/rest/config")
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var config struct {
		Providers []struct {
			Nodes []struct {
				ViewURL string `json:"viewUrl"`
			} `json:"nodes"`
		} `json:"providers"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&config))

	var viewURLs []string
	for _, p := range config.Providers {
		for _, n := range p.Nodes {
			viewURLs = append(viewURLs, n.ViewURL)
		}
	}
	// No trailing slash: Luigi appends "/:virtualSegment_1" to the url of a virtual tree.
	assert.Subset(t, viewURLs, []string{
		"http://starter.handbook.localhost:3003",
		"http://starter-two.handbook.localhost:3003",
	})
}
