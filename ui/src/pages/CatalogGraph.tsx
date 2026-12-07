import {
  Background,
  Controls,
  type Edge,
  MarkerType,
  MiniMap,
  type Node,
  Position,
  ReactFlow,
  type ReactFlowInstance,
  useEdgesState,
  useNodesState,
} from '@xyflow/react';
import {
  ArrowRight,
  ChevronDown,
  ChevronRight,
  Focus,
  GitBranch,
  Network,
  Share2,
} from 'lucide-react';
import type React from 'react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useNavigate } from 'react-router';
import '@xyflow/react/dist/style.css';

import InferenceEndpointDetails from '../components/details/InferenceEndpointDetails';
import PropertiesPanel from '../components/PropertiesPanel';
import RelationDetails from '../components/RelationDetails';
import { Badge } from '../components/ui/badge';
import { Button } from '../components/ui/button';
import { Card, CardContent } from '../components/ui/card';
import { Input } from '../components/ui/input';
import {
  type CatalogGraphEdge,
  type CatalogGraphNode,
  type CatalogGraphRoot,
  useCatalogGraph,
} from '../hooks/useCatalogGraph';

// TODO: how to make in a way that is not hardcoded?
const typePalette: Record<string, { fill: string; stroke: string }> = {
  application: { fill: '#dff4ff', stroke: '#0b6fa4' },
  model: { fill: '#fff1d6', stroke: '#b36b00' },
  dataset: { fill: '#def7e5', stroke: '#13795b' },
  deployment: { fill: '#f3e8ff', stroke: '#6b21a8' },
  service: { fill: '#fce7f3', stroke: '#9d174d' },
  'Kustomization.fluxcd': { fill: '#e0f2fe', stroke: '#0369a1' },
  'HelmChart.fluxcd': { fill: '#fef3c7', stroke: '#b45309' },
  git_repository: { fill: '#e0e7ff', stroke: '#3730a3' },
};

/** Depth of the graph slice loaded when the tab is first opened. */
const DEFAULT_DEPTH = 2;
/** Horizontal distance between two consecutive depth columns. */
const COLUMN_SPACING = 300;
/** Vertical distance between two nodes of the same depth column. */
const ROW_SPACING = 150;

type GraphGroup = {
  id: string;
  kind: string;
  direction: 'incoming' | 'outgoing';
  fixedNode: string;
  memberKind: string;
  members: CatalogGraphNode[];
  relations: CatalogGraphEdge[];
  depth: number;
};

type DisplayEdge = {
  id: string;
  edge: CatalogGraphEdge;
  fromNode: string;
  toNode: string;
  label: string;
};

function graphNodeId(node: CatalogGraphNode) {
  return node.name;
}

function buildGraphGroups(nodes: CatalogGraphNode[], edges: CatalogGraphEdge[]): GraphGroup[] {
  const nodeById = new Map(nodes.map((node) => [graphNodeId(node), node]));
  const candidates = new Map<string, CatalogGraphEdge[]>();

  for (const edge of edges) {
    const fixedNode = edge.direction === 'outgoing' ? edge.fromNode : edge.toNode;
    const memberId = edge.direction === 'outgoing' ? edge.toNode : edge.fromNode;
    const member = nodeById.get(memberId);
    if (!member || member.isRoot) continue;

    const key = JSON.stringify([edge.direction, fixedNode, edge.kind, member.kind]);
    candidates.set(key, [...(candidates.get(key) ?? []), edge]);
  }

  const groups = Array.from(candidates.entries())
    .map(([key, relations]) => {
      const first = relations[0];
      const fixedNode = first.direction === 'outgoing' ? first.fromNode : first.toNode;
      const memberKind = nodeById.get(
        first.direction === 'outgoing' ? first.toNode : first.fromNode,
      )?.kind;
      const members = Array.from(
        new Set(
          relations.map((edge) => (edge.direction === 'outgoing' ? edge.toNode : edge.fromNode)),
        ),
      )
        .map((id) => nodeById.get(id))
        .filter((node): node is CatalogGraphNode => node !== undefined)
        .sort((left, right) => left.label.localeCompare(right.label));

      return {
        id: `group:${encodeURIComponent(key)}`,
        kind: first.kind,
        direction: first.direction,
        fixedNode,
        memberKind: memberKind ?? 'resource',
        members,
        relations,
        depth: members[0]?.depth ?? 0,
      } satisfies GraphGroup;
    })
    .filter((group) => group.members.length >= 5)
    .sort(
      (left, right) =>
        right.members.length - left.members.length || left.id.localeCompare(right.id),
    );

  const claimedMembers = new Set<string>();
  const nonOverlappingGroups: GraphGroup[] = [];
  for (const group of groups) {
    if (group.members.some((member) => claimedMembers.has(member.name))) continue;
    for (const member of group.members) claimedMembers.add(member.name);
    nonOverlappingGroups.push(group);
  }
  return nonOverlappingGroups;
}

