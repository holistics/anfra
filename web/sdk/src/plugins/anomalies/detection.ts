/**
 * The detection controller: `detect()` turns detection on for some measures of a query, each new
 * result of the query is checked again with the detect-anomaly skill's query (./request.ts), one
 * query for every measure, and what it finds goes to the chart (annotations), to the app
 * (`query.anomalies`) and, through `DetectionHooks`, to the panel.
 */
import type { FrameKernel } from '../../app/kernel';
import type { App } from '../../app/app';
import type { Query } from '../../app/query';
import type {
  AnomalySummary, BackendQueryResult, ColumnMeta, QueryResult, UnusualBucket,
} from '../../common/types';
import type { DataAppError } from '../../common/errors';
import { detectAnomalies, grainOf, periodTime } from './detect';
import {
  columnSuffix, combinedDetectionRequest, detectionPlan, skillRows, type MeasurePlan,
} from './request';
import {
  annotationsFor, differencesOf, findingsOf, summaryOf,
} from './report';
import { timeSeriesOf } from './series';
import type {
  MeasureCheck, QueryRecords, Watch,
} from './records';

/** What the check's queries are shown as, under the chart's query, in the host's request log. */
export const VARIANT = 'anomalies';

/** The most measures one detection checks: each adds to the check's query, and each flags by chance now and then. */
export const MAX_MEASURES = 5;

/** What the detection controller tells the panel controller. */
export interface DetectionHooks {
  /** A check of the query finished: the panel showing it draws it again. */
  checked: (query: Query, watch: Watch) => void;
  /** A check of the query started, or failed: the panel showing it draws its status in place of the last findings. */
  statusChanged: (query: Query) => void;
  /** Detection on the query went off: the panel showing it closes. */
  stopped: (query: Query) => void;
}

/** One measure of the check, with its plan. */
interface PlannedMeasure {
  measure: ColumnMeta;
  plan: MeasurePlan;
}

export type Detections = ReturnType<typeof createDetections>;

