import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import WorkspacesPage from './WorkspacesPage';

const session = vi.hoisted(() => ({ token: 'oidc-token', userId: 'alice', isReady: true }));
vi.mock('../hooks/useOpenMFPContext', () => ({ useOpenMFPContext: () => session }));

afterEach(() => {
  session.token = 'oidc-token';
  session.userId = 'alice';
  vi.unstubAllGlobals();
});

test('creates a private workspace, registers and tests a cluster, then removes it', async () => {
  // Given a signed-in user with no workspaces, the mock follows the saved state across requests.
  const workspace = { id: 'workspace-id', name: 'My workspace' };
  const cluster = {
    id: 'cluster-id',
    workspaceId: workspace.id,
    name: 'production',
    kubernetes: { apiEndpoint: 'https://target.example.com', context: 'reader' },
    validationStatus: 'PENDING',
  };
  let created = false;
  let tested = false;
  let workspaceCreated = false;
  const fetchMock = vi.fn(async (_url: string, options: RequestInit) => {
    if (_url === '/v1/workspaces') {
      if (options.method === 'POST') {
        workspaceCreated = true;
        return Response.json(workspace, { status: 201 });
      }
      return Response.json({ workspaces: workspaceCreated ? [workspace] : [] });
    }
    if (options.method === 'DELETE') {
      created = false;
      return new Response(null, { status: 204 });
    }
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
  expect(screen.getByRole('note')).toHaveTextContent('Workspaces are private');
  await screen.findByText('No workspaces yet.');

  // When the user creates a workspace and uploads a kubeconfig, its cluster appears there.
  fireEvent.change(screen.getByLabelText('Workspace name'), { target: { value: 'My workspace' } });
  fireEvent.submit(screen.getByRole('form', { name: 'Create workspace' }));
  await screen.findByRole('heading', { name: 'Workspace: My workspace' });
  await screen.findByText('No clusters registered.');
  fireEvent.click(screen.getByRole('button', { name: 'Add cluster' }));
  fireEvent.change(screen.getByLabelText('Cluster name'), { target: { value: 'production' } });
  fireEvent.change(screen.getByLabelText('Kubeconfig'), {
    target: { value: 'private-page-kubeconfig' },
  });
  fireEvent.submit(screen.getByRole('form', { name: 'Cluster registration' }));
  await screen.findByText('production');

  // Then the upload is not retained in either React Query cache.
  expect(screen.queryByRole('form', { name: 'Cluster registration' })).not.toBeInTheDocument();
  expect(
    client
      .getMutationCache()
      .getAll()
      .map((mutation) => mutation.state.variables),
  ).toEqual(['My workspace']);
  expect(
    JSON.stringify(
      client
        .getQueryCache()
        .getAll()
        .map((query) => query.state.data),
    ),
  ).not.toContain('private-page-kubeconfig');
  // When the user tests the connection, it uses the saved registration rather than another upload.
  fireEvent.click(screen.getByRole('button', { name: 'Test connection' }));
  await screen.findByText('READY');
  await waitFor(() =>
    expect(fetchMock).toHaveBeenCalledWith(
      '/v1/workspaces/workspace-id/registrations/cluster-id:test',
      expect.objectContaining({ method: 'POST', headers: { Authorization: 'Bearer oidc-token' } }),
    ),
  );
  // Then only confirming removal changes the list on the server.
  fireEvent.click(screen.getByRole('button', { name: 'Remove production' }));
  fireEvent.click(screen.getByRole('button', { name: 'Cancel removal' }));
  expect(screen.getByText('production')).toBeInTheDocument();
  expect(fetchMock.mock.calls.some(([, options]) => options.method === 'DELETE')).toBe(false);
  fireEvent.click(screen.getByRole('button', { name: 'Remove production' }));
  fireEvent.click(screen.getByRole('button', { name: 'Confirm removal' }));
  await screen.findByText('No clusters registered.');
  expect(fetchMock).toHaveBeenCalledWith(
    '/v1/workspaces/workspace-id/registrations/cluster-id',
    expect.objectContaining({ method: 'DELETE', headers: { Authorization: 'Bearer oidc-token' } }),
  );
  client.clear();
});

test('shows only one cluster action at a time', async () => {
  const workspace = { id: 'development', name: 'Development' };
  const cluster = {
    id: 'cluster-id',
    name: 'production',
    kubernetes: { apiEndpoint: 'https://target.example.com' },
    validationStatus: 'READY',
  };
  vi.stubGlobal('fetch', async (url: string) =>
    Response.json(
      url === '/v1/workspaces' ? { workspaces: [workspace] } : { registrations: [cluster] },
    ),
  );
  const client = new QueryClient();
  render(
    <QueryClientProvider client={client}>
      <WorkspacesPage />
    </QueryClientProvider>,
  );

  const remove = await screen.findByRole('button', { name: 'Remove production' });
  for (const action of ['Add cluster', 'Edit']) {
    fireEvent.click(remove);
    expect(screen.getByRole('button', { name: 'Confirm removal' })).toBeInTheDocument();
    expect(screen.queryByRole('form', { name: 'Cluster registration' })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: action }));
    expect(screen.queryByRole('button', { name: 'Confirm removal' })).not.toBeInTheDocument();
    expect(screen.getByRole('form', { name: 'Cluster registration' })).toBeInTheDocument();
  }
  client.clear();
});

