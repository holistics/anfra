/**
 * `anomalies`' frame half: `query.anomalies`, for a query whose result is one series over time (a
 * line, column, bar, area or combination chart). The app draws its own controls, as it does a
 * download button for `query.export()`: `available` says whether to offer Detect anomalies,
 * `detect()` turns detection on, `status` and `summary` are what its controls show, `showDetails()`
 * opens the Anomalies panel, and `clear()` turns detection off.
 *
 * While on, each result of the query is checked with the detect-anomaly skill's query
 * (./request.ts), sent as a variant of the query through `core.submitQuery`: each measure checked
 * over the whole series, with the chart's filters but not its date range, side by side in one
 * query. Each measure is judged on its own. What it finds in the chart's dates (./detect.ts) becomes
 * annotations the chart draws, a `mark` on each unusual bucket and a `series` band for the expected
 * range of one measure (the one the panel shows), and the findings the panel shows.
 *
 * The panel is a popover beside the chart, in the frame's plugin layer, drawn by the frame body
 * (./panel.ts). It shows one measure: the app picks which (`showDetails({ measure })`, or a mark's
 * click, `showDetails({ at })`), and on a chart of several, its own controls offer each. Its Details, Query & data and Break down open modals in its place, since one popover
 * or modal shows at a time, and it opens again as it was when the modal closes.
 */
import type { FrameKernel } from '../../app/kernel';
import type { PopoverInput } from '../../app/menu';
import type { ColumnMeta, StructureNode } from '../../common/types';
import type { App } from '../../app/app';
import type { Query } from '../../app/query';
import type {
  AnnotationInput, AnomalyStatus, AnomalySummary, BackendQueryResult, QueryAnomalies, QueryResult, UnusualBucket,
} from '../../common/types';
import type { DataAppError } from '../../common/errors';
import { markersFor } from '../../app/structure';
import {
  bucketEnd, detectAnomalies, grainOf, periodTime, shownLower, type Detection, type Grain, type SkillRow,
} from './detect';
import {
  periodLabel, statusLabel, unusualDetail, type Findings, type ReportedBucket,
} from './findings';
import {
  columnSuffix, combinedDetectionRequest, comparisonRequest, detectionPlan, type ChartScope, type DetectionPlan,
} from './request';
import { timeSeriesOf } from './series';
import { explain } from './explain';
import type { QueryData, FieldPickerInput } from './body';
import {
  comparisonOf, fieldCatalog, findField, type Comparison,
} from './breakdown';
import type { PanelInput } from './panel';
import { panelState, type Breakdown, type PanelState } from './state';

/** What the frame body draws: the panel, and the modals it opens. */
interface Body {
  panel: (root: ShadowRoot, input: PanelInput) => () => void;
  explainView: (root: ShadowRoot, explanation: NonNullable<ReturnType<typeof explain>>) => void;
  queryView: (root: ShadowRoot, data: QueryData) => void;
  fieldPicker: (root: ShadowRoot, input: FieldPickerInput) => void;
}

/**
 * When a check ran, its rows and how long it took, as the Query & data modal says it: "Ran at 4:48
 * PM · 104 rows · 0.1 s"; and for a check of several measures, that one query checked them all,
 * so its SQL is theirs too.
 */
function ranLine (answer: BackendQueryResult, rows: number, measures = 1): string {
  const { debug } = answer;
  const parts = [];
  if (debug?.executedAt) parts.push(`Ran at ${new Date(debug.executedAt).toLocaleTimeString('en-US', { hour: 'numeric', minute: '2-digit' })}`);
  parts.push(`${rows} ${rows === 1 ? 'row' : 'rows'}`);
  if (debug?.timings) parts.push(`${(debug.timings.endMs / 1000).toFixed(1)} s`);
  if (debug?.fromCache) parts.push('from cache');
  if (measures > 1) parts.push(`checked with ${measures - 1} other ${measures === 2 ? 'measure' : 'measures'} in one query`);
  return parts.join(' · ');
}

/** What the check's query is shown as, under the chart's query, in the host's request log. */
const VARIANT = 'anomalies';

/** The skill's query for one measure, and what it groups by. */
type MeasurePlan = Exclude<DetectionPlan, { refused: string }>;

/** The most measures one detection checks: each adds to the check's query, and each flags by chance now and then. */
export const MAX_MEASURES = 5;

