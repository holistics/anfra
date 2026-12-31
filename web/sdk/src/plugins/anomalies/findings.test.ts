import { describe, expect, it } from 'vitest';
import { formatChange, formatValue } from './findings';

describe('formatValue', () => {
  it('writes at most two decimals, and thousands separated', () => {
    expect([278322, 3.4249, -1234.5, 1, 0].map(formatValue)).toEqual(['278,322', '3.42', '-1,234.5', '1', '0']);
  });

  it('keeps three significant digits below 1, so a small rate shows, and what adding up decimals leaves over is 0', () => {
    expect([0.021, 0.002134, 0.5, -0.0456789, 0.1 + 0.2 - 0.3].map(formatValue)).toEqual(['0.021', '0.00213', '0.5', '-0.0457', '0']);
    expect([0.002, -0.002].map(formatChange)).toEqual(['+0.002', '−0.002']);
  });
});
