import { type NodeResource, nodeProps } from '../../lib/catalogApi';
import { bedrockPanels } from './catalogPlugins/bedrock';
import { litellmPanels } from './catalogPlugins/litellm';
import type { PanelConfig } from './types';

type PanelBuilder = (props: Record<string, string>) => PanelConfig[];

// Keyed by the name of the plugin that claimed the node.
const panelBuilders: Record<string, PanelBuilder> = {
  bedrock: (props) => (props.model_id ? bedrockPanels(props.model_id, props.region_name) : []),
  // The LiteLLM plugin stores the deployment's model_info.id as `id`, which is
  // the `model_id` label on LiteLLM's Prometheus metrics.
  litellm: (props) => litellmPanels(props.id),
};

/** Default metric panels for `node`. Providers without a registered builder get none. */
export function panelsForNode(node: NodeResource): PanelConfig[] {
  const props = nodeProps(node);
  for (const claim of node.pluginClaims ?? []) {
    const build = Object.hasOwn(panelBuilders, claim.plugin) ? panelBuilders[claim.plugin] : undefined;
    if (build) {
      return build(props);
    }
  }
  return [];
}
