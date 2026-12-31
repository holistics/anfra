import { describe, expect, it } from 'vitest';
import type { Comparison } from './breakdown';
import {
  contributionOf, keyFinding, netChange, shareLabel,
} from './contribution';

const comparison = (segments: Comparison['segments'], field = 'orders.country', label = 'Country'): Comparison => ({
  field, label, previousAt: '2026-08-31', at: '2026-09-07', segments,
});

describe('netChange', () => {
  it('is the change from the bucket before and its share of it, a missing value counting as 0', () => {
    expect(netChange(200, 250)).toEqual({ previous: 200, current: 250, delta: 50, percent: 25 });
    expect(netChange(200, 150)).toMatchObject({ delta: -50, percent: 25 });
    expect(netChange(null, 40)).toEqual({ previous: 0, current: 40, delta: 40, percent: 0 });
    expect(netChange(-200, -150)).toMatchObject({ delta: 50, percent: 25 });
  });
});

describe('contributionOf', () => {
  it('ranks a rise\'s values by their change, biggest rise first, with each one\'s share of the net change', () => {
    const net = netChange(100, 150);
    const result = contributionOf(comparison([
      { value: 'SG', previous: 30, current: 25 },
      { value: 'VN', previous: 50, current: 100 },
      { value: 'TH', previous: 20, current: 25 },
    ]), net)!;
    expect(result.values.map((v) => [v.value, v.delta, v.share, v.impact])).toEqual([
      ['VN', 50, 100, 'driver'], ['TH', 5, 10, 'driver'], ['SG', -5, -10, 'offset'],
    ]);
    expect(result.top?.value).toBe('VN');
    expect(result.additive).toBe(true);
  });

  it('ranks a drop\'s values biggest drop first, counts a missing value as 0, and flags new and gone values', () => {
    const net = netChange(100, 60);
    const result = contributionOf(comparison([
      { value: 'new', previous: null, current: 10 },
      { value: 'gone', previous: 30, current: null },
      { value: 'VN', previous: 70, current: 50 },
    ]), net)!;
    expect(result.values.map((v) => [v.value, v.delta, v.share])).toEqual([['gone', -30, 75], ['VN', -20, 50], ['new', 10, -25]]);
    expect(result.values.map((v) => [v.isNew, v.gone])).toEqual([[false, true], [false, false], [true, false]]);
  });

  it('says when the values don\'t add up to the total, as a rate\'s don\'t', () => {
    const result = contributionOf(comparison([{ value: 'a', previous: 0.2, current: 0.3 }, { value: 'b', previous: 0.4, current: 0.5 }]), netChange(0.3, 0.4))!;
    expect(result.additive).toBe(false);
    // A small rate too: the parts add up to twice the total.
    const small = contributionOf(comparison([{ value: 'a', previous: 0.003, current: 0.003 }, { value: 'b', previous: 0.001, current: 0.004 }]), netChange(0.002, 0.0035))!;
    expect(small.additive).toBe(false);
  });

  it('takes parts that cancel out to about 0 as adding up to it', () => {
    const result = contributionOf(comparison([{ value: 'a', previous: 1e9 + 0.1, current: 5 }, { value: 'b', previous: -1e9, current: 5 }, { value: 'c', previous: -0.1, current: 0 }]), netChange(0, 10))!;
    expect(result.additive).toBe(true);
  });

  it('has nothing to split when the net change is 0, and no top value when none drives it', () => {
    expect(contributionOf(comparison([{ value: 'a', previous: 1, current: 2 }]), netChange(5, 5))).toBeUndefined();
    expect(contributionOf(comparison([{ value: 'a', previous: 10, current: 5 }]), netChange(5, 10))?.top).toBeUndefined();
  });
});

describe('shareLabel and keyFinding', () => {
  it('shows a share past 100% as a multiple of the net change', () => {
    expect(shareLabel(85.4)).toEqual({ percent: '85%' });
    expect(shareLabel(-7.25)).toEqual({ percent: '7.3%' });
    expect(shareLabel(230)).toEqual({ times: '2.3×' });
    // A sum's last digits aren't a multiple.
    expect(shareLabel(100.0000000001)).toEqual({ percent: '100%' });
  });

  it('is the field whose top value drives the most of the net change', () => {
    const net = netChange(100, 200);
    const country = contributionOf(comparison([{ value: 'VN', previous: 50, current: 130 }, { value: 'SG', previous: 50, current: 70 }]), net)!;
    const channel = contributionOf(comparison([{ value: 'web', previous: 60, current: 150 }, { value: 'app', previous: 40, current: 50 }], 'orders.channel', 'Channel'), net)!;
    expect(keyFinding([country, channel])?.label).toBe('Channel');
    expect(keyFinding([])).toBeUndefined();
  });
});