function buildDisplayEdges(
  edges: CatalogGraphEdge[],
  groups: GraphGroup[],
  expandedGroupIds: Set<string>,
): DisplayEdge[] {
  const collapsedGroups = groups.filter((group) => !expandedGroupIds.has(group.id));
  const memberToGroup = new Map<string, GraphGroup>();
  const relationToGroup = new Map<string, GraphGroup>();

  for (const group of collapsedGroups) {
    for (const member of group.members) memberToGroup.set(member.name, group);
    for (const relation of group.relations) relationToGroup.set(relation.id, group);
  }

  const displayEdges: DisplayEdge[] = [];
  const emittedGroups = new Set<string>();
  const remappedEdges = new Map<string, DisplayEdge>();

  for (const edge of edges) {
    const group = relationToGroup.get(edge.id);
    if (group) {
      if (!emittedGroups.has(group.id)) {
        emittedGroups.add(group.id);
        displayEdges.push({
          id: group.id,
          edge,
          fromNode: group.direction === 'outgoing' ? group.fixedNode : group.id,
          toNode: group.direction === 'outgoing' ? group.id : group.fixedNode,
          label: `${group.kind} · ${group.members.length}`,
        });
      }
      continue;
    }

    const fromGroup = memberToGroup.get(edge.fromNode);
    const toGroup = memberToGroup.get(edge.toNode);
    const fromNode = fromGroup?.id ?? edge.fromNode;
    const toNode = toGroup?.id ?? edge.toNode;
    if (fromNode === toNode) continue;

    const key = JSON.stringify([fromNode, toNode, edge.kind, edge.direction]);
    if (!remappedEdges.has(key)) {
      remappedEdges.set(key, {
        id: fromGroup || toGroup ? `aggregated:${key}` : edge.id,
        edge,
        fromNode,
        toNode,
        label: edge.kind,
      });
    }
  }

  displayEdges.push(...remappedEdges.values());
  return displayEdges;
}

/** Extra, kind-specific content rendered below the label of a graph node. */
const kindDetails: Record<string, React.ComponentType<{ node: CatalogGraphNode }>> = {
  inference_endpoint: InferenceEndpointDetails,
};

