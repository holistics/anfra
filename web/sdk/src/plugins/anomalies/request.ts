/**
 * The detect-anomaly skill's query for a chart: the chart's measure by its date field, every bucket
 * judged against all the changes before it. It keeps what narrows the chart (its controls, its
 * cross-filters, its own `filters { }`) but not what narrows its dates: the baseline reaches back to
 * the start of the series, and the chart shows only its own window of it. Sent as a variant of the
 * chart's query, through the plugin's host half.
 */
import type { BackendQueryResult, ColumnMeta, QueryRequest } from '../../common/types';
import {
  bareNames, exploreFilters, fieldNames, preambleOf,
} from '../shared/aqlText';
import {
  DEFAULT_K, GRAINS, type Grain, type SkillRow,
} from './detect';

/** The query to send, the date field and grain it groups by; or why the chart can't be checked. */
export type DetectionPlan = MeasurePlan | { refused: string };

/** The skill's query for one measure of a chart, and the date field and grain it groups by. */
export interface MeasurePlan {
  request: QueryRequest;
  time: string;
  grain: Grain;
  scope: ChartScope;
}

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

/** What `detectionAql` builds the skill's query from: the chart's preamble, date field, grain and filters, and the threshold. */
interface SkillQueryParams {
  preamble: string;
  time: string;
  grain: Grain;
  k: number;
  filters: readonly string[];
}

/**
 * The names the skill's query gives one measure's columns, of the `count` it checks at once: as
 * the skill names them for one (`actual`), with the measure's number after for several (`actual_2`).
 */
export const columnSuffix = (index: number, count: number): string => (count === 1 ? '' : `_${index + 1}`);

/** The skill's query over `measures`, their AQL each, with their metrics and columns named by `columnSuffix`. */
function skillAql (params: SkillQueryParams, measures: readonly string[]): string {
  const {
    preamble, time, grain, k, filters,
  } = params;
  const order = `order: ${time} | ${grain}() | asc(), partition: []`;
  const names = measures.map((_, index) => columnSuffix(index, measures.length));
  const metrics = measures.flatMap((measure, index) => {
    const m = (name: string) => `anomaly${names[index]}_${name}`;
    return [
      `metric ${m('actual')}     = ${measure};`,
      `metric ${m('prev')}       = window_avg(${m('actual')}, -1..-1, ${order});`,
      `metric ${m('delta')}      = ${m('actual')} - ${m('prev')};`,
      `metric ${m('avg_change')} = window_avg(${m('delta')}, ..-1, ${order});`,
      `metric ${m('spread')}     = window_stdev(${m('delta')}, ..-1, ${order});`,
      `metric ${m('expected')}   = ${m('prev')} + ${m('avg_change')};`,
      `metric ${m('z')}          = safe_divide(${m('actual')} - ${m('expected')}, ${m('spread')});`,
      `metric ${m('lower')}      = ${m('expected')} - ${k} * ${m('spread')};`,
      `metric ${m('upper')}      = ${m('expected')} + ${k} * ${m('spread')};`,
      `metric ${m('verdict')}    = case(`,
      `  when: abs(${m('z')}) > ${k},  then: 'unusual',`,
      `  when: abs(${m('z')}) >= 0, then: 'normal',`,
      "  else: 'not assessed'",
      ');',
    ];
  });
  const columns = names.flatMap((name) => [
    `actual${name}: anomaly${name}_actual`,
    `expected${name}: anomaly${name}_expected`,
    `lower_bound${name}: anomaly${name}_lower`,
    `upper_bound${name}: anomaly${name}_upper`,
    `z_score${name}: anomaly${name}_z`,
    `verdict${name}: anomaly${name}_verdict`,
  ]);
  return [
    ...(preamble ? [preamble] : []),
    ...metrics,
    'explore {',
    '  dimensions {',
    `    bucket: ${time} | ${grain}()`,
    '  }',
    '  measures {',
    ...columns.map((column, at) => `    ${column}${at < columns.length - 1 ? ',' : ''}`),
    '  }',
    ...(filters.length ? ['  filters {', ...filters.map((filter, at) => `    ${filter}${at < filters.length - 1 ? ',' : ''}`), '  }'] : []),
    '  sorts {',
    '    bucket asc nulls last',
    '  }',
    '}',
  ].join('\n');
}

/**
 * The skill's query (its `references/method.md`), with its own names, so none meets one the chart
 * declares. The measure goes in a metric of its own, so a ratio or a query-local metric works.
 */
export function detectionAql (options: SkillQueryParams & { measure: string }): string {
  return skillAql(options, [options.measure]);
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
      // An "or" naming the date field anywhere goes whole, as a mixed condition does, so no date range gets back in.
      filters: chart.input.filters.filter((filter) => ('or' in filter
        ? !filter.or.some((branch) => branch.filters.some((inner) => inner.field === time))
        : filter.field !== time)),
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

/**
 * One query that checks every measure planned for a chart: each measure's part of the skill's
 * query, as its own plan's query has it, side by side, its columns named by `columnSuffix`. The
 * plans share the chart's scope and grain, and differ only in their measure. For one plan, its own
 * query as it is.
 */
export function combinedDetectionRequest (plans: readonly { time: string, grain: Grain, scope: ChartScope }[], k = DEFAULT_K): QueryRequest {
  const [first] = plans;
  return requestOf(first.scope, skillAql({
    preamble: first.scope.preamble, time: first.time, grain: first.grain, k, filters: first.scope.filters,
  }, plans.map((plan) => plan.scope.measure)));
}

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
