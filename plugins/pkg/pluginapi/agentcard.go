package pluginapi

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// AgentCardNodeID returns the ID of the agent_card node for an A2A Agent Card URL
// (https://agent2agent.info/docs/concepts/agentcard/).
//
// Every plugin that knows a card URL must emit the same node, so the path is the URL
// normalized as decided in ADR-014
// (https://github.com/naira-project/architecture/blob/main/adr/014-agents-catalog-and-discovery.md):
// the host is lowercased, the default port 443, the query, the fragment and trailing
// slashes are removed, and the scheme is dropped. For example,
// "https://Agents.Example.com:443/.well-known/agent-card.json?v=2#top" yields the path
// "agents.example.com/.well-known/agent-card.json".
//
// ADR-014 places this helper in plugins/internal; it lives here instead because
// plugins outside this module cannot import an internal package.
//
// The URL must be absolute, use https and carry no user info; anything else is
// rejected instead of guessed. Errors never contain the URL, because its user
// info or query can carry credentials.
func AgentCardNodeID(rawURL string) (NodeID, error) {
	cardURL, err := url.Parse(rawURL)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			// url.Error repeats the whole URL; keep only the cause.
			err = urlErr.Err
		}
		return NodeID{}, fmt.Errorf("parsing Agent Card URL: %w", err)
	}
	if cardURL.User != nil {
		return NodeID{}, errors.New("invalid Agent Card URL: user info is not allowed")
	}
	if cardURL.Scheme != "https" {
		return NodeID{}, errors.New("invalid Agent Card URL: scheme must be https")
	}
	host := strings.ToLower(cardURL.Hostname())
	if host == "" {
		return NodeID{}, errors.New("invalid Agent Card URL: host is empty")
	}

	switch port := cardURL.Port(); {
	case port != "" && port != "443":
		host = net.JoinHostPort(host, port)
	case strings.Contains(host, ":"):
		// An IPv6 address keeps its brackets so that the path stays unambiguous.
		host = "[" + host + "]"
	}

	return NodeID{
		Kind: NodeKindAgentCard,
		Path: host + strings.TrimRight(cardURL.EscapedPath(), "/"),
	}, nil
}
