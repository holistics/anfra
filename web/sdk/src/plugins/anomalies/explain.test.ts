import { describe, expect, it } from 'vitest';
import type { SkillRow } from './detect';
import { CHART_BUCKETS, explain } from './explain';
import { measureFormat } from './findings';

const row = (bucket: string, actual: number | null, judged?: { expected: number, lower: number, upper: number, z: number }): SkillRow => ({
  bucket,
  actual,
  expected: judged?.expected ?? null,
  lower: judged?.lower ?? null,
  upper: judged?.upper ?? null,
  z: judged?.z ?? null,
  verdict: judged ? (Math.abs(judged.z) > 3 ? 'unusual' : 'normal') : 'not assessed',
});

const OPTIONS = {
  grain: 'week' as const, measureLabel: 'Revenue', format: measureFormat(undefined), k: 3, nonNegative: true,
};

describe('explain', () => {
  it('works out the three steps from the skill\'s numbers', () => {
    const rows = [
      row('2026-01-05', 100),
      row('2026-01-12', 110),
      row('2026-01-19', 100),
      // Expected 104 with a swing of 5: the range is 89 to 119, and 140 is 7.2 swings off.
      row('2026-01-26', 140, {
        expected: 104, lower: 89, upper: 119, z: 7.2,
      }),
    ];
    expect(explain(rows, '2026-01-26', OPTIONS)).toMatchObject({
      previousAt: '2026-01-19',
      previous: 100,
      averageChange: 4,
      expected: 104,
      swing: 5,
      lower: 89,
      upper: 119,
      delta: 36,
      swings: 7.2,
      values: [{ value: 100 }, { value: 110 }, { value: 100 }, { value: 140 }],
      changes: [{ change: 10 }, { change: -10 }, { change: 40 }],
    });
  });

  it('draws at most the last buckets up to the one explained, and counts the whole history', () => {
    const rows = Array.from({ length: 200 }, (_, at) => row(`b${String(at).padStart(3, '0')}`, 100 + at, {
      expected: 100 + at, lower: 90 + at, upper: 110 + at, z: 0,
    }));
    const explanation = explain(rows, 'b150', OPTIONS)!;
    expect(explanation.values).toHaveLength(CHART_BUCKETS);
    expect(explanation.values.at(-1)?.at).toBe('b150');
    expect(explanation.changes.at(-1)?.at).toBe('b150');
    expect(explanation.totals).toEqual({ values: 151, changes: 150 });
  });

  it('draws the whole history when it fits, counting no change across a missing value', () => {
    const rows = [row('a', 100), row('b', null), row('c', 110), row('d', 100), row('e', 140, {
      expected: 104, lower: 89, upper: 119, z: 7.2,
    })];
    const explanation = explain(rows, 'e', OPTIONS)!;
    expect(explanation.values).toHaveLength(4);
    expect(explanation.totals).toEqual({ values: 4, changes: 2 });
  });

  it('explains nothing without a judgement: no previous bucket, no range, or no swing', () => {
    const rows = [row('a', 100), row('b', 110), row('c', 120, {
      expected: 120, lower: 120, upper: 120, z: 0,
    })];
    expect(explain(rows, 'a', OPTIONS)).toBeUndefined();
    expect(explain(rows, 'b', OPTIONS)).toBeUndefined();
    expect(explain(rows, 'c', OPTIONS)).toBeUndefined();
    expect(explain(rows, 'missing', OPTIONS)).toBeUndefined();
  });
});
