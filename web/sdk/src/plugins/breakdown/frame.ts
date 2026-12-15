/**
 * `breakdown`'s frame half: "Break down" on a point's menu and on a block's, which opens a popover
 * over the query's breakdowns: change one to another field, add one, remove one, and step back and
 * forward through what the reader changed. Each change rewrites the query's `dimensions { }` and runs
 * it again, through `query.update`, so the definition's chart redraws as for any new result. Nothing
 * is saved: a reload shows the query as its definition wrote it. The popover's view is the plugin's
 * body.
 */
import type { FrameKernel } from '../../app/kernel';
import type { App } from '../../app/app';
import type { Query } from '../../app/query';
import { markersFor } from '../../app/structure';
import type { MenuTarget, NodeTarget } from '../../common/menu';
import type { StructureNode } from '../../common/types';
import {
  addOf, allowanceOf, appliedAql, breakdownsOf, DATE_DRILLED, canAdd, canRemove, changeTo, exploreAliases, fieldRefsIn, newHistory, pickerOptions,
  redone, removalOf, undone, withChange, type Allowance, type Change, type History,
} from './model';
import type { BreakdownPanel, PanelState } from './view';

interface Body {
  view: (root: ShadowRoot, panel: BreakdownPanel) => () => void;
}

/** The attribute a definition sets on a query's element to say what its chart can draw. */
export const ALLOWANCE_ATTRIBUTE = 'data-anfra-breakdown';

const LABEL = 'Break down';

/** The query a block draws: the first query node in it. */
function queryIn (node: StructureNode): { app: number, name: string } | undefined {
  if (node.kind === 'query' && node.name !== undefined) return { app: node.app ?? 0, name: node.name };
  for (const child of node.children) {
    const found = queryIn(child);
    if (found) return found;
  }
  return undefined;
}