/** What the last check found in one measure. */
interface MeasureCheck {
  detection: Detection;
  /** The measure's values in the chart's rows, by period, as the rows carry them. */
  values: ReadonlyMap<string, string>;
  /** For the panel. */
  findings: Findings;
  /** For the Details view's modals: the check's rows (buckets named as the chart's rows name them), its query and its answer. */
  rows: SkillRow[];
  /** The measure's own query: its part of the one that ran, as a query of its own. */
  request: { aql: string };
  /** The answer of the query that ran, for every measure checked. */
  answer: BackendQueryResult;
  /** How many measures the query that ran checked: one is this measure's own query. */
  checkedTogether: number;
  grain: Grain;
  /** The date field the series is by, and what narrows the chart: a breakdown's query keeps it too. */
  time: string;
  scope: ChartScope;
}

/** A query's detection while it is on. */
interface Watch {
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
  /** Cancels the check's queries in flight. */
  controller?: AbortController;
  /** The `detect()` calls waiting for the check to answer. */
  waiting: { resolve: (summary: AnomalySummary) => void, reject: (error: DataAppError) => void }[];
}

/** The unusual buckets as the panel reads them: with a range, which every unusual bucket has. */
function reportedOf (detection: Detection, rows: readonly SkillRow[] = []): ReportedBucket[] {
  const index = new Map(rows.map((row, at) => [row.bucket, at]));
  return detection.unusual.map((bucket) => {
    const before = rows[(index.get(bucket.at) ?? 0) - 1];
    return {
    at: bucket.at,
    actual: bucket.actual!,
    expected: bucket.expected!,
    lower: bucket.lower!,
    upper: bucket.upper!,
    z: bucket.z!,
    rebound: !!bucket.rebound,
    // The bucket before, for the net change a breakdown splits.
    ...(before ? { previousAt: before.bucket, previous: before.actual } : {}),
    };
  });
}

/** One measure's detection, as the summary reads it: its column, what was found, and its values in the chart's rows. */
export interface MeasureDetection {
  measure: string;
  detection: Detection;
  values: ReadonlyMap<string, string>;
}

/**
 * What the app's controls show, over every measure checked: the count's words and the unusual
 * buckets. A bucket unusual in several measures counts once in the words, and is listed for each.
 */
export function summaryOf (checked: readonly MeasureDetection[]): AnomalySummary {
  const unusual = checked.flatMap(({ measure, detection, values }) => detection.unusual.map((bucket): UnusualBucket => ({
    measure,
    at: bucket.at,
    value: values.get(bucket.at) ?? String(bucket.actual),
    direction: bucket.direction!,
    swings: Math.abs(bucket.z!),
    rebound: !!bucket.rebound,
  })));
  // Earliest first; within a bucket, in the measures' order (the sort is stable).
  const time = (at: string) => periodTime(at) ?? 0;
  unusual.sort((a, b) => time(a.at) - time(b.at));
  const grain = checked.find(({ detection }) => detection.grain)?.detection.grain;
  // Nothing judged in any measure: too little history if any measure had too little, else series that never moved.
  const unjudged = checked.length > 0 && checked.every(({ detection }) => detection.unjudged)
    ? (checked.some(({ detection }) => detection.unjudged === 'history') ? 'history' : 'flat')
    : undefined;
  const sum = (kind: 'above' | 'below' | 'rebounds') => checked.reduce((total, { detection }) => total + detection.counts[kind], 0);
  return {
    measures: checked.map(({ measure }) => measure),
    ...(grain ? { grain } : {}),
    label: statusLabel(new Set(unusual.map((bucket) => bucket.at)).size, grain, unjudged),
    ...(unjudged ? { unjudged } : {}),
    unusual,
    counts: { above: sum('above'), below: sum('below'), rebounds: sum('rebounds') },
  };
}

/**
 * The annotations the chart draws for one measure: each unusual bucket marked, and with `band`, the
 * expected range as a band, over the buckets that were judged (not the opening ones, nor one still
 * in progress). On a chart of several measures, `label` names the measure in each mark's detail.
 */
