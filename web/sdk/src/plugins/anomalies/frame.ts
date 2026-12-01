/**
 * `anomalies`' frame half: `query.anomalies`, for a query whose result is one series over time (a
 * line, column, bar, area or combination chart). The app draws its own controls, as it does a
 * download button for `query.export()`: `available` says whether to offer Detect anomalies,
 * `detect()` turns detection on, `status` and `summary` are what its controls show, `showDetails()`
 * opens the panel's Anomalies tab, and `clear()` turns detection off.
 *
 * While on, each result of the query is checked with the detect-anomaly skill's query
 * (./request.ts), sent as a variant of the query through `core.submitQuery`: the measure over the
 * whole series, with the chart's filters but not its date range. What it finds in the chart's dates
 * (./detect.ts) becomes annotations the chart draws, a `mark` on each unusual bucket and a `series`
 * band for the expected range, and a report for the panel.
 */
import type { FrameKernel } from '../../app/kernel';
import type { App } from '../../app/app';
import type { Query } from '../../app/query';
import type {
  AnnotationInput, AnomalyStatus, AnomalySummary, BackendQueryResult, QueryAnomalies, QueryResult,
} from '../../common/types';
import type { DataAppError } from '../../common/errors';
import { markersFor } from '../../app/structure';
import {
  bucketEnd, detectAnomalies, grainOf, periodTime, shownLower, type Detection, type Grain, type SkillRow,
} from './detect';
import {
  periodLabel, statusLabel, unusualDetail, type Findings, type Report, type ReportedBucket,
} from './findings';
import { comparisonRequest, detectionPlan, type ChartScope } from './request';
import { timeSeriesOf } from './series';
import { explain } from './explain';
import type { QueryData, FieldPickerInput } from './body';
import {
  comparisonOf, fieldCatalog, findField, type Comparison,
} from './breakdown';

/** What the frame body draws: the Details view's two modals. */
interface Body {
  explainView: (root: ShadowRoot, explanation: NonNullable<ReturnType<typeof explain>>) => void;
  queryView: (root: ShadowRoot, data: QueryData) => void;
  fieldPicker: (root: ShadowRoot, input: FieldPickerInput) => void;
}

/** When a check ran, its rows and how long it took, as the Query & data modal says it: "Ran at 4:48 PM · 104 rows · 0.1 s". */
function ranLine (answer: BackendQueryResult, rows: number): string {
  const { debug } = answer;
  const parts = [];
  if (debug?.executedAt) parts.push(`Ran at ${new Date(debug.executedAt).toLocaleTimeString('en-US', { hour: 'numeric', minute: '2-digit' })}`);
  parts.push(`${rows} ${rows === 1 ? 'row' : 'rows'}`);
  if (debug?.timings) parts.push(`${(debug.timings.endMs / 1000).toFixed(1)} s`);
  if (debug?.fromCache) parts.push('from cache');
  return parts.join(' · ');
}

/** The panel's tab `showDetails()` opens. */
export const DETAILS_TAB = 'anomalies.details';

/** What the check's query is shown as, under the chart's query, in the host's request log. */
const VARIANT = 'anomalies';