export default function setup (kernel: FrameKernel): void {
  /**
   * Each query's history, and the AQL this plugin last gave it: when the query's AQL is anything
   * else, its definition changed it, and the history starts over from that.
   */
  const histories = new WeakMap<Query, { history: History, aql: string }>();
  const listeners = new WeakMap<Query, Set<() => void>>();

  const historyOf = (query: Query): History => {
    const kept = histories.get(query);
    const { aql } = query.declaration;
    if (kept && kept.aql === aql) return kept.history;
    const history = newHistory(aql);
    histories.set(query, { history, aql });
    return history;
  };

  const allowanceFor = (appIndex: number, query: Query): Allowance => {
    const markers = markersFor(kernel.window.document, 'query', appIndex, query.name);
    return allowanceOf(markers.find((marker) => marker.hasAttribute(ALLOWANCE_ATTRIBUTE))?.getAttribute(ALLOWANCE_ATTRIBUTE));
  };

  /** The `model.field`s the app's other queries on the same dataset use: what the picker ranks up. */
  const relatedFields = (app: App, query: Query): Set<string> => {
    const related = new Set<string>();
    Object.values(app.queries)
      .filter((other) => other !== query && other.declaration.dataset === query.declaration.dataset)
      .forEach((other) => fieldRefsIn(other.declaration.aql).forEach((ref) => related.add(ref)));
    return related;
  };

  /** Why each `model.field` of the query can't change: a date drill is mapped to it there. */
  const locksOf = (app: App, query: Query): Map<string, string> => new Map(app.mappings
    .flatMap((edge) => (edge.kind === 'control' && edge.to === query && edge.from.kind === 'dateDrill' ? [[edge.field, DATE_DRILLED(edge.from.name)] as const] : [])));

  /** Give the query the history's AQL, and run it. */
  function commit (query: Query, history: History): void {
    const before = query.declaration.aql;
    const aql = appliedAql(history);
    histories.set(query, { history, aql });
    if (aql !== before) {
      // A sort on a breakdown that is gone names a column the result no longer has.
      const kept = exploreAliases(aql);
      const gone = new Set([...exploreAliases(before)].filter((name) => !kept.has(name)));
      query.update({ aql, sort: query.sort.filter((sort) => !gone.has(sort.field)) });
      void query.execute();
    }
    listeners.get(query)?.forEach((listener) => listener());
  }

  const enabledOn = (appIndex: number, query: Query) => {
    const allowance = allowanceFor(appIndex, query);
    return allowance.enabled && breakdownsOf(query.declaration.aql, query.dataset.descriptor) !== undefined;
  };

  /** The panel the view draws, over one query. */
  function panelOf (app: App, appIndex: number, query: Query): BreakdownPanel {
    const labels = (): Record<string, string> => Object.fromEntries((query.result?.columns ?? []).map((column) => [column.name, column.label]));
    const state = (): PanelState => {
      const history = historyOf(query);
      const breakdowns = breakdownsOf(query.declaration.aql, query.dataset.descriptor, labels(), locksOf(app, query)) ?? [];
      const allowance = allowanceFor(appIndex, query);
      return {
        breakdowns,
        canAdd: canAdd(allowance, breakdowns),
        canRemove: canRemove(allowance, breakdowns),
        applied: history.applied,
        undone: history.undone,
        running: query.state === 'executing',
        error: query.state === 'error' ? query.error?.message : undefined,
      };
    };
    const apply = (change: Change) => commit(query, withChange(historyOf(query), change));
    return {
      title: query.name,
      state,
      options: (purpose) => {
        const { breakdowns } = state();
        return pickerOptions(purpose, query.declaration.aql, breakdowns, query.dataset.descriptor, relatedFields(app, query));
      },
      change: (breakdown, option) => apply(changeTo(breakdown, option)),
      add: (option) => {
        const taken = new Set([...exploreAliases(query.declaration.aql), ...(query.result?.columns ?? []).map((column) => column.name)]);
        apply(addOf(option, taken));
      },
      remove: (breakdown) => apply(removalOf(breakdown)),
      back: (steps) => commit(query, undone(historyOf(query), steps)),
      forward: (steps) => commit(query, redone(historyOf(query), steps)),
      reset: () => commit(query, newHistory(historyOf(query).original)),
      subscribe: (listener) => {
        if (!listeners.has(query)) listeners.set(query, new Set());
        listeners.get(query)!.add(listener);
        const stop = query.subscribe(listener);
        return () => {
          listeners.get(query)?.delete(listener);
          stop();
        };
      },
    };
  }

  async function open (appIndex: number, query: Query, anchor: NodeTarget | { x: number, y: number }): Promise<void> {
    const app = kernel.sdk.apps[appIndex];
    if (!app) return;
    const body = await kernel.body<Body>();
    await kernel.popover({
      anchor,
      side: 'bottom',
      dismiss: 'outside',
      // Removing the query closes it: the breakdowns it shows belong to a query that is gone.
      about: { app: appIndex, query: query.name },
      mount: (root) => body.view(root, panelOf(app, appIndex, query)),
    });
  }

  const located = (appIndex: number, name: string): Query | undefined => kernel.sdk.apps[appIndex]?.queries[name];

  kernel.menuItem({
    id: 'open',
    target: 'rows',
    entries: (target: MenuTarget) => {
      if (target.kind !== 'rows') return [];
      const query = located(target.app, target.query);
      if (!query || !enabledOn(target.app, query)) return [];
      return [{ label: LABEL, run: () => open(target.app, query, target.at ?? target.node ?? { x: 16, y: 16 }) }];
    },
  });

  kernel.menuItem({
    id: 'block',
    target: 'node',
    entries: (target: MenuTarget) => {
      if (target.kind !== 'node') return [];
      const ref = queryIn(target.node);
      const query = ref && located(ref.app, ref.name);
      if (!ref || !query || !enabledOn(ref.app, query)) return [];
      return [{ label: LABEL, run: () => open(ref.app, query, target) }];
    },
  });

  // query.breakdown: for a definition that offers breakdown from its own button.
  kernel.provideOnQuery((query: Query) => ({
    /** Opens the breakdown popover at the element marked for the query, or at a point. */
    open: (at?: { x: number, y: number }) => {
      const appIndex = kernel.sdk.apps.findIndex((app) => app.queries[query.name] === query);
      if (appIndex < 0) return Promise.resolve();
      const marker = markersFor(kernel.window.document, 'query', appIndex, query.name)[0];
      const rect = marker?.getBoundingClientRect();
      return open(appIndex, query, at ?? (rect ? { x: rect.left, y: rect.bottom } : { x: 16, y: 16 }));
    },
    /** Undoes every change the reader made, back to the query as the definition wrote it. */
    reset: () => commit(query, newHistory(historyOf(query).original)),
    /** The changes applied, oldest first. */
    get changes (): readonly Change[] {
      return historyOf(query).applied;
    },
  }));
}
