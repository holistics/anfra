/**
 * `breakdown`'s frame half: `query.breakdown`, for the definition's own "Break down" button, the only
 * way in. It opens a popover over the query's breakdowns: change one to another field, and step back
 * and forward through what the reader changed. A chart that declares its slots (`data-anfra-slots`)
 * also says where one can be added or removed, and which kinds of field it draws. Each change
 * is applied to the query (./apply.ts) and runs it again, so the definition's chart redraws as for
 * any new result. Nothing is saved: a reload shows the query as its definition wrote it. The
 * plugin draws nothing on the chart: what changed, and the way back, are in the popover, which its
 * body draws.
 */
import type { FrameKernel } from '../../app/kernel';
import type { App } from '../../app/app';
import type { Query } from '../../app/query';
import type { Opened } from '../../app/menu';
import { bareNames } from '../../app/aqlText';
import { markersFor } from '../../app/structure';
import { ValidationError } from '../../common/errors';
import { applyChanges } from './apply';
import {
  addedIn, addOf, appliedAql, breakdownsOf, changeNote, changeTo, DATE_DRILLED, exploreAliases, fieldRefsIn, newHistory, openingsIn,
  pickerOptions, placedIn, redone, removalOf, undone, withChange, type Breakdown, type Change, type History, type Opening,
} from './model';
import type { BreakdownPanel, PanelState } from './view';

interface Body {
  view: (root: ShadowRoot, panel: BreakdownPanel) => () => void;
}

interface Kept {
  history: History;
  aql?: string;
  dataset: string;
  /** The breakdowns as written, read before the first change: a formula's label is its result column's, which a change replaces. */
  written?: Breakdown[];
}

