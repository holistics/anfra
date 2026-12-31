/**
 * What detection found in one measure of a chart, as the panel shows it: the series it judged, and
 * its unusual buckets. Also the words the chart's annotations and the panel both write about it, so
 * they say the same thing.
 */
import { periodTime, type FlaggedBucket, type Grain } from './detect';

export interface Findings {
  /** The measure judged: its column, and its label. */
  measure: string;
  measureLabel: string;
  grain?: Grain;
  /** The first and the last bucket of the series. */
  from: string;
  to: string;
  k: number;
  /** How many buckets got a verdict, and how many didn't. */
  assessed: number;
  notAssessed: number;
  /** The buckets that aren't over yet, so were left out: the first of them, and how many. */
  inProgress?: { from: string, count: number };
  /** The buckets the chart shows another value for than the one judged, earliest first. */
  differs?: readonly string[];
  /** Ranges are shown from zero. */
  nonNegative: boolean;
  /** Earliest first. */
  unusual: FlaggedBucket[];
  /** Buckets with no row in the series, and the first of them. */
  missing: number;
  firstMissing?: string;
  /** The month or quarter flagged in different years. */
  seasonal?: string;
  /** The early flag that widened every later range. */
  widenedBy?: string;
  /** Why nothing could be judged, and for a flat series its one value. */
  unjudged?: 'history' | 'flat';
  flatValue?: number;
}

const PLURALS: Record<Grain, [string, string]> = {
  day: ['day', 'days'], week: ['week', 'weeks'], month: ['month', 'months'], quarter: ['quarter', 'quarters'], year: ['year', 'years'],
};

/** A grain's word, one or many: "week", "weeks"; "point" when the grain isn't known. */
export const grainWord = (grain: Grain | undefined, count = 1): string => {
  const [one, many] = grain ? PLURALS[grain] : ['point', 'points'];
  return count === 1 ? one : many;
};

/** "6 unusual weeks", "1 unusual month", or "Nothing unusual": the count, in the series' own buckets. */
export function unusualCount (count: number, grain: Grain | undefined): string {
  return count === 0 ? 'Nothing unusual' : `${count} unusual ${grainWord(grain, count)}`;
}

/** What a detection found, in a few words: the chart's count button and the panel's headline. */
export function statusLabel (count: number, grain: Grain | undefined, unjudged: Findings['unjudged']): string {
  if (unjudged === 'history') return 'Not enough history';
  if (unjudged === 'flat') return 'No change to judge';
  return unusualCount(count, grain);
}

/** A bucket, as the reader names it: "12 Jan 2026", "Jan 2026", "Q1 2026", "2026". */
export function periodLabel (at: string, grain: Grain | undefined): string {
  const time = periodTime(at);
  if (time === undefined) return at;
  const date = new Date(time);
  if (grain === 'year') return String(date.getUTCFullYear());
  if (grain === 'quarter') return `Q${Math.floor(date.getUTCMonth() / 3) + 1} ${date.getUTCFullYear()}`;
  // Day, month, year, with the month's three-letter name ("Sep", where en-GB writes "Sept").
  const month = new Intl.DateTimeFormat('en-US', { month: 'short', timeZone: 'UTC' }).format(date);
  const year = date.getUTCFullYear();
  return grain === 'month' ? `${month} ${year}` : `${date.getUTCDate()} ${month} ${year}`;
}

/** Below this, a value is what adding up decimals leaves over, and reads as 0. */
export const LEFTOVER = 1e-9;

/**
 * A value with its thousands separated, to at most two decimals ("278,322", "3.42"), or below 1, to
 * three significant digits, so a small rate keeps its digits ("0.021", "0.00213").
 */
export const formatValue = (value: number): string => {
  const size = Math.abs(value);
  const small = size < 1 && size >= LEFTOVER;
  return new Intl.NumberFormat('en-US', small ? { maximumSignificantDigits: 3 } : { maximumFractionDigits: 2 }).format(value);
};

/** A change with its sign, as `formatValue` writes the value: "+1,234", "−56.5". */
export const formatChange = (value: number): string => `${value < 0 ? '−' : '+'}${formatValue(Math.abs(value))}`;

/** A multiple of the usual swing, to one decimal with no trailing ".0": "5.6", "7". */
export const swingMultiple = (z: number): string => String(Math.round(Math.abs(z) * 10) / 10);

/**
 * The detail a chart's tooltip shows for an unusual bucket, beside its label: which way it moved, and
 * how far, as the panel's rows say it ("↑ 5.6× usual swing"). The panel explains the rest.
 */
export function unusualDetail (bucket: Pick<FlaggedBucket, 'z'>): string {
  return `${bucket.z > 0 ? '↑' : '↓'} ${swingMultiple(bucket.z)}× usual swing`;
}
