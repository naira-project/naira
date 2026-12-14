import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { queryKeys } from '../lib/queryKeys';
import { createWorkspace, deleteWorkspace, fetchWorkspaces } from '../lib/workspacesApi';
import { useOpenMFPContext } from './useOpenMFPContext';

export function useWorkspaces(session: string) {
  const { token } = useOpenMFPContext();
  const client = useQueryClient();
  const queryKey = queryKeys.workspaces(session);
  const query = useQuery({
    queryKey,
    queryFn: () => fetchWorkspaces(token),
    enabled: !!token,
  });
  const create = useMutation({
    mutationFn: (name: string) => createWorkspace(token, name),
    onSuccess: async (workspace) => {
      client.setQueryData(queryKey, (previous: typeof query.data) => [
        ...(previous ?? []),
        workspace,
      ]);
      await client.invalidateQueries({ queryKey, exact: true });
    },
  });
  const removeWorkspace = useMutation({
    mutationFn: (workspaceId: string) => deleteWorkspace(token, workspaceId),
    onSuccess: async (_, workspaceId) => {
      // An in-flight list response may still contain the deleted workspace.
      await client.cancelQueries({ queryKey, exact: true });
      client.setQueryData(queryKey, (previous: typeof query.data) =>
        previous?.filter((workspace) => workspace.id !== workspaceId),
      );
      client.removeQueries({ queryKey: queryKeys.workspaceClusters(session, workspaceId) });
      await client.invalidateQueries({ queryKey, exact: true });
    },
  });
  return { query, create, removeWorkspace };
}
