import type { CatalogGraphNode } from './catalogGraph';

export function sortGraphColumnNodes<T extends Pick<CatalogGraphNode, 'kind' | 'path'>>(
  nodes: T[],
): T[] {
  return [...nodes].sort((left, right) => {
    if (left.kind === right.kind) {
      return left.path.localeCompare(right.path);
    }
    return left.kind.localeCompare(right.kind);
  });
}
