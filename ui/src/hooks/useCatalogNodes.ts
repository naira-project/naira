import { type UseQueryResult, useQueries, useQuery } from '@tanstack/react-query';
import { buildEqualityFilter, fetchNodes, type NodeResource } from '../lib/catalogApi';
import { queryKeys } from '../lib/queryKeys';
import { useOpenMFPContext } from './useOpenMFPContext';

export interface CatalogNodes {
  nodes: NodeResource[];
  loading: boolean;
  error: string | null;
}

function nodesOfKindQuery(token: string | null, kind: string) {
  return {
    queryKey: queryKeys.nodes(kind),
    queryFn: () => fetchNodes(token, { filter: buildEqualityFilter('kind', kind), pageSize: 1000 }),
  };
}

/**
 * Generic hook to fetch all catalog nodes of a given kind.
 */
export function useCatalogNodes(kind: string): CatalogNodes {
  const { token } = useOpenMFPContext();

  const {
    data: nodes = [],
    isLoading,
    error,
  } = useQuery({
    ...nodesOfKindQuery(token, kind),
    enabled: kind.length > 0,
  });

  return {
    nodes,
    loading: isLoading,
    error: error ? `Failed to load nodes of kind "${kind}"` : null,
  };
}

// Module-level so its reference is stable: useQueries re-runs combine, and
// returns a new object, whenever the function changes.
function combineNodes(results: UseQueryResult<NodeResource[]>[]): CatalogNodes {
  return {
    nodes: results.flatMap((result) => result.data ?? []),
    loading: results.some((result) => result.isLoading),
    error: results.some((result) => result.error) ? 'Failed to load catalog nodes' : null,
  };
}

/**
 * Fetches the catalog nodes of all given kinds, one request per kind. Shares
 * its cache with useCatalogNodes.
 */
export function useCatalogNodesOfKinds(kinds: string[]): CatalogNodes {
  const { token } = useOpenMFPContext();

  return useQueries({
    queries: kinds.map((kind) => nodesOfKindQuery(token, kind)),
    combine: combineNodes,
  });
}
