import { useQuery } from '@tanstack/react-query';
import { useCallback, useMemo } from 'react';
import { fetchKinds } from '../lib/catalogApi';
import { queryKeys } from '../lib/queryKeys';
import { useOpenMFPContext } from './useOpenMFPContext';

interface UseKindsResult {
  kinds: string[];
  kindsLoading: boolean;
  kindsError: string | null;
  refreshKinds: () => void;
}

/**
 * Encapsulates node kind loading/error state and a refresh mechanism.
 */
export function useKinds(viewpointKinds?: string[]): UseKindsResult {
  const { token } = useOpenMFPContext();

  const {
    data: discoveredKinds = [],
    isLoading: kindsLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: queryKeys.kinds,
    queryFn: () => fetchKinds(token),
  });

  const kinds = useMemo(
    () =>
      viewpointKinds ? viewpointKinds.filter((k) => discoveredKinds.includes(k)) : discoveredKinds,
    [viewpointKinds, discoveredKinds],
  );

  const refreshKinds = useCallback(() => {
    refetch();
  }, [refetch]);

  return {
    kinds,
    kindsLoading,
    kindsError: error ? 'Failed to load node kinds' : null,
    refreshKinds,
  };
}
