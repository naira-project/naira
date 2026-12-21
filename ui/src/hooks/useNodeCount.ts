import { type UseQueryResult, useQueries } from '@tanstack/react-query';
import { buildEqualityFilter, fetchNodeCount } from '../lib/catalogApi';
import { queryKeys } from '../lib/queryKeys';
import { useOpenMFPContext } from './useOpenMFPContext';

interface NodeCountResult {
  count: number;
  loading: boolean;
  error: string | null;
}

/** Sum of node counts across the given kinds. count is partial when error is set. */
export function useNodeCount(kinds: string[]): NodeCountResult {
  const { token } = useOpenMFPContext();

  const results: UseQueryResult<number>[] = useQueries({
    queries: kinds.map((kind) => ({
      queryKey: queryKeys.nodeCount(kind),
      queryFn: () => fetchNodeCount(token, buildEqualityFilter('kind', kind)),
    })),
  });

  const count = results.reduce((sum, { data }) => sum + (data ?? 0), 0);
  const loading = results.some(({ isLoading }) => isLoading);
  const error = results.some(({ isError }) => isError) ? 'Failed to load asset count' : null;

  return { count, loading, error };
}