test('confirms workspace deletion and switches to the remaining workspace', async () => {
  // Given two workspaces, deleting the selected one must leave the other available.
  const workspace = { id: 'development', name: 'Development' };
  const remaining = { id: 'production', name: 'Production' };
  let workspaces = [workspace, remaining];
  const fetchMock = vi.fn(async (url: string, options: RequestInit) => {
    if (url === '/v1/workspaces') return Response.json({ workspaces });
    if (options.method === 'DELETE') {
      workspaces = [remaining];
      return new Response(null, { status: 204 });
    }
    return Response.json({ registrations: [] });
  });
  vi.stubGlobal('fetch', fetchMock);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <WorkspacesPage />
    </QueryClientProvider>,
  );
  await screen.findByRole('heading', { name: 'Workspace: Development' });
  fireEvent.click(screen.getByRole('button', { name: 'Delete workspace' }));
  expect(
    screen.getByText(/Delete Development and all its cluster registrations/),
  ).toBeInTheDocument();
  // When the user cancels the warning, no deletion request is sent.
  fireEvent.click(screen.getByRole('button', { name: 'Cancel workspace deletion' }));
  expect(fetchMock.mock.calls.some(([, options]) => options.method === 'DELETE')).toBe(false);

  fireEvent.click(screen.getByRole('button', { name: 'Delete workspace' }));
  fireEvent.click(screen.getByRole('button', { name: 'Confirm workspace deletion' }));
  // Then the selection moves to a workspace that still exists.
  await screen.findByRole('heading', { name: 'Workspace: Production' });
  expect(screen.queryByRole('option', { name: 'Development' })).not.toBeInTheDocument();
  expect(fetchMock).toHaveBeenCalledWith(
    '/v1/workspaces/development',
    expect.objectContaining({ method: 'DELETE', headers: { Authorization: 'Bearer oidc-token' } }),
  );
  client.clear();
});

test.each(['account switch', 'token change without an account ID'])(
  'discards private workspace state on %s',
  async (change) => {
    if (change === 'token change without an account ID') session.userId = '';
    // Given two identities on the same page and query client, neither may see the other's private state.
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, options: RequestInit) => {
        if (url !== '/v1/workspaces') return Response.json({ registrations: [] });
        const alice = new Headers(options.headers).get('Authorization') === 'Bearer oidc-token';
        return Response.json({
          workspaces: alice ? [{ id: 'a', name: 'Alice only' }] : [{ id: 'b', name: 'Bob only' }],
        });
      }),
    );
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const page = () => (
      <QueryClientProvider client={client}>
        <WorkspacesPage />
      </QueryClientProvider>
    );
    const { rerender } = render(page());
    await screen.findByRole('heading', { name: 'Workspace: Alice only' });
    fireEvent.click(screen.getByRole('button', { name: 'Add cluster' }));
    fireEvent.change(screen.getByLabelText('Kubeconfig'), {
      target: { value: 'unsaved-kubeconfig' },
    });

    session.token = 'other-token';
    if (change === 'account switch') session.userId = 'bob';
    rerender(page());
    expect(screen.queryByText('Alice only')).not.toBeInTheDocument();
    expect(screen.queryByLabelText('Kubeconfig')).not.toBeInTheDocument();
    await screen.findByRole('heading', { name: 'Workspace: Bob only' });
    client.clear();
  },
);

test('keeps the cluster draft after token refresh and submits it with the new token', async () => {
  const workspace = { id: 'development', name: 'Development' };
  const fetchMock = vi.fn(async (url: string, options: RequestInit) => {
    if (url === '/v1/workspaces') return Response.json({ workspaces: [workspace] });
    if (options.method === 'POST') return Response.json({}, { status: 201 });
    return Response.json({ registrations: [] });
  });
  vi.stubGlobal('fetch', fetchMock);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const page = () => (
    <QueryClientProvider client={client}>
      <WorkspacesPage />
    </QueryClientProvider>
  );
  const { rerender } = render(page());
  await screen.findByRole('heading', { name: 'Workspace: Development' });
  fireEvent.click(screen.getByRole('button', { name: 'Add cluster' }));
  fireEvent.change(screen.getByLabelText('Cluster name'), { target: { value: 'lab' } });
  fireEvent.change(screen.getByLabelText('Kubeconfig'), {
    target: { value: 'unsaved-kubeconfig' },
  });

  session.token = 'refreshed-token';
  rerender(page());
  expect(screen.getByLabelText('Cluster name')).toHaveValue('lab');
  expect(screen.getByLabelText('Kubeconfig')).toHaveValue('unsaved-kubeconfig');
  fireEvent.submit(screen.getByRole('form', { name: 'Cluster registration' }));

  expect(fetchMock).toHaveBeenCalledWith(
    '/v1/workspaces/development/registrations',
    expect.objectContaining({
      method: 'POST',
      headers: { Authorization: 'Bearer refreshed-token', 'Content-Type': 'application/json' },
      body: '{"name":"lab","kubeconfig":"unsaved-kubeconfig","kubernetes":{"context":""}}',
    }),
  );
  await waitFor(() => {
    expect(screen.queryByRole('form', { name: 'Cluster registration' })).not.toBeInTheDocument();
  });
  client.clear();
});
