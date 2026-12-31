/**
 * What anomaly detection found, read from the detect-anomaly skill's query (./request.ts). The
 * query judges every bucket of the series, from its first, against all the changes before it: its
 * `expected` value, its range (`lower_bound` to `upper_bound`), its `z_score` in usual swings and its
 * `verdict`. This reads those rows and works out what the skill leaves to its caller: rebounds, an
 * unfinished last bucket, buckets with no data, and the notes the panel shows. The chart shows only
 * its own dates, so only the buckets in its window are reported. Pure.
 */

import type { AnomalyGrain } from '../../common/types';

/** The size of a series' buckets. */
export type Grain = AnomalyGrain;

export const GRAINS: readonly Grain[] = ['day', 'week', 'month', 'quarter', 'year'];

/** One row of the skill's query: a bucket and its judgement. Numbers are null where the query had none. */
export interface SkillRow {
  bucket: string;
  actual: number | null;
  expected: number | null;
  lower: number | null;
  upper: number | null;
  z: number | null;
  verdict: string;
}

/** Why a bucket has no verdict. */
export type NotAssessedReason = 'history' | 'flat' | 'in-progress' | 'missing';

export interface Bucket {
  at: string;
  /** The bucket's value; null when the row has none. */
  actual: number | null;
  /** What the bucket was expected to be, and the range around it; absent before there is a baseline. */
  expected?: number;
  lower?: number;
  upper?: number;
  /** How many usual swings the value is from the expected value, signed. */
  z?: number;
  verdict: 'unusual' | 'normal' | 'not-assessed';
  /** Why there is no verdict, for a bucket not assessed. */
  reason?: NotAssessedReason;
  /** For an unusual bucket: above or below its range. */
  direction?: 'above' | 'below';
  /** An unusual bucket right after an unusual one the other way: the series returning, not a new event. */
  rebound?: boolean;
  /** The bucket before it in the whole series, and its value (null when it has none): the net change a breakdown splits. */
  previousAt?: string;
  previous?: number | null;
}

/**
 * A bucket detection flagged: its value, expected value, range and swing are all known. Apps read it
 * as an `UnusualBucket`, in the rows' own strings and the reader's words (`value`, `swings`).
 */
export type FlaggedBucket = Bucket & {
  actual: number;
  expected: number;
  lower: number;
  upper: number;
  z: number;
  verdict: 'unusual';
  direction: 'above' | 'below';
};

export interface Detection {
  /** How many usual swings away counts as unusual. */
  k: number;
  grain: Grain;
  /** The buckets in the chart's window, earliest first. */
  buckets: Bucket[];
  /** The unusual buckets in the window, earliest first. */
  unusual: FlaggedBucket[];
  counts: { above: number, below: number, rebounds: number, assessed: number };
  /** Every value is zero or more, so a range below zero is shown from zero. */
  nonNegative: boolean;
  /** Buckets with no row in the window, and the first of them: the change across each gap counts as one step. */
  gaps: { count: number, first?: string };
  /** The month or quarter ('Dec', 'Q4') that flags share across different years: maybe a yearly pattern. */
  seasonal?: string;
  /** An early flag that widened the range for every bucket after it, so milder changes later may not be flagged. */
  widenedBy?: string;
  /** Why no bucket in the window could be judged: too little history, or a series that never moved. */
  unjudged?: 'history' | 'flat';
}

/** The skill's default: 3 usual swings. */
export const DEFAULT_K = 3;

const DAY_MS = 86_400_000;

/** A date, or a timestamp, at the start of its bucket, in UTC. */
const DATE = /^(\d{4})-(\d{2})-(\d{2})(?:[T ](\d{2}):(\d{2})(?::(\d{2})(?:\.\d+)?)?(?:Z|[+-]00(?::?00)?)?)?$/;

/** The time of a period as rows carry it, in UTC milliseconds; undefined when it isn't a date. */
export function periodTime (at: string): number | undefined {
  const match = DATE.exec(at);
  if (!match) return undefined;
  const [, y, m, d, hh = '0', mm = '0', ss = '0'] = match;
  return Date.UTC(+y, +m - 1, +d, +hh, +mm, +ss);
}

