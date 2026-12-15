import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { renderHook, waitFor } from '@testing-library/react';
import type { PropsWithChildren } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { checkPermissions } from '../lib/catalogApi';
import { CAN_RUN_PLUGINS, PLATFORM_OBJECT, usePermissions } from './usePermissions';

vi.mock('../lib/catalogApi', () => ({ checkPermissions: vi.fn() }));

vi.mock('./useOpenMFPContext', () => ({
  useOpenMFPContext: () => ({ token: 'token', userId: null, userEmail: null, isReady: true }),
}));

const checkPermissionsMock = vi.mocked(checkPermissions);

function renderPermissions() {
  const queryClient = new QueryClient();
  const wrapper = ({ children }: PropsWithChildren) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
  return renderHook(() => usePermissions(PLATFORM_OBJECT, [CAN_RUN_PLUGINS]), { wrapper });
}

describe('usePermissions', () => {
  beforeEach(() => {
    checkPermissionsMock.mockReset();
  });

  it('denies while the check is in flight', () => {
    checkPermissionsMock.mockReturnValue(new Promise(() => {}));
    const { result } = renderPermissions();

    expect(result.current.loading).toBe(true);
    expect(result.current.has(CAN_RUN_PLUGINS)).toBe(false);
  });

  it('grants only the relations the catalog returns', async () => {
    checkPermissionsMock.mockResolvedValue([]);
    const { result } = renderPermissions();

    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.has(CAN_RUN_PLUGINS)).toBe(false);
    expect(checkPermissionsMock).toHaveBeenCalledWith('token', PLATFORM_OBJECT, [CAN_RUN_PLUGINS]);
  });

  it('grants a returned relation', async () => {
    checkPermissionsMock.mockResolvedValue([CAN_RUN_PLUGINS]);
    const { result } = renderPermissions();

    await waitFor(() => expect(result.current.has(CAN_RUN_PLUGINS)).toBe(true));
  });

  it('leaves the decision to the catalog when the check fails', async () => {
    checkPermissionsMock.mockRejectedValue(new Error('Permission check failed: 404'));
    const { result } = renderPermissions();

    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.has(CAN_RUN_PLUGINS)).toBe(true);
  });
});
