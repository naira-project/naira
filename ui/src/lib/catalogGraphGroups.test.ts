import { describe, expect, it } from 'vitest';
import type { CatalogGraphEdge, CatalogGraphNode } from './catalogGraph';
import {
  buildDisplayEdges,
  buildGraphGroups,
  hiddenMembers,
  MIN_GROUP_SIZE,
  resolveMinimumGroupSize,
} from './catalogGraphGroups';

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

const BIG_GROUP = MIN_GROUP_SIZE + 1; // comfortably above the threshold
const TOO_SMALL = MIN_GROUP_SIZE - 1; // one short of forming a group

function makeNode(
  name: string,
  { kind = 'model', depth = 1, isRoot = false } = {},
): CatalogGraphNode {
  return { id: name, name, kind, path: name, label: name, depth, isRoot };
}

function makeEdge(
  from: string,
  to: string,
  { kind = 'uses', direction = 'outgoing' as 'outgoing' | 'incoming', id = '' } = {},
): CatalogGraphEdge {
  return {
    id: id || `${direction}:${from}>${to}`,
    kind,
    fromNode: from,
    toNode: to,
    direction,
  };
}

/**
 * Creates `count` nodes named `<prefix>0`, `<prefix>1`, ... that are all
 * connected to `parent` by an outgoing "uses" edge.
 */
function childrenOf(
  parent: string,
  prefix: string,
  count: number,
  { kind = 'model', depth = 1 } = {},
) {
  const nodes = Array.from({ length: count }, (_, i) => makeNode(`${prefix}${i}`, { kind, depth }));
  const edges = nodes.map((child) => makeEdge(parent, child.name));
  return { nodes, edges };
}

const root = makeNode('root', { kind: 'service', depth: 0, isRoot: true });

// ---------------------------------------------------------------------------
// resolveMinimumGroupSize
// ---------------------------------------------------------------------------

describe('resolveMinimumGroupSize', () => {
  it('uses a positive integer configuration value', () => {
    expect(resolveMinimumGroupSize(3)).toBe(3);
  });

  it.each([undefined, null, 0, -1, 1.5, '3'])('uses the default for invalid value %s', (value) => {
    expect(resolveMinimumGroupSize(value)).toBe(MIN_GROUP_SIZE);
  });
});

// ---------------------------------------------------------------------------
// buildGraphGroups
// ---------------------------------------------------------------------------

describe('buildGraphGroups', () => {
  it('uses a configured minimum group size', () => {
    const models = childrenOf('root', 'model', 3);

    const groups = buildGraphGroups([root, ...models.nodes], models.edges, 3);

    expect(groups).toHaveLength(1);
    expect(groups[0].members).toHaveLength(3);
  });

  it('creates a group when enough nodes share the same parent, relation and kind', () => {
    const models = childrenOf('root', 'model', MIN_GROUP_SIZE);

    const groups = buildGraphGroups([root, ...models.nodes], models.edges);

    expect(groups).toHaveLength(1);
    expect(groups[0].kind).toBe('uses');
    expect(groups[0].memberKind).toBe('model');
    expect(groups[0].depth).toBe(1);
    expect(groups[0].members).toHaveLength(MIN_GROUP_SIZE);
  });

  it('does not create a group when there are too few nodes', () => {
    const models = childrenOf('root', 'model', TOO_SMALL);

    const groups = buildGraphGroups([root, ...models.nodes], models.edges);

    expect(groups).toEqual([]);
  });

  it('does not count the same node twice when two parallel edges lead to it', () => {
    // TOO_SMALL distinct nodes + a duplicate edge to one of them
    // must still be below the threshold.
    const models = childrenOf('root', 'model', TOO_SMALL);
    const duplicateEdge = makeEdge('root', 'model0', { id: 'duplicate' });

    const groups = buildGraphGroups([root, ...models.nodes], [...models.edges, duplicateEdge]);

    expect(groups).toEqual([]);
  });

  it('puts a node in only one group, and the bigger group wins', () => {
    // root --uses--> 6 models
    // other --owns--> the first 5 of those same models
    const other = makeNode('other', { kind: 'service' });
    const models = childrenOf('root', 'model', BIG_GROUP);
    const ownedByOther = models.nodes
      .slice(0, MIN_GROUP_SIZE)
      .map((model) => makeEdge('other', model.name, { kind: 'owns' }));

    const groups = buildGraphGroups(
      [root, other, ...models.nodes],
      [...models.edges, ...ownedByOther],
    );

    expect(groups.map((group) => group.kind)).toEqual(['uses']);
    expect(groups[0].members).toHaveLength(BIG_GROUP);
  });

  it('groups incoming relations in the same column as the members', () => {
    // 5 applications (depth -1) --uses--> root
    const applications = Array.from({ length: MIN_GROUP_SIZE }, (_, i) =>
      makeNode(`app${i}`, { kind: 'application', depth: -1 }),
    );
    const incomingEdges = applications.map((app) =>
      makeEdge(app.name, 'root', { direction: 'incoming' }),
    );

    const [group] = buildGraphGroups([root, ...applications], incomingEdges);

    expect(group.memberKind).toBe('application');
    expect(group.depth).toBe(-1);
    expect(group.members).toHaveLength(MIN_GROUP_SIZE);
  });
});

// ---------------------------------------------------------------------------
// hiddenMembers
// ---------------------------------------------------------------------------