export default function setup (kernel: FrameKernel): void {
  /**
   * Each query's history, and the AQL and dataset it had once that was applied: when it has any
   * other, its definition changed it, and the history starts over from that. No AQL while a change
   * is being applied, as the query tells its listeners before that is done.
   */
  const histories = new WeakMap<Query, Kept>();
  const listeners = new WeakMap<Query, Set<() => void>>();

  const historyOf = (query: Query): History => {
    const kept = histories.get(query);
    const { aql, dataset } = query.declaration;
    if (kept && (kept.aql === undefined || (kept.aql === aql && kept.dataset === dataset))) return kept.history;
    const history = newHistory(aql);
    histories.set(query, { history, aql, dataset });
    return history;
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

  /** The query's breakdowns with a history's changes applied, as the reader sees them now. */
  const breakdownsIn = (app: App, query: Query, history: History): Breakdown[] => {
    const aql = appliedAql(history);
    return placedIn(
      kernel.slots(query),
      breakdownsOf(aql, query.dataset.descriptor, query.result?.columns, locksOf(app, query)) ?? [],
      aql,
      addedIn(history),
    );
  };

  const openingsOf = (query: Query, breakdowns: readonly Breakdown[]): Opening[] => openingsIn(kernel.slots(query), breakdowns, {
    paged: query.pageSize !== undefined,
    measures: new Set((query.result?.columns ?? []).filter((column) => column.isMeasure).map((column) => column.name)),
  });

  /** Apply a history's changes to the query, and run what they change. */
  function commit (app: App, query: Query, history: History): void {
    // Applying clears a selection made in this chart, whose values it no longer shows. The queries
    // that ran with it run again without it, or they would stay filtered by nothing on the page.
    const filtered = app.appliedSelection?.source === query.name
      ? app.crossFilters.filter((edge) => edge.from === query && edge.to !== query).map((edge) => edge.to)
      : [];
    const written = histories.get(query)?.written ?? breakdownsIn(app, query, newHistory(history.original));
    const entry: Kept = { history, dataset: query.declaration.dataset, written };
    histories.set(query, entry);
    let changed: boolean;
    try {
      changed = applyChanges(query, history, changeNote(written, breakdownsIn(app, query, history)));
    } finally {
      entry.aql = query.declaration.aql;
    }
    if (changed) [query, ...filtered].forEach((each) => { void each.execute(); });
    listeners.get(query)?.forEach((listener) => listener());
  }

  const reset = (app: App, query: Query) => commit(app, query, newHistory(historyOf(query).original));

  /** The panel the view draws, over one query. */
  function panelOf (app: App, query: Query): BreakdownPanel {
    const current = () => appliedAql(historyOf(query));
    const state = (): PanelState => {
      const history = historyOf(query);
      const breakdowns = breakdownsIn(app, query, history);
      return {
        breakdowns,
        openings: openingsOf(query, breakdowns),
        applied: history.applied,
        undone: history.undone,
        running: query.state === 'executing',
        error: query.state === 'error' ? query.error?.message : undefined,
      };
    };
    const apply = (change: Change) => commit(app, query, withChange(historyOf(query), change));
    return {
      dataset: query.dataset.descriptor.label || query.dataset.descriptor.name,
      state,
      options: (purpose) => {
        const { breakdowns } = state();
        return pickerOptions(purpose, current(), breakdowns, query.dataset.descriptor, relatedFields(app, query));
      },
      change: (breakdown, option) => apply(changeTo(breakdown, option)),
      add: (option, opening) => {
        const taken = new Set([...exploreAliases(current()), ...bareNames(current()), ...(query.result?.columns ?? []).map((column) => column.name)]);
        apply(addOf(option, opening, taken));
      },
      remove: (breakdown) => apply(removalOf(breakdown)),
      back: (steps) => commit(app, query, undone(historyOf(query), steps)),
      forward: (steps) => commit(app, query, redone(historyOf(query), steps)),
      reset: () => reset(app, query),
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

  async function open (app: App, query: Query, anchor: Element | { x: number, y: number }, onClose?: () => void): Promise<Opened> {
    const body = await kernel.body<Body>();
    return kernel.popover({
      anchor,
      side: 'bottom',
      dismiss: 'outside',
      closeButton: false,
      onClose,
      // Removing the query closes it: the breakdowns it shows belong to a query that is gone.
      about: { app: app.name, query: query.name },
      mount: (root) => body.view(root, panelOf(app, query)),
    });
  }

  /** The definition's button whose popover is open, or opening. */
  let openedFrom: { element: Element, close: () => void } | undefined;
  /** That button, while the pointer is down on it: the press closes the popover before its click comes. */
  let pressed: Element | undefined;

  /** Open the popover beside a button of the definition's; or close it, when it is open from there. */
  async function toggleFrom (element: Element, app: App, query: Query): Promise<void> {
    const closedByPress = pressed === element;
    pressed = undefined;
    if (openedFrom?.element === element) {
      openedFrom.close();
      return;
    }
    if (closedByPress) return;
    const from = { element, close: () => {} };
    openedFrom = from;
    const gone = () => { if (openedFrom === from) openedFrom = undefined; };
    try {
      const popover = await open(app, query, element, gone);
      from.close = popover.close;
    } catch (err) {
      gone();
      throw err;
    }
  }

  // Added before the popover's own listener, which it adds as it opens, so this runs before it closes.
  kernel.window.document.addEventListener('pointerdown', (event) => {
    pressed = openedFrom && event.composedPath().includes(openedFrom.element) ? openedFrom.element : undefined;
  }, true);

  // query.breakdown: for a definition that offers breakdown from its own button.
  kernel.provideOnQuery((query: Query) => ({
    /** Opens the breakdown popover under a button, which closes it again; at a point; or at the element marked for the query. */
    open: async (at?: Element | { x: number, y: number }): Promise<void> => {
      const app = kernel.sdk.apps.find((candidate) => candidate.queries[query.name] === query);
      if (!app) return;
      // Such an app can run only the AQL it declares, which a change rewrites.
      if (app.isDeclared) {
        throw new ValidationError(
          `query.breakdown.open can't be used on query '${query.name}', which is in an app from Anfra.loadApp(): such an app can `
          + 'run only the AQL it declares, and a breakdown changes it. Leave the button off this chart, or make its app with '
          + 'Anfra.createApp().',
          query.name,
        );
      }
      if (at && 'getBoundingClientRect' in at) {
        await toggleFrom(at, app, query);
        return;
      }
      const marker = markersFor(kernel.window.document, 'query', app.name, query.name)[0];
      const rect = marker?.getBoundingClientRect();
      await open(app, query, at ?? (rect ? { x: rect.left, y: rect.bottom } : { x: 16, y: 16 }));
    },
    /** Undoes every change the reader made, back to the query as the definition wrote it. */
    reset: () => {
      const app = kernel.sdk.apps.find((candidate) => candidate.queries[query.name] === query);
      if (app) reset(app, query);
    },
    /** The changes applied, oldest first. */
    get changes (): readonly Change[] {
      return historyOf(query).applied;
    },
  }));
}
