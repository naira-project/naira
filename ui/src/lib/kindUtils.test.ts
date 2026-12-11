import { describe, expect, it } from 'vitest';
import { displayName, isPluginSourcedKind } from './kindUtils';

describe('displayName', () => {
  it('uses the name property of an agent', () => {
    expect(displayName('agent', 'registry/arn:aws:bedrock:agent/42', { name: 'Support Bot' })).toBe(
      'Support Bot',
    );
  });

  it('falls back to the last path segment for an agent without a name', () => {
    expect(displayName('agent', 'kagent/default/support-bot', {})).toBe('support-bot');
  });

  it('shows the whole path of an Agent Card', () => {
    expect(displayName('agent_card', 'agents.example.com/.well-known/agent-card.json')).toBe(
      'agents.example.com/.well-known/agent-card.json',
    );
  });

  it('keeps the last path segment for other kinds', () => {
    expect(displayName('deployment', 'cluster-1/default/web', { name: 'ignored' })).toBe('web');
  });
});

describe('isPluginSourcedKind', () => {
  it.each(['agent', 'agent_card'])('shows the plugin column for %s', (kind) => {
    expect(isPluginSourcedKind(kind)).toBe(true);
  });
});
