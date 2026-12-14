package kubeaccess

import (
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/rest"
)

func TestTargetPolicyRejectsLocalMetadataAndNairaAddresses(t *testing.T) {
	policy := TargetPolicy{BlockedEndpoints: []string{"https://10.96.0.1"}}
	config := &rest.Config{Host: "https://target.example.com"}
	policy.apply(config)
	for _, address := range []string{"127.0.0.1:443", "[::1]:443", "169.254.169.254:443", "[fe80::1]:443", "[fd00:ec2::254]:443", "100.100.100.200:443", "10.96.0.1:6443", "0.0.0.0:443"} {
		conn, err := config.Dial(t.Context(), "tcp", address)
		require.ErrorIs(t, err, ErrTargetNotAllowed)
		assert.Nil(t, conn)
	}
	for _, ip := range []string{"10.20.0.1", "192.168.10.1", "172.16.0.1", "fd00::1"} {
		assert.False(t, unsafeTarget(netip.MustParseAddr(ip)), "private external clusters remain supported")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTargetPolicyRejectsCrossEndpointRedirectBeforeSendingCredentials(t *testing.T) {
	// Given a redirect from the registered endpoint, the credentials must not follow it to another endpoint.
	transport := &endpointTransport{
		endpoint: "https://cluster.example.com:6443",
		next: roundTripFunc(func(*http.Request) (*http.Response, error) {
			t.Fatal("redirect must not reach the transport")
			return nil, nil
		}),
	}
	for _, address := range []string{"http://cluster.example.com:6443", "https://other.example.com", "https://cluster.example.com:443"} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, nil)
		require.NoError(t, err)
		_, err = transport.RoundTrip(request)
		require.ErrorIs(t, err, ErrTargetNotAllowed)
	}
}

func TestBlockedTargetHasActionableSafeResult(t *testing.T) {
	// Given a blocked target, the report should explain the policy failure without exposing request details.
	err := &url.Error{
		Op:  "Get",
		URL: "https://private-endpoint.example.com/version",
		Err: fmt.Errorf("private-network-details: %w", ErrTargetNotAllowed),
	}
	assert.Equal(t, Check{
		Name:    "connection",
		Code:    "TARGET_NOT_ALLOWED",
		Message: "The target address or redirect is blocked. Use a cluster endpoint reachable from the Naira backend; localhost and loopback addresses refer to the backend itself.",
	}, outcome("connection", "unused", err))
}
