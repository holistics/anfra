/**
 * The detect-anomaly skill's query for a chart: the chart's measure by its date field, every bucket
 * judged against all the changes before it. It keeps what narrows the chart (its controls, its
 * cross-filters, its own `filters { }`) but not what narrows its dates: the baseline reaches back to
 * the start of the series, and the chart shows only its own window of it. Sent as a variant of the
 * chart's query, through the plugin's host half.
 */
import type { BackendQueryRequest, BackendQueryResult, ColumnMeta, QueryRequest } from '../../common/types';
import {
  bareNames, exploreFilters, exploreParts, fieldNames, preambleOf,
} from '../shared/aqlText';
import {
  DEFAULT_K, GRAINS, type Grain, type SkillRow,
} from './detect';

/** The query to send, the date field and grain it groups by; or why the chart can't be checked. */
export type DetectionPlan = MeasurePlan | { refused: string };

/** The skill's query for one measure of a chart, and the date field and grain it groups by. */
export interface MeasurePlan {
  request: PluginRequest;
  time: string;
  grain: Grain;
  scope: ChartScope;
  dropped: DroppedFilters;
}

/** A query of the plugin's own: the chart's, and how old a cached answer to it may be. */
export type PluginRequest = QueryRequest & Pick<BackendQueryRequest, 'minCachedAt'>;

/** Which of the chart's filters the check leaves out that may make a bucket's value differ from the chart's. */
export interface DroppedFilters {
  /** One on the dates alone: it may cut the chart's first and last buckets short. */
  dates: boolean;
  /** One that narrows by something else too: the check may cover rows the chart leaves out. */
  other: boolean;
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
  /** When the chart's rows were read, if they were cached: an answer cached before then would be of older data. */
  minCachedAt?: BackendQueryRequest['minCachedAt'];
}

/** The parts of an `explore` the check can carry over, or that don't change a bucket's value, only which buckets show. */
const KNOWN_PARTS = new Set(['dimensions', 'measures', 'filters', 'having', 'sorts', 'limit']);

/**
 * Why the check can't run for a chart of this query, whatever its measures: it has a part the check
 * would lose, and so could judge other values than the chart's. Undefined when it can.
 */
export function queryRefusal (aql: string): string | undefined {
  const parts = exploreParts(aql);
  if (!parts) return "The chart's query isn't an `explore { }`, the only kind the check can read.";
  const lost = [...new Set(parts.names.filter((name) => !KNOWN_PARTS.has(name)))].map((name) => `\`${name}\``);
  if (parts.followed) lost.push('steps after its `explore { }`');
  if (!lost.length) return undefined;
  const list = new Intl.ListFormat('en-US').format(lost);
  return `The chart's query has ${list}, which the check can't carry over, so the check could judge other values than the chart's. To check the chart, write its query without ${lost.length === 1 && !parts.followed ? 'it' : 'them'}, unless the chart's numbers depend on ${lost.length === 1 && !parts.followed ? 'it' : 'them'}.`;
}

/** The grain the chart's query names for its dates: its date drill's, or the one it truncates the date to. */
const namedGrain = (chart: QueryRequest, period: ColumnMeta): string | undefined => chart.input.dateDrills
  .find((drill) => drill.field === `${period.modelId}.${period.fieldName}`)?.grain ?? period.transform?.grain;

const wrongGrain = (named?: string): string => `Its dates aren't by day, week, month, quarter or year${named ? ` (it is by ${named})` : ''}, so the check can't tell how to group them.`;

/** Why the check can't group by the chart's date column, as its query has it. Undefined when it can. */
export function periodRefusal (chart: QueryRequest, period: ColumnMeta): string | undefined {
  if (period.adhoc || !period.modelId) {
    return `Its date column '${period.name}' is worked out in the query, not a dataset field, so the check can't group by it.`;
  }
  const named = namedGrain(chart, period);
  return named !== undefined && !(GRAINS as readonly string[]).includes(named) ? wrongGrain(named) : undefined;
}

/** The words a condition may hold that aren't a name of the chart's own. */
const KEYWORDS = new Set(['and', 'or', 'not', 'is', 'in', 'null', 'true', 'false', 'like', 'ilike', 'matches']);

/**
 * What the check does with one of the chart's filters: keeps it, or leaves it out. One left out
 * narrows the chart's dates alone, something else too, or only which buckets show (a condition on a
 * measure's alias, which applies to each bucket's total).
 */
type FilterUse = 'kept' | 'dates' | 'other' | 'buckets';

/** The check's use of a filter that reads `fields`. */
const filterUse = (fields: ReadonlySet<string>, time: string): FilterUse => {
  if (!fields.has(time)) return 'kept';
  return fields.size > 1 ? 'other' : 'dates';
};

