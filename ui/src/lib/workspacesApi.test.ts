import { afterEach, expect, test, vi } from 'vitest';
import { fetchRegistrations, saveRegistration, testRegistration } from './workspacesApi';

afterEach(() => vi.unstubAllGlobals());

test('uploads a kubeconfig as write-only JSON with authentication and no cache', async () => {
  // When sending a credential, keep it in the authenticated request body, never the URL or HTTP cache.
  const fetchMock = vi.fn().mockResolvedValue(new Response(null, { status: 201 }));
  vi.stubGlobal('fetch', fetchMock);
  const input = {
    name: 'production',
    kubeconfig: 'private-kubeconfig',
    kubernetes: { context: 'reader' },
  };
  await saveRegistration('oidc-token', 'test-workspace', input);
  expect(fetchMock).toHaveBeenCalledWith('/v1/workspaces/test-workspace/registrations', {
    method: 'POST',
    cache: 'no-store',
    headers: { Authorization: 'Bearer oidc-token', 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  });
});

test('preserves credentials when editing without a kubeconfig and tests saved credentials', async () => {
  // Given saved credentials, a rename and a connection test do not send them back to the server.
  const fetchMock = vi
    .fn()
    .mockResolvedValueOnce(new Response(null, { status: 204 }))
    .mockResolvedValueOnce(new Response('{"status":"FAILED","checks":[]}'));
  vi.stubGlobal('fetch', fetchMock);
  await saveRegistration('token', 'test-workspace', { name: 'renamed' }, 'id');
  expect(fetchMock.mock.calls[0][1].body).toBe('{"name":"renamed"}');
  await expect(testRegistration('token', 'test-workspace', 'id')).resolves.toEqual({
    status: 'FAILED',
    checks: [],
  });
  expect(fetchMock.mock.calls[1][0]).toBe('/v1/workspaces/test-workspace/registrations/id:test');
  expect(fetchMock.mock.calls[1][1]).not.toHaveProperty('body');
});

test('explains why a rotation was rejected without displaying upstream text', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn().mockResolvedValue(
      new Response(
        `{
      "validation":{"checks":[{"code":"CLUSTER_CHANGED","message":"private-upstream-token"}]}
    }`,
        { status: 422 },
      ),
    ),
  );
  await expect(
    saveRegistration('token', 'workspace-a', { name: 'cluster', kubeconfig: 'private' }, 'id'),
  ).rejects.toThrow(
    'Replacement rejected: the kubeconfig points to a different cluster. Existing credentials and the saved test result were kept.',
  );
});

test('distinguishes the rejected candidate permissions from the saved test result', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn().mockResolvedValue(
      Response.json(
        {
          validation: {
            checks: [
              { name: 'deployments', passed: true, code: 'OK' },
              { name: 'services', passed: false, code: 'FORBIDDEN', message: 'private-details' },
            ],
          },
        },
        { status: 422 },
      ),
    ),
  );
  await expect(
    saveRegistration('token', 'workspace-a', { name: 'cluster', kubeconfig: 'replacement' }, 'id'),
  ).rejects.toThrow(
    /^Replacement rejected: the new credentials cannot list services \(FORBIDDEN\)\. Existing credentials and the saved test result were kept\.$/,
  );
});

test('lists registrations and never echoes upstream errors containing credentials', async () => {
  // Given a failing response with sensitive text, surface the client-safe message instead.
  vi.stubGlobal(
    'fetch',
    vi
      .fn()
      .mockResolvedValueOnce(new Response('{"registrations":[]}'))
      .mockResolvedValueOnce(new Response('private-upstream-token', { status: 400 })),
  );
  await expect(fetchRegistrations('token', 'test-workspace')).resolves.toEqual([]);
  await expect(
    saveRegistration('token', 'test-workspace', { name: 'bad', kubeconfig: 'private' }),
  ).rejects.toThrow('Invalid registration.');
});
