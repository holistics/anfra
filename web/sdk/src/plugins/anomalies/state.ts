/**
 * What the Anomalies panel keeps per measure of a chart while its detection is on: how the reader
 * sorts the list, the bucket open and what its page shows, Method & limitations beside the list,
 * and the breakdown run on it. The frame half holds it, so it outlives the popover: a bucket's page
 * shows again as it was when the reader opens the panel again, or another measure's closes it.
 */
import type { Comparison } from './breakdown';
import type { Findings } from './findings';

export type Sort = 'date' | 'size';

/** Which unusual buckets the list shows: all, those above or below their range, or the rebounds. */
export type ListFilter = 'all' | 'above' | 'below' | 'rebound';

/** What a bucket's page shows under its card. */
export type BucketTab = 'breakdown' | 'details' | 'query';

/** The tab Method & limitations shows. */
export type MethodTab = 'method' | 'limitations';

/** The code Query & data shows. */
export type CodeTab = 'aql' | 'sql';

/** One field of a breakdown: being compared, compared, or failed with why. */
export type FieldResult =
  | { status: 'loading' }
  | { status: 'ready', comparison: Comparison }
  | { status: 'failed', message: string };

/** A bucket's breakdown: the fields picked, in the order they were ticked, and each one's result. */
export interface Breakdown {
  /** The findings it was run for: a new check (the filters changed) runs it again. */
  findings: Findings;
  at: string;
  fields: string[];
  results: Map<string, FieldResult>;
  /** Cancels its queries in flight. */
  controller: AbortController;
}

export interface PanelState {
  sort: Sort;
  filter: ListFilter;
  /** The unusual bucket whose page is shown, by its period; the list when unset. */
  selected: string | undefined;
  /** What the bucket's page shows: back to the list, it starts on the breakdown again. */
  tab: BucketTab;
  /** The step of Details shown, from 0. */
  step: number;
  code: CodeTab;
  /** Method & limitations, open beside the list on this tab; undefined when shut. */
  method: MethodTab | undefined;
  /** The breakdown run last: one at a time, of the bucket it was run for. */
  breakdown: Breakdown | undefined;
  /** The fields whose breakdown row is open, listing their values. */
  readonly opened: Set<string>;
  /** The fields whose open row lists every value, not only the first. */
  readonly expanded: Set<string>;
}

export const panelState = (): PanelState => ({
  sort: 'date', filter: 'all', selected: undefined, tab: 'breakdown', step: 0, code: 'aql', method: undefined, breakdown: undefined, opened: new Set(), expanded: new Set(),
});
