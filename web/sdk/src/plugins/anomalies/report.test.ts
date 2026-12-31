import { describe, expect, it } from 'vitest';
import type { Detection } from './detect';
import { differencesOf } from './report';

const detection = (values: (number | null)[], unfinished = 0) => ({
  buckets: values.map((actual, at) => ({ at: `w${at}`, actual, verdict: 'normal', ...(at >= values.length - unfinished ? { reason: 'in-progress' } : {}) })),
}) as Detection;
const chart = (values: string[]) => new Map(values.map((value, at) => [`w${at}`, value]));
const NONE = { dates: false, other: false };

describe('differencesOf', () => {
  it('is the buckets whose value in the chart isn\'t the one checked, but for the last digits of a sum', () => {
    expect(differencesOf(detection([100, 200, 300, null]), chart(['100.0000001', '150', '300', 'null']), NONE)).toEqual(['w1']);
    expect(differencesOf(detection([null, 0]), chart(['5', '0']), NONE)).toEqual(['w0']);
  });

  it('takes no value in the chart, null or a division by zero, as the check\'s null, and what a sum leaves over as 0', () => {
    expect(differencesOf(detection([null, null, null, 0]), chart(['NaN', 'Infinity', 'null', '5.6e-14']), NONE)).toEqual([]);
    expect(differencesOf(detection([5]), chart(['NaN']), NONE)).toEqual(['w0']);
  });

  it('leaves out a bucket that isn\'t over, whose value still changes', () => {
    expect(differencesOf(detection([100, 200], 1), chart(['100', '190']), NONE)).toEqual([]);
  });

  it('allows for a date range cutting the first and last buckets short, but not when more than dates was dropped', () => {
    const [checked, shown] = [detection([100, 200, 300]), chart(['40', '200', '90'])];
    expect(differencesOf(checked, shown, { dates: true, other: false })).toEqual([]);
    expect(differencesOf(checked, shown, { dates: true, other: true })).toEqual(['w0', 'w2']);
    expect(differencesOf(checked, shown, NONE)).toEqual(['w0', 'w2']);
  });
});
