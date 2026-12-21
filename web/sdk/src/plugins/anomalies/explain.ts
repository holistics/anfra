/**
 * How one bucket was flagged, worked out with its own numbers from the detect-anomaly skill's rows:
 * the three steps the Details modal shows (Expected value, Expected range, Flag), and the history of
 * changes its small charts draw. Every number comes from the skill's query: the average change is
 * its expected value less the previous value, and the usual swing is its range's half-width over
 * `k`. Pure.
 */
import type { Grain, SkillRow } from './detect';
import type { MeasureFormat } from './findings';

export interface Explanation {
  /** The bucket, as the chart's rows name it. */
  at: string;
  grain: Grain;
  measureLabel: string;
  /** How the measure's values and changes are written. */
  format: MeasureFormat;
  k: number;
  actual: number;
  /** The bucket before it in the series, and its value. */
  previousAt: string;
  previous: number;
  /** The average change from one bucket to the next, up to this one. */
  averageChange: number;
  expected: number;
  /** How far buckets usually land from the expected value: one standard deviation of the changes. */
  swing: number;
  lower: number;
  upper: number;
  /** The value less the expected value, and how many usual swings that is (unsigned). */
  delta: number;
  swings: number;
  nonNegative: boolean;
  /** The series' values up to this bucket, oldest first, the last `CHART_BUCKETS` at most: the Expected value step's chart. */
  values: { at: string, value: number }[];
  /** Each bucket's change from the one before, up to this one, in the same buckets: the Expected range step's chart. */
  changes: { at: string, change: number }[];
  /**
   * How many values and changes the series has up to this bucket, drawn or not: the average change
   * and the usual swing are worked out from them all, so a chart that draws fewer says so.
   */
  totals: { values: number, changes: number };
}

/**
 * The most buckets a step's chart draws, ending at the one explained: few enough that each bar is
 * wide enough to see, and this bucket's stands out. More than a year of weeks fits; a longer
 * series is cut, and its chart says so.
 */
export const CHART_BUCKETS = 60;

/** The explanation of the bucket at `at` among the skill's rows (oldest first), or undefined when it has no judgement to explain. */
export function explain (rows: readonly SkillRow[], at: string, options: { grain: Grain, measureLabel: string, format: MeasureFormat, k: number, nonNegative: boolean }): Explanation | undefined {
  const index = rows.findIndex((row) => row.bucket === at);
  const row = rows[index];
  const before = rows[index - 1];
  if (!row || !before || row.actual === null || before.actual === null || row.expected === null || row.upper === null || row.lower === null) return undefined;
  const swing = (row.upper - row.expected) / options.k;
  if (!(swing > 0)) return undefined;
  const delta = row.actual - row.expected;
  const upTo = rows.slice(Math.max(0, index + 1 - CHART_BUCKETS), index + 1);
  const values = upTo.filter((r) => r.actual !== null).map((r) => ({ at: r.bucket, value: r.actual! }));
  const changes: Explanation['changes'] = [];
  for (let i = Math.max(1, index + 1 - CHART_BUCKETS); i <= index; i += 1) {
    const now = rows[i].actual;
    const then = rows[i - 1].actual;
    if (now !== null && then !== null) changes.push({ at: rows[i].bucket, change: now - then });
  }
  const history = rows.slice(0, index + 1);
  const totals = {
    values: history.filter((r) => r.actual !== null).length,
    changes: history.filter((r, i) => i > 0 && r.actual !== null && history[i - 1].actual !== null).length,
  };
  return {
    at,
    grain: options.grain,
    measureLabel: options.measureLabel,
    format: options.format,
    k: options.k,
    actual: row.actual,
    previousAt: before.bucket,
    previous: before.actual,
    averageChange: row.expected - before.actual,
    expected: row.expected,
    swing,
    lower: row.lower,
    upper: row.upper,
    delta,
    swings: Math.abs(delta) / swing,
    nonNegative: options.nonNegative,
    values,
    changes,
    totals,
  };
}
