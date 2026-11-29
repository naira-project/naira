import assert from 'node:assert/strict';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { after, describe, it } from 'node:test';
import { loadHandbookNodes, parseHandbooks, handbookNodes, type Handbook } from './handbooks.js';

const dir = mkdtempSync(path.join(tmpdir(), 'handbooks-'));
after(() => rmSync(dir, { recursive: true, force: true }));

const DOCS = { id: 'docs', label: 'Docs', isGroup: true };
const RESERVED = new Set(['overview', 'plugins']);

function entry(id: string, extra: Record<string, unknown> = {}) {
  return { id, label: id, url: `http://${id}.handbook.localhost:3002/`, primary: false, order: 0, ...extra };
}

function file(content: unknown): string {
  const name = path.join(dir, `${Math.random().toString(36).slice(2)}.json`);
  writeFileSync(name, typeof content === 'string' ? content : JSON.stringify(content));
  return name;
}

function load(filePath: string | undefined) {
  const errors: string[] = [];
  const nodes = loadHandbookNodes(filePath, {
    category: DOCS,
    firstOrder: 9,
    reservedIds: RESERVED,
    log: (message) => errors.push(message),
  });
  return { nodes, errors };
}

describe('parseHandbooks', () => {
  it('reads the fields nodes need and ignores the rest', () => {
    const handbooks = parseHandbooks(
      JSON.stringify([entry('platform', { label: 'Platform Handbook', owner: 'team', source: 'https://x', extra: 1 })]),
    );
    assert.deepEqual(handbooks, [{ id: 'platform', label: 'Platform Handbook', url: 'http://platform.handbook.localhost:3002/' }]);
  });

  it('accepts an empty list', () => {
    assert.deepEqual(parseHandbooks('[]'), []);
  });

  it('keeps the order of the list, which the chart has sorted', () => {
    const handbooks = parseHandbooks(JSON.stringify([entry('c', { order: 5 }), entry('a', { primary: true }), entry('b')]));
    assert.deepEqual(handbooks.map((h) => h.id), ['c', 'a', 'b']);
  });

  const invalid: [string, string, RegExp][] = [
    ['not JSON', '{nope', /not valid JSON/],
    ['an object, not a list', '{"id":"a"}', /must be a list/],
    ['an entry that is not an object', '["a"]', /\[0\]: must be an object/],
    ['a missing id', JSON.stringify([{ label: 'A', url: 'http://a.example/' }]), /\[0\]: id is required/],
    ['an id that is not a string', JSON.stringify([entry('a', { id: 1 })]), /\[0\]: id is required/],
    ['a missing label', JSON.stringify([{ id: 'a', url: 'http://a.example/' }]), /\[0\]: label is required/],
    ['a missing url', JSON.stringify([{ id: 'a', label: 'A' }]), /\[0\]: url must be an http\(s\) URL/],
    ['a url that is not a URL', JSON.stringify([entry('a', { url: 'nope' })]), /url must be an http\(s\) URL/],
    ['a url with another scheme', JSON.stringify([entry('a', { url: 'javascript:alert(1)' })]), /url must be an http\(s\) URL/],
  ];
  for (const [name, content, message] of invalid) {
    it(`rejects ${name}`, () => {
      assert.throws(() => parseHandbooks(content), message);
    });
  }
});

describe('handbookNodes', () => {
  const handbooks: Handbook[] = [
    { id: 'platform', label: 'Platform Handbook', url: 'http://platform.handbook.localhost:3002/' },
    { id: 'runbooks', label: 'Runbooks', url: 'https://runbooks.handbook.example.com/' },
  ];

  it('maps a handbook to a Luigi virtual tree node in the Docs group', () => {
    const [node] = handbookNodes(handbooks, DOCS, 9);
    assert.deepEqual(node, {
      pathSegment: 'platform',
      icon: 'assets/icons/handbook.svg',
      label: 'Platform Handbook',
      order: 9,
      category: DOCS,
      entityType: 'naira',
      hideFromNav: false,
      url: 'http://platform.handbook.localhost:3002',
      virtualTree: true,
      loadingIndicator: { enabled: false },
    });
  });

  // Luigi builds the page URL as viewUrl + "/" + ":virtualSegment_1", so a trailing slash gives "//guide".
  it('drops the trailing slash of the url', () => {
    assert.deepEqual(handbookNodes(handbooks, DOCS, 9).map((n) => n.url), [
      'http://platform.handbook.localhost:3002',
      'https://runbooks.handbook.example.com',
    ]);
  });

  it('numbers the nodes from firstOrder in list order, so the first handbook comes first', () => {
    assert.deepEqual(handbookNodes(handbooks, DOCS, 9).map((n) => [n.pathSegment, n.order]), [
      ['platform', 9],
      ['runbooks', 10],
    ]);
  });

  it('gives an empty list no nodes', () => {
    assert.deepEqual(handbookNodes([], DOCS, 9), []);
  });
});

describe('loadHandbookNodes', () => {
  it('reads the file and maps the handbooks in file order', () => {
    const { nodes, errors } = load(file([entry('first', { primary: true }), entry('later', { order: 3 })]));
    assert.deepEqual(nodes.map((n) => [n.pathSegment, n.order]), [
      ['first', 9],
      ['later', 10],
    ]);
    assert.deepEqual(errors, []);
  });

  it('leaves out a handbook with a reserved id, logs it and keeps the others', () => {
    const { nodes, errors } = load(file([entry('good'), entry('plugins')]));
    assert.deepEqual(nodes.map((n) => [n.pathSegment, n.order]), [['good', 9]]);
    assert.equal(errors.length, 1);
    assert.match(errors[0], /"plugins".*already a portal page/);
  });

  it('returns no nodes and stays silent for an empty list', () => {
    assert.deepEqual(load(file([])), { nodes: [], errors: [] });
  });

  it('returns no nodes and stays silent when no file is configured', () => {
    assert.deepEqual(load(undefined), { nodes: [], errors: [] });
    assert.deepEqual(load(''), { nodes: [], errors: [] });
  });

  it('logs one error and returns no nodes for a file that does not exist', () => {
    const { nodes, errors } = load(path.join(dir, 'missing.json'));
    assert.deepEqual(nodes, []);
    assert.equal(errors.length, 1);
    assert.match(errors[0], /missing\.json/);
  });

  it('logs one error and returns no nodes for a file that is not JSON', () => {
    const { nodes, errors } = load(file('{nope'));
    assert.deepEqual(nodes, []);
    assert.equal(errors.length, 1);
    assert.match(errors[0], /not valid JSON/);
  });

  it('logs one error and returns no nodes when a single entry is invalid', () => {
    const { nodes, errors } = load(file([entry('good'), entry('bad', { url: 'nope' })]));
    assert.deepEqual(nodes, []);
    assert.equal(errors.length, 1);
    assert.match(errors[0], /\[1\]: url must be/);
  });

  it('names the file in the error', () => {
    const name = file('[]x');
    assert.match(load(name).errors[0], new RegExp(path.basename(name).replace('.', '\\.')));
  });

  it('logs one error for a directory', () => {
    const { nodes, errors } = load(dir);
    assert.deepEqual(nodes, []);
    assert.equal(errors.length, 1);
  });
});
