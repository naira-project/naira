import type { CatalogGraphEdge, CatalogGraphNode } from './catalogGraph';

/** Fan-outs smaller than this stay as individual nodes. */
export const MIN_GROUP_SIZE = 5;

export type GraphGroup = {
  id: string;
  /** Relation kind shared by every edge of the group. */
  kind: string;
  direction: CatalogGraphEdge['direction'];
  /** The node every member is connected to. */
  anchor: string;
  memberKind: string;
  members: CatalogGraphNode[];
  /** Column the group is drawn in: right next to its anchor. */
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
 * Finds big fan-outs (>= MIN_GROUP_SIZE nodes of the same kind attached to the
 * same node by the same relation kind and direction). A node belongs to at
 * most one group; the biggest group wins.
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

    const id = `group:${edge.direction}|${anchor}|${edge.kind}|${member.kind}`;
    const group = buckets.get(id);
    if (group) {
      group.members.push(member);
      continue;
    }

    const anchorDepth = nodeByName.get(anchor)?.depth ?? 0;
    buckets.set(id, {
      id,
      kind: edge.kind,
      direction: edge.direction,
      anchor,
      memberKind: member.kind,
      members: [member],
      depth: anchorDepth + (outgoing ? 1 : -1),
    });
  }

  const claimed = new Set<string>();
  return Array.from(buckets.values())
    .filter((group) => group.members.length >= MIN_GROUP_SIZE)
    .sort((a, b) => b.members.length - a.members.length || a.id.localeCompare(b.id))
    .filter((group) => {
      if (group.members.some((member) => claimed.has(member.name))) return false;
      for (const member of group.members) claimed.add(member.name);
      return true;
    });
}

/**
 * Edges to draw for the current expand/collapse state. Endpoints that are
 * hidden inside a collapsed group are re-pointed at the group node, and edges
 * that end up with the same endpoints, kind and direction are merged into one
 * edge labelled with their count.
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

  const merged = new Map<string, DisplayEdge>();
  const counts = new Map<string, number>();

  for (const edge of edges) {
    const fromNode = resolve(edge.fromNode);
    const toNode = resolve(edge.toNode);
    if (fromNode === toNode) continue; // both ends hidden in the same group

    const key = JSON.stringify([fromNode, toNode, edge.kind, edge.direction]);
    const count = (counts.get(key) ?? 0) + 1;
    counts.set(key, count);
    merged.set(key, {
      id: merged.get(key)?.id ?? edge.id,
      fromNode,
      toNode,
      direction: edge.direction,
      label: count > 1 ? `${edge.kind} · ${count}` : edge.kind,
    });
  }

  return Array.from(merged.values());
}