function toFlowNode(
  node: CatalogGraphNode,
  position: { x: number; y: number },
  onFocus: (node: CatalogGraphNode) => void,
): Node {
  const palette = typePalette[node.kind] ?? { fill: '#ffffff', stroke: '#94a3b8' };
  const KindDetails = kindDetails[node.kind];

  const displayLabel = (
    <div className="flex gap-2 text-left h-full">
      <div className="flex-1 min-w-0 flex flex-col gap-1.5">
        <div className="flex items-center justify-between gap-2">
          <span
            className="text-[10px] font-bold uppercase tracking-wider truncate"
            style={{ color: palette.stroke }}
          >
            {node.kind}
          </span>
          {!node.isRoot && (
            <Button
              type="button"
              variant="ghost"
              size="icon-xs"
              onClick={(e) => {
                e.stopPropagation();
                onFocus(node);
              }}
              title="Set as root"
              className="h-auto shrink-0 rounded p-1 text-gray-400 transition-colors hover:bg-black/5 hover:text-gray-700"
            >
              <Focus size={13} />
            </Button>
          )}
        </div>
        <span className="font-semibold break-all text-sm leading-tight text-[#17324d]">
          {node.label}
        </span>
        {KindDetails && <KindDetails node={node} />}
      </div>
    </div>
  );

  return {
    id: graphNodeId(node),
    position,
    sourcePosition: Position.Right,
    targetPosition: Position.Left,
    data: {
      label: displayLabel,
      path: node.path,
      nodeKind: node.kind,
      depth: node.depth,
      isRoot: node.isRoot,
    },
    draggable: true,
    selectable: true,
    style: {
      width: 220,
      borderRadius: 10,
      border: '1px solid #e2e8f0',
      borderLeft: `6px solid ${palette.stroke}`,
      background: node.isRoot ? '#f0faf4' : '#ffffff',
      boxShadow: node.isRoot
        ? '0 20px 40px rgba(15, 23, 42, 0.12)'
        : '0 12px 28px rgba(15, 23, 42, 0.06)',
      padding: '14px 14px 14px 14px',
      color: '#17324d',
    },
  };
}

function toFlowGroupNode(
  group: GraphGroup,
  position: { x: number; y: number },
  onToggle: (groupId: string) => void,
): Node {
  const color = typePalette[group.memberKind]?.stroke ?? '#64748b';
  const label = (
    <Button
      type="button"
      variant="outline"
      size="sm"
      aria-label={`Expand ${group.members.length} ${group.memberKind} nodes connected by ${group.kind}`}
      aria-expanded={false}
      onClick={(event) => {
        event.stopPropagation();
        onToggle(group.id);
      }}
      className="h-auto min-h-12 w-[220px] justify-start gap-2 whitespace-normal rounded-xl border-gray-200 bg-white px-3 py-2 text-left shadow-md"
    >
      <ChevronRight size={16} className="shrink-0 text-primary" />
      <span className="min-w-0">
        <span className="block text-[10px] font-bold uppercase tracking-wider" style={{ color }}>
          {group.kind}
        </span>
        <span className="block font-semibold text-[#17324d]">
          {group.members.length} {group.memberKind}s
        </span>
        <span className="block text-xs font-normal text-muted-foreground">Click to expand</span>
      </span>
    </Button>
  );

  return {
    id: group.id,
    position,
    sourcePosition: Position.Right,
    targetPosition: Position.Left,
    data: { label, isGroup: true, groupId: group.id, depth: group.depth },
    draggable: true,
    selectable: true,
    style: { width: 230, padding: 0, border: 'none', background: 'transparent' },
  };
}

function layoutNodes(
  nodes: CatalogGraphNode[],
  groups: GraphGroup[],
  expandedGroupIds: Set<string>,
  onFocus: (node: CatalogGraphNode) => void,
  onToggleGroup: (groupId: string) => void,
): Node[] {
  const collapsedGroups = groups.filter((group) => !expandedGroupIds.has(group.id));
  const hiddenMembers = new Set(
    collapsedGroups.flatMap((group) => group.members.map((member) => member.name)),
  );
  type LayoutItem = { node?: CatalogGraphNode; group?: GraphGroup; depth: number };
  const grouped = new Map<number, LayoutItem[]>();
  const visibleItems: LayoutItem[] = [
    ...nodes
      .filter((node) => !hiddenMembers.has(node.name))
      .map((node) => ({ node, depth: node.depth })),
    ...collapsedGroups.map((group) => ({ group, depth: group.depth })),
  ];
  const sortedDepths = Array.from(new Set(visibleItems.map((item) => item.depth))).sort(
    (left, right) => left - right,
  );
  const depthOffsets = new Map(sortedDepths.map((depth, index) => [depth, index]));

  for (const item of visibleItems) {
    const current = grouped.get(item.depth) ?? [];
    current.push(item);
    grouped.set(item.depth, current);
  }

  const positioned: Node[] = [];

  Array.from(grouped.entries())
    .sort(([leftDepth], [rightDepth]) => leftDepth - rightDepth)
    .forEach(([depth, groupNodes]) => {
      const orderedNodes = [...groupNodes].sort((left, right) => {
        const leftLabel =
          left.node?.label ?? `${left.group?.members.length} ${left.group?.memberKind}`;
        const rightLabel =
          right.node?.label ?? `${right.group?.members.length} ${right.group?.memberKind}`;
        return leftLabel.localeCompare(rightLabel);
      });

      // Centring the column keeps neighbours roughly level with each other
      const columnOffset = ((orderedNodes.length - 1) * ROW_SPACING) / 2;

      orderedNodes.forEach((item, index) => {
        const position = {
          x: (depthOffsets.get(depth) ?? 0) * COLUMN_SPACING,
          y: index * ROW_SPACING - columnOffset,
        };
        positioned.push(
          item.node
            ? toFlowNode(item.node, position, onFocus)
            : toFlowGroupNode(item.group as GraphGroup, position, onToggleGroup),
        );
      });
    });

  return positioned;
}

