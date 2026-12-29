/**
 * `breakdown`'s frame half: "Break down" on the chart under the pointer, on a point's menu and on a
 * block's, which opens a popover over the query's breakdowns: change one to another field,
 * and step back and forward through what the reader changed. A chart that declares its slots
 * (`data-anfra-slots`) also says where one can be added or removed, and which kinds of field it
 * draws, and its changed columns are named for their fields. Each change
 * is applied to the query (./apply.ts) and runs it again, so the definition's chart redraws as for
 * any new result, and a tag on the chart says what it shows now. Nothing is saved: a reload shows
 * the query as its definition wrote it. The popover, the button and the tag are drawn by the
 * plugin's body.
 */
import type { FrameKernel } from '../../app/kernel';
import type { App } from '../../app/app';
import type { Query } from '../../app/query';
import { LAYER_ATTRIBUTE } from '../../app/layer';
import { ATTR, markersFor, parseRef } from '../../app/structure';
import type { MenuTarget, NodeTarget } from '../../common/menu';
import type { StructureNode } from '../../common/types';
import { applyChanges } from './apply';
import {
  addOf, appliedAql, breakdownsOf, changeNote, changeTo, DATE_DRILLED, exploreAliases, fieldRefsIn, newHistory, openingsIn,
  pickerOptions, placedIn, redone, removalOf, undone, withChange, type Breakdown, type Change, type History, type Opening,
} from './model';
import type { Tag } from './tag';
import type { Trigger } from './trigger';
import type { BreakdownPanel, PanelState } from './view';

interface Body {
  view: (root: ShadowRoot, panel: BreakdownPanel) => () => void;
  tags: (root: ShadowRoot, list: readonly Tag[]) => void;
  trigger: (root: ShadowRoot, input: Trigger | undefined) => void;
}

/** The attribute a definition sets to `off` on a query's element, for no Break down on that query. */
export const BREAKDOWN_ATTRIBUTE = 'data-anfra-breakdown';

const LABEL = 'Break down';

/** The popover's width (./view.ts), for opening it with its right edge on the button's. */
const WIDTH = 320;

/** The least an element is to get the button: a title or a number marked with the query is no chart. */
const CHART = { width: 160, height: 80 };

