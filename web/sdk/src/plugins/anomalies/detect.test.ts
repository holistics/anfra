import { describe, expect, it } from 'vitest';
import {
  bucketEnd, detectAnomalies, grainOf, periodTime, shownLower, zonedInstant, type SkillRow,
} from './detect';

const WEEK = 7 * 86_400_000;
const START = Date.UTC(2026, 0, 5);
const weekAt = (at: number) => new Date(START + at * WEEK).toISOString().slice(0, 10);

/** The skill's rows: `normal` unless a z says otherwise, with a range of ±3 around 100. */
function rows (values: (number | null)[], z: Record<number, number> = {}, options: { from?: number, verdicts?: Record<number, string> } = {}): SkillRow[] {
  const from = options.from ?? 3;
  return values.map((actual, at) => {
    const judged = at >= from;
    const zAt = z[at] ?? (judged ? 0.5 : null);
    return {
      bucket: weekAt(at),
      actual,
      expected: judged ? 100 : null,
      lower: judged ? 70 : null,
      upper: judged ? 130 : null,
      z: actual === null ? null : zAt,
      verdict: options.verdicts?.[at] ?? (actual === null || !judged ? 'not assessed' : Math.abs(zAt!) > 3 ? 'unusual' : 'normal'),
    };
  });
}

