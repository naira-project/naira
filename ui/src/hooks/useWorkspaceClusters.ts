import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { queryKeys } from '../lib/queryKeys';
import {
  type ClusterInput,
  fetchRegistrations,
  saveRegistration,
  testRegistration,
} from '../lib/workspacesApi';
import { useOpenMFPContext } from './useOpenMFPContext';

export function useWorkspaceClusters(workspace: string) {
  const { token, isReady } = useOpenMFPContext();
  const client = useQueryClient();
  const [busy, setBusy] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const query = useQuery({
    queryKey: queryKeys.workspaceClusters(workspace),
    queryFn: () => fetchRegistrations(token, workspace),
    enabled: isReady,
  });

  async function run(action: () => Promise<void>) {
    setBusy(true);
    setActionError(null);
    try {
      await action();
      await client.invalidateQueries({ queryKey: queryKeys.workspaceClusters(workspace) });
      return true;
    } catch (error) {
      setActionError(error instanceof Error ? error.message : 'The cluster request failed.');
      return false;
    } finally {
      setBusy(false);
    }
  }

  return {
    registrations: query.data ?? [],
    loading: query.isLoading,
    error: actionError ?? query.error?.message ?? null,
    busy,
    refresh: () => query.refetch(),
    // Do not use mutation caches: their variables would retain uploaded credentials.
    save: (input: ClusterInput, id?: string) =>
      run(() => saveRegistration(token, workspace, input, id)),
    test: (id: string) =>
      run(async () => {
        await testRegistration(token, workspace, id);
      }),
  };
}
