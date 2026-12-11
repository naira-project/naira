package kubeaccess

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"k8s.io/client-go/rest"
)

var ErrTargetNotAllowed = errors.New("target endpoint is not allowed")

// TargetPolicy restricts uploaded connections. Private cluster addresses remain supported.
// BlockedEndpoints must include Naira's own Kubernetes API endpoint.
type TargetPolicy struct {
	BlockedEndpoints []string
}

func unsafeTarget(address netip.Addr) bool {
	address = address.Unmap()
	// These cloud metadata addresses are not covered by loopback or link-local checks.
	return !address.IsGlobalUnicast() || address.IsLoopback() || address.IsLinkLocalUnicast() ||
		address == netip.MustParseAddr("100.100.100.200") || address == netip.MustParseAddr("fd00:ec2::254")
}

func (p TargetPolicy) apply(config *rest.Config) {
	config.Dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, fmt.Errorf("parse target address: %w", ErrInvalidKubeconfig)
		}
		addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil || len(addresses) == 0 {
			return nil, fmt.Errorf("resolve target address: %w", ErrInvalidKubeconfig)
		}
		// Reject mixed DNS answers too, rather than choosing one apparently safe address.
		for _, ip := range addresses {
			if unsafeTarget(ip) {
				return nil, fmt.Errorf("check target address: %w", ErrTargetNotAllowed)
			}
		}
		// Compare resolved IPs as well as names: aliases must not bypass the blocked endpoint list.
		blocked := make(map[netip.Addr]bool)
		for _, endpoint := range p.BlockedEndpoints {
			u, err := url.Parse(endpoint)
			if err != nil || u.Hostname() == "" {
				return nil, fmt.Errorf("parse blocked endpoint: %w", ErrInvalidKubeconfig)
			}
			if strings.EqualFold(host, u.Hostname()) {
				return nil, fmt.Errorf("target is Naira's Kubernetes API: %w", ErrTargetNotAllowed)
			}
			addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
			if err != nil {
				return nil, fmt.Errorf("resolve blocked endpoint: %w", ErrInvalidKubeconfig)
			}
			for _, ip := range addresses {
				blocked[ip.Unmap()] = true
			}
		}
		for _, ip := range addresses {
			if blocked[ip.Unmap()] {
				return nil, fmt.Errorf("check target address: %w", ErrTargetNotAllowed)
			}
		}
		// Dial the checked IP, not the hostname, to prevent DNS rebinding.
		dialer := net.Dialer{Timeout: 8 * time.Second}
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(addresses[0].String(), port))
		if err != nil {
			return nil, fmt.Errorf("dial target: %w", err)
		}
		return conn, nil
	}
	config.Wrap(func(next http.RoundTripper) http.RoundTripper {
		return &endpointTransport{next: next, endpoint: config.Host}
	})
}

type endpointTransport struct {
	next     http.RoundTripper
	endpoint string
}

func (t *endpointTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	endpoint, err := url.Parse(t.endpoint)
	if err != nil || request.URL.Scheme != endpoint.Scheme || !strings.EqualFold(request.URL.Host, endpoint.Host) {
		return nil, fmt.Errorf("cross-endpoint redirect is not allowed: %w", ErrTargetNotAllowed)
	}
	response, err := t.next.RoundTrip(request)
	if err != nil {
		return nil, fmt.Errorf("request target: %w", err)
	}
	return response, nil
}
