import { render, screen } from '@testing-library/react';
import type { NodeResource } from '../lib/catalogApi';
import ReportedBy from './ReportedBy';

function cardNode(pluginClaims: NodeResource['pluginClaims']): NodeResource {
  return {
    name: 'nodes/agent_card/agents.example.com/.well-known/agent-card.json',
    kind: 'agent_card',
    path: 'agents.example.com/.well-known/agent-card.json',
    pluginClaims,
  };
}

test('lists plugins with and without properties', () => {
  render(
    <ReportedBy
      node={cardNode([
        { plugin: 'kagent', props: {} },
        { plugin: 'a2a', props: { description: 'Answers support tickets' } },
      ])}
    />,
  );

  expect(screen.getByText('Reported by')).toBeInTheDocument();
  expect(screen.getByText('kagent')).toBeInTheDocument();
  expect(screen.getByText('a2a')).toBeInTheDocument();
});

test('renders nothing for a node without claims', () => {
  const { container } = render(<ReportedBy node={cardNode([])} />);

  expect(container).toBeEmptyDOMElement();
});
