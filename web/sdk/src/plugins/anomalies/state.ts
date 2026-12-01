/**
 * What the Anomalies tab keeps per mount: each query's findings as its frame last reported them,
 * the one the tab shows, and how the reader sorts them. A tab is taken down when another is shown;
 * this outlives it. A reload of the frame starts afresh, since its detections went with it.
 */
import type { MountContext } from '../../host/plugin';
import type { Comparison } from './breakdown';
import type { Findings, Report } from './findings';

export type Sort = 'date' | 'size';

/** One field of a breakdown: being compared, compared, or failed with why. */
export type FieldResult =
  | { status: 'loading' }
  | { status: 'ready', comparison: Comparison }
  | { status: 'failed', message: string };

/** A bucket's breakdown: the fields picked, in the order they were ticked, the one shown, and each one's result. */
export interface Breakdown {
  /** The findings it was run for: a new check (the filters changed) runs it again. */
  findings: Findings;
  at: string;
  fields: string[];
  page: number;
  results: Map<string, FieldResult>;
  /** Cancels its queries in flight. */
  controller: AbortController;
}

export interface AnomaliesState {
  /** Every query's findings, by `<app>/<query>`, in the order they were last reported. */
  readonly findings: ReadonlyMap<string, Findings>;
  /** The query the tab shows, by its key; the last reported when unset or gone. */
  shown: string | undefined;
  sort: Sort;
  /** The last reveal the tab honored. */
  revealed: number | undefined;
  /** The unusual bucket the tab shows the details of, by its period; the list when unset. */
  selected: string | undefined;
  /** The chart whose bucket the app asked for, until the reveal that follows it is honored. */
  selectedBy: string | undefined;
  /** Each chart's breakdown, by its key: one at a time, of the bucket it was run for. */
  readonly breakdowns: Map<string, Breakdown>;
  /** Show a chart's bucket, as the app asked (`showDetails({ at })`). */
  select: (key: string, at: string) => void;
  report: (report: Report) => void;
  /** Each detection the reader cleared, by its key. Returns the function that stops listening. */
  onCleared: (listener: (key: string) => void) => () => void;
  reset: () => void;
  /** Tell the tab the view changed. */
  changed: () => void;
  subscribe: (listener: () => void) => () => void;
}

export const findingsKey = (app: number, query: string) => `${app}/${query}`;

const states = new WeakMap<MountContext, AnomaliesState>();

/** The mount's state, made on first use. */
export function stateOf (mount: MountContext): AnomaliesState {
  let state = states.get(mount);
  if (!state) {
    state = createState();
    states.set(mount, state);
  }
  return state;
}

/** Forget a mount's state, when it is unmounted. */
export function dropState (mount: MountContext): void {
  states.delete(mount);
}

function createState (): AnomaliesState {
  const listeners = new Set<() => void>();
  const clearedListeners = new Set<(key: string) => void>();
  const findings = new Map<string, Findings>();
  const changed = () => listeners.forEach((listener) => {
    try { listener(); } catch { /* one listener must not stop the others */ }
  });
  const breakdowns = new Map<string, Breakdown>();
  return {
    findings,
    breakdowns,
    shown: undefined,
    sort: 'date',
    revealed: undefined,
    selected: undefined,
    selectedBy: undefined,
    select (key, at) {
      this.shown = key;
      this.selected = at;
      this.selectedBy = key;
      changed();
    },
    report ({
      app, query, findings: found, cleared,
    }) {
      const key = findingsKey(app, query);
      findings.delete(key);
      if (found) findings.set(key, found);
      if (!found) {
        breakdowns.get(key)?.controller.abort();
        breakdowns.delete(key);
      }
      if (cleared) {
        clearedListeners.forEach((listener) => {
          try { listener(key); } catch { /* one listener must not stop the others */ }
        });
      }
      changed();
    },
    onCleared (listener) {
      clearedListeners.add(listener);
      return () => { clearedListeners.delete(listener); };
    },
    reset () {
      if (!findings.size) return;
      findings.clear();
      breakdowns.forEach((breakdown) => breakdown.controller.abort());
      breakdowns.clear();
      changed();
    },
    changed,
    subscribe (listener) {
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
  };
}

/** Where the reader's picks of fields are kept, by dataset: the host's storage, since a Data App's frame has none. */
const PICKS = 'anfra-anomalies-fields:';

/** The fields last picked to break down a chart of `dataset` by; none when they were never picked or can't be read. */
export function loadPicks (win: Window | null, dataset: string | undefined): string[] {
  if (!win || !dataset) return [];
  try {
    const raw: unknown = JSON.parse(win.localStorage.getItem(PICKS + dataset) ?? '[]');
    return Array.isArray(raw) ? raw.filter((id): id is string => typeof id === 'string').slice(0, 50) : [];
  } catch {
    return [];
  }
}

/** Keep the fields picked for `dataset`, where the host can keep them. */
export function savePicks (win: Window | null, dataset: string | undefined, fields: readonly string[]): void {
  if (!win || !dataset) return;
  try {
    win.localStorage.setItem(PICKS + dataset, JSON.stringify(fields));
  } catch { /* storage full or refused: the picks last this session only */ }
}
