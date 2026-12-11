import { fetchRelations, type NodeResource, nodeProps } from './catalogApi';

/**
 * Parse a node path into its structural segments.
 * Path format varies per kind, but the last segment is always the short name,
 * and the second-to-last is the namespace or source.
 *
 * @example
 *   "deployment/8d8c…/cert-manager/cert-manager-cainjector"
 *     → { name: "cert-manager-cainjector", namespace: "cert-manager" }
 *   "model/litellm/idp-claude-sonnet"
 *     → { name: "idp-claude-sonnet", namespace: "litellm" }
 */
export function parsePath(path: string): { name: string; namespace?: string } {
  const segments = path.split('/').filter(Boolean);
  const name = segments[segments.length - 1] ?? path;
  const namespace = segments.length >= 2 ? segments[segments.length - 2] : undefined;
  return { name, namespace };
}

/**
 * Human-readable name for a node. The last path segment is the short name for
 * most kinds, with these exceptions:
 * - an inference endpoint's last segment is an opaque deployment ID (litellm)
 *   or a model ID, so its `model_name` property is preferred;
 * - an agent's last segment is a source-native ID (an ARN, a UID), so its
 *   `name` property is preferred;
 * - an Agent Card's path is its URL, whose last segment is usually the same
 *   file name for every card, so the whole path is shown.
 */
export function displayName(kind: string, path: string, props?: Record<string, unknown>): string {
  if (kind === 'inference_endpoint') {
    const modelName = props?.model_name;
    if (typeof modelName === 'string' && modelName !== '') return modelName;
  }
  if (kind === 'agent') {
    const name = props?.name;
    if (typeof name === 'string' && name !== '') return name;
  }
  if (kind === 'agent_card') return path;
  return parsePath(path).name;
}

const KIND_LABEL_WORDS: Record<string, string> = { mcp: 'MCP' };

/**
 * Readable label for a node kind, e.g. "agent_card" -> "Agent Card". Kinds that
 * carry a dot, such as "Kustomization.fluxcd", name a resource type and stay as they are.
 */
export function kindLabel(kind: string): string {
  if (kind.includes('.')) return kind;
  return kind
    .split('_')
    .map((word) => KIND_LABEL_WORDS[word] ?? word.charAt(0).toUpperCase() + word.slice(1))
    .join(' ');
}

/**
 * Label for the "second-to-last segment" column produced by `parsePath`, tailored per kind.
 * That segment is a real Kubernetes namespace for kinds sourced from cluster objects
 * (deployment, service, flux resources, litellm applications).
 */
const NAMESPACE_COLUMN_LABELS: Record<string, string> = {
  application: 'namespace',
  deployment: 'namespace',
  service: 'namespace',
  'Kustomization.fluxcd': 'namespace',
  'HelmChart.fluxcd': 'namespace',
};

export function namespaceColumnLabel(kind: string): string {
  return NAMESPACE_COLUMN_LABELS[kind] ?? 'group';
}

/**
 * Kinds sourced from external systems. For these, the path segment before the name is
 * just a configurable plugin path prefix, so the table shows the plugins that claimed
 * the node (see `nodePlugins`) instead of a path-derived column.
 */
const PLUGIN_COLUMN_KINDS = new Set([
  'model',
  'dataset',
  'git_repository',
  'inference_endpoint',
  'agent',
  'agent_card',
]);

export function isPluginSourcedKind(kind: string): boolean {
  return PLUGIN_COLUMN_KINDS.has(kind);
}

/** Names of the plugins that claimed `node`, deduplicated and sorted. */
export function nodePlugins(node: NodeResource): string[] {
  const plugins = new Set<string>();
  for (const claim of node.pluginClaims ?? []) {
    if (claim.plugin) plugins.add(claim.plugin);
  }
  return Array.from(plugins).sort((a, b) => a.localeCompare(b, undefined, { sensitivity: 'base' }));
}

/**
 * Discover all unique plugin names that have claimed at least one of the given nodes.
 */