/** The buckets' grain, from the most common step between them; undefined when it isn't one of the five. */
export function grainOf (times: readonly number[]): Grain | undefined {
  const steps = new Map<number, number>();
  for (let at = 1; at < times.length; at += 1) {
    const days = Math.round((times[at] - times[at - 1]) / DAY_MS);
    steps.set(days, (steps.get(days) ?? 0) + 1);
  }
  const [step] = [...steps].sort((a, b) => b[1] - a[1] || a[0] - b[0])[0] ?? [];
  if (step === undefined) return undefined;
  if (step === 1) return 'day';
  if (step === 7) return 'week';
  if (step >= 28 && step <= 31) return 'month';
  if (step >= 89 && step <= 92) return 'quarter';
  if (step === 365 || step === 366) return 'year';
  return undefined;
}

/**
 * How far `timeZone`'s clocks are ahead of UTC at the instant `at`, in ms; 0 for no zone, or one
 * `Intl` doesn't know.
 */
function zoneOffset (timeZone: string | undefined, at: number): number {
  if (!timeZone) return 0;
  try {
    const parts = new Intl.DateTimeFormat('en-US', {
      timeZone, hourCycle: 'h23', year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric', second: 'numeric',
    }).formatToParts(new Date(at));
    const part = (type: Intl.DateTimeFormatPartTypes) => Number(parts.find((p) => p.type === type)?.value ?? 0);
    return Date.UTC(part('year'), part('month') - 1, part('day'), part('hour'), part('minute'), part('second')) - Math.floor(at / 1000) * 1000;
  } catch {
    return 0;
  }
}

/**
 * The instant a wall-clock time in `timeZone` falls on: a bucket's period is the query's local date,
 * written as if it were UTC. Read twice, so a time near a change of clocks takes the offset it has.
 */
export function zonedInstant (wall: number, timeZone: string | undefined): number {
  const first = wall - zoneOffset(timeZone, wall);
  return wall - zoneOffset(timeZone, first);
}

/** When the bucket that starts at `time` ends: the next one's start. */
export function bucketEnd (time: number, grain: Grain): number {
  const date = new Date(time);
  const y = date.getUTCFullYear();
  const m = date.getUTCMonth();
  const d = date.getUTCDate();
  switch (grain) {
    case 'day': return time + DAY_MS;
    case 'week': return time + 7 * DAY_MS;
    case 'month': return Date.UTC(y, m + 1, d);
    case 'quarter': return Date.UTC(y, m + 3, d);
    default: return Date.UTC(y + 1, m, d);
  }
}

/**
 * How many earlier buckets a bucket needs before it is judged, as the detect-anomaly skill says
 * ("fewer than 6 earlier buckets" can't be decided). The skill's query gives a verdict from the 4th
 * bucket, once two changes give a usual swing, but one swing from so few is too unsteady to judge by.
 */
export const LEAD_IN = 6;

/** A row's bucket as the detection reads it, at its position in the series: the skill's verdict, and why there is none. */
function bucketOf (row: SkillRow, position: number): Bucket {
  const bucket: Bucket = { at: row.bucket, actual: row.actual, verdict: 'not-assessed' };
  if (row.expected !== null) bucket.expected = row.expected;
  if (row.lower !== null && row.upper !== null) {
    bucket.lower = row.lower;
    bucket.upper = row.upper;
  }
  if (row.z !== null) bucket.z = row.z;
  if (row.actual === null) bucket.reason = 'missing';
  else if (position < LEAD_IN) bucket.reason = 'history';
  else if (row.verdict === 'unusual' && row.z !== null && row.expected !== null && row.lower !== null && row.upper !== null) {
    bucket.verdict = 'unusual';
    bucket.direction = row.z > 0 ? 'above' : 'below';
  } else if (row.verdict === 'normal') bucket.verdict = 'normal';
  // Not assessed: too little history before it, or a baseline that never moved (its range is one value).
  else if (row.expected === null || row.lower === null || row.upper === null) bucket.reason = 'history';
  else bucket.reason = row.lower === row.upper ? 'flat' : 'history';
  return bucket;
}

/**
 * What detection found in the chart's window, from the skill's rows for the whole series, oldest
 * first. `inWindow` says whether a bucket's time is one the chart shows (every bucket, when absent).
 * `now` decides which buckets aren't over yet: a partial period would read as a false drop, so it
 * gets no verdict, nor does any after it (a series of bookings has future ones). A bucket ends at
 * midnight in `timeZone`, the query's, since its dates are the query's local dates; in UTC without one.
 */