export function createDetections (kernel: FrameKernel, records: QueryRecords, hooks: DetectionHooks) {
  const realm = (kernel.window.document.defaultView ?? kernel.window) as Window & typeof globalThis;
  const { invalidRequest, DataAppError: AppError, isDataAppError } = kernel.errors;
  const warn = (what: string, err: unknown) => realm.console?.warn(`anfra: anomalies: ${what}:`, err);

  /** Tell the app's listeners that the query's detection changed. */
  function notify (query: Query): void {
    records.of(query).listeners.forEach((listener) => {
      try { listener(); } catch (err) { warn('a listener failed', err); }
    });
  }

  /**
   * The measure the panel shows: the one the app last asked for, while it is still checked; else
   * the first with an unusual bucket; else the first.
   */
  function shownMeasureOf (watch: Watch): string {
    if (watch.shownMeasure !== undefined && watch.measures.includes(watch.shownMeasure)) return watch.shownMeasure;
    return watch.measures.find((measure) => (watch.checks.get(measure)?.findings.unusual.length ?? 0) > 0) ?? watch.measures[0];
  }

  function fail (query: Query, watch: Watch, error: DataAppError): void {
    watch.status = 'failed';
    watch.error = error;
    watch.waiting.splice(0).forEach(({ reject }) => reject(error));
    notify(query);
    hooks.statusChanged(query);
  }

  /** Set the chart's annotations: every measure's unusual buckets, and the expected range of the measure the panel shows. */
  function annotate (query: Query, watch: Watch): void {
    const result = watch.checked;
    const period = timeSeriesOf(result)?.period.name;
    if (!result || !period || query.isRemoved) return;
    const shown = shownMeasureOf(watch);
    const several = watch.checks.size > 1;
    const annotations = [...watch.checks.entries()].flatMap(([measure, check]) => annotationsFor(check.detection, period, measure, {
      band: measure === shown, ...(several ? { label: check.findings.measureLabel } : {}),
    }));
    try {
      kernel.annotate(query, annotations, { result });
    } catch (err) {
      warn('the annotations were refused', err);
    }
  }

  /** What one measure's part of the answer found, in the chart's dates. */
  function measureCheckOf (result: QueryResult, planned: PlannedMeasure, answer: BackendQueryResult, column: { index: number, count: number }): MeasureCheck {
    const { measure, plan } = planned;
    const series = timeSeriesOf(result)!;
    // The chart's periods by time: the check names a bucket as the chart's rows do, so its anchors match them.
    const shown = new Map<number, string>();
    const values = new Map<string, string>();
    for (const row of result.rows) {
      const at = row[series.period.name];
      const time = at === null || at === undefined ? undefined : periodTime(String(at));
      if (time === undefined) continue;
      shown.set(time, String(at));
      values.set(String(at), String(row[measure.name]));
    }
    const rows = skillRows(answer, columnSuffix(column.index, column.count)).map((row) => {
      const time = periodTime(row.bucket);
      return time !== undefined && shown.has(time) ? { ...row, bucket: shown.get(time)! } : row;
    });
    const detection = detectAnomalies(rows, {
      grain: plan.grain, now: Date.now(), timeZone: plan.scope.input.timezone, inWindow: (time) => shown.has(time),
    });
    return {
      plan,
      answer,
      checkedTogether: column.count,
      rows,
      detection,
      values,
      findings: findingsOf(detection, { name: measure.name, label: measure.label || measure.name }, differencesOf(detection, values, plan.dropped)),
    };
  }

  /** What the check's query found, in the chart's dates: annotate the chart, tell the panel and the app. */
  function finish (query: Query, watch: Watch, result: QueryResult, planned: readonly PlannedMeasure[], answer: BackendQueryResult): void {
    watch.checks = new Map(planned.map((one, index) => [one.measure.name, measureCheckOf(result, one, answer, { index, count: planned.length })]));
    watch.summary = summaryOf(planned.map(({ measure }) => ({ measure: measure.name, ...watch.checks.get(measure.name)! })));
    // The bucket open in the panel, as the new check finds it; none when it's no longer unusual.
    const { selected } = watch;
    const still = selected && watch.summary.unusual.find((bucket) => bucket.measure === selected.measure && bucket.at === selected.at);
    if (still) watch.selected = still;
    else delete watch.selected;
    watch.status = 'ready';
    delete watch.error;
    annotate(query, watch);
    hooks.checked(query, watch);
    watch.waiting.splice(0).forEach(({ resolve }) => resolve(watch.summary!));
    notify(query);
  }

  /**
   * Check the query's current result with the skill's query, unless it is checked already: one query
   * for every measure, each measure's part as its own plan has it. Turns detection off when the
   * result can't be checked.
   */
  function check (app: App, query: Query, watch: Watch): void {
    const { result } = query;
    if (!result || watch.checked === result) return;
    const series = timeSeriesOf(result);
    const measures = watch.measures.map((name) => series?.measures.find((column) => column.name === name));
    if (!series || measures.some((measure) => !measure)) {
      stop(query);
      return;
    }
    watch.checked = result;
    watch.controller?.abort();
    const controller = new AbortController();
    watch.controller = controller;
    const times = result.rows.map((row) => periodTime(String(row[series.period.name] ?? ''))).filter((time): time is number => time !== undefined);
    const rowsGrain = grainOf(times.sort((a, b) => a - b));
    // The chart's rows may be newer than what the check's query has in the cache (a refresh): never judge older ones.
    const cachedAt = result.debug?.cache?.cachedAt?.toISOString();
    const chart = { ...kernel.queryRequest(query), ...(cachedAt ? { minCachedAt: cachedAt } : {}) };
    const planned: PlannedMeasure[] = [];
    for (const measure of measures as ColumnMeta[]) {
      const plan = detectionPlan(chart, series.period, measure, result.columns, rowsGrain);
      if ('refused' in plan) {
        fail(query, watch, invalidRequest(`This chart can't be checked for anomalies. ${plan.refused}`, query.name));
        return;
      }
      planned.push({ measure, plan });
    }
    watch.status = 'checking';
    notify(query);
    hooks.statusChanged(query);
    const stamp = { app: app.name, query: query.name, variant: VARIANT };
    const current = () => !controller.signal.aborted && records.watchOf(query) === watch && watch.checked === result;
    const request = combinedDetectionRequest(planned.map(({ plan }) => plan));
    kernel.call<BackendQueryResult>('anomalies.runQuery', request, controller.signal, stamp).then(
      (answer) => {
        if (current()) finish(query, watch, result, planned, answer);
      },
      (err: unknown) => {
        if (!current()) return;
        fail(query, watch, isDataAppError(err) ? err : new AppError({ code: 'call_failed', scope: 'server', message: 'The anomaly check failed, and the server gave no reason. Try again.', entity: query.name }));
      },
    );
  }

  /** Turn detection off for the query: its annotations go, and the panel showing it closes. */
  function stop (query: Query): void {
    const record = records.of(query);
    const { watch } = record;
    if (!watch) return;
    delete record.watch;
    hooks.stopped(query);
    record.panels.forEach((state) => state.breakdown?.controller.abort());
    record.panels.clear();
    watch.controller?.abort();
    watch.waiting.splice(0).forEach(({ reject }) => reject(new AppError({
      code: 'cancelled', scope: 'client', message: `Anomaly detection on query '${query.name}' was turned off before its check finished.`, entity: query.name,
    })));
    const { result } = query;
    if (result && !query.isRemoved) {
      try { kernel.annotate(query, [], { result }); } catch { /* the result went with the query */ }
    }
    notify(query);
    if (query.isRemoved) records.remove(query);
  }

  /** Each new result of the app's watched queries is checked again; a removed query stops. */
  function update (app: App): void {
    for (const [query, watch] of [...records.watched()]) {
      if (watch.app !== app) continue;
      if (query.isRemoved) stop(query);
      else check(app, query, watch);
    }
  }

  /** The measures `detect()` was asked to check, as the result has them; or why it can't check them. */
  function measuresToCheck (query: Query, names: readonly string[], asked: unknown): string[] | DataAppError {
    if (asked === undefined) {
      if (names.length <= MAX_MEASURES) return [...names];
      return invalidRequest(`Query '${query.name}' has ${names.length} measures, and detection checks at most ${MAX_MEASURES} at once. Name the ones to check: detect({ measures: ['${names[0]}'] }). Its measures are ${names.join(', ')}.`, query.name);
    }
    if (!Array.isArray(asked) || asked.length === 0 || !asked.every((name) => typeof name === 'string')) {
      return invalidRequest(`Name the measures to check as a list, such as detect({ measures: ['${names[0]}'] }). Query '${query.name}' has ${names.join(', ')}.`, query.name);
    }
    const measures = [...new Set(asked as string[])];
    const unknown = measures.filter((name) => !names.includes(name));
    if (unknown.length) {
      return invalidRequest(`Query '${query.name}' has no number measure ${unknown.map((name) => `'${name}'`).join(', ')}. Its measures are ${names.join(', ')}.`, query.name);
    }
    if (measures.length > MAX_MEASURES) {
      return invalidRequest(`Detection checks at most ${MAX_MEASURES} measures at once, and ${measures.length} were named. Name ${MAX_MEASURES} or fewer.`, query.name);
    }
    return measures;
  }

  /** Whether two lists of measures hold the same ones, in any order. */
  const sameMeasures = (a: readonly string[], b: readonly string[]) => a.length === b.length && a.every((name) => b.includes(name));

  /** Turn detection on for the query's measures (`asked`, or all of them), and check its current result. */
  function detect (app: App, query: Query, asked: unknown): Promise<AnomalySummary> {
    const series = timeSeriesOf(query.result);
    if (!series) {
      return Promise.reject(invalidRequest(query.result
        ? `Query '${query.name}' isn't one series over time, so it can't be checked for anomalies. It needs one date dimension and at least one number measure.`
        : `Query '${query.name}' has no result yet. Call detect() once it has run.`, query.name));
    }
    const measures = measuresToCheck(query, series.measures.map((column) => column.name), asked);
    if (isDataAppError(measures)) return Promise.reject(measures);
    const record = records.of(query);
    const current = record.watch;
    const same = !!current && sameMeasures(current.measures, measures);
    if (same && current.status === 'ready' && current.checked === query.result) return Promise.resolve(current.summary!);
    if (same && current.status === 'checking') {
      return new Promise((resolve, reject) => { current.waiting.push({ resolve, reject }); });
    }
    // Other measures, a retry after a failure, or the first check: start afresh, keeping the last summary on screen.
    current?.controller?.abort();
    current?.waiting.splice(0).forEach(({ reject }) => reject(new AppError({
      code: 'cancelled', scope: 'client', message: `Anomaly detection on query '${query.name}' was asked for other measures before its check finished.`, entity: query.name,
    })));
    const watch: Watch = {
      app,
      measures,
      status: 'off',
      checks: same ? current.checks : new Map(),
      waiting: [],
      ...(same && current.summary ? { summary: current.summary } : {}),
      ...(current?.shownMeasure !== undefined && measures.includes(current.shownMeasure) ? { shownMeasure: current.shownMeasure } : {}),
    };
    record.watch = watch;
    const answered = new Promise<AnomalySummary>((resolve, reject) => { watch.waiting.push({ resolve, reject }); });
    check(app, query, watch);
    return answered;
  }

  /** Show `measure` in the panel when it next opens, and its expected range on the chart now. */
  function showMeasure (query: Query, watch: Watch, measure: string): void {
    const changed = shownMeasureOf(watch) !== measure;
    watch.shownMeasure = measure;
    // The last check's marks don't match a result still being checked, or one whose check failed.
    if (changed && watch.status === 'ready') annotate(query, watch);
  }

  /** The panel's open bucket, for the app to draw highlighted: an unusual bucket of a measure, or null for none. */
  function highlight (query: Query, open: { measure: string, at: string } | null): void {
    const watch = records.watchOf(query);
    if (!watch) return;
    const next: UnusualBucket | undefined = open ? watch.summary?.unusual.find((bucket) => bucket.measure === open.measure && bucket.at === open.at) : undefined;
    if (next === watch.selected) return;
    if (next === undefined) delete watch.selected;
    else watch.selected = next;
    notify(query);
  }

  return {
    detect, stop, update, showMeasure, shownMeasureOf, highlight,
  };
}
