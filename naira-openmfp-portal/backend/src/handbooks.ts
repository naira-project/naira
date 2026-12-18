import { readFileSync } from 'node:fs';
import type { LuigiNode, LuigiNodeCategory } from '@openmfp/portal-server-lib';

/** A handbook as listed in the handbooks file. */
export interface Handbook {
  id: string;
  label: string;
  url: string;
}

export interface LoadOptions {
  category: LuigiNodeCategory;
  /** Order of the first handbook node; the others follow in list order. */
  firstOrder: number;
  /** Path segments that handbooks must not take. */
  reservedIds: ReadonlySet<string>;
  log: (message: string) => void;
}

function isWebUrl(value: unknown): value is string {
  if (typeof value !== 'string') return false;
  try {
    const { protocol } = new URL(value);
    return protocol === 'http:' || protocol === 'https:';
  } catch {
    return false;
  }
}

function parseHandbook(raw: unknown, position: string): Handbook {
  if (typeof raw !== 'object' || raw === null || Array.isArray(raw)) {
    throw new Error(`${position}: must be an object`);
  }
  const { id, label, url } = raw as Record<string, unknown>;
  if (typeof id !== 'string' || id === '') throw new Error(`${position}: id is required`);
  if (typeof label !== 'string') throw new Error(`${position}: label is required`);
  if (!isWebUrl(url)) throw new Error(`${position}: url must be an http(s) URL`);
  return { id, label, url };
}

/**
 * Parses the list of handbooks the Naira Helm chart renders (see deploy/charts/naira/README.md).
 * The chart validates and sorts the list; this only checks what building nodes needs and
 * keeps the list order. Throws on the first entry that does not fit. Unknown fields are ignored.
 */
export function parseHandbooks(text: string): Handbook[] {
  let list: unknown;
  try {
    list = JSON.parse(text);
  } catch (error) {
    throw new Error(`not valid JSON: ${error instanceof Error ? error.message : error}`);
  }
  if (!Array.isArray(list)) throw new Error('must be a list of handbooks');
  return list.map((raw, i) => parseHandbook(raw, `[${i}]`));
}

/**
 * Maps handbooks to Luigi virtual tree nodes, numbered from `firstOrder` in list order.
 * Luigi appends "/:virtualSegment_1" to the node's url, so the url loses its trailing slash.
 */
export function handbookNodes(handbooks: Handbook[], category: LuigiNodeCategory, firstOrder: number): LuigiNode[] {
  return handbooks.map((handbook, i) => ({
    pathSegment: handbook.id,
    icon: 'assets/icons/handbook.svg',
    label: handbook.label,
    order: firstOrder + i,
    category,
    entityType: 'naira',
    hideFromNav: false,
    url: handbook.url.replace(/\/+$/, ''),
    virtualTree: true,
    loadingIndicator: { enabled: false },
  }));
}

/**
 * Reads the handbooks file and returns a node for each handbook. No file name means no handbooks.
 * A handbook whose id is reserved is left out with one error each, so it cannot shadow a portal page.
 * A file that cannot be read or does not fit logs one error and yields no nodes at all.
 */
export function loadHandbookNodes(file: string | undefined, options: LoadOptions): LuigiNode[] {
  if (!file) return [];
  let handbooks: Handbook[];
  try {
    handbooks = parseHandbooks(readFileSync(file, 'utf8'));
  } catch (error) {
    options.log(`No handbook is shown, ${file} is unusable: ${error instanceof Error ? error.message : error}`);
    return [];
  }
  const shown = handbooks.filter((handbook) => {
    if (!options.reservedIds.has(handbook.id)) return true;
    options.log(`Handbook "${handbook.id}" in ${file} is not shown: the id is already a portal page`);
    return false;
  });
  return handbookNodes(shown, options.category, options.firstOrder);
}
