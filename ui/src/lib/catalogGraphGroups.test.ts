import { describe, expect, it } from 'vitest';
import type { CatalogGraphEdge, CatalogGraphNode } from './catalogGraph';
import {
  buildDisplayEdges,
  buildGraphGroups,
  hiddenMembers,
  MIN_GROUP_SIZE,
} from './catalogGraphGroups';

function node(name: string, kind = 'model', depth = 1, isRoot = false): CatalogGraphNode {
  return { id: name, name, kind, path: name, label: name, depth, isRoot };
}

function edge(from: string, to: string, kind = 'uses'): CatalogGraphEdge {
  return { id: `outgoing:${from}>${to}`, kind, fromNode: from, toNode: to, direction: 'outgoing' };
}

function connectedNodes(parent: string, prefix: string, count: number, kind = 'model', depth = 1) {
  const members = Array.from({ length: count }, (_, i) => node(`${prefix}${i}`, kind, depth));
  return { members, edges: members.map((member) => edge(parent, member.name)) };
}

const root = node('root', 'service', 0, true);

describe('buildGraphGroups', () => {
  it('groups at least MIN_GROUP_SIZE connected nodes', () => {
    const { members, edges } = connectedNodes('root', 'm', MIN_GROUP_SIZE);
    const groups = buildGraphGroups([root, ...members], edges);

    expect(groups).toHaveLength(1);
    expect(groups[0]).toMatchObject({ kind: 'uses', memberKind: 'model', depth: 1 });
    expect(groups[0].members).toHaveLength(MIN_GROUP_SIZE);
  });

  it('leaves smaller groups unchanged', () => {
    const { members, edges } = connectedNodes('root', 'm', MIN_GROUP_SIZE - 1);
    expect(buildGraphGroups([root, ...members], edges)).toEqual([]);
  });

  it('never puts a node into two groups; the bigger group wins', () => {
    const big = connectedNodes('root', 'm', 6);
    const other = node('other', 'service');
    const overlapping = big.members
      .slice(0, MIN_GROUP_SIZE)
      .map((member) => edge('other', member.name, 'owns'));

    const groups = buildGraphGroups([root, other, ...big.members], [...big.edges, ...overlapping]);

    expect(groups.map((group) => group.kind)).toEqual(['uses']);
  });

  it('counts a member once when parallel relations point at it', () => {
    const { members, edges } = connectedNodes('root', 'm', MIN_GROUP_SIZE - 1);
    const parallel = { ...edge('root', 'm0'), id: 'outgoing:parallel' };
    expect(buildGraphGroups([root, ...members], [...edges, parallel])).toEqual([]);
  });

  it('groups incoming relations in the members’ own column', () => {
    const members = Array.from({ length: MIN_GROUP_SIZE }, (_, i) =>
      node(`c${i}`, 'application', -1),
    );
    const edges = members.map((member) => ({
      ...edge(member.name, 'root'),
      id: `incoming:${member.name}`,
      direction: 'incoming' as const,
    }));

    const [group] = buildGraphGroups([root, ...members], edges);
    expect(group).toMatchObject({ memberKind: 'application', depth: -1 });
    expect(group.members).toHaveLength(MIN_GROUP_SIZE);
  });
});

describe('hiddenMembers', () => {
  const { members, edges } = connectedNodes('root', 'm', 6);
  const groups = buildGraphGroups([root, ...members], edges);

  it('maps members of collapsed groups to their group id', () => {
    const hidden = hiddenMembers(groups, new Set());

    expect(hidden.size).toBe(6);
    expect(hidden.get('m0')).toBe(groups[0].id);
  });

  it('hides nothing once the group is expanded', () => {
    expect(hiddenMembers(groups, new Set([groups[0].id])).size).toBe(0);
  });
});

describe('buildDisplayEdges', () => {
  const { members, edges } = connectedNodes('root', 'm', 6);
  const groups = buildGraphGroups([root, ...members], edges);

  it('collapses a group into one counted edge', () => {
    const display = buildDisplayEdges(edges, groups, new Set());

    expect(display).toHaveLength(1);
    expect(display[0]).toMatchObject({
      fromNode: 'root',
      toNode: groups[0].id,
      kind: 'uses',
      count: 6,
    });
  });

  it('shows every edge once the group is expanded', () => {
    const display = buildDisplayEdges(edges, groups, new Set([groups[0].id]));

    expect(display).toHaveLength(6);
    expect(display.every((item) => item.count === 1)).toBe(true);
  });

  it('merges parallel relations even when nothing is grouped', () => {
    const parallel = { ...edge('root', 'x'), id: 'outgoing:parallel' };
    const display = buildDisplayEdges([edge('root', 'x'), parallel], [], new Set());

    expect(display).toEqual([
      expect.objectContaining({ fromNode: 'root', toNode: 'x', kind: 'uses', count: 2 }),
    ]);
  });

  it('attaches a nested group to the group that hides its anchor', () => {
    const parents = connectedNodes('root', 'a', 5);
    const children = connectedNodes('a0', 'b', 5, 'dataset', 2);
    const allEdges = [...parents.edges, ...children.edges];
    const nestedGroups = buildGraphGroups(
      [root, ...parents.members, ...children.members],
      allEdges,
    );
    const parentGroup = nestedGroups.find((group) => group.memberKind === 'model');
    const childGroup = nestedGroups.find((group) => group.memberKind === 'dataset');

    const display = buildDisplayEdges(allEdges, nestedGroups, new Set());

    expect(display.find((item) => item.toNode === childGroup?.id)?.fromNode).toBe(parentGroup?.id);
  });
});
