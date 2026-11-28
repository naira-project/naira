import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { queryKeys } from '../lib/queryKeys';
import {
  type ClusterInput,
  deleteRegistration,
  fetchRegistrations,
  saveRegistration,
  testRegistration,
} from '../lib/workspacesApi';
import { useOpenMFPContext } from './useOpenMFPContext';

export function useWorkspaceClusters(session: string, workspace: string) {
  const { token } = useOpenMFPContext();
  const client = useQueryClient();
  const [busy, setBusy] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const queryKey = queryKeys.workspaceClusters(session, workspace);
  const query = useQuery({
    queryKey,
    queryFn: () => fetchRegistrations(token, workspace),
    enabled: !!token,
  });

  async function run(action: () => Promise<void>) {
    setBusy(true);
    setActionError(null);
    try {
      await action();
      await client.invalidateQueries({ queryKey });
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
    saveRegistration: (input: ClusterInput, id?: string) =>
      run(() => saveRegistration(token, workspace, input, id)),
    testConnection: (id: string) =>
      run(async () => {
        // Probe only the selected registration. The following GET refreshes the workspace list.
        await testRegistration(token, workspace, id);
      }),
    deleteRegistration: (id: string) => run(() => deleteRegistration(token, workspace, id)),
  };
}
