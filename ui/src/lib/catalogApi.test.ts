import { afterEach, describe, expect, it, vi } from 'vitest';
import { checkPermissions, fetchKinds, runAllPlugins, runPlugin } from './catalogApi';

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('fetchKinds', () => {
  it('fetches every page of node kinds with authentication', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(new Response('{"kinds":["application"],"nextPageToken":"next-token"}'))
      .mockResolvedValueOnce(new Response('{"kinds":["model"]}'));
    vi.stubGlobal('fetch', fetchMock);

    await expect(fetchKinds('token')).resolves.toEqual(['application', 'model']);
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(fetchMock).toHaveBeenNthCalledWith(1, '/v1/kinds?pageSize=1000', {
      headers: { Authorization: 'Bearer token' },
    });
    expect(fetchMock).toHaveBeenNthCalledWith(2, '/v1/kinds?pageSize=1000&pageToken=next-token', {
      headers: { Authorization: 'Bearer token' },
    });
  });

  it('returns an empty list for an empty catalog', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{"kinds":[],"totalSize":0}')));
    await expect(fetchKinds(null)).resolves.toEqual([]);
  });

  it('propagates errors from subsequent pages', async () => {
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValueOnce(new Response('{"kinds":["model"],"nextPageToken":"next-token"}'))
        .mockResolvedValueOnce(new Response(null, { status: 500 })),
    );
    await expect(fetchKinds(null)).rejects.toThrow('Request failed');
  });
});

describe('checkPermissions', () => {
  it('posts the object and relations and returns the granted ones', async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response('{"relations":["can_run_plugins"]}'));
    vi.stubGlobal('fetch', fetchMock);

    await expect(
      checkPermissions('token', 'platform:naira', ['can_run_plugins', 'can_admin']),
    ).resolves.toEqual(['can_run_plugins']);
    expect(fetchMock).toHaveBeenCalledWith('/v1/permissions:check', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: 'Bearer token' },
      body: '{"object":"platform:naira","relations":["can_run_plugins","can_admin"]}',
    });
  });

  it('fails on an error status', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(null, { status: 503 })));
    await expect(checkPermissions(null, 'platform:naira', ['can_run_plugins'])).rejects.toThrow(
      'Permission check failed: 503',
    );
  });
});

describe('plugin run errors', () => {
  const respond = (status: number, body: object) =>
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(new Response(JSON.stringify(body), { status })),
    );

  it('words a denied run for people', async () => {
    respond(403, {
      error: 'running plugins needs operator on platform:naira',
      reason: 'PERMISSION_DENIED',
    });
    await expect(runAllPlugins('token')).rejects.toThrow('Only operators can run plugins.');
  });

  it('words an authorization outage for people', async () => {
    respond(503, { error: 'authorization unavailable', reason: 'AUTHZ_UNAVAILABLE' });
    await expect(runPlugin('token', 'mlflow')).rejects.toThrow(
      'Permissions are unavailable right now.',
    );
  });

  it('falls back to the catalog message for other reasons', async () => {
    respond(409, { error: 'plugin is already running' });
    await expect(runPlugin('token', 'mlflow')).rejects.toThrow('plugin is already running');
  });
});
