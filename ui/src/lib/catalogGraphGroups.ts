import type { CatalogGraphEdge, CatalogGraphNode } from './catalogGraph';

/** Default minimum group size; groups smaller than this stay as individual nodes. */
export const MIN_GROUP_SIZE = 5;

/** Returns a valid configured group size, falling back to the default for invalid values. */
export function resolveMinimumGroupSize(value: unknown): number {
  return typeof value === 'number' && Number.isInteger(value) && value > 0
    ? value
    : MIN_GROUP_SIZE;
}

export type GraphGroup = {
  id: string;
  /** Relation kind shared by every edge of the group. */
  kind: string;
  memberKind: string;
  members: CatalogGraphNode[];
  /** Same column as the members. */
  depth: number;
};

export type DisplayEdge = CatalogGraphEdge & {
  /** Number of relations merged into this edge. */
  count: number;
};

/**
 * Finds groups of at least `minimumGroupSize` nodes of the same kind and depth
 * connected to the same node by the same relation kind and direction.
 * A node belongs to at most one group; bigger groups claim their members first.
 */
export function buildGraphGroups(
  nodes: CatalogGraphNode[],
  edges: CatalogGraphEdge[],
  minimumGroupSize = MIN_GROUP_SIZE,
): GraphGroup[] {
  const nodeByName = new Map(nodes.map((node) => [node.name, node]));
  const buckets = new Map<string, GraphGroup>();

  for (const edge of edges) {
    const outgoing = edge.direction === 'outgoing';
    const anchor = outgoing ? edge.fromNode : edge.toNode;
    const member = nodeByName.get(outgoing ? edge.toNode : edge.fromNode);
    if (!member || member.isRoot) continue;

    const id = `group:${edge.direction}|${anchor}|${edge.kind}|${member.kind}|${member.depth}`;
    let group = buckets.get(id);
    if (!group) {
      group = { id, kind: edge.kind, memberKind: member.kind, members: [], depth: member.depth };
      buckets.set(id, group);
    }
    // Parallel relations of the same kind must not count a member twice.
    if (!group.members.includes(member)) group.members.push(member);
  }

  const claimed = new Set<string>();
  const groups: GraphGroup[] = [];
  const bySize = Array.from(buckets.values()).sort(
    (a, b) => b.members.length - a.members.length || a.id.localeCompare(b.id),
  );

  for (const group of bySize) {
    const members = group.members.filter((member) => !claimed.has(member.name));
    if (members.length < minimumGroupSize) continue;
    for (const member of members) claimed.add(member.name);
    groups.push({ ...group, members });
  }
  return groups;
}

/** Member name → id of the collapsed group that currently hides it. */
export function hiddenMembers(
  groups: GraphGroup[],
  expandedGroupIds: Set<string>,
): Map<string, string> {
  const hidden = new Map<string, string>();
  for (const group of groups) {
    if (expandedGroupIds.has(group.id)) continue;
    for (const member of group.members) hidden.set(member.name, group.id);
  }
  return hidden;
}

/**
 * Edges to draw for the current expand/collapse state. Endpoints hidden inside
 * a collapsed group are re-pointed at the group node, and edges that end up
 * with the same endpoints, kind and direction are merged (see `count`).
 */
export function buildDisplayEdges(
  edges: CatalogGraphEdge[],
  groups: GraphGroup[],
  expandedGroupIds: Set<string>,
): DisplayEdge[] {
  const hidden = hiddenMembers(groups, expandedGroupIds);
  const resolve = (name: string) => hidden.get(name) ?? name;

  const merged = new Map<string, DisplayEdge>();
  for (const edge of edges) {
    const fromNode = resolve(edge.fromNode);
    const toNode = resolve(edge.toNode);
    if (fromNode === toNode) continue; // both ends hidden in the same group

    const key = JSON.stringify([fromNode, toNode, edge.kind, edge.direction]);
    const existing = merged.get(key);
    if (existing) existing.count += 1;
    else merged.set(key, { ...edge, fromNode, toNode, count: 1 });
  }
  return Array.from(merged.values());
}
