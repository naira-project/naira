import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { vi } from 'vitest';
import type { NodeResource } from '../lib/catalogApi';
import AgentCardDetails from './AgentCardDetails';

const cardPath = 'agents.example.com/.well-known/agent-card.json';

const cards = [
  {
    name: `nodes/agent_card/${cardPath}`,
    kind: 'agent_card',
    path: cardPath,
    displayName: cardPath,
  },
];

const mocks = vi.hoisted(() => ({
  card: null as NodeResource | null,
}));

vi.mock('../hooks/useCatalogDetail', () => ({
  useCatalogDetail: () => ({ node: mocks.card, loading: false, error: null }),
}));

function renderDetails() {
  render(
    <MemoryRouter>
      <AgentCardDetails cards={cards} />
    </MemoryRouter>,
  );
}

test('shows the card content and every source of the card', () => {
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
  mocks.card = {
    name: `nodes/agent_card/${cardPath}`,
    kind: 'agent_card',
    path: cardPath,
    pluginClaims: [{ plugin: 'kagent', props: {} }],
  };

  renderDetails();

  expect(screen.getByText('No plugin has read the content of this card yet.')).toBeInTheDocument();
});
