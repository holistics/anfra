/**
 * The structure: a Data App's semantic parts, declared by the definition on its own elements with
 * `data-anfra-*` attributes and read from the running page. Optional and partial: anything
 * unmarked is simply not in it. Built only while a host inspects, and never thrown over: a problem
 * in the markup is reported on the node it concerns.
 */
import type { App } from './app';
import type { OverlayLabel } from './overlay';
import { slotProblems } from './slots';
import type {
  EntityUsage, InspectedStructure, LocateKind, StructureNode,
} from '../common/types';
import { ValidationError } from '../common/errors';
import { findApp, isName } from '../common/names';

export const ATTR = {
  container: 'data-anfra-container',
  block: 'data-anfra-block',
  query: 'data-anfra-query',
  control: 'data-anfra-control',
  label: 'data-anfra-label',
} as const;

/** Every element that is in the structure. */
export const MARKED = `[${ATTR.container}],[${ATTR.block}],[${ATTR.query}],[${ATTR.control}]`;

/** A `[app/]name` reference as a marker writes it: `app` is an app's name, empty for the app without one. */
export interface EntityRef {
  app: string;
  name: string;
}

/** Parse one token of a `data-anfra-query` or `data-anfra-control` attribute; undefined if malformed. */
export function parseRef (token: string): EntityRef | undefined {
  const parts = token.split('/');
  const name = parts.pop();
  const app = parts.length ? parts.join('/') : undefined;
  if (!name || (app !== undefined && !isName(app))) return undefined;
  return { app: app ?? '', name };
}

const tokens = (value: string | null): string[] => (value ?? '').split(/\s+/).filter(Boolean);

/**
 * What's wrong with a page whose marks name an app by its position (`1/trend`), as they did before
 * apps had names; undefined when none does. No name starts with a digit, so such a mark is never right.
 */
