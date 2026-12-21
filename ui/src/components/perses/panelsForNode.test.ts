import { describe, expect, it } from 'vitest';
import type { NodeResource } from '../../lib/catalogApi';
import { panelsForNode } from './panelsForNode';

function endpoint(plugin: string, props: Record<string, string>): NodeResource {
  return {
    name: 'ep',
    kind: 'inference_endpoint',
    path: 'ep',
    pluginClaims: [{ plugin, props }],
  };
}

describe('panelsForNode', () => {
  it('builds LiteLLM panels filtered by deployment id', () => {
    const panels = panelsForNode(endpoint('litellm', { id: 'abc123' }));
    expect(panels.map((p) => p.title)).toEqual([
      'Input Token Rate',
      'Failure Rate per Deployment',
      'P95 Latency',
      'Request rate per Deployment',
    ]);
    expect(panels[0].query).toBe(
      'sum by (requested_model, model_id) (rate(litellm_input_tokens_metric_total{job="litellm", model!~"MCP:.*", model_id="abc123"}[1m]))',
    );
  });

  it('builds Bedrock panels filtered by model and region', () => {
    const panels = panelsForNode(
      endpoint('bedrock', {
        model_id: 'anthropic.claude-3-sonnet-20240229-v1:0',
        region_name: 'eu-central-1',
      }),
    );
    expect(panels.map((p) => p.title)).toEqual([
      'Invocations (per 1m)',
      'Input Tokens (per 1m)',
      'Output Tokens (per 1m)',
      'Average Invocation Latency (ms)',
    ]);
    expect(panels[0].query).toBe(
      'sum by (dimension_ModelId, region) (aws_bedrock_invocations_sum{dimension_ModelId="anthropic.claude-3-sonnet-20240229-v1:0", region="eu-central-1"})',
    );
  });

  it('gives a Bedrock node without model_id no panels', () => {
    expect(panelsForNode(endpoint('bedrock', {}))).toEqual([]);
  });

  it('gives unknown providers no panels', () => {
    expect(panelsForNode(endpoint('some-other-plugin', { id: 'x', model_id: 'y' }))).toEqual([]);
  });

  it('gives a node with no claims no panels', () => {
    expect(
      panelsForNode({ name: 'ep', kind: 'inference_endpoint', path: 'ep', pluginClaims: [] }),
    ).toEqual([]);
  });

  it('does not treat Object prototype keys as providers', () => {
    expect(panelsForNode(endpoint('constructor', { id: 'x' }))).toEqual([]);
  });
});