function toFlowEdge(displayEdge: DisplayEdge): Edge {
  const { edge } = displayEdge;
  const color = edge.direction === 'incoming' ? '#7b4bb3' : '#3b6a8a';
  const labelColor = edge.direction === 'incoming' ? '#5e3789' : '#24455f';

  return {
    id: displayEdge.id,
    source: displayEdge.fromNode,
    target: displayEdge.toNode,
    label: displayEdge.label,
    data: { catalogEdge: edge },
    animated: false,
    markerEnd: {
      type: MarkerType.ArrowClosed,
      width: 18,
      height: 18,
      color,
    },
    style: {
      stroke: color,
      strokeWidth: 2,
    },
    labelStyle: {
      fill: labelColor,
      fontWeight: 700,
      fontSize: 11,
    },
    labelBgStyle: {
      fill: '#ffffff',
      fillOpacity: 0.88,
    },
  };
}

type CatalogGraphProps = {
  rootNode: CatalogGraphRoot;
  /** Rendered in the toolbar, right before the graph stats. */
  toolbarAddon?: React.ReactNode;
};

export default function CatalogGraph({ rootNode, toolbarAddon }: CatalogGraphProps) {
  const navigate = useNavigate();
  const [depth, setDepth] = useState(DEFAULT_DEPTH);
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null);
  const [selectedEdgeId, setSelectedEdgeId] = useState<string | null>(null);
  const [expandedGroupIds, setExpandedGroupIds] = useState<Set<string>>(() => new Set());
  const { graph, loading, error } = useCatalogGraph(rootNode, depth);
  const groups = useMemo(() => buildGraphGroups(graph.nodes, graph.edges), [graph]);
  const displayEdges = useMemo(
    () => buildDisplayEdges(graph.edges, groups, expandedGroupIds),
    [graph.edges, groups, expandedGroupIds],
  );

  // The state of nodes/edges is controlled by React Flow, allowing the
  // user to drag them. The layout is recalculated from scratch on every
  // data change from the hook (e.g., after a depth change).
  const [flowNodes, setFlowNodes, onNodesChange] = useNodesState<Node>([]);
  const [flowEdges, setFlowEdges, onEdgesChange] = useEdgesState<Edge>([]);
  const instanceRef = useRef<ReactFlowInstance | null>(null);

  const handleFocusNode = useCallback(
    (graphNode: CatalogGraphNode) => {
      navigate(
        `/catalog/${encodeURIComponent(graphNode.kind)}/${encodeURIComponent(graphNode.path)}`,
      );
    },
    [navigate],
  );

  const handleToggleGroup = useCallback((groupId: string) => {
    setExpandedGroupIds((current) => {
      const next = new Set(current);
      if (next.has(groupId)) next.delete(groupId);
      else next.add(groupId);
      return next;
    });
    setSelectedNodeId(null);
    setSelectedEdgeId(null);
  }, []);

  useEffect(() => {
    setFlowNodes(
      layoutNodes(graph.nodes, groups, expandedGroupIds, handleFocusNode, handleToggleGroup),
    );
    setFlowEdges(displayEdges.map(toFlowEdge));
    setSelectedEdgeId(null);
  }, [
    graph,
    groups,
    expandedGroupIds,
    displayEdges,
    setFlowNodes,
    setFlowEdges,
    handleFocusNode,
    handleToggleGroup,
  ]);

  // Auto-fit view after each layout change (e.g., depth change).
  useEffect(() => {
    requestAnimationFrame(() => {
      instanceRef.current?.fitView({
        maxZoom: 1, // Prevents from zooming in too much in default view
      });
    });
  }, []);

  const selectedNode =
    graph.nodes.find((node) => graphNodeId(node) === selectedNodeId) ?? graph.nodes[0] ?? null;
  const selectedEdge = displayEdges.find((edge) => edge.id === selectedEdgeId)?.edge ?? null;
  const incomingCount = graph.edges.filter((edge) => edge.direction === 'incoming').length;
  const outgoingCount = graph.edges.filter((edge) => edge.direction === 'outgoing').length;

  const handleNodeClick = (_: React.MouseEvent, node: Node) => {
    if (node.data.isGroup === true) {
      handleToggleGroup(String(node.data.groupId));
      return;
    }
    setSelectedNodeId(node.id);
    setSelectedEdgeId(null);
  };

  const handleEdgeClick = (_: React.MouseEvent, edge: Edge) => {
    setSelectedEdgeId(edge.id);
  };

  const handlePaneClick = () => setSelectedEdgeId(null);

  return (
    <div className="flex flex-col gap-3">
      {/* Compact toolbar: depth controls + inline stats */}
      <div className="flex flex-wrap items-center gap-3">
        <div className="flex items-center gap-2">
          <label
            htmlFor="catalog-graph-depth"
            className="text-[0.65rem] font-semibold uppercase tracking-[0.18em] text-muted-foreground"
          >
            Depth
          </label>
          <Input
            id="catalog-graph-depth"
            type="number"
            min={1}
            value={depth}
            onChange={(event) => setDepth(Math.max(1, Number(event.target.value) || 1))}
            className="w-16 h-8"
          />
        </div>

        {groups.length > 0 && (
          <fieldset className="flex flex-wrap items-center gap-1.5">
            <legend className="sr-only">Graph groups</legend>
            {groups.map((group) => {
              const expanded = expandedGroupIds.has(group.id);
              return (
                <Button
                  key={group.id}
                  type="button"
                  variant="outline"
                  size="xs"
                  aria-expanded={expanded}
                  onClick={() => handleToggleGroup(group.id)}
                  title={`${expanded ? 'Collapse' : 'Expand'} ${group.members.length} ${group.memberKind}s`}
                >
                  {expanded ? <ChevronDown /> : <ChevronRight />}
                  {expanded ? 'Collapse' : 'Expand'} {group.members.length} {group.memberKind}s
                </Button>
              );
            })}
          </fieldset>
        )}

        <div className="flex-1 min-w-4" />

        {toolbarAddon}

        <div className="flex items-center gap-3 text-xs text-muted-foreground">
          <span className="inline-flex items-center gap-1">
            <Network size={14} className="text-primary" />
            <strong className="text-foreground">{graph.nodes.length}</strong> nodes
          </span>
          <span className="inline-flex items-center gap-1">
            <Share2 size={14} className="text-primary" />
            <strong className="text-foreground">{graph.edges.length}</strong> edges
          </span>
          <span className="inline-flex items-center gap-1">
            <ArrowRight size={14} className="text-[#7b4bb3]" />
            <strong className="text-foreground">{incomingCount}</strong> in
          </span>
          <span className="inline-flex items-center gap-1">
            <ArrowRight size={14} className="text-[#3b6a8a]" />
            <strong className="text-foreground">{outgoingCount}</strong> out
          </span>
          <span className="inline-flex items-center gap-1">
            <GitBranch size={14} className="text-primary" />
            <strong className="text-foreground">{depth}</strong> depth
          </span>
        </div>
      </div>

      <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_320px]">
        <Card className="min-h-0 overflow-hidden rounded-[20px] border-gray-200">
          <div className="relative h-[580px]">
            {loading && (
              <div className="absolute inset-0 z-20 flex items-center justify-center bg-card/85">
                <p className="text-sm text-muted-foreground">Loading graph...</p>
              </div>
            )}

            {error && !loading && (
              <div className="absolute inset-0 z-20 flex items-center justify-center bg-card/90">
                <p className="text-sm font-medium text-red-500">{error}</p>
              </div>
            )}

            <ReactFlow
              nodes={flowNodes}
              edges={flowEdges}
              onNodesChange={onNodesChange}
              onEdgesChange={onEdgesChange}
              onInit={(instance) => {
                instanceRef.current = instance;
              }}
              fitView
              onNodeClick={handleNodeClick}
              onEdgeClick={handleEdgeClick}
              onPaneClick={handlePaneClick}
              nodesDraggable
              nodesConnectable={false}
              elementsSelectable
              proOptions={{ hideAttribution: true }}
              defaultEdgeOptions={{ markerEnd: { type: MarkerType.ArrowClosed } }}
            >
              <MiniMap
                pannable
                zoomable
                nodeColor={(node) => {
                  const typedNode = graph.nodes.find((item) => graphNodeId(item) === node.id);
                  const palette = typePalette[typedNode?.kind ?? ''] ?? {
                    fill: '#ced6de',
                    stroke: '#94a3b8',
                  };
                  return typedNode?.isRoot ? '#0f5c61' : palette.stroke;
                }}
              />
              <Controls showInteractive={false} />
              <Background color="#d7e2ec" gap={20} size={1.2} />
            </ReactFlow>
          </div>
        </Card>

        <div className="space-y-4">
          <Card className="rounded-[20px] border-gray-200">
            <CardContent>
              <h2 className="text-base font-semibold text-foreground">
                {selectedEdge ? 'Relation Details' : 'Node Details'}
              </h2>
              <p className="mt-1 text-sm text-muted-foreground">
                {selectedEdge
                  ? 'Source information for the selected relation.'
                  : 'Selected node in the current rooted graph slice.'}
              </p>
              <hr className="my-4 border-t border-white/10" />

              {selectedEdge ? (
                <RelationDetails edge={selectedEdge} nodes={graph.nodes} />
              ) : selectedNode ? (
                <div className="space-y-4">
                  <div>
                    <h3 className="text-xl font-bold text-foreground">{selectedNode.label}</h3>
                  </div>

                  <div className="flex gap-2">
                    <Badge variant={selectedNode.isRoot ? 'default' : 'outline'} className="w-fit">
                      {selectedNode.isRoot ? 'Root node' : 'Discovered node'}
                    </Badge>
                    <Badge variant="outline" className="w-fit">
                      Depth {selectedNode.depth}
                    </Badge>
                  </div>

                  <div>
                    <p className="text-[0.65rem] font-semibold uppercase tracking-[0.18em] text-muted-foreground">
                      Kind
                    </p>
                    <p className="mt-1 text-sm text-foreground">{selectedNode.kind}</p>
                  </div>

                  <div>
                    <p className="text-[0.65rem] font-semibold uppercase tracking-[0.18em] text-muted-foreground">
                      Path
                    </p>
                    <p className="mt-1 break-words font-mono text-sm text-foreground">
                      {selectedNode.path}
                    </p>
                  </div>

                  <PropertiesPanel
                    props={selectedNode.properties ?? {}}
                    title="Properties"
                    layout="stacked"
                  />
                </div>
              ) : (
                <p className="text-sm text-muted-foreground">No node selected.</p>
              )}
            </CardContent>
          </Card>
        </div>
      </div>
    </div>
  );
}
