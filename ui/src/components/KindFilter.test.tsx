import { fireEvent, render, screen } from '@testing-library/react';
import { vi } from 'vitest';
import KindFilter from './KindFilter';

test('shows readable labels and which kinds are selected', () => {
  render(
    <KindFilter kinds={['agent', 'agent_card']} selectedKinds={['agent']} onToggle={() => {}} />,
  );

  expect(screen.getByRole('group', { name: 'Filter by kind' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Agent' })).toHaveAttribute('aria-pressed', 'true');
  expect(screen.getByRole('button', { name: 'Agent Card' })).toHaveAttribute(
    'aria-pressed',
    'false',
  );
});

test('toggles a kind on click', () => {
  const onToggle = vi.fn();
  render(
    <KindFilter kinds={['agent', 'agent_card']} selectedKinds={['agent']} onToggle={onToggle} />,
  );

  fireEvent.click(screen.getByRole('button', { name: 'Agent' }));

  expect(onToggle).toHaveBeenCalledWith('agent');
});
