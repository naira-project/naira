import { useQuery } from '@tanstack/react-query';
import { checkPermissions } from '../lib/catalogApi';
import { queryKeys } from '../lib/queryKeys';
import { useOpenMFPContext } from './useOpenMFPContext';

export const PLATFORM_OBJECT = 'platform:naira';
export const CAN_RUN_PLUGINS = 'can_run_plugins';

export interface UsePermissionsResult {
  /** Whether the user has `relation`; see usePermissions for the unknown cases. */
  has: (relation: string) => boolean;
  /** True until the first answer or error. */
  loading: boolean;
}

/**
 * Which of `relations` the signed-in user has on `object`, for showing or
 * disabling actions. The catalog enforces every right itself.
 *
 * `has` is false while the check is in flight, and true if the check fails,
 * so a failing check never blocks an action the catalog would allow.
 */
export function usePermissions(object: string, relations: string[]): UsePermissionsResult {
  const { token } = useOpenMFPContext();
  const { data, isPending, isError } = useQuery({
    queryKey: queryKeys.permissions(object, relations),
    queryFn: () => checkPermissions(token, object, relations),
    staleTime: 60_000,
    retry: false,
  });

  const has = (relation: string) => {
    if (isPending) return false;
    if (isError) return true;
    return (data ?? []).includes(relation);
  };

  return { has, loading: isPending };
}