export function annotationsFor (detection: Detection, period: string, measure: string, options: { band: boolean, label?: string }): AnnotationInput[] {
  const text = (value: number) => String(Number(value.toPrecision(12)));
  const annotations: AnnotationInput[] = [];
  const points = options.band
    ? detection.buckets
      .filter((bucket) => bucket.verdict !== 'not-assessed' && bucket.lower !== undefined && bucket.upper !== undefined)
      .map((bucket) => ({
        at: { [period]: bucket.at },
        lower: text(shownLower(bucket.lower!, detection.nonNegative)),
        upper: text(bucket.upper!),
      }))
    : [];
  if (points.length) {
    annotations.push({
      id: `expected:${measure}`, kind: 'series', anchor: { measure, points }, label: 'Expected range', severity: 'info',
    });
  }
  for (const bucket of reportedOf(detection)) {
    annotations.push({
      id: `unusual:${measure}:${bucket.at}`,
      kind: 'mark',
      anchor: { rows: [{ [period]: bucket.at }], measure },
      label: bucket.rebound ? 'Rebound' : 'Unusual',
      detail: options.label ? `${options.label} ${unusualDetail(bucket)}` : unusualDetail(bucket),
      severity: 'critical',
    });
  }
  return annotations;
}

/**
 * One measure's rows of the skill's query, by their columns' names, which end in `suffix` in a query
 * of several measures (`columnSuffix`); a number the query had none for is null.
 */
export function skillRows (answer: BackendQueryResult, suffix = ''): SkillRow[] {
  const at = (name: string) => answer.columns.findIndex((column) => column.name === name);
  const bucket = at('bucket');
  const [actual, expected, lower, upper, z, verdict] = ['actual', 'expected', 'lower_bound', 'upper_bound', 'z_score', 'verdict'].map((name) => at(`${name}${suffix}`));
  const num = (value: unknown) => {
    if (value === null || value === undefined || value === '') return null;
    const n = Number(value);
    return Number.isFinite(n) ? n : null;
  };
  return answer.values
    .filter((row) => row[bucket] !== null && row[bucket] !== undefined)
    .map((row) => ({
      bucket: String(row[bucket]),
      actual: num(row[actual]),
      expected: num(row[expected]),
      lower: num(row[lower]),
      upper: num(row[upper]),
      z: num(row[z]),
      verdict: String(row[verdict] ?? 'not assessed'),
    }));
}

