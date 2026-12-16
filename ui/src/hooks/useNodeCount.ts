import { type UseQueryResult, useQueries } from '@tanstack/react-query';
import { buildEqualityFilter, fetchNodes, type NodeResource } from '../lib/catalogApi';
import { queryKeys } from '../lib/queryKeys';
import { useOpenMFPContext } from './useOpenMFPContext';

/** Sum of node counts across the given kinds. */
export function useNodeCount(kinds: string[]) {
  const { token } = useOpenMFPContext();

  const results: UseQueryResult<NodeResource[]>[] = useQueries({
    queries: kinds.map((kind) => ({
      queryKey: queryKeys.nodes(kind),
      queryFn: () =>
        fetchNodes(token, { filter: buildEqualityFilter('kind', kind), pageSize: 1000 }),
    })),
  });

  const count = results.reduce((sum, { data }) => sum + (data?.length ?? 0), 0);
  const loading = results.some(({ isLoading }) => isLoading);

  return { count, loading };
}
