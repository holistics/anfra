import { describe, expect, it } from 'vitest';
import { numberFormatter, valueFormatOf } from './numberFormat';
import type { ValueFormat } from './types';

const write = (format: ValueFormat, value: number) => numberFormatter(format)!(value);

describe('numberFormatter', () => {
  it('writes a currency before the number', () => {
    expect(write('[$$]#,###0', 278322.17)).toBe('$278,322');
    expect(write('[$€]#,###0.00', 54)).toBe('€54.00');
    expect(write('[$A$]#,###', 12345)).toBe('A$12,345');
  });

  it('writes a currency or unit after the number', () => {
    expect(write('#,###[$€]', 1236)).toBe('1,236€');
    expect(write('#,### [$VND]', 12345)).toBe('12,345 VND');
    expect(write('#,###0.0[$ GiB]', 3.25)).toBe('3.3 GiB');
  });

  it('groups thousands, with or without #,###', () => {
    expect(write('#,###', 586347)).toBe('586,347');
    expect(write('0.00', 123456789.0123)).toBe('123,456,789.01');
  });

  it('writes as many decimals as the pattern has, rounding half up', () => {
    expect(write('#,###0.00', 532.255)).toBe('532.26');
    expect(write('#,###0.00', 1.005)).toBe('1.01');
    expect(write('#,###0.0', 7)).toBe('7.0');
    expect(write('#,###', 0.5)).toBe('1');
  });

  it('writes two decimals when the pattern has no integer part or decimals', () => {
    expect(write('[$$]', 1234.5)).toBe('$1,234.50');
  });

  it('multiplies by 100 for %, and only adds the sign for \\%', () => {
    expect(write('#,###0.0%', 12.3456)).toBe('1,234.6%');
    expect(write('#,###0.0\\%', 12.3456)).toBe('12.3%');
    expect(write('#,###%', 0.125669)).toBe('13%');
  });

  it('shows no currency with a percent', () => {
    expect(write('[$$]#,###0.00%', 0.5)).toBe('50.00%');
  });

  it('scales by a thousand, a million or a billion', () => {
    expect(write('#,###0.000,"K"', 124412.4)).toBe('124.412K');
    expect(write('#,###0.000,,"M"', 157698)).toBe('0.158M');
    expect(write('#,###0.00,,,"B"', 123456000555.55)).toBe('123.46B');
    expect(write('[$$]#,###0.0,"K"', 123456.55)).toBe('$123.5K');
    expect(write('#,###0.0,"K" [$$]', 123456.55)).toBe('123.5K $');
    expect(write('[$$]#,###0.00,,"\\M"', 1234567)).toBe('$1.23M');
  });

  it('picks the scale for "A" by the value, the next one up when rounding reaches 1,000', () => {
    expect(write('#,###0.00"A"', 500)).toBe('500.00');
    expect(write('#,###0.00"A"', 1234)).toBe('1.23K');
    expect(write('#,###0.00"A"', 1234000)).toBe('1.23M');
    expect(write('#,###0.0"A"', 1500000000)).toBe('1.5B');
    expect(write('#,###0.00"A"', 999999)).toBe('1.00M');
    expect(write('#,###0.000"A"', 999999)).toBe('999.999K');
    expect(write('[$$]#,###0.00"A"', -1234567)).toBe('-$1.23M');
  });

  it('uses the full form\'s separators', () => {
    expect(write({ pattern: '#,###0.00', groupSeparator: '.', decimalSeparator: ',' }, 53255.255)).toBe('53.255,26');
    expect(write({ pattern: '#,###', groupSeparator: ' ' }, 543213)).toBe('543 213');
    expect(write({ pattern: '#,###0.00"A"', groupSeparator: '.', decimalSeparator: ',' }, 1234567)).toBe('1,23M');
  });

  it('writes a negative number\'s sign before its currency', () => {
    expect(write('[$$]#,###', -12345)).toBe('-$12,345');
    expect(write('#,###0.0%', -0.25)).toBe('-25.0%');
  });

  it('writes zero', () => {
    expect(write('[$$]#,###0', 0)).toBe('$0');
    expect(write('#,###0.00,"K"', 0)).toBe('0.00K');
  });

  it('writes the number as it is for "none"', () => {
    expect(write('none', 123456.99)).toBe('123456.99');
    expect(write('none', -0.1)).toBe('-0.1');
  });

  it('reads no pattern it does not fully understand, so the caller writes the number its own way', () => {
    expect(numberFormatter('[>=1000]#,##0,"K";0')).toBeUndefined();
    expect(numberFormatter('MMMM')).toBeUndefined();
    expect(numberFormatter('#,###0.00 dollars')).toBeUndefined();
    expect(numberFormatter('')).toBeUndefined();
  });
});

describe('valueFormatOf', () => {
  it('keeps a pattern, and the full form with the separators Holistics allows', () => {
    expect(valueFormatOf('[$$]#,###0')).toBe('[$$]#,###0');
    expect(valueFormatOf({ pattern: '#,###', groupSeparator: ' ', decimalSeparator: ',' })).toEqual({ pattern: '#,###', groupSeparator: ' ', decimalSeparator: ',' });
    expect(valueFormatOf({ pattern: '#,###', other: 1 })).toEqual({ pattern: '#,###' });
  });

  it('drops a format of another shape', () => {
    expect(valueFormatOf(undefined)).toBeUndefined();
    expect(valueFormatOf(3)).toBeUndefined();
    expect(valueFormatOf({ groupSeparator: ',' })).toBeUndefined();
    expect(valueFormatOf({ pattern: '#,###', groupSeparator: '_' })).toBeUndefined();
  });
});
