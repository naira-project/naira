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
import { ArrowRight, Focus, GitBranch, Network, Share2 } from 'lucide-react';
import type React from 'react';
import { useCallback, useEffect, useRef, useState } from 'react';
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

function graphNodeId(node: CatalogGraphNode) {
  return node.name;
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

function layoutNodes(nodes: CatalogGraphNode[], onFocus: (node: CatalogGraphNode) => void): Node[] {
  const grouped = new Map<number, CatalogGraphNode[]>();
  const sortedDepths = Array.from(new Set(nodes.map((node) => node.depth))).sort(
    (left, right) => left - right,
  );
  const depthOffsets = new Map(sortedDepths.map((depth, index) => [depth, index]));

  for (const node of nodes) {
    const current = grouped.get(node.depth) ?? [];
    current.push(node);
    grouped.set(node.depth, current);
  }

  const positioned: Node[] = [];

  Array.from(grouped.entries())
    .sort(([leftDepth], [rightDepth]) => leftDepth - rightDepth)
    .forEach(([depth, groupNodes]) => {
      const orderedNodes = [...groupNodes].sort((left, right) => {
        if (left.kind === right.kind) {
          return left.path.localeCompare(right.path);
        }
        return left.kind.localeCompare(right.kind);
      });

      // Centring the column keeps neighbours roughly level with each other
      const columnOffset = ((orderedNodes.length - 1) * ROW_SPACING) / 2;

      orderedNodes.forEach((node, index) => {
        positioned.push(
          toFlowNode(
            node,
            {
              x: (depthOffsets.get(depth) ?? 0) * COLUMN_SPACING,
              y: index * ROW_SPACING - columnOffset,
            },
            onFocus,
          ),
        );
      });
    });

  return positioned;
}

function toFlowEdge(edge: CatalogGraphEdge): Edge {
  const color = edge.direction === 'incoming' ? '#7b4bb3' : '#3b6a8a';
  const labelColor = edge.direction === 'incoming' ? '#5e3789' : '#24455f';

  return {
    id: edge.id,
    source: edge.fromNode,
    target: edge.toNode,
    label: edge.kind,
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
  const { graph, loading, error } = useCatalogGraph(rootNode, depth);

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

  useEffect(() => {
    setFlowNodes(layoutNodes(graph.nodes, handleFocusNode));
    setFlowEdges(graph.edges.map(toFlowEdge));
    setSelectedEdgeId(null);
  }, [graph, setFlowNodes, setFlowEdges, handleFocusNode]);

  useEffect(() => {
    setFlowEdges((edges) =>
      edges.map((edge) => {
        const selected = edge.id === selectedEdgeId;
        return {
          ...edge,
          selected,
          style: { ...edge.style, strokeWidth: selected ? 3.5 : 2 },
          zIndex: selected ? 10 : 0,
        };
      }),
    );
  }, [selectedEdgeId, setFlowEdges]);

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
  const selectedEdge = graph.edges.find((edge) => edge.id === selectedEdgeId) ?? null;
  const incomingCount = graph.edges.filter((edge) => edge.direction === 'incoming').length;
  const outgoingCount = graph.edges.filter((edge) => edge.direction === 'outgoing').length;

  const handleNodeClick = (_: React.MouseEvent, node: Node) => {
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