describe('hiddenMembers', () => {
  const models = childrenOf('root', 'model', BIG_GROUP);
  const groups = buildGraphGroups([root, ...models.nodes], models.edges);
  const groupId = groups[0].id;

  it('hides every member of a collapsed group, pointing to the group id', () => {
    const collapsed = new Set<string>();

    const hidden = hiddenMembers(groups, collapsed);

    expect(hidden.size).toBe(BIG_GROUP);
    expect(hidden.get('model0')).toBe(groupId);
  });

  it('hides nothing when the group is expanded', () => {
    const expanded = new Set([groupId]);

    const hidden = hiddenMembers(groups, expanded);

    expect(hidden.size).toBe(0);
  });
});

// ---------------------------------------------------------------------------
// buildDisplayEdges
// ---------------------------------------------------------------------------

describe('buildDisplayEdges', () => {
  const models = childrenOf('root', 'model', BIG_GROUP);
  const groups = buildGraphGroups([root, ...models.nodes], models.edges);
  const groupId = groups[0].id;

  it('replaces all edges to a collapsed group with one edge carrying a count', () => {
    const edges = buildDisplayEdges(models.edges, groups, new Set());

    expect(edges).toHaveLength(1);
    expect(edges[0]).toMatchObject({
      fromNode: 'root',
      toNode: groupId,
      kind: 'uses',
      count: BIG_GROUP,
    });
  });

  it('keeps every edge separate when the group is expanded', () => {
    const edges = buildDisplayEdges(models.edges, groups, new Set([groupId]));

    expect(edges).toHaveLength(BIG_GROUP);
    expect(edges.every((edge) => edge.count === 1)).toBe(true);
  });

  it('merges parallel edges even when there are no groups at all', () => {
    const original = makeEdge('root', 'x');
    const parallel = makeEdge('root', 'x', { id: 'parallel' });

    const edges = buildDisplayEdges([original, parallel], [], new Set());

    expect(edges).toHaveLength(1);
    expect(edges[0]).toMatchObject({ fromNode: 'root', toNode: 'x', kind: 'uses', count: 2 });
  });

  it('connects a nested group to the group that hides its parent node', () => {
    // root --> model0..model4 (group A)
    //           model0 --> dataset0..dataset4 (group B)
    // model0 is hidden inside group A, so group B must hang off group A.
    const modelsLevel = childrenOf('root', 'model', MIN_GROUP_SIZE);
    const datasetsLevel = childrenOf('model0', 'dataset', MIN_GROUP_SIZE, {
      kind: 'dataset',
      depth: 2,
    });
    const allEdges = [...modelsLevel.edges, ...datasetsLevel.edges];
    const nestedGroups = buildGraphGroups(
      [root, ...modelsLevel.nodes, ...datasetsLevel.nodes],
      allEdges,
    );
    const modelGroup = nestedGroups.find((group) => group.memberKind === 'model');
    const datasetGroup = nestedGroups.find((group) => group.memberKind === 'dataset');

    const edges = buildDisplayEdges(allEdges, nestedGroups, new Set());

    const edgeIntoDatasets = edges.find((edge) => edge.toNode === datasetGroup?.id);
    expect(edgeIntoDatasets?.fromNode).toBe(modelGroup?.id);
  });

  it('does not merge relations from one collapsed group into two different target groups', () => {
    // root --> model0..model4 (group A)
    // model0..model4 --calls--> dataset0..dataset4 (group B)
    // model0..model4 --calls--> service0..service4 (group C)
    // Group A is collapsed, so its "calls" edges are re-pointed at A,
    // but they go to two distinct groups and must stay as two edges.
    const modelsLevel = childrenOf('root', 'model', MIN_GROUP_SIZE);
    const datasetNodes = Array.from({ length: MIN_GROUP_SIZE }, (_, i) =>
      makeNode(`dataset${i}`, { kind: 'dataset', depth: 2 }),
    );
    const serviceNodes = Array.from({ length: MIN_GROUP_SIZE }, (_, i) =>
      makeNode(`service${i}`, { kind: 'service', depth: 2 }),
    );
    const callEdges = modelsLevel.nodes.flatMap((model) => [
      ...datasetNodes.map((dataset) => makeEdge(model.name, dataset.name, { kind: 'calls' })),
      ...serviceNodes.map((service) => makeEdge(model.name, service.name, { kind: 'calls' })),
    ]);
    const allEdges = [...modelsLevel.edges, ...callEdges];
    const allGroups = buildGraphGroups(
      [root, ...modelsLevel.nodes, ...datasetNodes, ...serviceNodes],
      allEdges,
    );
    const modelGroup = allGroups.find((group) => group.memberKind === 'model');
    const datasetGroup = allGroups.find((group) => group.memberKind === 'dataset');
    const serviceGroup = allGroups.find((group) => group.memberKind === 'service');

    const edges = buildDisplayEdges(allEdges, allGroups, new Set());

    const callsEdges = edges.filter((edge) => edge.kind === 'calls');
    expect(callsEdges).toHaveLength(2);
    expect(callsEdges.map((edge) => edge.fromNode)).toEqual([modelGroup?.id, modelGroup?.id]);
    expect(callsEdges.map((edge) => edge.toNode).sort()).toEqual(
      [datasetGroup?.id, serviceGroup?.id].sort(),
    );
    // Each target group receives every member's call: 5 models x 5 targets.
    expect(callsEdges.every((edge) => edge.count === MIN_GROUP_SIZE * MIN_GROUP_SIZE)).toBe(true);
  });
});
