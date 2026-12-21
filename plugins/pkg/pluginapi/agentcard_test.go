package pluginapi

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAgentCardNodeID(t *testing.T) {
	tests := []struct {
		name     string
		rawURL   string
		wantPath string
		wantErr  string
	}{
		{
			name:     "ADR-014 example",
			rawURL:   "https://Agents.Example.com:443/.well-known/agent-card.json?v=2#top",
			wantPath: "agents.example.com/.well-known/agent-card.json",
		},
		{
			name:     "already normalized",
			rawURL:   "https://agents.example.com/.well-known/agent-card.json",
			wantPath: "agents.example.com/.well-known/agent-card.json",
		},
		{
			name:     "uppercase scheme",
			rawURL:   "HTTPS://agents.example.com/.well-known/agent-card.json",
			wantPath: "agents.example.com/.well-known/agent-card.json",
		},
		{
			name:     "non-default port is kept",
			rawURL:   "https://agents.example.com:8443/.well-known/agent-card.json",
			wantPath: "agents.example.com:8443/.well-known/agent-card.json",
		},
		{
			name:     "trailing slashes are removed",
			rawURL:   "https://agents.example.com/support/",
			wantPath: "agents.example.com/support",
		},
		{
			name:     "host without path",
			rawURL:   "https://agents.example.com/",
			wantPath: "agents.example.com",
		},
		{
			name:     "IPv6 host keeps brackets",
			rawURL:   "https://[2001:DB8::1]:443/.well-known/agent-card.json",
			wantPath: "[2001:db8::1]/.well-known/agent-card.json",
		},
		{
			name:     "IPv6 host with non-default port",
			rawURL:   "https://[2001:db8::1]:8443/.well-known/agent-card.json",
			wantPath: "[2001:db8::1]:8443/.well-known/agent-card.json",
		},
		{
			name:    "http is rejected",
			rawURL:  "http://agents.example.com/.well-known/agent-card.json",
			wantErr: "scheme must be https",
		},
		{
			name:    "relative URL is rejected",
			rawURL:  "/.well-known/agent-card.json",
			wantErr: "scheme must be https",
		},
		{
			name:    "empty URL is rejected",
			rawURL:  "",
			wantErr: "scheme must be https",
		},
		{
			name:    "user info is rejected",
			rawURL:  "https://user:secret@agents.example.com/.well-known/agent-card.json",
			wantErr: "user info is not allowed",
		},
		{
			name:    "user info with http is rejected",
			rawURL:  "http://user:secret@agents.example.com/.well-known/agent-card.json",
			wantErr: "user info is not allowed",
		},
		{
			name:    "user info in an unparsable URL is rejected",
			rawURL:  "https://user:secret@agents.example.com/%zz",
			wantErr: "parsing Agent Card URL",
		},
		{
			name:    "token in the query of an http URL is rejected",
			rawURL:  "http://agents.example.com/.well-known/agent-card.json?api_key=secret",
			wantErr: "scheme must be https",
		},
		{
			name:    "empty host is rejected",
			rawURL:  "https:///.well-known/agent-card.json",
			wantErr: "host is empty",
		},
		{
			name:    "unparsable URL is rejected",
			rawURL:  "https://agents.example.com/%zz",
			wantErr: "parsing Agent Card URL",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := AgentCardNodeID(tt.rawURL)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				assert.NotContains(t, err.Error(), "secret", "error must not leak credentials")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, NodeID{
				Kind: "agent_card",
				Path: tt.wantPath,
			}, got)
		})
	}
}

func TestAgentCardNodeIDIsSharedAcrossSpellings(t *testing.T) {
	first, err := AgentCardNodeID("https://Agents.Example.com:443/.well-known/agent-card.json")
	require.NoError(t, err)
	second, err := AgentCardNodeID("https://agents.example.com/.well-known/agent-card.json/?ref=registry")
	require.NoError(t, err)

	assert.Equal(t, first, second)
}