export default function setup (kernel: FrameKernel): void {
  const doc = kernel.window.document;
  const realm = (doc.defaultView ?? kernel.window) as Window & typeof globalThis;
  const watched = new Map<Query, Watch>();
  const listeners = new Map<Query, Set<() => void>>();
  const { invalidRequest, DataAppError: AppError, isDataAppError } = kernel.errors;

  const warn = (what: string, err: unknown) => realm.console?.warn(`anfra: anomalies: ${what}:`, err);
  const appOf = (query: Query) => kernel.sdk.apps.find((candidate) => candidate.queries[query.name] === query);

  const notify = (query: Query) => listeners.get(query)?.forEach((listener) => {
    try { listener(); } catch (err) { warn('a listener failed', err); }
  });

  /** The panel's state per watched query and measure, and what redraws the panel. */
  const panels = new Map<Query, Map<string, PanelState>>();
  const panelListeners = new Map<Query, Set<() => void>>();
  const redrawPanel = (query: Query) => panelListeners.get(query)?.forEach((listener) => {
    try { listener(); } catch (err) { warn('the panel failed to draw', err); }
  });
  const panelOf = (query: Query, measure: string) => {
    const states = panels.get(query) ?? new Map<string, PanelState>();
    panels.set(query, states);
    let state = states.get(measure);
    if (!state) {
      state = panelState();
      states.set(measure, state);
    }
    return state;
  };

  /**
   * The measure the panel shows: the one the app last asked for, while it is still checked; else the first
   * with an unusual bucket; else the first.
   */
  const shownMeasureOf = (watch: Watch): string => {
    if (watch.shownMeasure !== undefined && watch.measures.includes(watch.shownMeasure)) return watch.shownMeasure;
    return watch.measures.find((measure) => (watch.checks.get(measure)?.findings.unusual.length ?? 0) > 0) ?? watch.measures[0];
  };

  /** The label the reader knows the chart by: its block's, or the query's name. */
  const titleOf = (app: App, query: Query) => markersFor(doc, 'query', app.index, query.name)
    .map((element) => element.closest('[data-anfra-label]')?.getAttribute('data-anfra-label'))
    .find((label) => !!label) ?? query.name;

  function fail (query: Query, watch: Watch, error: DataAppError): void {
    watch.status = 'failed';
    watch.error = error;
    watch.waiting.splice(0).forEach(({ reject }) => reject(error));
    notify(query);
  }

  /** Set the chart's annotations: every measure's unusual buckets, and the expected range of the measure the panel shows. */
  function annotate (query: Query, watch: Watch): void {
    const result = watch.checked;
    const period = timeSeriesOf(result)?.period.name;
    if (!result || !period || query.isRemoved) return;
    const shown = shownMeasureOf(watch);
    const several = watch.checks.size > 1;
    const annotations = [...watch.checks.entries()].flatMap(([measure, measureCheck]) => annotationsFor(measureCheck.detection, period, measure, {
      band: measure === shown, ...(several ? { label: measureCheck.findings.measureLabel } : {}),
    }));
    try {
      kernel.annotate(query, annotations, { result });
    } catch (err) {
      warn('the annotations were refused', err);
    }
  }

  /** What one measure's check found, in the chart's dates. */
  function measureCheckOf (app: App, query: Query, result: QueryResult, measure: ColumnMeta, answer: BackendQueryResult, plan: MeasurePlan, column: { index: number, count: number }): MeasureCheck {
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
    const detection = detectAnomalies(rows, { grain: plan.grain, now: Date.now(), inWindow: (time) => shown.has(time) });
    const { buckets } = detection;
    const last = buckets[buckets.length - 1];
    const assessedFrom = buckets.find((bucket) => bucket.verdict !== 'not-assessed');
    const flatValue = detection.unjudged === 'flat' ? buckets.find((bucket) => bucket.actual !== null)?.actual : undefined;
    const findings: Findings = {
      app: app.index,
      query: query.name,
      title: titleOf(app, query),
      measure: measure.name,
      measureLabel: measure.label || measure.name,
      dataset: plan.scope.dataset,
      timeField: plan.time,
      grain: detection.grain,
      from: buckets[0]?.at ?? '',
      to: last?.at ?? '',
      k: detection.k,
      assessed: detection.counts.assessed,
      notAssessed: buckets.length - detection.counts.assessed,
      ...(buckets[0]?.reason === 'history' && assessedFrom ? { assessedFrom: assessedFrom.at } : {}),
      ...(last?.reason === 'in-progress' ? { inProgress: last.at } : {}),
      nonNegative: detection.nonNegative,
      unusual: reportedOf(detection, rows),
      missing: detection.gaps.count,
      ...(detection.gaps.first ? { firstMissing: detection.gaps.first } : {}),
      ...(detection.seasonal ? { seasonal: detection.seasonal } : {}),
      ...(detection.widenedBy ? { widenedBy: detection.widenedBy } : {}),
      ...(detection.unjudged ? { unjudged: detection.unjudged } : {}),
      ...(flatValue !== undefined && flatValue !== null ? { flatValue } : {}),
    };
    return {
      detection, values, findings, rows, request: plan.request, answer, checkedTogether: column.count, grain: plan.grain, time: plan.time, scope: plan.scope,
    };
  }

  /** What the check's query found, in the chart's dates: annotate the chart, tell the panel and the app. */
  function finish (app: App, query: Query, watch: Watch, result: QueryResult, plans: readonly { measure: ColumnMeta, plan: MeasurePlan }[], answer: BackendQueryResult): void {
    watch.checks = new Map(plans.map(({ measure, plan }, index) => [
      measure.name, measureCheckOf(app, query, result, measure, answer, plan, { index, count: plans.length }),
    ]));
    watch.summary = summaryOf(plans.map(({ measure }) => ({ measure: measure.name, ...watch.checks.get(measure.name)! })));
    // The bucket open in the panel, as the new check finds it; none when it's no longer unusual.
    const { selected } = watch;
    const still = selected && watch.summary.unusual.find((bucket) => bucket.measure === selected.measure && bucket.at === selected.at);
    if (still) watch.selected = still;
    else delete watch.selected;
    watch.status = 'ready';
    delete watch.error;
    annotate(query, watch);
    // A panel on a measure no longer checked (detect() was asked for others) closes.
    if (shown?.query === query && !watch.checks.has(shown.measure)) shown.close();
    redrawPanel(query);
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
      stop(app, query);
      return;
    }
    watch.checked = result;
    watch.controller?.abort();
    const controller = new AbortController();
    watch.controller = controller;
    const times = result.rows.map((row) => periodTime(String(row[series.period.name] ?? ''))).filter((time): time is number => time !== undefined);
    const rowsGrain = grainOf(times.sort((a, b) => a - b));
    const chart = kernel.queryRequest(query);
    const plans: { measure: ColumnMeta, plan: MeasurePlan }[] = [];
    for (const measure of measures as ColumnMeta[]) {
      const plan = detectionPlan(chart, series.period, measure, rowsGrain);
      if ('refused' in plan) {
        fail(query, watch, invalidRequest(`Query '${query.name}' can't be checked for anomalies. ${plan.refused}`, query.name));
        return;
      }
      plans.push({ measure, plan });
    }
    watch.status = 'checking';
    notify(query);
    const stamp = { app: app.index, query: query.name, variant: VARIANT };
    const current = () => !controller.signal.aborted && watched.get(query) === watch && watch.checked === result;
    const request = combinedDetectionRequest(plans.map(({ plan }) => plan));
    kernel.call<BackendQueryResult>('core.submitQuery', request, controller.signal, stamp).then(
      (answer) => {
        if (current()) finish(app, query, watch, result, plans, answer);
      },
      (err: unknown) => {
        if (!current()) return;
        fail(query, watch, isDataAppError(err) ? err : new AppError({ code: 'call_failed', scope: 'server', message: 'The anomaly check failed.', entity: query.name }));
      },
    );
  }

  /** Turn detection off for the query: its annotations go, and the panel showing it closes. */
  function stop (app: App, query: Query): void {
    const watch = watched.get(query);
    if (!watch) return;
    watched.delete(query);
    if (shown?.query === query) shown.close();
    panels.get(query)?.forEach((state) => state.breakdown?.controller.abort());
    panels.delete(query);
    watch.controller?.abort();
    watch.waiting.splice(0).forEach(({ reject }) => reject(new AppError({
      code: 'cancelled', scope: 'client', message: `Anomaly detection on query '${query.name}' was turned off before its check finished.`, entity: query.name,
    })));
    const { result } = query;
    if (result && !query.isRemoved) {
      try { kernel.annotate(query, [], { result }); } catch { /* the result went with the query */ }
    }
    notify(query);
  }

  /** Each new result of a watched query is checked again; a removed query stops. */
  function update (app: App): void {
    for (const [query, watch] of watched) {
      if (watch.app !== app) continue;
      if (query.isRemoved) stop(app, query);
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

  kernel.provideOnQuery((query: Query): QueryAnomalies => ({
    get available () {
      return timeSeriesOf(query.result) !== undefined;
    },
    get measures () {
      return timeSeriesOf(query.result)?.measures.map((column) => column.name) ?? [];
    },
    get status () {
      return watched.get(query)?.status ?? 'off';
    },
    get summary () {
      return watched.get(query)?.summary;
    },
    get error () {
      return watched.get(query)?.error;
    },
    get selected () {
      return watched.get(query)?.selected;
    },
    detect (options = {}) {
      const app = appOf(query);
      if (!app) return Promise.reject(invalidRequest(`Query '${query.name}' belongs to no app.`, query.name));
      const series = timeSeriesOf(query.result);
      if (!series) {
        return Promise.reject(invalidRequest(query.result
          ? `Query '${query.name}' isn't one series over time, so it can't be checked for anomalies. It needs one date dimension and at least one number measure.`
          : `Query '${query.name}' has no result yet. Call detect() once it has run.`, query.name));
      }
      const measures = measuresToCheck(query, series.measures.map((column) => column.name), options.measures);
      if (isDataAppError(measures)) return Promise.reject(measures);
      const current = watched.get(query);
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
      watched.set(query, watch);
      const answered = new Promise<AnomalySummary>((resolve, reject) => { watch.waiting.push({ resolve, reject }); });
      check(app, query, watch);
      return answered;
    },
    clear () {
      const app = appOf(query);
      if (app) stop(app, query);
    },
    showDetails (options = {}) {
      const app = appOf(query);
      const watch = watched.get(query);
      if (!app || !watch) return Promise.resolve(false);
      const at = options.at === undefined ? null : String(options.at);
      const measure = options.measure !== undefined ? String(options.measure)
        : at !== null ? watch.summary?.unusual.find((bucket) => bucket.at === at)?.measure : undefined;
      if (measure !== undefined) {
        if (!watch.checks.has(measure)) return Promise.resolve(false);
        showMeasure(query, watch, measure);
      }
      return openPanel(app, query, at);
    },
    subscribe (listener) {
      const set = listeners.get(query) ?? new Set();
      set.add(listener);
      listeners.set(query, set);
      return () => { set.delete(listener); };
    },
  }));

  /** Show `measure` in the panel when it next opens, and its expected range on the chart now. */
  function showMeasure (query: Query, watch: Watch, measure: string): void {
    const changed = shownMeasureOf(watch) !== measure;
    watch.shownMeasure = measure;
    if (changed) annotate(query, watch);
  }

  /** The last check of one measure, for the panel's modals; refused when it has none. */
  const checkOf = (query: Query, measure: string) => {
    const measureCheck = watched.get(query)?.checks.get(measure);
    if (!measureCheck) throw invalidRequest(`Query '${query.name}' has no anomaly check of '${measure}' to show.`, query.name);
    return measureCheck;
  };

  /** The panel's open bucket, for the app to draw highlighted: an unusual bucket of a measure, or null for none. */
  function highlight (query: Query, open: { measure: string, at: string } | null): void {
    const watch = watched.get(query);
    if (!watch) return;
    const next = open ? watch.summary?.unusual.find((bucket) => bucket.measure === open.measure && bucket.at === open.at) : undefined;
    if (next === watch.selected) return;
    if (next === undefined) delete watch.selected;
    else watch.selected = next;
    notify(query);
  }

  /**
   * The panel on screen: its query, the measure it shows, and how to close it. `replacing`: one of
   * its modals, or the panel of another measure, is opening in its place.
   */
  let shown: { query: Query, measure: string, close: () => void, replacing: boolean } | undefined;
  /** Counts what the plugin opens, so a modal closing reopens the panel only when nothing of the plugin's opened since. */
  let opens = 0;
  /**
   * Where the panel opens, as Ask AI's card does (anfra-host-example): beside the chart's block, or
   * the chart itself when it is in none, following it as the page scrolls. The frame's top right
   * corner when the page doesn't mark the query.
   */
  function anchorOf (app: App, query: Query): PopoverInput['anchor'] {
    const structure = kernel.structure();
    const find = (nodes: readonly StructureNode[], ancestors: StructureNode[]): { node: StructureNode, ancestors: StructureNode[] } | undefined => {
      for (const node of nodes) {
        if (node.kind === 'query' && node.app === app.index && node.name === query.name && node.problems.length === 0) return { node, ancestors };
        const found = find(node.children, [...ancestors, node]);
        if (found) return found;
      }
      return undefined;
    };
    const found = find(structure.nodes, []);
    if (!found) return { x: realm.innerWidth - 8, y: 8 };
    const blockAt = found.ancestors.map((node) => node.kind).lastIndexOf('block');
    const node = blockAt >= 0 ? found.ancestors[blockAt] : found.node;
    const ancestors = blockAt >= 0 ? found.ancestors.slice(0, blockAt) : found.ancestors;
    const { x, y, width, height } = structure.elements.get(node.key)!.getBoundingClientRect();
    return {
      kind: 'node', node: { ...node, children: [] }, ancestors: ancestors.map((ancestor) => ({ ...ancestor, children: [] })), rect: { x, y, width, height },
    };
  }

  /**
   * Open the panel on the query's shown measure: at `at`, an unusual bucket's period; at its list for
   * null; as it was for `keep`. Already open on the measure, it shows the bucket asked for; open on
   * another measure of the query, it opens again on this one. Whether it opened.
   */
  async function openPanel (app: App, query: Query, at: string | null | 'keep'): Promise<boolean> {
    const watch = watched.get(query);
    if (!watch?.checks.size) return false;
    const measure = shownMeasureOf(watch);
    const state = panelOf(query, measure);
    if (at !== 'keep') state.selected = at ?? undefined;
    if (shown?.query === query && shown.measure === measure) {
      redrawPanel(query);
      return true;
    }
    if (shown?.query === query) {
      shown.replacing = true;
      shown.close();
    }
    const body = await kernel.body<Body>();
    if (!watched.get(query)?.checks.has(measure)) return false;
    opens += 1;
    const entry = {
      query, measure, close: () => {}, replacing: false,
    };
    shown = entry;
    const opened = await kernel.popover({
      about: { app: app.index, query: query.name },
      anchor: anchorOf(app, query),
      closeButton: false,
      mount: (root) => body.panel(root, inputOf(app, query, measure, entry)),
      onClose: () => {
        if (shown === entry) shown = undefined;
        // The reader closed it, not one of its modals: the chart has no bucket open.
        if (!entry.replacing) highlight(query, null);
      },
    });
    entry.close = opened.close;
    if (shown !== entry) opened.close();
    return true;
  }

  /** Open one of the panel's modals in its place, and the panel again, as it was, once the modal closes. */
  async function overPanel (app: App, query: Query, open: (reopen: () => void) => Promise<unknown>): Promise<void> {
    if (shown?.query === query) shown.replacing = true;
    opens += 1;
    const mine = opens;
    await open(() => {
      if (opens === mine && watched.has(query)) openPanel(app, query, 'keep').catch((err: unknown) => warn('the panel did not open again', err));
    });
  }

  /** "Details": how the bucket was flagged, with its own numbers. */
  async function explainBucket (app: App, query: Query, measure: string, at: string): Promise<void> {
    const last = checkOf(query, measure);
    const explanation = explain(last.rows, at, {
      grain: last.grain, measureLabel: last.findings.measureLabel, k: last.detection.k, nonNegative: last.detection.nonNegative,
    });
    if (!explanation) throw invalidRequest(`The check of query '${query.name}' has no judgement for ${at} to explain.`, query.name);
    const body = await kernel.body<Body>();
    await overPanel(app, query, (reopen) => kernel.modal({
      title: `How this ${last.grain} was flagged`, size: 'lg', about: { app: app.index, query: query.name }, mount: (root) => body.explainView(root, explanation), onClose: reopen,
    }));
  }

  /** "Query & data": the check's rows, its AQL and its SQL. */
  async function showQueryData (app: App, query: Query, measure: string, at: string): Promise<void> {
    const last = checkOf(query, measure);
    const { measureLabel } = last.findings;
    const grainName = `${last.grain[0].toUpperCase()}${last.grain.slice(1)}`;
    const body = await kernel.body<Body>();
    await overPanel(app, query, (reopen) => kernel.modal({
      title: 'Query & data',
      size: 'lg',
      about: { app: app.index, query: query.name },
      onClose: reopen,
      mount: (root) => body.queryView(root, {
        measureLabel,
        at,
        columns: [
          { name: 'bucket', label: grainName }, { name: 'actual', label: measureLabel }, { name: 'expected', label: 'Expected' },
          { name: 'lower_bound', label: 'Lower bound' }, { name: 'upper_bound', label: 'Upper bound' }, { name: 'z_score', label: 'Usual swings off' },
          { name: 'verdict', label: 'Verdict' },
        ],
        rows: last.rows.map((row) => [row.bucket, row.actual, row.expected, row.lower, row.upper, row.z, row.verdict]),
        // The measure's own query: with others, its part of the one that ran, which the SQL is of.
        aql: last.checkedTogether > 1 ? last.request.aql : last.answer.debug?.executedAql ?? last.request.aql,
        ...(last.answer.debug?.executedSql ? { sql: last.answer.debug.executedSql } : {}),
        label: (bucket) => periodLabel(bucket, last.grain),
        ran: ranLine(last.answer, last.rows.length, last.checkedTogether),
      }),
    }));
  }

  /** The bucket before `at` in the check's series, as the chart names it; refused when `at` is its first. */
  const previousOf = (last: MeasureCheck, at: string, name: string) => {
    const index = last.rows.findIndex((row) => row.bucket === at);
    const previous = index > 0 ? last.rows[index - 1] : undefined;
    if (!previous) throw invalidRequest(`The check of query '${name}' has no ${last.grain} before ${at} to compare it with.`, name);
    return previous.bucket;
  };

  /** One field of a breakdown: the measure in the bucket and the one before, by the field's values. */
  async function compare (app: App, query: Query, measure: string, at: string, field: string, signal: AbortSignal): Promise<Comparison> {
    const last = checkOf(query, measure);
    const catalog = fieldCatalog(kernel.sdk.datasets[last.scope.dataset], { time: last.time, input: last.scope.input });
    const found = findField(catalog, field);
    if (!found) throw invalidRequest(`Query '${query.name}' can't be broken down by ${JSON.stringify(field)}: name one of its dataset's text fields, as model.field.`, query.name);
    const previousAt = previousOf(last, at, query.name);
    // A field the chart holds to one value (its filters changed since it was picked) has nothing to split.
    if (found.fixed) {
      return {
        field: found.id, label: found.label, previousAt, at, segments: [], fixed: found.fixed,
      };
    }
    const from = periodTime(previousAt);
    const start = periodTime(at);
    if (from === undefined || start === undefined) throw invalidRequest(`The check of query '${query.name}' names its ${last.grain}s in a way the breakdown can't read: ${at}.`, query.name);
    const answer = await kernel.call<BackendQueryResult>('core.submitQuery', comparisonRequest(last.scope, {
      time: last.time, grain: last.grain, field: found.id, from, to: bucketEnd(start, last.grain),
    }), signal, { app: app.index, query: query.name, variant: VARIANT });
    return comparisonOf(answer, {
      field: found.id, label: found.label, previousAt, at,
    });
  }

  /** Break the measure's bucket down by each field, one query each, into the panel's state. */
  function run (app: App, query: Query, measure: string, at: string, fields: string[]): void {
    const findings = watched.get(query)?.checks.get(measure)?.findings;
    if (!findings) return;
    const state = panelOf(query, measure);
    state.breakdown?.controller.abort();
    const controller = new AbortController();
    const breakdown: Breakdown = {
      findings, at, fields, page: 0, results: new Map(fields.map((field) => [field, { status: 'loading' }])), controller,
    };
    state.breakdown = breakdown;
    state.expanded.clear();
    redrawPanel(query);
    for (const field of fields) {
      compare(app, query, measure, at, field, controller.signal).then(
        (comparison) => { breakdown.results.set(field, { status: 'ready', comparison }); },
        (err: unknown) => {
          const message = err instanceof Error && err.message ? err.message : 'The comparison failed.';
          breakdown.results.set(field, { status: 'failed', message: `Couldn't compare by this field. ${message}` });
        },
      ).finally(() => {
        if (!controller.signal.aborted) redrawPanel(query);
      });
    }
  }

  /** The reader's last picks for the dataset, which the host keeps; none when it can't say. */
  const picksOf = (dataset: string, fields?: string[]) => kernel.call<unknown>('anomalies.picks', { dataset, ...(fields ? { fields } : {}) })
    .then((answer) => (Array.isArray(answer) ? answer.filter((id): id is string => typeof id === 'string') : []), () => []);

  /** "Break down": pick the fields in a modal, ticked as last time, then break the bucket down by them. */
  async function breakDown (app: App, query: Query, measure: string, at: string): Promise<void> {
    const last = checkOf(query, measure);
    const { dataset } = last.scope;
    const catalog = fieldCatalog(kernel.sdk.datasets[dataset], { time: last.time, input: last.scope.input });
    const [body, picked] = await Promise.all([kernel.body<Body>(), picksOf(dataset)]);
    let modal: { close: () => void } | undefined;
    let answered = false;
    const done = (fields: string[] | null) => {
      if (answered) return;
      answered = true;
      if (fields && fields.length > 0) {
        picksOf(dataset, fields).catch(() => {});
        run(app, query, measure, at, fields);
      }
      modal?.close();
    };
    await overPanel(app, query, async (reopen) => {
      modal = await kernel.modal({
        title: 'Choose fields to break down by',
        size: 'md',
        about: { app: app.index, query: query.name },
        mount: (root) => body.fieldPicker(root, {
          catalog,
          picked: picked.filter((id) => !!findField(catalog, id) && !findField(catalog, id)!.fixed),
          done,
        }),
        onClose: () => {
          done(null);
          reopen();
        },
      });
      if (answered) modal.close();
    });
  }

  /** What the panel is given for one measure of the query: its findings and state, and these actions on them. */
  function inputOf (app: App, query: Query, measure: string, entry: { close: () => void }): PanelInput {
    const failed = (what: string) => (err: unknown) => warn(`${what} failed`, err);
    return {
      findings: () => watched.get(query)?.checks.get(measure)?.findings,
      app: () => {
        try { return app.toInspectJSON(); } catch { return undefined; }
      },
      state: panelOf(query, measure),
      subscribe: (listener) => {
        const set = panelListeners.get(query) ?? new Set();
        set.add(listener);
        panelListeners.set(query, set);
        return () => { set.delete(listener); };
      },
      highlight: (at) => highlight(query, at === null ? null : { measure, at }),
      explain: (at) => { explainBucket(app, query, measure, at).catch(failed('Details')); },
      queryData: (at) => { showQueryData(app, query, measure, at).catch(failed('Query & data')); },
      breakDown: (at) => { breakDown(app, query, measure, at).catch(failed('Break down')); },
      run: (at, fields) => run(app, query, measure, at, fields),
      close: () => entry.close(),
    };
  }

  kernel.onApp((app) => {
    app.subscribe(() => update(app));
    app.onRemoved(() => update(app));
  });
}
