import { describe, expect, it } from 'vitest';
import type { CatalogGraphNode } from './catalogGraph';
import { sortGraphColumnNodes } from './catalogGraphLayout';

function node(name: string, kind: string, path: string, label: string): CatalogGraphNode {
  return { id: name, name, kind, path, label, depth: 1, isRoot: false };
}

describe('sortGraphColumnNodes', () => {
  it('orders nodes by kind, then by path within each kind', () => {
    const nodes = [
      node('service-z', 'service', 'z-service', 'A label'),
      node('model-z', 'model', 'z-model', 'A label'),
      node('service-a', 'service', 'a-service', 'Z label'),
      node('model-a', 'model', 'a-model', 'Z label'),
    ];

    expect(sortGraphColumnNodes(nodes).map((item) => item.name)).toEqual([
      'model-a',
      'model-z',
      'service-a',
      'service-z',
    ]);
  });
});
