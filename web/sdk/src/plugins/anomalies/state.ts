/**
 * What the Anomalies panel keeps per chart while its detection is on: how the reader sorts the list,
 * the bucket open, and the breakdown run on it. The frame half holds it, so it outlives the popover,
 * which closes while one of its modals is open and opens again after. Also the reader's picks of
 * fields, which the host keeps, since a Data App's frame has no storage.
 */
import type { Comparison } from './breakdown';
import type { Findings } from './findings';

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

export interface PanelState {
  sort: Sort;
  /** The unusual bucket whose details are shown, by its period; the list when unset. */
  selected: string | undefined;
  /** The breakdown run last: one at a time, of the bucket it was run for. */
  breakdown: Breakdown | undefined;
  /** The fields whose breakdown lists every value. */
  readonly expanded: Set<string>;
  /** "What's behind the change?" is folded open until the reader folds it. */
  behindOpen: boolean;
}

export const panelState = (): PanelState => ({
  sort: 'date', selected: undefined, breakdown: undefined, expanded: new Set(), behindOpen: true,
});

/** Where the reader's picks of fields are kept, by dataset, in the host page's storage. */
const PICKS = 'anfra-anomalies-fields:';

/** The most fields a reader's picks keep. */
export const MAX_PICKS = 50;

/** The fields last picked to break down a chart of `dataset` by; none when they were never picked or can't be read. */
export function loadPicks (win: Window | null | undefined, dataset: string): string[] {
  if (!win) return [];
  try {
    const raw: unknown = JSON.parse(win.localStorage.getItem(PICKS + dataset) ?? '[]');
    return Array.isArray(raw) ? raw.filter((id): id is string => typeof id === 'string').slice(0, MAX_PICKS) : [];
  } catch {
    return [];
  }
}

/** Keep the fields picked for `dataset`, where the host can keep them. */
export function savePicks (win: Window | null | undefined, dataset: string, fields: readonly string[]): void {
  if (!win) return;
  try {
    win.localStorage.setItem(PICKS + dataset, JSON.stringify(fields));
  } catch { /* storage full or refused: the picks last this session only */ }
}
