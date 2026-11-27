import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import WorkspacesPage from './WorkspacesPage';

vi.mock('../hooks/useOpenMFPContext', () => ({
  useOpenMFPContext: () => ({ token: 'oidc-token', isReady: true }),
}));

afterEach(() => vi.unstubAllGlobals());

test('adds a cluster through the form and tests saved credentials without caching the upload', async () => {
  const cluster = {
    id: 'cluster-id',
    workspaceId: 'test-workspace',
    name: 'production',
    kubernetes: { apiEndpoint: 'https://target.example.com', context: 'reader' },
    validationStatus: 'PENDING',
  };
  let created = false;
  let tested = false;
  const fetchMock = vi.fn(async (_url: string, options: RequestInit) => {
    if (options.method === 'POST' && String(_url).endsWith(':test')) {
      tested = true;
      return new Response('{"status":"READY","checks":[]}');
    }
    if (options.method === 'POST') {
      created = true;
      return new Response(null, { status: 201 });
    }
    return new Response(
      JSON.stringify({
        registrations: created
          ? [{ ...cluster, validationStatus: tested ? 'READY' : 'PENDING' }]
          : [],
      }),
    );
  });
  vi.stubGlobal('fetch', fetchMock);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <WorkspacesPage />
    </QueryClientProvider>,
  );
  expect(screen.getByRole('note')).toHaveTextContent('all signed-in users');
  await screen.findByText('No clusters registered.');
  fireEvent.click(screen.getByRole('button', { name: 'Add cluster' }));
  fireEvent.change(screen.getByLabelText('Cluster name'), { target: { value: 'production' } });
  fireEvent.change(screen.getByLabelText('Kubeconfig'), {
    target: { value: 'private-page-kubeconfig' },
  });
  fireEvent.submit(screen.getByRole('form', { name: 'Cluster registration' }));
  await screen.findByText('production');
  expect(screen.queryByRole('form')).not.toBeInTheDocument();
  expect(client.getMutationCache().getAll()).toHaveLength(0);
  expect(
    JSON.stringify(
      client
        .getQueryCache()
        .getAll()
        .map((query) => query.state.data),
    ),
  ).not.toContain('private-page-kubeconfig');
  fireEvent.click(screen.getByRole('button', { name: 'Test connection' }));
  await screen.findByText('READY');
  await waitFor(() =>
    expect(fetchMock).toHaveBeenCalledWith(
      '/v1/workspaces/test-workspace/registrations/cluster-id:test',
      expect.objectContaining({ method: 'POST', headers: { Authorization: 'Bearer oidc-token' } }),
    ),
  );
  client.clear();
});
