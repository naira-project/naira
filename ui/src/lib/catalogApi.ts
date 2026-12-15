export interface PluginClaim {
  plugin: string;
  props: Record<string, string>;
}

export interface NodeResource {
  name: string;
  kind: string;
  path: string;
  pluginClaims: PluginClaim[];
}

/**
 * Merge all plugin claim props into a single flat map.
 * Later plugins override earlier ones for the same key.
 */
export function nodeProps(node: NodeResource): Record<string, string> {
  const merged: Record<string, string> = {};
  for (const claim of node.pluginClaims ?? []) {
    for (const [key, value] of Object.entries(claim.props)) {
      merged[key] = value;
    }
  }
  return merged;
}

export interface NodeNameParts {
  kind: string;
  path: string;
}

interface ListNodesResponse {
  nodes?: NodeResource[];
}

interface ListKindsResponse {
  kinds?: string[];
  nextPageToken?: string;
}

export interface RelationResource {
  name: string;
  kind: string;
  fromNode: string;
  toNode: string;
}

interface ListRelationsResponse {
  relations?: RelationResource[];
}

interface ListRequest {
  filter?: string;
  pageSize?: number;
  pageToken?: string;
}

function buildListUrl(basePath: string, options: ListRequest = {}) {
  const params = new URLSearchParams();

  if (options.filter) {
    params.set('filter', options.filter);
  }
  if (typeof options.pageSize === 'number') {
    params.set('pageSize', String(options.pageSize));
  }
  if (options.pageToken) {
    params.set('pageToken', options.pageToken);
  }

  const query = params.toString();
  return query ? `${basePath}?${query}` : basePath;
}

export function encodeCatalogPath(path: string) {
  return path
    .split('/')
    .map((segment) => encodeURIComponent(segment))
    .join('/');
}

export function buildEqualityFilter(field: string, value: string) {
  return `${field}="${value}"`;
}

export function buildNodeUrl(kind: string, path: string) {
  return `/v1/nodes/${encodeURIComponent(kind)}/${encodeCatalogPath(path)}`;
}

export function parseNodeName(name: string): NodeNameParts | null {
  const parts = name.split('/');
  if (parts.length < 3 || parts[0] !== 'nodes') {
    return null;
  }

  const kind = parts[1] ?? '';
  const path = parts.slice(2).join('/');
  if (!kind || !path) {
    return null;
  }

  return { kind, path };
}

export function buildListNodesUrl(options: ListRequest = {}) {
  return buildListUrl('/v1/nodes', options);
}

export function buildListRelationsUrl(options: ListRequest = {}) {
  return buildListUrl('/v1/relations', options);
}

async function fetchJson<T>(url: string, token: string | null) {
  const response = await fetch(url, {
    headers: token ? { Authorization: `Bearer ${token}` } : {},
  });
  if (!response.ok) {
    throw new Error(`Request failed for ${url}`);
  }

  return response.json() as Promise<T>;
}

export async function fetchNodes(token: string | null, options: ListRequest = {}) {
  const data = await fetchJson<ListNodesResponse>(buildListNodesUrl(options), token);
  return data.nodes ?? [];
}

/** Fetch all pages of distinct node kinds. */
export async function fetchKinds(token: string | null): Promise<string[]> {
  const kinds: string[] = [];

  let pageToken: string | undefined;
  do {
    const data = await fetchJson<ListKindsResponse>(
      buildListUrl('/v1/kinds', { pageSize: 1000, pageToken }),
      token,
    );
    kinds.push(...(data.kinds ?? []));
    pageToken = data.nextPageToken;
  } while (pageToken);
  return kinds;
}

export async function fetchNode(token: string | null, kind: string, path: string) {
  return fetchJson<NodeResource>(buildNodeUrl(kind, path), token);
}

export async function fetchNodeByName(token: string | null, name: string) {
  const node = parseNodeName(name);
  if (!node) {
    throw new Error(`Invalid node name: ${name}`);
  }

  return fetchNode(token, node.kind, node.path);
}

export async function fetchRelations(token: string | null, options: ListRequest = {}) {
  const data = await fetchJson<ListRelationsResponse>(buildListRelationsUrl(options), token);
  return data.relations ?? [];
}

// ---------------------------------------------------------------------------
// Plugin discovery
// ---------------------------------------------------------------------------

export interface PluginResource {
  name: string;
  schedule: string;
}

