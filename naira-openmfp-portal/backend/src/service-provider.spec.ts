import assert from 'node:assert/strict';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { after, describe, it } from 'node:test';
import { Logger } from '@nestjs/common';
import type { LuigiNode, RawServiceProvider } from '@openmfp/portal-server-lib';
import { createServiceProviders, PORTAL_NODES, serviceProviders } from './service-provider.js';

// The unusable files and reserved ids below make the portal log an error each time.
Logger.overrideLogger(false);

const dir = mkdtempSync(path.join(tmpdir(), 'service-provider-'));
after(() => rmSync(dir, { recursive: true, force: true }));

const nodesOf = (providers: RawServiceProvider[]): LuigiNode[] =>
  providers.flatMap((p) => p.contentConfiguration.flatMap((c) => c.luigiConfigFragment.data.nodes));
const category = (node: LuigiNode) => (typeof node.category === 'string' ? node.category : node.category?.id);

const STATIC_SEGMENTS = [
  'naira',
  'overview',
  'plugins',
  'model',
  'mcp',
  'dataset',
  'inference_endpoints',
  'software_catalog',
  'agents',
  'tech-radar',
  'coming-soon',
];

const handbookNode = (id: string, order: number): LuigiNode => ({
  pathSegment: id,
  label: id,
  order,
  category: { id: 'docs', label: 'Docs' },
  entityType: 'naira',
  url: `http://${id}.handbook.localhost:3002`,
  virtualTree: true,
});

describe('serviceProviders', () => {
  it('has the portal pages and no handbook node when there are no handbooks', () => {
    assert.deepEqual(nodesOf(serviceProviders([])).map((n) => n.pathSegment), STATIC_SEGMENTS);
  });

  it('no longer has the placeholder handbook node, which pointed at a page the UI does not have', () => {
    assert.ok(!nodesOf(serviceProviders([])).some((n) => n.pathSegment === 'handbook'));
  });

  it('has no Docs group without handbooks, because Luigi builds groups from node categories', () => {
    assert.ok(!nodesOf(serviceProviders([])).some((n) => category(n) === 'docs'));
  });

  it('keeps the order of the portal pages', () => {
    const orders = nodesOf(serviceProviders([])).filter((n) => n.order !== undefined).map((n) => n.order);
    assert.deepEqual(orders, [0, 1, 2, 3, 4, 5, 6, 7, 8, 9]);
  });

  it('appends handbook nodes after the portal pages and leaves those unchanged', () => {
    const nodes = nodesOf(serviceProviders([handbookNode('platform', 10), handbookNode('runbooks', 11)]));
    assert.deepEqual(nodes.slice(0, STATIC_SEGMENTS.length), nodesOf(serviceProviders([])));
    assert.deepEqual(nodes.slice(STATIC_SEGMENTS.length).map((n) => n.pathSegment), ['platform', 'runbooks']);
  });

  it('starts with the portal nodes', () => {
    assert.deepEqual(nodesOf(serviceProviders([])), PORTAL_NODES);
  });

  it('puts the handbooks in the Docs group', () => {
    const docs = nodesOf(serviceProviders([handbookNode('platform', 10)])).filter((n) => category(n) === 'docs');
    assert.deepEqual(docs.map((n) => n.pathSegment), ['platform']);
  });
});

describe('createServiceProviders', () => {
  let n = 0;
  const handbooksFile = (content: unknown) => {
    const name = path.join(dir, `${n++}.json`);
    writeFileSync(name, JSON.stringify(content));
    return name;
  };
  const handbook = (id: string) => ({ id, label: id, url: `http://${id}.handbook.localhost:3002/` });
  const segments = (handbooksFile: string | undefined) => nodesOf(createServiceProviders(handbooksFile)).map((x) => x.pathSegment);

  it('has the portal pages only when no handbooks file is given', () => {
    assert.deepEqual(segments(undefined), STATIC_SEGMENTS);
  });

  it('adds the handbooks after the last portal page, in file order', () => {
    const providers = createServiceProviders(handbooksFile([handbook('first'), handbook('second')]));
    const added = nodesOf(providers).slice(STATIC_SEGMENTS.length);
    assert.deepEqual(added.map((x) => [x.pathSegment, x.order, x.url]), [
      ['first', 10, 'http://first.handbook.localhost:3002'],
      ['second', 11, 'http://second.handbook.localhost:3002'],
    ]);
  });

  it('adds nothing for an empty list', () => {
    assert.deepEqual(segments(handbooksFile([])), STATIC_SEGMENTS);
  });

  it('keeps every portal page and adds no handbook when the file is unusable', () => {
    assert.deepEqual(segments(path.join(dir, 'missing.json')), STATIC_SEGMENTS);
  });

  for (const segment of STATIC_SEGMENTS) {
    it(`leaves out a handbook called ${segment}, which would shadow a portal page`, () => {
      assert.deepEqual(segments(handbooksFile([handbook('fine'), handbook(segment)])), [...STATIC_SEGMENTS, 'fine']);
    });
  }
});
