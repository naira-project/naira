import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, test, vi } from 'vitest';
import App from './App';

vi.mock('./hooks/useNodeCount', () => ({
  useNodeCount: () => ({ count: 0, loading: false, error: null }),
}));
vi.mock('./hooks/usePluginOperations', () => ({ useOperationsSync: vi.fn() }));

test.each(['/', '/catalog'])('opens Workspaces & Clusters from %s', async (path) => {
  const user = userEvent.setup();
  window.history.replaceState(null, '', path);
  render(<App />);

  const link = await screen.findByRole('link', { name: 'Workspaces & Clusters' });
  expect(screen.getByRole('link', { name: 'Browse Models' })).toHaveAttribute(
    'href',
    '/catalog/model',
  );
  await user.click(link);

  expect(window.location.pathname).toBe('/workspaces');
  expect(await screen.findByRole('heading', { name: 'Workspaces & Clusters' })).toBeInTheDocument();
});