export function derivePlugins(nodes: NodeResource[]): string[] {
  const plugins = new Set<string>();
  for (const node of nodes) {
    for (const claim of node.pluginClaims ?? []) {
      if (claim.plugin) plugins.add(claim.plugin);
    }
  }
  return Array.from(plugins).sort((a, b) => a.localeCompare(b, undefined, { sensitivity: 'base' }));
}

/**
 * Infer display columns from a set of nodes of the same kind.
 * Always includes `name` and `namespace` as the first columns,
 * then deduplicates all keys found across every node's `props`.
 */
export function inferColumns(nodes: NodeResource[]): string[] {
  const propKeys = new Set<string>();
  for (const node of nodes) {
    const props = nodeProps(node);
    for (const key of Object.keys(props)) {
      propKeys.add(key);
    }
  }
  return ['name', 'namespace', ...Array.from(propKeys).sort()];
}

/**
 * Format a prop value for table display.
 * - null/undefined → '—'
 * - objects/arrays → JSON-stringified, truncated
 * - everything else → String(value)
 */
export function formatPropValue(value: unknown): string {
  if (value === null || value === undefined) return '—';
  if (isComplexValue(value)) {
    const parsed = tryParseJson(value);
    return Array.isArray(parsed)
      ? `[${parsed.length} items]`
      : `{${Object.keys(parsed as object).length} keys}`;
  }
  return String(value);
}

/**
 * Summary of all relations connected to a single node,
 * grouped by relation kind with inbound/outbound counts.
 */
export interface RelationSummary {
  [relationKind: string]: {
    inbound: number;
    outbound: number;
  };
}

/**
 * Safely attempt to parse a value as a JSON string.
 * Returns the parsed object/array if it looks like JSON and parses successfully,
 * otherwise returns the original value.
 */
export function tryParseJson(value: unknown): unknown {
  if (typeof value !== 'string') return value;
  const trimmed = value.trim();
  if (!(trimmed.startsWith('[') || trimmed.startsWith('{'))) return value;
  try {
    return JSON.parse(trimmed);
  } catch {
    return value;
  }
}

/**
 * Determine if a value is complex (an object, an array, or a valid JSON string
 * representing an object or an array).
 */
export function isComplexValue(value: unknown): boolean {
  if (value !== null && typeof value === 'object') return true;
  const parsed = tryParseJson(value);
  return parsed !== value && parsed !== null && typeof parsed === 'object';
}

/**
 * Check if a value is a valid HTTP or HTTPS URL string.
 */
export function isUrlValue(value: unknown): value is string {
  return typeof value === 'string' && /^https?:\/\//i.test(value);
}

/**
 * Compute relation summaries for each node in `nodes`.
 *
 * Fetches all relations from the API, then groups them by relation kind
 * for each node, counting inbound (toNode matches) and outbound (fromNode matches).
 *
 * Returns a Map keyed by node name.
 */
export async function computeRelationSummaries(
  token: string | null,
  nodes: NodeResource[],
): Promise<Map<string, RelationSummary>> {
  if (nodes.length === 0) {
    return new Map();
  }

  const nodeNames = new Set(nodes.map((n) => n.name));
  const relations = await fetchRelations(token, { pageSize: 1000 });
  const summaries = new Map<string, RelationSummary>();

  for (const rel of relations) {
    const isInbound = nodeNames.has(rel.toNode);
    const isOutbound = nodeNames.has(rel.fromNode);

    if (!isInbound && !isOutbound) {
      continue;
    }

    if (isInbound) {
      const nodeSummary = summaries.get(rel.toNode) ?? {};
      const kindEntry = nodeSummary[rel.kind] ?? { inbound: 0, outbound: 0 };
      kindEntry.inbound += 1;
      nodeSummary[rel.kind] = kindEntry;
      summaries.set(rel.toNode, nodeSummary);
    }

    if (isOutbound) {
      const nodeSummary = summaries.get(rel.fromNode) ?? {};
      const kindEntry = nodeSummary[rel.kind] ?? { inbound: 0, outbound: 0 };
      kindEntry.outbound += 1;
      nodeSummary[rel.kind] = kindEntry;
      summaries.set(rel.fromNode, nodeSummary);
    }
  }

  return summaries;
}