export function positionMarkError (doc: Document): ValidationError | undefined {
  for (const attr of [ATTR.query, ATTR.control]) {
    for (const element of doc.querySelectorAll(`[${attr}]`)) {
      const token = tokens(element.getAttribute(attr)).find((t) => /^\d+\//.test(t));
      if (!token) continue;
      const name = token.slice(token.indexOf('/') + 1);
      return new ValidationError(`${attr}="${token}" names its app by its position, which no longer works. Write the app's name instead, `
        + `such as builder/${name}, or ${name} alone for the app without a name.`);
    }
  }
  return undefined;
}

/** The elements marked as drawn by one entity, in DOM order. */
export function markersFor (doc: Document, kind: LocateKind, app: string, name: string): Element[] {
  const attr = kind === 'query' ? ATTR.query : ATTR.control;
  return [...doc.querySelectorAll(`[${attr}]`)].filter((element) => tokens(element.getAttribute(attr))
    .some((token) => { const ref = parseRef(token); return ref?.app === app && ref.name === name; }));
}

export interface BuiltStructure extends InspectedStructure {
  /** The marked element behind each node key, for highlighting and picking. */
  elements: Map<string, Element>;
  /** The node keys an element stands for: its own node, and one per entity it is marked with. */
  keysOf: Map<Element, string[]>;
}

const hasEntity = (apps: readonly App[], kind: LocateKind, ref: EntityRef): boolean => {
  const app = findApp(apps, ref.app);
  if (!app) return false;
  return Object.prototype.hasOwnProperty.call(kind === 'query' ? app.queries : app.controls, ref.name);
};

/**
 * Read the structure off the document: one node per container or block, and one per entity a
 * marked element names, placed under the nearest marked ancestor. Keys are index paths (`0.2.1`)
 * so an unchanged tree keeps the same keys from one snapshot to the next.
 */
export function buildStructure (doc: Document, apps: readonly App[]): BuiltStructure {
  const roots: StructureNode[] = [];
  const elements = new Map<string, Element>();
  const keysOf = new Map<Element, string[]>();
  const nodeOf = new Map<Element, StructureNode>();
  const kindOf = new Map<Element, 'container' | 'block'>();
  const seenIds: Record<'container' | 'block', Set<string>> = { container: new Set(), block: new Set() };
  const usage: Record<string, { elements: Set<Element>, blocks: Set<string> }> = {};

  const place = (parent: Element | null, node: Omit<StructureNode, 'key' | 'children'>, element: Element): StructureNode => {
    const siblings = parent ? nodeOf.get(parent)!.children : roots;
    const prefix = parent ? `${nodeOf.get(parent)!.key}.` : '';
    const full: StructureNode = { ...node, key: `${prefix}${siblings.length}`, children: [] };
    siblings.push(full);
    elements.set(full.key, element);
    keysOf.set(element, [...(keysOf.get(element) ?? []), full.key]);
    return full;
  };

  for (const element of doc.querySelectorAll(MARKED)) {
    const parent = element.parentElement?.closest(MARKED) ?? null;
    const containerId = element.getAttribute(ATTR.container);
    const blockId = element.getAttribute(ATTR.block);
    const label = element.getAttribute(ATTR.label) ?? undefined;
    const enclosingBlock = parent && (kindOf.get(parent) === 'block'
      ? parent
      : parent.closest(`[${ATTR.block}]`));

    // The element's own node, if it is a container or block.
    let own: StructureNode | undefined;
    if (containerId !== null || blockId !== null) {
      const kind = containerId !== null ? 'container' : 'block';
      const id = (containerId ?? blockId ?? '').trim();
      const problems: string[] = [];
      if (containerId !== null && blockId !== null) problems.push('This element is marked as a container and as a block. It counts as a container.');
      if (!id) problems.push(`This ${kind} has no id.`);
      else if (seenIds[kind].has(id)) problems.push(`Another ${kind} already has the id "${id}".`);
      else seenIds[kind].add(id);
      if (enclosingBlock) {
        problems.push(`A block can't hold a ${kind}. This one is inside the block "${enclosingBlock.getAttribute(ATTR.block)}".`);
      }
      own = place(parent, {
        kind, id, ...(label !== undefined ? { label } : {}), problems,
      }, element);
      nodeOf.set(element, own);
      kindOf.set(element, kind);
    }

    // One node per entity the element is marked with, under the element's own node if it has one.
    const under = own ? element : parent;
    for (const kind of ['query', 'control'] as const) {
      for (const token of tokens(element.getAttribute(kind === 'query' ? ATTR.query : ATTR.control))) {
        const ref = parseRef(token);
        const problems: string[] = [];
        if (!ref) problems.push(`Can't read "${token}". Write the ${kind}'s name, after its app's name if it has one, such as builder/${kind === 'query' ? 'trend' : 'region'}.`);
        else if (!hasEntity(apps, kind, ref)) {
          const inApp = ref.app ? ` in the app "${ref.app}"` : apps.length > 1 ? ' in the app without a name' : '';
          problems.push(findApp(apps, ref.app)
            ? `No ${kind} is called "${ref.name}"${inApp}.`
            : ref.app
              ? `The page has no app named "${ref.app}".`
              : `Every app on the page has a name, so write this ${kind}'s after its app's, such as ${apps[0]?.name ?? 'builder'}/${ref.name}.`);
        } else if (kind === 'query') {
          problems.push(...slotProblems(doc, element, ref.app, findApp(apps, ref.app)!.queries[ref.name]));
        }
        place(under, {
          kind, name: ref?.name ?? token, app: ref?.app ?? '', problems,
        }, element);
        if (ref && hasEntity(apps, kind, ref)) {
          const key = `${ref.app}/${ref.name}`;
          const entry = usage[`${kind}:${key}`] ??= { elements: new Set(), blocks: new Set() };
          entry.elements.add(element);
          const block = own?.kind === 'block' ? own.id : enclosingBlock?.getAttribute(ATTR.block);
          if (block) entry.blocks.add(block);
        }
      }
    }
  }

  const usageOut: Record<string, EntityUsage> = Object.fromEntries(
    Object.entries(usage).map(([key, entry]) => [key, { markers: entry.elements.size, blocks: [...entry.blocks] }]),
  );
  return {
    nodes: roots, usage: usageOut, elements, keysOf,
  };
}

/** The usage key the snapshot uses for one entity. */
export const usageKey = (kind: LocateKind, app: string, name: string): string => `${kind}:${app}/${name}`;

/** The element's size as the overlay shows it. */
export function sizeOf (element: Element): string {
  const rect = element.getBoundingClientRect();
  return `${Math.round(rect.width)} × ${Math.round(rect.height)}`;
}

/** What the overlay's label says for a node. */
export function describeNode (node: StructureNode, element: Element, structure: InspectedStructure): OverlayLabel {
  const size = sizeOf(element);
  if (node.kind === 'container' || node.kind === 'block') {
    return {
      kind: node.kind, name: node.id ?? '', ...(node.label ? { label: node.label } : {}), size,
    };
  }
  const use = structure.usage[usageKey(node.kind, node.app ?? '', node.name ?? '')];
  return {
    kind: node.kind,
    name: node.name ?? '',
    ...(use && use.markers > 1 ? { note: `1 of ${use.markers}` } : {}),
    size,
  };
}
