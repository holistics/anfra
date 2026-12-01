/**
 * Whether a query's result is a series over time, which the plugin offers to check: one date
 * dimension, the periods, and numeric measures. A line, a column, a bar, an area or a combination
 * chart draws such a result; a chart split by a second dimension draws several series, and one
 * by a category none, so neither is offered.
 */
import type { ColumnMeta, QueryResult } from '../../common/types';

export interface TimeSeries {
  period: ColumnMeta;
  measures: ColumnMeta[];
}

const PERIOD_TYPES = new Set(['date', 'datetime']);

/** The result's periods and measures, or undefined when it isn't one series over time. */
export function timeSeriesOf (result: QueryResult | undefined): TimeSeries | undefined {
  if (!result) return undefined;
  const dimensions = result.columns.filter((column) => !column.isMeasure);
  const measures = result.columns.filter((column) => column.isMeasure && column.semantic_type === 'number');
  if (dimensions.length !== 1 || !PERIOD_TYPES.has(dimensions[0].semantic_type) || !measures.length) return undefined;
  return { period: dimensions[0], measures };
}
