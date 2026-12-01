/**
 * The detect-anomaly skill's query for a chart: the chart's measure by its date field, every bucket
 * judged against all the changes before it. It keeps what narrows the chart (its controls, its
 * cross-filters, its own `filters { }`) but not what narrows its dates: the baseline reaches back to
 * the start of the series, and the chart shows only its own window of it. Sent as a variant of the
 * chart's query, through `core.submitQuery`.
 */
import type { ColumnMeta, QueryRequest } from '../../common/types';
import {
  bareNames, exploreFilters, fieldNames, preambleOf,
} from '../view-underlying-data/aqlText';
import { DEFAULT_K, GRAINS, type Grain } from './detect';

/** The query to send, the date field and grain it groups by; or why the chart can't be checked. */
export type DetectionPlan =
  | { request: QueryRequest, time: string, grain: Grain, scope: ChartScope }
  | { refused: string };

/**
 * What narrows the chart, but not its dates: the check's query keeps it, and so does a breakdown's.
 * `measure` is the measure's AQL; `filters`, the chart's own `filters { }` conditions it keeps.
 */
export interface ChartScope {
  dataset: string;
  preamble: string;
  measure: string;
  filters: readonly string[];
  input: QueryRequest['input'];
  cacheDuration?: QueryRequest['cacheDuration'];
}

/** The words a condition may hold that aren't a name of the chart's own. */
const KEYWORDS = new Set(['and', 'or', 'not', 'is', 'in', 'null', 'true', 'false', 'like', 'ilike', 'matches']);

/**
 * The skill's query (its `references/method.md`), with its own names, so none meets one the chart
 * declares. The measure goes in a metric of its own, so a ratio or a query-local metric works.
 */
export function detectionAql (options: { preamble: string, measure: string, time: string, grain: Grain, k: number, filters: readonly string[] }): string {
  const {
    preamble, measure, time, grain, k, filters,
  } = options;
  const order = `order: ${time} | ${grain}() | asc(), partition: []`;
  return [
    ...(preamble ? [preamble] : []),
    `metric anomaly_actual     = ${measure};`,
    `metric anomaly_prev       = window_avg(anomaly_actual, -1..-1, ${order});`,
    'metric anomaly_delta      = anomaly_actual - anomaly_prev;',
    `metric anomaly_avg_change = window_avg(anomaly_delta, ..-1, ${order});`,
    `metric anomaly_spread     = window_stdev(anomaly_delta, ..-1, ${order});`,
    'metric anomaly_expected   = anomaly_prev + anomaly_avg_change;',
    'metric anomaly_z          = safe_divide(anomaly_actual - anomaly_expected, anomaly_spread);',
    `metric anomaly_lower      = anomaly_expected - ${k} * anomaly_spread;`,
    `metric anomaly_upper      = anomaly_expected + ${k} * anomaly_spread;`,
    'metric anomaly_verdict    = case(',
    `  when: abs(anomaly_z) > ${k},  then: 'unusual',`,
    "  when: abs(anomaly_z) >= 0, then: 'normal',",
    "  else: 'not assessed'",
    ');',
    'explore {',
    '  dimensions {',
    `    bucket: ${time} | ${grain}()`,
    '  }',
    '  measures {',
    '    actual: anomaly_actual,',
    '    expected: anomaly_expected,',
    '    lower_bound: anomaly_lower,',
    '    upper_bound: anomaly_upper,',
    '    z_score: anomaly_z,',
    '    verdict: anomaly_verdict',
    '  }',
    ...(filters.length ? ['  filters {', ...filters.map((filter, at) => `    ${filter}${at < filters.length - 1 ? ',' : ''}`), '  }'] : []),
    '  sorts {',
    '    bucket asc nulls last',
    '  }',
    '}',
  ].join('\n');
}

/**
 * The skill's query for `measure` in `chart`, a query whose result is one series over `period`.
 * `rowsGrain` is the grain the chart's dates step by, for a chart that sets none with a date drill.
 */
