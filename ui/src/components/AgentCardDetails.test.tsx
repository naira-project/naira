import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { vi } from 'vitest';
import type { NodeResource } from '../lib/catalogApi';
import AgentCardDetails from './AgentCardDetails';

const cardPath = 'agents.example.com/.well-known/agent-card.json';

const mocks = vi.hoisted(() => ({
  related: [] as { name: string; kind: string; path: string; displayName: string }[],
  relatedError: null as string | null,
  card: null as NodeResource | null,
}));

vi.mock('./RelatedNodes', () => ({
  useRelatedNodes: () => ({ related: mocks.related, loading: false, error: mocks.relatedError }),
}));

vi.mock('../hooks/useCatalogDetail', () => ({
  useCatalogDetail: () => ({ node: mocks.card, loading: false, error: null }),
}));

const agent: NodeResource = {
  name: 'nodes/agent/kagent/default/support-bot',
  kind: 'agent',
  path: 'kagent/default/support-bot',
  pluginClaims: [{ plugin: 'kagent', props: { name: 'support-bot' } }],
};

function renderDetails() {
  render(
    <MemoryRouter>
      <AgentCardDetails agent={agent} />
    </MemoryRouter>,
  );
}

test('shows the card content and every source of the card', () => {
  mocks.related = [
    {
      name: `nodes/agent_card/${cardPath}`,
      kind: 'agent_card',
      path: cardPath,
      displayName: cardPath,
    },
  ];
  mocks.card = {
    name: `nodes/agent_card/${cardPath}`,
    kind: 'agent_card',
    path: cardPath,
    pluginClaims: [
      { plugin: 'kagent', props: {} },
      { plugin: 'a2a', props: { description: 'Answers support tickets' } },
    ],
  };

  renderDetails();

  expect(screen.getByRole('heading', { name: 'Agent Card' })).toBeInTheDocument();
  expect(screen.getByRole('link', { name: cardPath })).toHaveAttribute(
    'href',
    `https://${cardPath}`,
  );
  expect(screen.getByText('kagent')).toBeInTheDocument();
  expect(screen.getByText('Answers support tickets')).toBeInTheDocument();
});

test('says when no plugin has read the card content', () => {
  mocks.related = [
    {
      name: `nodes/agent_card/${cardPath}`,
      kind: 'agent_card',
      path: cardPath,
      displayName: cardPath,
    },
  ];
  mocks.card = {
    name: `nodes/agent_card/${cardPath}`,
    kind: 'agent_card',
    path: cardPath,
    pluginClaims: [{ plugin: 'kagent', props: {} }],
  };

  renderDetails();

  expect(screen.getByText('No plugin has read the content of this card yet.')).toBeInTheDocument();
});

test('says when the agent has no card', () => {
  mocks.related = [];

  renderDetails();

  expect(screen.getByText('This agent has no Agent Card.')).toBeInTheDocument();
});

test('shows when the Agent Card relation cannot be loaded', () => {
  mocks.related = [];
  mocks.relatedError = 'Failed to load graph';

  renderDetails();

  expect(screen.getByText('Failed to load graph')).toBeInTheDocument();
  mocks.relatedError = null;
});