interface ListPluginsResponse {
  plugins?: PluginResource[];
  nextPageToken?: string;
  totalSize?: number;
}

/** GET /v1/plugins — returns configured plugins and their schedules. */
export async function fetchPlugins(token: string | null): Promise<PluginResource[]> {
  const data = await fetchJson<ListPluginsResponse>('/v1/plugins', token);
  return data.plugins ?? [];
}

// ---------------------------------------------------------------------------
// Plugin run operations (AIP-151)
// ---------------------------------------------------------------------------

export interface ErrorResource {
  message: string;
}

export interface OperationMetadataResource {
  plugin: string;
  startTime?: string;
  endTime?: string;
  createdAt: string;
}

export interface RunPluginResponse {
  nodesUpserted: number;
  relationsUpserted: number;
}

export interface OperationResource {
  name: string;
  done: boolean;
  metadata: OperationMetadataResource;
  response?: RunPluginResponse;
  error?: ErrorResource;
}

interface RunPluginsResponse {
  operations: OperationResource[];
}

interface ListOperationsResponse {
  operations?: OperationResource[];
}

export function buildListOperationsUrl(options: ListRequest = {}) {
  return buildListUrl('/v1/operations', options);
}

interface ReasonedError {
  error?: string;
  reason?: string;
}

/** UI wording for the catalog's error reasons on plugin runs. */
const RUN_ERROR_MESSAGES: Record<string, string> = {
  PERMISSION_DENIED: 'Only operators can run plugins. Ask a Naira admin for access.',
  AUTHZ_UNAVAILABLE: 'Permissions are unavailable right now. Try again shortly.',
};

function runErrorMessage(payload: ReasonedError, fallback: string): string {
  const known = payload.reason ? RUN_ERROR_MESSAGES[payload.reason] : undefined;
  return known ?? payload.error ?? fallback;
}

/**
 * POST /v1/permissions:check — returns which of `relations` the caller has on
 * `object`, an OpenFGA object such as `platform:naira`. For display only: the
 * catalog enforces every right itself.
 */
export async function checkPermissions(
  token: string | null,
  object: string,
  relations: string[],
): Promise<string[]> {
  const response = await fetch('/v1/permissions:check', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: JSON.stringify({ object, relations }),
  });
  if (!response.ok) {
    throw new Error(`Permission check failed: ${response.status}`);
  }

  const payload = (await response.json()) as { relations?: string[] };
  return payload.relations ?? [];
}

/**
 * POST /v1/plugins:run — triggers all registered plugins asynchronously.
 * Returns the list of tracking operations.
 */
export async function runAllPlugins(token: string | null): Promise<OperationResource[]> {
  const response = await fetch('/v1/plugins:run', {
    method: 'POST',
    headers: token ? { Authorization: `Bearer ${token}` } : {},
  });
  if (!response.ok) {
    const payload: ReasonedError = await response.json().catch(() => ({}));
    throw new Error(runErrorMessage(payload, 'Failed to trigger plugin run'));
  }

  const payload = (await response.json()) as RunPluginsResponse;
  return payload.operations ?? [];
}

/**
 * POST /v1/plugins/{plugin}:run — triggers a single plugin asynchronously.
 * Returns the tracking operation.
 */
export async function runPlugin(token: string | null, plugin: string): Promise<OperationResource> {
  const response = await fetch(`/v1/plugins/${encodeURIComponent(plugin)}:run`, {
    method: 'POST',
    headers: token ? { Authorization: `Bearer ${token}` } : {},
  });
  if (!response.ok) {
    const payload: ReasonedError = await response.json().catch(() => ({}));
    throw new Error(runErrorMessage(payload, `Failed to trigger plugin "${plugin}"`));
  }

  return response.json() as Promise<OperationResource>;
}

/**
 * GET /v1/operations/{operationId} — fetches a single operation by name.
 */
export async function fetchOperation(
  token: string | null,
  operationId: string,
): Promise<OperationResource> {
  return fetchJson<OperationResource>(`/v1/operations/${encodeURIComponent(operationId)}`, token);
}

/**
 * GET /v1/operations — lists operations with optional filter.
 */
export async function fetchOperations(
  token: string | null,
  options: ListRequest = {},
): Promise<OperationResource[]> {
  const data = await fetchJson<ListOperationsResponse>(buildListOperationsUrl(options), token);
  return data.operations ?? [];
}
