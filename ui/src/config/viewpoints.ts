import endpointsIcon from '../assets/widget-endpoints-icon.svg';
import mcpIcon from '../assets/widget-mcp-icon.svg';
import modelsIcon from '../assets/widget-models-icon.svg';
import softwareIcon from '../assets/widget-software-icon.svg';
import trendUpWide from '../assets/widget-trend-up-wide.svg';
import trendUp from '../assets/widget-trend-up.svg';

/**
 * Catalog viewpoints — each maps a URL path segment (matching the portal's
 * nav config in naira-openmfp-portal/backend/src/service-provider.ts) to the
 * kinds and plugins that viewpoint should be scoped to.
 *
 * Add a new viewpoint here and it picks up its own route, kind selector,
 * and Plugins & Ingestion dialog without touching App.tsx.
 */
/** Optional summary card shown for a viewpoint on the overview page. */
export interface ViewpointWidget {
  title: string;
  order: number;
  icon: string;
  trendIcon: string;
  badgeClassName: string;
}

export interface CatalogViewpoint {
  path: string;
  heading: string;
  subheading: string;
  kinds: string[];
  relatedKinds?: string[];
  columns?: string[];
  plugins: string[];
  widget?: ViewpointWidget;
}

export const CATALOG_VIEWPOINTS: CatalogViewpoint[] = [
  {
    path: 'dataset',
    heading: 'Datasets & Sources',
    subheading: 'Datasets registered in the catalog.',
    kinds: ['dataset'],
    plugins: ['openmetadata'],
  },
  {
    path: 'software_catalog',
    heading: 'Software & Services',
    subheading: 'Deployments and services running in the cluster.',
    kinds: ['deployment', 'service'],
    plugins: ['depl-calls-svc', 'depl-uses-litellm', 'fluxcd'],
    widget: {
      title: 'Software Assets',
      order: 4,
      icon: softwareIcon,
      trendIcon: trendUp,
      badgeClassName: 'bg-cyan-20',
    },
  },
  {
    path: 'model',
    heading: 'AI Models',
    subheading: 'Models registered in the catalog.',
    kinds: ['model'],
    plugins: ['litellm', 'mlflow', 'bedrock'],
    widget: {
      title: 'Models',
      order: 1,
      icon: modelsIcon,
      trendIcon: trendUp,
      badgeClassName: 'bg-lightsky-blue-50',
    },
  },
  {
    path: 'mcp',
    heading: 'MCP Servers',
    subheading: 'MCP servers and the tools they expose.',
    kinds: ['mcp_server'],
    relatedKinds: ['mcp_tool'],
    columns: ['endpoint', 'description', 'instructions'],
    plugins: ['mcp-servers', 'litellm'],
    widget: {
      title: 'MCP Servers',
      order: 2,
      icon: mcpIcon,
      trendIcon: trendUp,
      badgeClassName: 'bg-success-green',
    },
  },
  {
    path: 'inference_endpoints',
    heading: 'Inference Endpoints',
    subheading: 'Inference endpoints served via different plugins.',
    kinds: ['inference_endpoint'],
    plugins: ['litellm', 'bedrock'],
    widget: {
      title: 'Inference endpoints',
      order: 3,
      icon: endpointsIcon,
      trendIcon: trendUpWide,
      badgeClassName: 'bg-type-badge-purple',
    },
  },
];

/**
 * Finds the viewpoint that owns a given node kind, e.g. "dataset" -> the
 * Datasets & Sources viewpoint. Used to route back to a node's parent catalog
 * page without relying on browser history.
 */
export function findViewpointForKind(kind: string): CatalogViewpoint | undefined {
  return CATALOG_VIEWPOINTS.find(
    (viewpoint) =>
      viewpoint.kinds.includes(kind) || (viewpoint.relatedKinds?.includes(kind) ?? false),
  );
}