describe('detectAnomalies', () => {
  it('takes the skill\'s verdicts, and the direction from the sign of its z score', () => {
    const { buckets, unusual, counts } = detectAnomalies(rows([100, 110, 100, 110, 100, 110, 100, 170, 100], { 7: 4.9 }), { grain: 'week' });
    expect(buckets.map((bucket) => bucket.verdict)).toEqual([...Array(6).fill('not-assessed'), 'normal', 'unusual', 'normal']);
    expect(unusual.map((bucket) => [bucket.at, bucket.direction])).toEqual([[weekAt(7), 'above']]);
    expect(counts).toEqual({
      above: 1, below: 0, rebounds: 0, assessed: 3,
    });
  });

  it('says why the opening buckets are not assessed: too little history', () => {
    const { buckets } = detectAnomalies(rows([1, 2, 3]), { grain: 'week' });
    expect(buckets.map((bucket) => bucket.reason)).toEqual(['history', 'history', 'history']);
  });

  it('judges no bucket with fewer than 6 earlier ones, as the skill says, whatever the query\'s verdict', () => {
    // The skill's query gives a verdict from the 4th bucket; the 5th is unusual by it.
    const { buckets, unusual } = detectAnomalies(rows([100, 100, 100, 100, 180, 100, 100], { 4: 5.6 }), { grain: 'week' });
    expect(buckets.map((bucket) => bucket.reason)).toEqual([...Array(6).fill('history'), undefined]);
    expect(buckets[6].verdict).toBe('normal');
    expect(unusual).toEqual([]);
  });

  it('reads a range of one value, after the opening buckets, as a series that never moved', () => {
    const flat = Array.from({ length: 8 }, () => 40).map((actual, at): SkillRow => ({
      bucket: weekAt(at), actual, expected: at ? 40 : null, lower: at ? 40 : null, upper: at ? 40 : null, z: null, verdict: 'not assessed',
    }));
    const detection = detectAnomalies(flat, { grain: 'week' });
    expect(detection.buckets.map((bucket) => bucket.reason)).toEqual([...Array(6).fill('history'), 'flat', 'flat']);
    expect(detection.unjudged).toBe('flat');
  });

  it('counts a swing back right after an unusual bucket as a rebound, not as above or below', () => {
    const detection = detectAnomalies(rows([100, 100, 100, 100, 100, 100, 100, 180, 100, 100], { 7: 5.6, 8: -3.8 }), { grain: 'week' });
    expect(detection.unusual.map((bucket) => [bucket.direction, !!bucket.rebound])).toEqual([['above', false], ['below', true]]);
    expect(detection.counts).toMatchObject({ above: 1, below: 0, rebounds: 1 });
  });

  it('reports only the buckets the chart shows, but judges a rebound by the bucket before it off the chart', () => {
    const series = rows([100, 100, 100, 100, 100, 100, 100, 180, 100, 100, 100], { 7: 5.6, 8: -3.8 });
    const fromWeek8 = START + 8 * WEEK;
    const detection = detectAnomalies(series, { grain: 'week', inWindow: (time) => time >= fromWeek8 });
    expect(detection.buckets.map((bucket) => bucket.at)).toEqual([weekAt(8), weekAt(9), weekAt(10)]);
    expect(detection.unusual).toEqual([expect.objectContaining({ at: weekAt(8), rebound: true })]);
    expect(detection.counts).toMatchObject({ above: 0, rebounds: 1, assessed: 3 });
  });

  it('leaves the series\' last bucket not assessed while it is still in progress', () => {
    const series = rows([100, 100, 100, 100, 100, 100, 100, 10], { 7: -6 });
    const lastStart = START + 7 * WEEK;
    expect(detectAnomalies(series, { grain: 'week', now: lastStart + 86_400_000 }).buckets[7]).toMatchObject({ verdict: 'not-assessed', reason: 'in-progress' });
    expect(detectAnomalies(series, { grain: 'week', now: lastStart + 8 * 86_400_000 }).buckets[7].verdict).toBe('unusual');
  });

  it('leaves every bucket that ends after now not assessed: a series of bookings has future ones', () => {
    const series = rows([100, 100, 100, 100, 100, 100, 100, 100, 10, 100, 100], { 8: -6 });
    const { buckets, unusual } = detectAnomalies(series, { grain: 'week', now: START + 8 * WEEK + 86_400_000 });
    expect(buckets.slice(6).map((bucket) => bucket.reason ?? bucket.verdict)).toEqual(['normal', 'normal', 'in-progress', 'in-progress', 'in-progress']);
    expect(unusual).toEqual([]);
  });

  it('counts as missing only the buckets the check has no row for, not those the chart hides', () => {
    const series = rows(Array.from({ length: 10 }, () => 100));
    const hidden = [START + 4 * WEEK, START + 5 * WEEK];
    const inWindow = (time: number) => !hidden.includes(time);
    expect(detectAnomalies(series, { grain: 'week', inWindow }).gaps).toEqual({ count: 0 });
    expect(detectAnomalies(series.filter((_, at) => at !== 7), { grain: 'week', inWindow }).gaps).toEqual({ count: 1, first: weekAt(7) });
  });

  it('ends the last bucket at midnight in the query\'s timezone, not in UTC', () => {
    const series = rows([100, 100, 100, 100, 100, 100, 100, 10], { 7: -6 });
    const end = START + 8 * WEEK;
    const at = (now: number, timeZone?: string) => detectAnomalies(series, { grain: 'week', now, timeZone }).buckets[7];
    // Two hours past midnight UTC: the week is over in UTC and in Ho Chi Minh City, not yet in New York.
    expect(at(end + 2 * 3_600_000).verdict).toBe('unusual');
    expect(at(end + 2 * 3_600_000, 'America/New_York')).toMatchObject({ verdict: 'not-assessed', reason: 'in-progress' });
    expect(at(end + 6 * 3_600_000, 'America/New_York').verdict).toBe('unusual');
    expect(at(end - 2 * 3_600_000, 'Asia/Ho_Chi_Minh').verdict).toBe('unusual');
  });

  it('reads a wall-clock time in a timezone as its instant, across a change of clocks', () => {
    const wall = Date.UTC(2026, 11, 2);
    expect(zonedInstant(wall, 'America/New_York')).toBe(Date.UTC(2026, 11, 2, 5));
    expect(zonedInstant(wall, 'Asia/Ho_Chi_Minh')).toBe(Date.UTC(2026, 11, 1, 17));
    // New York's clocks went forward on 8 Mar 2026: midnight after it is 4:00 UTC.
    expect(zonedInstant(Date.UTC(2026, 2, 9), 'America/New_York')).toBe(Date.UTC(2026, 2, 9, 4));
    expect(zonedInstant(wall, undefined)).toBe(wall);
    expect(zonedInstant(wall, 'Not/AZone')).toBe(wall);
  });

  it('gives a row with no value no verdict', () => {
    const { buckets } = detectAnomalies(rows([100, 110, 100, null, 110]), { grain: 'week' });
    expect(buckets[3]).toMatchObject({ verdict: 'not-assessed', reason: 'missing' });
  });

  it('knows when every value is zero or more, so the range is shown from zero', () => {
    expect(detectAnomalies(rows([1, 2, 3]), { grain: 'week' }).nonNegative).toBe(true);
    expect(detectAnomalies(rows([1, -2, 3]), { grain: 'week' }).nonNegative).toBe(false);
    expect(shownLower(-5, true)).toBe(0);
    expect(shownLower(-5, false)).toBe(-5);
  });
});

