/**
 * `anomalies`' frame half: `query.anomalies`, for a query whose result is one series over time (a
 * line, column, bar, area or combination chart). The app draws its own controls, as it does a
 * download button for `query.export()`: `available` says whether to offer Detect anomalies,
 * `detect()` turns detection on, `status` and `summary` are what its controls show, `showDetails()`
 * opens the Anomalies panel, and `clear()` turns detection off.
 *
 * Three parts, over one record per query (./records.ts):
 * - the detection controller (./detection.ts): checks each new result of a watched query with the
 *   detect-anomaly skill's query, one query for every measure, and annotates the chart;
 * - the panel controller (./panels.ts): opens the panel beside the chart on one measure, the one the
 *   app asks for (`showDetails({ measure })`, or a mark's click, `showDetails({ at })`);
 * - the breakdown runner (./breakdowns.ts), which the panel controller drives.
 */
import type { FrameKernel } from '../../app/kernel';
import type { App } from '../../app/app';
import type { Query } from '../../app/query';
import type { QueryAnomalies } from '../../common/types';
import { timeSeriesOf } from './series';
import { periodRefusal, queryRefusal } from './request';
import { QueryRecords } from './records';
import { createDetections } from './detection';
import { createPanels, type Panels } from './panels';

export default function setup (kernel: FrameKernel): void {
  const { invalidRequest } = kernel.errors;
  const records = new QueryRecords();
  // Each controller needs the other: the panel controller hears the detection controller's checks.
  let panelsHeard: Panels | undefined;
  const detections = createDetections(kernel, records, {
    checked: (query, watch) => panelsHeard?.checked(query, watch),
    stopped: (query) => panelsHeard?.stopped(query),
    statusChanged: (query) => panelsHeard?.statusChanged(query),
  });
  const panels = createPanels(kernel, records, detections);
  panelsHeard = panels;

  const appOf = (query: Query) => kernel.sdk.apps.find((candidate) => candidate.queries[query.name] === query);

  /**
   * Why the query can't be checked: the check is a query of its own on the dataset, which the app
   * doesn't declare, and it can't carry over every kind of query, or group by every date.
   */
  function refusalOf (app: App, query: Query): string | undefined {
    if (!query.dataset.descriptor.permissions.can_query) {
      return `Query '${query.name}' can't be checked for anomalies, because this reader can't query its dataset. The check is a query of its own.`;
    }
    if (!app.allowsPluginExploratoryQueries) {
      return `Query '${query.name}' can't be checked for anomalies, because this app doesn't allow exploratory queries. The check is a query the app doesn't declare. To allow it, add "guardrails": { "allowPluginExploratoryQueries": true } to the app declaration.`;
    }
    const chart = kernel.queryRequest(query);
    const series = timeSeriesOf(query.result);
    const refusal = queryRefusal(chart.aql) ?? (series && periodRefusal(chart, series.period));
    return refusal && `Query '${query.name}' can't be checked for anomalies. ${refusal}`;
  }

  /** The query's series, when it can be checked. */
  function checkable (query: Query) {
    const app = appOf(query);
    return app && refusalOf(app, query) === undefined ? timeSeriesOf(query.result) : undefined;
  }

  kernel.provideOnQuery((query: Query): QueryAnomalies => ({
    get available () {
      return checkable(query) !== undefined;
    },
    get measures () {
      return checkable(query)?.measures.map((column) => column.name) ?? [];
    },
    get status () {
      return records.watchOf(query)?.status ?? 'off';
    },
    get summary () {
      return records.watchOf(query)?.summary;
    },
    get error () {
      return records.watchOf(query)?.error;
    },
    get selected () {
      return records.watchOf(query)?.selected;
    },
    detect (options = {}) {
      const app = appOf(query);
      if (!app) return Promise.reject(invalidRequest(`Query '${query.name}' belongs to no app.`, query.name));
      const refusal = refusalOf(app, query);
      if (refusal) return Promise.reject(invalidRequest(refusal, query.name));
      return detections.detect(app, query, options.measures);
    },
    clear () {
      detections.stop(query);
    },
    showDetails (options = {}) {
      const app = appOf(query);
      const watch = records.watchOf(query);
      if (!app || !watch) return Promise.resolve(false);
      const at = options.at === undefined ? null : String(options.at);
      const measure = options.measure !== undefined ? String(options.measure)
        : at !== null ? watch.summary?.unusual.find((bucket) => bucket.at === at)?.measure : undefined;
      if (measure !== undefined) {
        if (!watch.checks.has(measure)) return Promise.resolve(false);
        detections.showMeasure(query, watch, measure);
      }
      return panels.open(app, query, at);
    },
    subscribe (listener) {
      const { listeners } = records.of(query);
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
  }));

  kernel.onApp((app) => {
    app.subscribe(() => detections.update(app));
    app.onRemoved(() => detections.update(app));
  });
}
