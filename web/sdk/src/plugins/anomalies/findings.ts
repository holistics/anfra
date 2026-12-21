/**
 * What detection found in one measure of a chart, as the panel shows it: the series it judged, and
 * its unusual buckets. Also the words the chart's annotations and the panel both write about it, so
 * they say the same thing.
 */
import type { ColumnMeta, DatasetDescriptor, ValueFormat } from '../../common/types';
import { numberFormatter } from '../../common/numberFormat';
import { periodTime, type FlaggedBucket, type Grain } from './detect';

/** How the panel writes a measure's numbers: its values, and the changes between them. */
export interface MeasureFormat {
  /** A value, in the measure's format when its field declares one it can read: "$278,322", else "278,322.17". */
  value: (value: number) => string;
  /** A change, its sign first: "+$1,234", "−56.5". */
  change: (value: number) => string;
}

export interface Findings {
  /** The measure judged: its column, and its label. */
  measure: string;
  measureLabel: string;
  /** How its values and changes are written. */
  format: MeasureFormat;
  grain?: Grain;
  /** The first and the last bucket of the series. */
  from: string;
  to: string;
  k: number;
  /** How many buckets got a verdict, and how many didn't. */
  assessed: number;
  notAssessed: number;
  /** The last bucket, when it is still in progress and was left out. */
  inProgress?: string;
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

/** A number with its thousands separated, to at most two decimals: "278,322", "3.42". How a number with no format of its own is written. */
export const plainNumber = (value: number): string => new Intl.NumberFormat('en-US', { maximumFractionDigits: 2 }).format(value);

/**
 * The format the dataset declares for a measure's column: its field's, or its metric's. None for
 * a measure the query writes itself (`sum(orders.amount)`): taking the format of a field inside it
 * would be a guess. The core names the field inside such a measure as its `fieldName`, and doesn't
 * always mark it `adhoc`, so the column must name the field and nothing more.
 */
export function columnFormat (dataset: DatasetDescriptor | undefined, column: ColumnMeta): ValueFormat | undefined {
  if (!dataset || column.adhoc) return undefined;
  const field = column.modelId ? `${column.modelId}.${column.fieldName}` : column.fieldName;
  if (column.expression !== undefined && column.expression.trim() !== field) return undefined;
  if (column.modelId) {
    return dataset.data_models.find((model) => model.name === column.modelId)?.fields.find((field) => field.name === column.fieldName)?.format;
  }
  return dataset.metrics.find((metric) => metric.name === column.fieldName)?.format;
}

/** How a measure's numbers are written in the format: as `plainNumber` writes them when there is none, or one that can't be read. */
export function measureFormat (format: ValueFormat | undefined): MeasureFormat {
  const value = (format === undefined ? undefined : numberFormatter(format)) ?? plainNumber;
  return { value, change: (change) => `${change < 0 ? '−' : '+'}${value(Math.abs(change))}` };
}

/** A multiple of the usual swing, to one decimal with no trailing ".0": "5.6", "7". */
export const swingMultiple = (z: number): string => String(Math.round(Math.abs(z) * 10) / 10);

/**
 * The detail a chart's tooltip shows for an unusual bucket, beside its label: which way it moved, and
 * how far, as the panel's rows say it ("↑ 5.6× usual swing"). The panel explains the rest.
 */
export function unusualDetail (bucket: Pick<FlaggedBucket, 'z'>): string {
  return `${bucket.z > 0 ? '↑' : '↓'} ${swingMultiple(bucket.z)}× usual swing`;
}