interface Kept {
  history: History;
  aql?: string;
  dataset: string;
  /** The breakdowns as written, read before the first change: a formula's label is its result column's, which a change replaces. */
  written?: Breakdown[];
}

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

  /** Whether an element drawing the query turns Break down off: for all of them, since they share its result. */
  const turnedOff = (appIndex: number, query: Query): boolean => markersFor(kernel.window.document, 'query', appIndex, query.name)
    .some((marker) => marker.getAttribute(BREAKDOWN_ATTRIBUTE)?.trim() === 'off');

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
  const breakdownsIn = (app: App, query: Query, aql: string): Breakdown[] => placedIn(
    kernel.slots(query),
    breakdownsOf(aql, query.dataset.descriptor, query.result?.columns, locksOf(app, query)) ?? [],
    aql,
  );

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
    const written = histories.get(query)?.written ?? breakdownsIn(app, query, history.original);
    const entry: Kept = { history, dataset: query.declaration.dataset, written };
    histories.set(query, entry);
    let changed: boolean;
    try {
      changed = applyChanges(query, history, kernel.slots(query), changeNote(written, breakdownsIn(app, query, appliedAql(history))));
    } finally {
      entry.aql = query.declaration.aql;
    }
    if (changed) [query, ...filtered].forEach((each) => { void each.execute(); });
    listeners.get(query)?.forEach((listener) => listener());
    scheduleTags();
  }

  /** Whether the reader can do anything here: a query with no breakdown (a KPI) has none to change. */
  const enabledOn = (app: App, appIndex: number, query: Query): boolean => {
    if (turnedOff(appIndex, query)) return false;
    const breakdowns = breakdownsIn(app, query, appliedAql(historyOf(query)));
    return breakdowns.length > 0 || openingsOf(query, breakdowns).length > 0;
  };

  const reset = (app: App, query: Query) => commit(app, query, newHistory(historyOf(query).original));

  /** The panel the view draws, over one query. */
  function panelOf (app: App, query: Query): BreakdownPanel {
    const current = () => appliedAql(historyOf(query));
    const state = (): PanelState => {
      const history = historyOf(query);
      const breakdowns = breakdownsIn(app, query, current());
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
        const taken = new Set([...exploreAliases(current()), ...(query.result?.columns ?? []).map((column) => column.name)]);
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

  async function open (appIndex: number, query: Query, anchor: NodeTarget | { x: number, y: number }, onClose?: () => void): Promise<void> {
    const app = kernel.sdk.apps[appIndex];
    if (!app) return;
    const body = await kernel.body<Body>();
    await kernel.popover({
      anchor,
      side: 'bottom',
      dismiss: 'outside',
      closeButton: false,
      onClose,
      // Removing the query closes it: the breakdowns it shows belong to a query that is gone.
      about: { app: appIndex, query: query.name },
      mount: (root) => body.view(root, panelOf(app, query)),
    });
  }

  /** The tags on the page now: one on each element of each query the reader changed. */
  function tagsNow (): Tag[] {
    return kernel.sdk.apps.flatMap((app, appIndex) => Object.values(app.queries).flatMap((query) => {
      if (!histories.has(query)) return [];
      const history = historyOf(query);
      if (!history.applied.length) return [];
      const note = changeNote(histories.get(query)?.written ?? [], breakdownsIn(app, query, appliedAql(history)));
      if (!note) return [];
      return markersFor(kernel.window.document, 'query', appIndex, query.name).map((element): Tag => ({
        element, note, onOpen: (at) => { open(appIndex, query, at).catch(failed); }, onReset: () => reset(app, query),
      }));
    }));
  }

  const failed = (err: unknown) => (kernel.window as Window & typeof globalThis).console?.error('anfra: the breakdown plugin failed:', err);

  let tagsScheduled = false;
  let shown: Tag[] = [];
  let observer: MutationObserver | undefined;

  async function drawTags (): Promise<void> {
    tagsScheduled = false;
    if (!shown.length && !tagsNow().length) return;
    const body = await kernel.body<Body>();
    // Read after the wait: the reader may have reset meanwhile.
    const list = tagsNow();
    // While a chart has a tag, the page is watched: an element drawn again later gets its tag back.
    const { MutationObserver: Observer } = kernel.window as Window & typeof globalThis;
    if (list.length && !observer && typeof Observer === 'function') {
      observer = new Observer(scheduleTags);
      observer.observe(kernel.window.document.documentElement, {
        subtree: true, childList: true, attributes: true, attributeFilter: [ATTR.query],
      });
    } else if (!list.length) {
      observer?.disconnect();
      observer = undefined;
    }
    // The same tags stay as they are, so one a reader is on keeps its focus.
    if (list.length === shown.length && list.every((tag, i) => tag.element === shown[i].element && tag.note === shown[i].note)) return;
    shown = list;
    body.tags(kernel.layer(), list);
  }

  function scheduleTags (): void {
    if (tagsScheduled) return;
    tagsScheduled = true;
    queueMicrotask(() => { drawTags().catch(failed); });
  }

  const located = (appIndex: number, name: string): Query | undefined => kernel.sdk.apps[appIndex]?.queries[name];

  /** A chart the button can be on. */
  interface Chart { element: Element, appIndex: number, query: Query }

  /** The chart the pointer is on, the one whose popover the button opened, and the one it is drawn on. */
  let pointed: Chart | undefined;
  let opened: Chart | undefined;
  let buttonOn: { chart: Chart, isOpen: boolean } | undefined;
  /** The query whose popover was open when the pointer last went down. */
  let pressedWhileOpen: Query | undefined;

  /** The innermost element around `from` drawing a query the reader can break down, if it is a chart's size. */
  function chartAround (from: Element | null): Chart | undefined {
    for (let element = from?.closest(`[${ATTR.query}]`); element; element = element.parentElement?.closest(`[${ATTR.query}]`)) {
      const { width, height } = element.getBoundingClientRect();
      if (width < CHART.width || height < CHART.height) continue;
      for (const token of (element.getAttribute(ATTR.query) ?? '').split(/\s+/)) {
        const ref = parseRef(token);
        const app = ref && kernel.sdk.apps[ref.app];
        const query = ref && located(ref.app, ref.name);
        if (ref && app && query && enabledOn(app, ref.app, query)) return { element, appIndex: ref.app, query };
      }
    }
    return undefined;
  }

  async function drawButton (): Promise<void> {
    if (!pointed && !opened && !buttonOn) return;
    const body = await kernel.body<Body>();
    // Read after the wait: the pointer may have moved on.
    const chart = opened ?? pointed;
    const isOpen = chart !== undefined && chart === opened;
    if (chart?.element === buttonOn?.chart.element && chart?.query === buttonOn?.chart.query && isOpen === (buttonOn?.isOpen ?? false)) return;
    buttonOn = chart && { chart, isOpen };
    body.trigger(kernel.layer(), chart && {
      element: chart.element,
      open: isOpen,
      badge: chart.query.annotations.length > 0,
      onPress: ({ right, bottom }) => {
        // The press was outside the popover, which closed it: it doesn't open it again.
        if (pressedWhileOpen === chart.query) return;
        opened = chart;
        const close = () => {
          if (opened === chart) opened = undefined;
          updateButton();
        };
        open(chart.appIndex, chart.query, { x: right - WIDTH, y: bottom }, close).then(updateButton, (err: unknown) => {
          close();
          failed(err);
        });
      },
    });
  }

  function updateButton (): void {
    drawButton().catch(failed);
  }

  const { document: doc } = kernel.window;
  // A tap is a pointer too, so on a touch screen the button comes with a tap on the chart.
  doc.addEventListener('pointerover', (event) => {
    const target = event.target as Element | null;
    // On the button, or anything else plugins draw: the chart under it stays the one pointed at.
    if (typeof target?.closest !== 'function' || target.closest(`[${LAYER_ATTRIBUTE}]`)) return;
    pointed = chartAround(target);
    updateButton();
  });
  doc.documentElement.addEventListener('pointerleave', (event) => {
    if (event.pointerType === 'touch') return;
    pointed = undefined;
    updateButton();
  });
  // Added before the popover's own listener, which it adds as it opens, so this runs before it closes.
  doc.addEventListener('pointerdown', () => { pressedWhileOpen = opened?.query; }, true);

  // The definition may change or remove a query the reader changed: its tag goes.
  kernel.onApp((app) => {
    app.subscribe(scheduleTags);
    app.onRemoved(() => {
      scheduleTags();
      pointed = undefined;
      updateButton();
    });
  });

  kernel.menuItem({
    id: 'open',
    target: 'rows',
    entries: (target: MenuTarget) => {
      if (target.kind !== 'rows') return [];
      const app = kernel.sdk.apps[target.app];
      const query = located(target.app, target.query);
      if (!app || !query || !enabledOn(app, target.app, query)) return [];
      return [{ label: LABEL, run: () => open(target.app, query, target.at ?? target.node ?? { x: 16, y: 16 }) }];
    },
  });

  kernel.menuItem({
    id: 'block',
    target: 'node',
    entries: (target: MenuTarget) => {
      if (target.kind !== 'node') return [];
      const ref = queryIn(target.node);
      const app = ref && kernel.sdk.apps[ref.app];
      const query = ref && located(ref.app, ref.name);
      if (!ref || !app || !query || !enabledOn(app, ref.app, query)) return [];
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
