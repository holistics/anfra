/**
 * What the frame half tells the host about one query's detection, for the panel's tab: the series
 * it judged, and its unusual buckets. The frame sends it with `anomalies.report`, so the host half
 * checks it (`checkReport`) as it checks any request a Data App makes up. Also the words both
 * halves write about it, so the chart and the panel say the same thing.
 */
import { invalidRequest } from '../../common/errors';
import { periodTime, type Grain } from './detect';

export interface ReportedBucket {
  at: string;
  actual: number;
  expected: number;
  lower: number;
  upper: number;
  /** Usual swings from the expected value, signed. */
  z: number;
  rebound: boolean;
  /** The bucket before it in the series, and its value (null when it has none): the net change a breakdown splits. */
  previousAt?: string;
  previous?: number | null;
}

export interface Findings {
  /** The query's app, by its index in the frame, and the query's name. */
  app: number;
  query: string;
  /** The block's label on the page, or the query's name. */
  title: string;
  /** The measure judged: its column, and its label. */
  measure: string;
  measureLabel: string;
  /** The dataset the chart queries: the reader's picks of fields to break a change down by are kept by it. */
  dataset?: string;
  /** The date field the series is by (`orders.ordered_at`): a filter on it narrows the chart's window, not the check. */
  timeField?: string;
  grain?: Grain;
  /** The first and the last bucket of the series. */
  from: string;
  to: string;
  k: number;
  /** How many buckets got a verdict, and how many didn't. */
  assessed: number;
  notAssessed: number;
  /** The first bucket on the chart that was judged, when those before it had too little history. */
  assessedFrom?: string;
  /** The last bucket, when it is still in progress and was left out. */
  inProgress?: string;
  /** Ranges are shown from zero. */
  nonNegative: boolean;
  /** Earliest first. */
  unusual: ReportedBucket[];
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

/**
 * What the frame sends: a query's findings, or null once its detection stopped. `cleared` says the
 * reader cleared it, which closes the panel showing it.
 */
export type Report = { app: number, query: string, findings: Findings | null, cleared?: boolean };

/** The most unusual buckets a report may carry, and the longest text in one. */
const MAX_UNUSUAL = 1000;
const MAX_TEXT = 200;

const isObject = (value: unknown): value is Record<string, unknown> => typeof value === 'object' && value !== null && !Array.isArray(value);
const GRAINS: readonly Grain[] = ['day', 'week', 'month', 'quarter', 'year'];

/** The report as sent, checked and copied; throws `invalid_request` on anything else. */
export function checkReport (request: unknown): Report {
  const fail = (what: string): never => { throw invalidRequest(`anomalies.report needs ${what}.`); };
  const text = (value: unknown, what: string): string => (typeof value === 'string' && value.length <= MAX_TEXT ? value : fail(what));
  const number = (value: unknown, what: string): number => (typeof value === 'number' && Number.isFinite(value) ? value : fail(what));
  const index = (value: unknown, what: string): number => (Number.isInteger(value) && (value as number) >= 0 ? value as number : fail(what));

  if (!isObject(request)) return fail('an object: { app, query, findings }');
  const app = index(request.app, 'app, the app\'s index');
  const query = text(request.query, 'query, the query\'s name');
  if (request.findings === null) return { app, query, findings: null, ...(request.cleared === true ? { cleared: true } : {}) };
  const f = request.findings;
  if (!isObject(f)) return fail('findings, an object or null');
  if (!Array.isArray(f.unusual) || f.unusual.length > MAX_UNUSUAL) fail(`findings.unusual, a list of at most ${MAX_UNUSUAL} buckets`);
  if (f.grain !== undefined && !GRAINS.includes(f.grain as Grain)) fail(`findings.grain, one of ${GRAINS.join(', ')}`);
  for (const key of ['inProgress', 'firstMissing', 'seasonal', 'widenedBy', 'timeField', 'dataset', 'assessedFrom'] as const) {
    if (f[key] !== undefined) text(f[key], `findings.${key}, text`);
  }
  if (f.unjudged !== undefined && f.unjudged !== 'history' && f.unjudged !== 'flat') fail('findings.unjudged, history or flat');
  if (f.flatValue !== undefined) number(f.flatValue, 'findings.flatValue, a number');
  const optional = (key: 'inProgress' | 'firstMissing' | 'seasonal' | 'widenedBy' | 'timeField' | 'dataset' | 'assessedFrom') => (f[key] !== undefined ? { [key]: f[key] as string } : {});
  return {
    app,
    query,
    findings: {
      app,
      query,
      title: text(f.title, 'findings.title'),
      measure: text(f.measure, 'findings.measure'),
      measureLabel: text(f.measureLabel, 'findings.measureLabel'),
      ...(f.grain !== undefined ? { grain: f.grain as Grain } : {}),
      from: text(f.from, 'findings.from'),
      to: text(f.to, 'findings.to'),
      k: number(f.k, 'findings.k'),
      assessed: index(f.assessed, 'findings.assessed, a count'),
      notAssessed: index(f.notAssessed, 'findings.notAssessed, a count'),
      ...optional('dataset'),
      ...optional('timeField'),
      ...optional('assessedFrom'),
      ...optional('inProgress'),
      ...optional('firstMissing'),
      ...optional('seasonal'),
      ...optional('widenedBy'),
      ...(f.unjudged !== undefined ? { unjudged: f.unjudged as 'history' | 'flat' } : {}),
      ...(f.flatValue !== undefined ? { flatValue: f.flatValue as number } : {}),
      missing: index(f.missing ?? 0, 'findings.missing, a count'),
      nonNegative: f.nonNegative === true,
      unusual: (f.unusual as unknown[]).map((bucket) => {
        if (!isObject(bucket)) return fail('findings.unusual to hold buckets');
        return {
          at: text(bucket.at, 'each unusual bucket\'s at'),
          actual: number(bucket.actual, 'each unusual bucket\'s actual'),
          expected: number(bucket.expected, 'each unusual bucket\'s expected'),
          lower: number(bucket.lower, 'each unusual bucket\'s lower'),
          upper: number(bucket.upper, 'each unusual bucket\'s upper'),
          z: number(bucket.z, 'each unusual bucket\'s z'),
          rebound: bucket.rebound === true,
          ...(bucket.previousAt !== undefined ? {
            previousAt: text(bucket.previousAt, 'each unusual bucket\'s previousAt, text'),
            previous: bucket.previous === null || bucket.previous === undefined ? null : number(bucket.previous, 'each unusual bucket\'s previous, a number or null'),
          } : {}),
        };
      }),
    },
  };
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

/** A value with its thousands separated, to at most two decimals: "278,322", "3.42". */
export const formatValue = (value: number): string => new Intl.NumberFormat('en-US', { maximumFractionDigits: 2 }).format(value);

/** A multiple of the usual swing, to one decimal with no trailing ".0": "5.6", "7". */
export const swingMultiple = (z: number): string => String(Math.round(Math.abs(z) * 10) / 10);

/**
 * The detail a chart's tooltip shows for an unusual bucket, beside its label: which way it moved, and
 * how far, as the panel's rows say it ("↑ 5.6× usual swing"). The panel explains the rest.
 */
export function unusualDetail (bucket: Pick<ReportedBucket, 'z'>): string {
  return `${bucket.z > 0 ? '↑' : '↓'} ${swingMultiple(bucket.z)}× usual swing`;
}