export function detectionPlan (chart: QueryRequest, period: ColumnMeta, measure: ColumnMeta, rowsGrain: Grain | undefined, k = DEFAULT_K): DetectionPlan {
  if (period.adhoc || !period.modelId) {
    return { refused: `Its date column '${period.name}' is worked out in the query, not a dataset field, so the check can't group by it.` };
  }
  const time = `${period.modelId}.${period.fieldName}`;
  const expression = measure.expression?.trim() || (measure.adhoc ? undefined : measure.fieldName);
  if (!expression) return { refused: `Its measure '${measure.name}' has no AQL the check can reuse.` };
  const drilled = chart.input.dateDrills.find((drill) => drill.field === time)?.grain;
  const grain = (drilled ?? rowsGrain) as Grain | undefined;
  if (!grain || !GRAINS.includes(grain)) {
    return { refused: `Its dates aren't by day, week, month, quarter or year${drilled ? ` (it is by ${drilled})` : ''}, so the check can't tell how to group them.` };
  }
  // The chart's own conditions, but none on its dates, and none naming what only the chart declares (an alias).
  const filters = exploreFilters(chart.aql)
    .filter((condition) => !fieldNames(condition).has(time))
    .filter((condition) => [...bareNames(condition)].every((name) => KEYWORDS.has(name.toLowerCase())));
  const scope: ChartScope = {
    dataset: chart.dataset,
    preamble: preambleOf(chart.aql),
    measure: expression,
    filters,
    input: {
      filters: chart.input.filters.filter((filter) => filter.field !== time),
      conditions: chart.input.conditions.filter((condition) => !fieldNames(condition.expr).has(time)),
      sorts: [],
      dateDrills: [],
      ...(chart.input.timezone ? { timezone: chart.input.timezone } : {}),
      ...(chart.input.weekStartDay ? { weekStartDay: chart.input.weekStartDay } : {}),
    },
    ...(chart.cacheDuration ? { cacheDuration: chart.cacheDuration } : {}),
  };
  const request = requestOf(scope, detectionAql({
    preamble: scope.preamble, measure: expression, time, grain, k, filters,
  }));
  return {
    request, time, grain, scope,
  };
}

const requestOf = (scope: ChartScope, aql: string): QueryRequest => ({
  dataset: scope.dataset,
  aql,
  input: scope.input,
  ...(scope.cacheDuration ? { cacheDuration: scope.cacheDuration } : {}),
});

/** A date as an AQL literal: `@2026-09-07`, or with its time when it has one. */
function dateLiteral (time: number): string {
  const iso = new Date(time).toISOString();
  return iso.endsWith('T00:00:00.000Z') ? `@${iso.slice(0, 10)}` : `@${iso.slice(0, 19).replace('T', ' ')}`;
}

/**
 * A breakdown's query: the measure in each bucket from `from` up to (not including) `to`, split by
 * `field`, in the chart's scope. Its rows are the values as they are, a bucket and a value of the
 * field each; how the change splits is worked out from them.
 */
export function comparisonRequest (scope: ChartScope, options: { time: string, grain: Grain, field: string, from: number, to: number }): QueryRequest {
  const {
    time, grain, field, from, to,
  } = options;
  const filters = [`${time} >= ${dateLiteral(from)}`, `${time} < ${dateLiteral(to)}`, ...scope.filters];
  return requestOf(scope, [
    ...(scope.preamble ? [scope.preamble] : []),
    `metric breakdown_value = ${scope.measure};`,
    'explore {',
    '  dimensions {',
    `    bucket: ${time} | ${grain}(),`,
    `    segment: ${field}`,
    '  }',
    '  measures {',
    '    value: breakdown_value',
    '  }',
    '  filters {',
    ...filters.map((filter, at) => `    ${filter}${at < filters.length - 1 ? ',' : ''}`),
    '  }',
    '}',
  ].join('\n'));
}
