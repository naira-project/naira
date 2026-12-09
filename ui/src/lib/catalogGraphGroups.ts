import type { CatalogGraphEdge, CatalogGraphNode } from './catalogGraph';

/** Fan-outs smaller than this stay as individual nodes. */
export const MIN_GROUP_SIZE = 5;

export type GraphGroup = {
  id: string;
  /** Relation kind shared by every edge of the group. */
  kind: string;
  memberKind: string;
  members: CatalogGraphNode[];
  /** Same column as the members. */
  depth: number;
};

export type DisplayEdge = {
  id: string;
  fromNode: string;
  toNode: string;
  label: string;
  direction: CatalogGraphEdge['direction'];
};

/**
 * Finds big fan-outs: >= MIN_GROUP_SIZE nodes of the same kind and depth
 * attached to the same node by the same relation kind and direction.
 * A node belongs to at most one group; bigger groups claim their members first.
 */
export function buildGraphGroups(
  nodes: CatalogGraphNode[],
  edges: CatalogGraphEdge[],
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
    if (members.length < MIN_GROUP_SIZE) continue;
    for (const member of members) claimed.add(member.name);
    groups.push({ ...group, members });
  }
  return groups;
}

/**
 * Edges to draw for the current expand/collapse state. Endpoints hidden inside
 * a collapsed group are re-pointed at the group node, and edges that end up
 * with the same endpoints, kind and direction are merged into one counted edge.
 */
export function buildDisplayEdges(
  edges: CatalogGraphEdge[],
  groups: GraphGroup[],
  expandedGroupIds: Set<string>,
): DisplayEdge[] {
  const groupOfMember = new Map<string, string>();
  for (const group of groups) {
    if (expandedGroupIds.has(group.id)) continue;
    for (const member of group.members) groupOfMember.set(member.name, group.id);
  }
  const resolve = (name: string) => groupOfMember.get(name) ?? name;

  const merged = new Map<string, { edge: DisplayEdge; count: number }>();
  for (const edge of edges) {
    const fromNode = resolve(edge.fromNode);
    const toNode = resolve(edge.toNode);
    if (fromNode === toNode) continue; // both ends hidden in the same group

    const key = JSON.stringify([fromNode, toNode, edge.kind, edge.direction]);
    const entry = merged.get(key);
    if (entry) {
      entry.count += 1;
    } else {
      const displayEdge = {
        id: edge.id,
        fromNode,
        toNode,
        label: edge.kind,
        direction: edge.direction,
      };
      merged.set(key, { edge: displayEdge, count: 1 });
    }
  }

  return Array.from(merged.values(), ({ edge, count }) =>
    count > 1 ? { ...edge, label: `${edge.label} · ${count}` } : edge,
  );
}