export function detectAnomalies (rows: readonly SkillRow[], options: {
  grain: Grain, k?: number, now?: number, timeZone?: string, inWindow?: (time: number) => boolean,
}): Detection {
  const { grain } = options;
  const k = options.k ?? DEFAULT_K;
  const all = rows.map((row, position) => bucketOf(row, position));
  // The rows are oldest first, so the buckets that aren't over are the last ones.
  for (let at = all.length - 1; at >= 0 && options.now !== undefined; at -= 1) {
    const bucket = all[at];
    const time = periodTime(bucket.at);
    if (time !== undefined && zonedInstant(bucketEnd(time, grain), options.timeZone) <= options.now) break;
    if (time !== undefined && bucket.actual !== null) {
      Object.assign(bucket, { verdict: 'not-assessed', reason: 'in-progress' });
      delete bucket.direction;
    }
  }
  // A rebound is judged against the bucket before it in the whole series, which may be off the chart.
  all.forEach((bucket, at) => {
    const before = all[at - 1];
    if (!before) return;
    Object.assign(bucket, { previousAt: before.at, previous: before.actual });
    if (bucket.verdict === 'unusual' && before.verdict === 'unusual' && before.direction !== bucket.direction) bucket.rebound = true;
  });

  const shown = all.filter((bucket) => {
    const time = periodTime(bucket.at);
    return !options.inWindow || (time !== undefined && options.inWindow(time));
  });
  const counts = { above: 0, below: 0, rebounds: 0, assessed: 0 };
  for (const bucket of shown) {
    if (bucket.verdict !== 'not-assessed') counts.assessed += 1;
    if (bucket.verdict !== 'unusual') continue;
    if (bucket.rebound) counts.rebounds += 1;
    else if (bucket.direction === 'above') counts.above += 1;
    else counts.below += 1;
  }
  const unusual = shown.filter((bucket): bucket is FlaggedBucket => bucket.verdict === 'unusual');
  const assessed = shown.filter((bucket) => bucket.verdict !== 'not-assessed');
  const widened = assessed.length >= 6 && unusual.length > 0 && assessed.indexOf(unusual[0]) < assessed.length / 3;
  const settled = all.filter((bucket) => bucket.actual !== null && bucket.reason !== 'in-progress');
  const flat = settled.length >= 4 && settled.every((bucket) => bucket.actual === settled[0].actual);
  const seasonal = seasonOf(unusual, grain);
  // Every bucket the check has between the chart's first and last: one the chart's own filters hide still has data.
  const span = shown.length ? all.slice(all.indexOf(shown[0]), all.indexOf(shown[shown.length - 1]) + 1) : [];
  const times = span.map((bucket) => periodTime(bucket.at)).filter((time): time is number => time !== undefined);

  return {
    k,
    grain,
    buckets: shown,
    unusual,
    counts,
    nonNegative: all.every((bucket) => bucket.actual === null || bucket.actual >= 0),
    gaps: gapsIn(times, grain),
    ...(seasonal ? { seasonal } : {}),
    ...(widened ? { widenedBy: unusual[0].at } : {}),
    ...(assessed.length === 0 ? { unjudged: flat ? 'flat' : 'history' } as const : {}),
  };
}

/** The bottom of a bucket's range as shown: from zero for a series that never goes below it. */
export const shownLower = (lower: number, nonNegative: boolean) => (nonNegative ? Math.max(0, lower) : lower);

/** The most gaps counted, so a sparse series over a long span can't loop for long. */
const MAX_GAPS = 10_000;

/** The buckets missing between consecutive rows, and the first of them as a date. */
function gapsIn (times: readonly number[], grain: Grain): { count: number, first?: string } {
  let count = 0;
  let first: number | undefined;
  for (let at = 1; at < times.length && count < MAX_GAPS; at += 1) {
    for (let time = bucketEnd(times[at - 1], grain); time < times[at] && count < MAX_GAPS; time = bucketEnd(time, grain)) {
      first ??= time;
      count += 1;
    }
  }
  return first === undefined ? { count } : { count, first: new Date(first).toISOString().slice(0, 10) };
}

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

/** The month or quarter flagged in two or more different years; only for those grains, as the prototype does. */
function seasonOf (unusual: readonly Bucket[], grain: Grain): string | undefined {
  if (grain !== 'month' && grain !== 'quarter') return undefined;
  const years = new Map<string, Set<number>>();
  for (const bucket of unusual) {
    const time = periodTime(bucket.at);
    if (time === undefined) continue;
    const date = new Date(time);
    const position = grain === 'month' ? MONTHS[date.getUTCMonth()] : `Q${Math.floor(date.getUTCMonth() / 3) + 1}`;
    const seen = years.get(position) ?? new Set<number>();
    seen.add(date.getUTCFullYear());
    years.set(position, seen);
    if (seen.size >= 2) return position;
  }
  return undefined;
}