describe('what a detection notes', () => {
  const months = (values: number[], z: Record<number, number>) => values.map((actual, at): SkillRow => {
    const judged = at >= 3;
    return {
      bucket: new Date(Date.UTC(2023, at, 1)).toISOString().slice(0, 10),
      actual,
      expected: judged ? 100 : null,
      lower: judged ? 70 : null,
      upper: judged ? 130 : null,
      z: z[at] ?? (judged ? 0.5 : null),
      verdict: !judged ? 'not assessed' : Math.abs(z[at] ?? 0) > 3 ? 'unusual' : 'normal',
    };
  });

  it('counts the buckets with no row in the window, and names the first', () => {
    const series = rows([100, 110, 100, 110]).filter((_, at) => at !== 2);
    expect(detectAnomalies(series, { grain: 'week' }).gaps).toEqual({ count: 1, first: weekAt(2) });
    expect(detectAnomalies(rows([1, 2, 3]), { grain: 'week' }).gaps).toEqual({ count: 0 });
  });

  it('names an early flag that widened every later range', () => {
    const z = { 7: 5 };
    const series = rows(Array.from({ length: 14 }, () => 100), z);
    expect(detectAnomalies(series, { grain: 'week' }).widenedBy).toBe(weekAt(7));
    expect(detectAnomalies(rows(Array.from({ length: 14 }, () => 100), { 13: 5 }), { grain: 'week' }).widenedBy).toBeUndefined();
  });

  it('names the month flagged in different years', () => {
    const detection = detectAnomalies(months(Array.from({ length: 24 }, () => 100), { 11: 4, 23: 5 }), { grain: 'month' });
    expect(detection.seasonal).toBe('Dec');
    expect(detectAnomalies(rows([100, 100, 100, 100, 180], { 4: 5 }), { grain: 'week' }).seasonal).toBeUndefined();
  });

  it('says why nothing was judged: too little history', () => {
    expect(detectAnomalies(rows([1, 2, 3]), { grain: 'week' }).unjudged).toBe('history');
    expect(detectAnomalies(rows([100, 110, 100, 110, 100, 110]), { grain: 'week' }).unjudged).toBe('history');
    expect(detectAnomalies(rows([100, 110, 100, 110, 100, 110, 100]), { grain: 'week' }).unjudged).toBeUndefined();
  });
});

describe('grains', () => {
  const at = (...dates: string[]) => dates.map((date) => periodTime(date)!);

  it('reads the grain from the usual step between buckets', () => {
    expect(grainOf(at('2026-01-01', '2026-01-02', '2026-01-03'))).toBe('day');
    expect(grainOf(at('2026-01-05', '2026-01-12', '2026-01-19'))).toBe('week');
    expect(grainOf(at('2026-01-01', '2026-02-01', '2026-03-01', '2026-04-01'))).toBe('month');
    expect(grainOf(at('2026-01-01', '2026-04-01', '2026-07-01'))).toBe('quarter');
    expect(grainOf(at('2024-01-01', '2025-01-01', '2026-01-01'))).toBe('year');
    expect(grainOf(at('2026-01-01', '2026-01-04'))).toBeUndefined();
    expect(grainOf(at('2026-01-01'))).toBeUndefined();
  });

  it('reads timestamps as rows carry them', () => {
    expect(periodTime('2026-03-01T00:00:00Z')).toBe(Date.UTC(2026, 2, 1));
    expect(periodTime('2026-03-01 00:00:00')).toBe(Date.UTC(2026, 2, 1));
    expect(periodTime('APAC')).toBeUndefined();
  });

  it('ends a month at the next month\'s start', () => {
    expect(bucketEnd(Date.UTC(2026, 0, 1), 'month')).toBe(Date.UTC(2026, 1, 1));
    expect(bucketEnd(Date.UTC(2026, 0, 1), 'quarter')).toBe(Date.UTC(2026, 3, 1));
  });
});