/** A query's detection while it is on. */
interface Watch {
  app: App;
  measure: string;
  status: AnomalyStatus;
  /** The result being checked, or last checked. */
  checked?: QueryResult;
  summary?: AnomalySummary;
  error?: DataAppError;
  /** The unusual bucket open in the panel, which the app draws highlighted. */
  selected?: string;
  /** Cancels the check's query in flight. */
  controller?: AbortController;
  /** The `detect()` calls waiting for the check to answer. */
  waiting: { resolve: (summary: AnomalySummary) => void, reject: (error: DataAppError) => void }[];
  /** The last check's answer, for the Details view's modals: its rows (buckets named as the chart's rows name them), its query and what it found. */
  last?: {
    rows: SkillRow[],
    request: { aql: string },
    answer: BackendQueryResult,
    grain: Grain,
    k: number,
    nonNegative: boolean,
    measureLabel: string,
    /** The date field the series is by, and what narrows the chart: a breakdown's query keeps it too. */
    time: string,
    scope: ChartScope,
  };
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

/** What the app's controls show: the count's words and the unusual buckets. */
export function summaryOf (detection: Detection, measure: string, values: ReadonlyMap<string, string>): AnomalySummary {
  return {
    measure,
    grain: detection.grain,
    label: statusLabel(detection.unusual.length, detection.grain, detection.unjudged),
    ...(detection.unjudged ? { unjudged: detection.unjudged } : {}),
    unusual: detection.unusual.map((bucket) => ({
      at: bucket.at,
      value: values.get(bucket.at) ?? String(bucket.actual),
      direction: bucket.direction!,
      swings: Math.abs(bucket.z!),
      rebound: !!bucket.rebound,
    })),
    counts: { above: detection.counts.above, below: detection.counts.below, rebounds: detection.counts.rebounds },
  };
}

/**
 * The annotations the chart draws: the expected range as a band, over the buckets that were judged
 * (not the opening ones, nor one still in progress), and each unusual bucket marked.
 */
export function annotationsFor (detection: Detection, period: string, measure: string, grain: Grain | undefined): AnnotationInput[] {
  const text = (value: number) => String(Number(value.toPrecision(12)));
  const points = detection.buckets
    .filter((bucket) => bucket.verdict !== 'not-assessed' && bucket.lower !== undefined && bucket.upper !== undefined)
    .map((bucket) => ({
      at: { [period]: bucket.at },
      lower: text(shownLower(bucket.lower!, detection.nonNegative)),
      upper: text(bucket.upper!),
    }));
  const annotations: AnnotationInput[] = [];
  if (points.length) {
    annotations.push({
      id: 'expected', kind: 'series', anchor: { measure, points }, label: 'Expected range', severity: 'info',
    });
  }
  for (const bucket of reportedOf(detection)) {
    annotations.push({
      id: `unusual:${bucket.at}`,
      kind: 'mark',
      anchor: { rows: [{ [period]: bucket.at }], measure },
      label: bucket.rebound ? 'Rebound' : 'Unusual',
      detail: unusualDetail(bucket),
      severity: 'critical',
    });
  }
  return annotations;
}

/** The skill's query's rows, by their columns' names; a number the query had none for is null. */
export function skillRows (answer: BackendQueryResult): SkillRow[] {
  const at = (name: string) => answer.columns.findIndex((column) => column.name === name);
  const [bucket, actual, expected, lower, upper, z, verdict] = ['bucket', 'actual', 'expected', 'lower_bound', 'upper_bound', 'z_score', 'verdict'].map(at);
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

  const report = (app: App, query: Query, findings: Findings | null, cleared = false) => {
    const request: Report = { app: app.index, query: query.name, findings, ...(cleared ? { cleared } : {}) };
    kernel.call('anomalies.report', request, undefined, { app: app.index, query: query.name }).catch((err: unknown) => warn('the panel was not told', err));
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

  /** What the check's query found, in the chart's dates: annotate the chart, tell the panel and the app. */
  function finish (app: App, query: Query, watch: Watch, result: QueryResult, answer: BackendQueryResult, plan: { time: string, grain: Grain, request: { aql: string }, scope: ChartScope }): void {
    const series = timeSeriesOf(result)!;
    const measure = series.measures.find((column) => column.name === watch.measure)!;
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
    const rows = skillRows(answer).map((row) => {
      const time = periodTime(row.bucket);
      return time !== undefined && shown.has(time) ? { ...row, bucket: shown.get(time)! } : row;
    });
    const detection = detectAnomalies(rows, { grain: plan.grain, now: Date.now(), inWindow: (time) => shown.has(time) });
    watch.last = {
      rows,
      request: plan.request,
      answer,
      grain: plan.grain,
      k: detection.k,
      nonNegative: detection.nonNegative,
      measureLabel: measure.label || measure.name,
      time: plan.time,
      scope: plan.scope,
    };
    try {
      kernel.annotate(query, annotationsFor(detection, series.period.name, measure.name, detection.grain), { result });
    } catch (err) {
      warn('the annotations were refused', err);
    }
    watch.summary = summaryOf(detection, measure.name, values);
    // A bucket the new check doesn't find unusual is no longer open in the panel.
    if (watch.selected !== undefined && !watch.summary.unusual.some((bucket) => bucket.at === watch.selected)) delete watch.selected;
    watch.status = 'ready';
    delete watch.error;
    const { buckets } = detection;
    const last = buckets[buckets.length - 1];
    const assessedFrom = buckets.find((bucket) => bucket.verdict !== 'not-assessed');
    const flatValue = detection.unjudged === 'flat' ? buckets.find((bucket) => bucket.actual !== null)?.actual : undefined;
    report(app, query, {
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
    });
    watch.waiting.splice(0).forEach(({ resolve }) => resolve(watch.summary!));
    notify(query);
  }

  /** Check the query's current result with the skill's query, unless it is checked already. Turns detection off when the result can't be checked. */
  function check (app: App, query: Query, watch: Watch): void {
    const { result } = query;
    if (!result || watch.checked === result) return;
    const series = timeSeriesOf(result);
    const measure = series?.measures.find((column) => column.name === watch.measure);
    if (!series || !measure) {
      stop(app, query);
      return;
    }
    watch.checked = result;
    watch.controller?.abort();
    const controller = new AbortController();
    watch.controller = controller;
    const times = result.rows.map((row) => periodTime(String(row[series.period.name] ?? ''))).filter((time): time is number => time !== undefined);
    const plan = detectionPlan(kernel.queryRequest(query), series.period, measure, grainOf(times.sort((a, b) => a - b)));
    if ('refused' in plan) {
      fail(query, watch, invalidRequest(`Query '${query.name}' can't be checked for anomalies. ${plan.refused}`, query.name));
      return;
    }
    watch.status = 'checking';
    notify(query);
    const stamp = { app: app.index, query: query.name, variant: VARIANT };
    kernel.call<BackendQueryResult>('core.submitQuery', plan.request, controller.signal, stamp).then(
      (answer) => {
        if (controller.signal.aborted || watched.get(query) !== watch || watch.checked !== result) return;
        finish(app, query, watch, result, answer, plan);
      },
      (err: unknown) => {
        if (controller.signal.aborted || watched.get(query) !== watch || watch.checked !== result) return;
        fail(query, watch, isDataAppError(err) ? err : new AppError({ code: 'call_failed', scope: 'server', message: 'The anomaly check failed.', entity: query.name }));
      },
    );
  }

  /** Turn detection off for the query. `cleared`: the reader asked, so the panel showing it closes. */
  function stop (app: App, query: Query, cleared = false): void {
    const watch = watched.get(query);
    if (!watch) return;
    watched.delete(query);
    watch.controller?.abort();
    watch.waiting.splice(0).forEach(({ reject }) => reject(new AppError({
      code: 'cancelled', scope: 'client', message: `Anomaly detection on query '${query.name}' was turned off before its check finished.`, entity: query.name,
    })));
    const { result } = query;
    if (result && !query.isRemoved) {
      try { kernel.annotate(query, [], { result }); } catch { /* the result went with the query */ }
    }
    report(app, query, null, cleared);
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
      const names = series.measures.map((column) => column.name);
      const measure = options.measure ?? (names.length === 1 ? names[0] : undefined);
      if (measure === undefined) {
        return Promise.reject(invalidRequest(`Query '${query.name}' has ${names.length} measures. Name the one to check: detect({ measure: '${names[0]}' }). Its measures are ${names.join(', ')}.`, query.name));
      }
      if (!names.includes(measure)) {
        return Promise.reject(invalidRequest(`Query '${query.name}' has no number measure '${measure}'. Its measures are ${names.join(', ')}.`, query.name));
      }
      const current = watched.get(query);
      if (current?.measure === measure && current.status === 'ready' && current.checked === query.result) return Promise.resolve(current.summary!);
      if (current?.measure === measure && current.status === 'checking') {
        return new Promise((resolve, reject) => { current.waiting.push({ resolve, reject }); });
      }
      // A new measure, a retry after a failure, or the first check: start afresh, keeping the last summary on screen.
      current?.controller?.abort();
      const watch: Watch = {
        app, measure, status: 'off', waiting: [], ...(current?.measure === measure && current.summary ? { summary: current.summary } : {}),
      };
      watched.set(query, watch);
      const answered = new Promise<AnomalySummary>((resolve, reject) => { watch.waiting.push({ resolve, reject }); });
      check(app, query, watch);
      return answered;
    },
    clear () {
      const app = appOf(query);
      if (app) stop(app, query, true);
    },
    showDetails (options = {}) {
      const app = appOf(query);
      if (app && options.at !== undefined) kernel.emit('select', { app: app.index, query: query.name, at: String(options.at) });
      return query.inspect({ tab: DETAILS_TAB });
    },
    subscribe (listener) {
      const set = listeners.get(query) ?? new Set();
      set.add(listener);
      listeners.set(query, set);
      return () => { set.delete(listener); };
    },
  }));

  /** The watched query a call from the panel names, with its last check; refused when it has none. */
  const lastCheck = (request: unknown) => {
    const { app: index, query: name, at } = (request ?? {}) as { app?: unknown, query?: unknown, at?: unknown };
    if (!Number.isInteger(index) || typeof name !== 'string' || typeof at !== 'string') {
      throw invalidRequest('The panel asked about a bucket without its app, query and period: { app, query, at }.');
    }
    const query = kernel.sdk.apps[index as number]?.queries[name];
    const last = query && watched.get(query)?.last;
    if (!query || !last) throw invalidRequest(`Query '${name}' has no anomaly check to show.`, name);
    return {
      app: index as number, query, at, last,
    };
  };

  // The panel's open bucket, for the app to draw highlighted: an unusual bucket's period, or null
  // when the panel shows none of this chart's (back to the list, closed, another chart). Answers
  // whether the highlight changed.
  kernel.handle('highlight', (request) => {
    const { app: index, query: name, at } = (request ?? {}) as { app?: unknown, query?: unknown, at?: unknown };
    if (!Number.isInteger(index) || typeof name !== 'string' || (at !== null && typeof at !== 'string')) {
      throw invalidRequest('The panel asked to highlight a bucket without its app, query and period (or null): { app, query, at }.');
    }
    const query = kernel.sdk.apps[index as number]?.queries[name];
    const watch = query && watched.get(query);
    if (!query || !watch) return false;
    const next = at !== null && watch.summary?.unusual.some((bucket) => bucket.at === at) ? at : undefined;
    if (next === watch.selected) return false;
    if (next === undefined) delete watch.selected;
    else watch.selected = next;
    notify(query);
    return true;
  });

  // The Details view's "Details": how the bucket was flagged, with its own numbers.
  kernel.handle('explain', async (request) => {
    const { app, query, at, last } = lastCheck(request);
    const explanation = explain(last.rows, at, {
      grain: last.grain, measureLabel: last.measureLabel, k: last.k, nonNegative: last.nonNegative,
    });
    if (!explanation) throw invalidRequest(`The check of query '${query.name}' has no judgement for ${at} to explain.`, query.name);
    const body = await kernel.body<Body>();
    await kernel.modal({
      title: `How this ${last.grain} was flagged`, size: 'lg', about: { app, query: query.name }, mount: (root) => body.explainView(root, explanation),
    });
    return null;
  });

  // The Details view's "Query & data": the check's rows, its AQL and its SQL.
  kernel.handle('queryData', async (request) => {
    const { app, query, at, last } = lastCheck(request);
    const grainName = `${last.grain[0].toUpperCase()}${last.grain.slice(1)}`;
    const body = await kernel.body<Body>();
    await kernel.modal({
      title: 'Query & data',
      size: 'lg',
      about: { app, query: query.name },
      mount: (root) => body.queryView(root, {
        measureLabel: last.measureLabel,
        at,
        columns: [
          { name: 'bucket', label: grainName }, { name: 'actual', label: last.measureLabel }, { name: 'expected', label: 'Expected' },
          { name: 'lower_bound', label: 'Lower bound' }, { name: 'upper_bound', label: 'Upper bound' }, { name: 'z_score', label: 'Usual swings off' },
          { name: 'verdict', label: 'Verdict' },
        ],
        rows: last.rows.map((row) => [row.bucket, row.actual, row.expected, row.lower, row.upper, row.z, row.verdict]),
        aql: last.answer.debug?.executedAql ?? last.request.aql,
        ...(last.answer.debug?.executedSql ? { sql: last.answer.debug.executedSql } : {}),
        label: (bucket) => periodLabel(bucket, last.grain),
        ran: ranLine(last.answer, last.rows.length),
      }),
    });
    return null;
  });

  /** The bucket before `at` in the check's series, as the chart names it; refused when `at` is its first. */
  const previousOf = (last: NonNullable<Watch['last']>, at: string, name: string) => {
    const index = last.rows.findIndex((row) => row.bucket === at);
    const previous = index > 0 ? last.rows[index - 1] : undefined;
    if (!previous) throw invalidRequest(`The check of query '${name}' has no ${last.grain} before ${at} to compare it with.`, name);
    return previous.bucket;
  };

  // "Break down": the fields to break the change down by, picked in a modal. Answers the picks, in
  // the order they were ticked, or null when the reader cancels.
  kernel.handle('pickFields', async (request) => {
    const { app, query, last } = lastCheck(request);
    const picked = (request as { picked?: unknown }).picked;
    const catalog = fieldCatalog(kernel.sdk.datasets[last.scope.dataset], { time: last.time, input: last.scope.input });
    const body = await kernel.body<Body>();
    return new Promise<string[] | null>((resolve) => {
      let opened: { close: () => void } | undefined;
      let answered = false;
      const answer = (fields: string[] | null) => {
        if (answered) return;
        answered = true;
        resolve(fields);
        opened?.close();
      };
      kernel.modal({
        title: 'Choose fields to break down by',
        size: 'md',
        about: { app, query: query.name },
        mount: (root) => body.fieldPicker(root, {
          catalog,
          picked: Array.isArray(picked) ? picked.filter((id): id is string => typeof id === 'string' && !!findField(catalog, id) && !findField(catalog, id)!.fixed) : [],
          done: answer,
        }),
        onClose: () => answer(null),
      }).then((modal) => {
        opened = modal;
        if (answered) modal.close();
      }, () => answer(null));
    });
  });

  // One field of a breakdown: the measure in the bucket and the one before, by the field's values.
  kernel.handle('compare', async (request, signal) => {
    const { app, query, at, last } = lastCheck(request);
    const { field } = (request ?? {}) as { field?: unknown };
    const catalog = fieldCatalog(kernel.sdk.datasets[last.scope.dataset], { time: last.time, input: last.scope.input });
    const found = typeof field === 'string' ? findField(catalog, field) : undefined;
    if (!found) throw invalidRequest(`Query '${query.name}' can't be broken down by ${JSON.stringify(field)}: name one of its dataset's text fields, as model.field.`, query.name);
    const previousAt = previousOf(last, at, query.name);
    // A field the chart holds to one value (its filters changed since it was picked) has nothing to split.
    if (found.fixed) {
      return {
        field: found.id, label: found.label, previousAt, at, segments: [], fixed: found.fixed,
      } satisfies Comparison;
    }
    const from = periodTime(previousAt);
    const start = periodTime(at);
    if (from === undefined || start === undefined) throw invalidRequest(`The check of query '${query.name}' names its ${last.grain}s in a way the breakdown can't read: ${at}.`, query.name);
    const answer = await kernel.call<BackendQueryResult>('core.submitQuery', comparisonRequest(last.scope, {
      time: last.time, grain: last.grain, field: found.id, from, to: bucketEnd(start, last.grain),
    }), signal, { app, query: query.name, variant: VARIANT });
    return comparisonOf(answer, {
      field: found.id, label: found.label, previousAt, at,
    }) satisfies Comparison;
  });

  kernel.onApp((app) => {
    app.subscribe(() => update(app));
    app.onRemoved(() => update(app));
  });
}