/** The check's use of a condition of the chart's own `filters { }`, which may also name what only the chart declares. */
function conditionUse (condition: string, time: string): FilterUse {
  const fields = fieldNames(condition);
  const use = filterUse(fields, time);
  if (use !== 'kept' || [...bareNames(condition)].every((name) => KEYWORDS.has(name.toLowerCase()))) return use;
  return fields.size ? 'other' : 'buckets';
}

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
 * The grain is its date drill's, or the one its query truncates the date to; `rowsGrain`, the one
 * its dates step by, is only for a query that groups by the date field as it is.
 */
export function detectionPlan (chart: PluginRequest, period: ColumnMeta, measure: ColumnMeta, rowsGrain: Grain | undefined, k = DEFAULT_K): DetectionPlan {
  const refused = queryRefusal(chart.aql) ?? periodRefusal(chart, period);
  if (refused) return { refused };
  const time = `${period.modelId}.${period.fieldName}`;
  const expression = measure.expression?.trim() || (measure.adhoc ? undefined : measure.fieldName);
  if (!expression) return { refused: `Its measure '${measure.name}' has no AQL the check can reuse.` };
  const grain = (namedGrain(chart, period) ?? rowsGrain) as Grain | undefined;
  if (!grain) return { refused: wrongGrain() };
  // The chart's own conditions, but none on its dates, and none naming what only the chart declares (an alias).
  const own = exploreFilters(chart.aql).map((condition) => ({ condition, use: conditionUse(condition, time) }));
  // An "or" naming the date field anywhere goes whole, as a mixed condition does, so no date range gets back in.
  const mapped = chart.input.filters.map((filter) => ({
    filter,
    use: filterUse(new Set('or' in filter ? filter.or.flatMap((branch) => branch.filters.map((inner) => inner.field)) : [filter.field]), time),
  }));
  const conditions = chart.input.conditions.map((condition) => ({ condition, use: filterUse(fieldNames(condition.expr), time) }));
  const uses = new Set([...own, ...mapped, ...conditions].map(({ use }) => use));
  const filters = own.filter(({ use }) => use === 'kept').map(({ condition }) => condition);
  const scope: ChartScope = {
    dataset: chart.dataset,
    preamble: preambleOf(chart.aql),
    measure: expression,
    filters,
    input: {
      filters: mapped.filter(({ use }) => use === 'kept').map(({ filter }) => filter),
      conditions: conditions.filter(({ use }) => use === 'kept').map(({ condition }) => condition),
      sorts: [],
      dateDrills: [],
      ...(chart.input.timezone ? { timezone: chart.input.timezone } : {}),
      ...(chart.input.weekStartDay ? { weekStartDay: chart.input.weekStartDay } : {}),
    },
    ...(chart.cacheDuration ? { cacheDuration: chart.cacheDuration } : {}),
    ...(chart.minCachedAt ? { minCachedAt: chart.minCachedAt } : {}),
  };
  const request = requestOf(scope, detectionAql({
    preamble: scope.preamble, measure: expression, time, grain, k, filters,
  }));
  return {
    request, time, grain, scope, dropped: { dates: uses.has('dates'), other: uses.has('other') },
  };
}

const requestOf = (scope: ChartScope, aql: string): PluginRequest => ({
  dataset: scope.dataset,
  aql,
  input: scope.input,
  ...(scope.cacheDuration ? { cacheDuration: scope.cacheDuration } : {}),
  ...(scope.minCachedAt ? { minCachedAt: scope.minCachedAt } : {}),
});

/**
 * One query that checks every measure planned for a chart: each measure's part of the skill's
 * query, as its own plan's query has it, side by side, its columns named by `columnSuffix`. The
 * plans share the chart's scope and grain, and differ only in their measure. For one plan, its own
 * query as it is.
 */
export function combinedDetectionRequest (plans: readonly { time: string, grain: Grain, scope: ChartScope }[], k = DEFAULT_K): PluginRequest {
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
 * field each; how the change splits is worked out from them. A filter on an aggregate ("revenue over
 * 1,000") is left out: the chart holds each bucket's total to it, and here it would hold each value
 * of the field to it, and hide the small ones. `isMeasure` says whether a filter's field is a measure.
 */
export function comparisonRequest (scope: ChartScope, options: {
  time: string, grain: Grain, field: string, from: number, to: number, isMeasure: (field: string) => boolean,
}): PluginRequest {
  const {
    time, grain, field, from, to, isMeasure,
  } = options;
  const input = { ...scope.input, filters: scope.input.filters.filter((filter) => 'or' in filter || !(filter.aggregation || isMeasure(filter.field))) };
  const filters = [`${time} >= ${dateLiteral(from)}`, `${time} < ${dateLiteral(to)}`, ...scope.filters];
  return requestOf({ ...scope, input }, [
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
