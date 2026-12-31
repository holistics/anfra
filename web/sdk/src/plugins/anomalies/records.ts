/**
 * What the plugin keeps for each query, in one record: who hears its detection, the detection while
 * it is on, and the panel's state per measure, with who draws it. The detection controller
 * (./detection.ts) and the panel controller (./panels.ts) share it.
 */
import type { App } from '../../app/app';
import type { Query } from '../../app/query';
import type {
  AnomalyStatus, AnomalySummary, BackendQueryResult, QueryResult, UnusualBucket,
} from '../../common/types';
import type { DataAppError } from '../../common/errors';
import type { Detection, SkillRow } from './detect';
import type { Findings } from './findings';
import type { MeasurePlan } from './request';
import { panelState, type PanelState } from './state';

/** One measure of a chart's query: what the panel shows, and what its actions and breakdowns act on. */
export interface ChartMeasure {
  app: App;
  query: Query;
  /** The measure's column in the query's result. */
  measure: string;
}

/** What the last check found in one measure, and what it ran to find it. */
export interface MeasureCheck {
  /** The measure's own query: its part of the one that ran, as a query of its own. */
  plan: MeasurePlan;
  /** The answer of the query that ran, for every measure checked. */
  answer: BackendQueryResult;
  /** How many measures the query that ran checked: one is this measure's own query. */
  checkedTogether: number;
  /** The measure's rows of the answer, its buckets named as the chart's rows name them. */
  rows: SkillRow[];
  detection: Detection;
  /** The measure's values in the chart's rows, by period, as the rows carry them. */
  values: ReadonlyMap<string, string>;
  /** What the panel shows of it. */
  findings: Findings;
}

/** A query's detection while it is on. */
export interface Watch {
  app: App;
  /** The measures checked, in the order they were asked for. */
  measures: string[];
  status: AnomalyStatus;
  /** The result being checked, or last checked. */
  checked?: QueryResult;
  summary?: AnomalySummary;
  /** What the last check found, by measure. */
  checks: Map<string, MeasureCheck>;
  error?: DataAppError;
  /** The measure the panel shows, and whose expected range the chart draws. */
  shownMeasure?: string;
  /** The unusual bucket open in the panel, which the app draws highlighted. */
  selected?: UnusualBucket;
  /** Cancels the check's query in flight. */
  controller?: AbortController;
  /** The `detect()` calls waiting for the check to answer. */
  waiting: { resolve: (summary: AnomalySummary) => void, reject: (error: DataAppError) => void }[];
}

/** What the plugin keeps for one query. */
export interface QueryRecord {
  /** The app's `subscribe()` listeners: they hear each change of detection. */
  readonly listeners: Set<() => void>;
  /** Its detection, while it is on. */
  watch?: Watch;
  /** The panel's state per measure, while detection is on. */
  readonly panels: Map<string, PanelState>;
  /** The panel drawn for the query: it draws again on each check, and on a breakdown's results. */
  readonly panelListeners: Set<() => void>;
}

/** The records of a frame's queries, each made when it is first needed. */
export class QueryRecords {
  private readonly records = new Map<Query, QueryRecord>();

  /** The query's record, made empty when it has none. */
  of (query: Query): QueryRecord {
    let record = this.records.get(query);
    if (!record) {
      record = { listeners: new Set(), panels: new Map(), panelListeners: new Set() };
      this.records.set(query, record);
    }
    return record;
  }

  /** The query's detection while it is on. */
  watchOf (query: Query): Watch | undefined {
    return this.records.get(query)?.watch;
  }

  /** The queries whose detection is on, with it. */
  * watched (): Generator<[Query, Watch]> {
    for (const [query, record] of this.records) if (record.watch) yield [query, record.watch];
  }

  /** The panel's state for one measure of the query, made fresh when it has none. */
  panelStateOf (query: Query, measure: string): PanelState {
    const { panels } = this.of(query);
    let state = panels.get(measure);
    if (!state) {
      state = panelState();
      panels.set(measure, state);
    }
    return state;
  }

  /** Forget the query: it was removed from its app. */
  remove (query: Query): void {
    this.records.delete(query);
  }
}
