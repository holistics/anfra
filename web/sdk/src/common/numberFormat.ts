/**
 * A number in its field's format: the AML's number patterns (`[$$]#,###0`, `#,###0.0%`,
 * `#,###0.00,,"M"`), read as Holistics reads them, so a value shows the same in both. See
 * docs.holistics.io/reference/aml/number-format.
 */
import type { ValueFormat } from './types';

const GROUP_SEPARATORS = [',', '.', ' '];
const DECIMAL_SEPARATORS = [',', '.'];

/**
 * The format as `ValueFormat` types it, or undefined when it has another shape: a pattern, or an
 * object with a pattern and the separators Holistics allows.
 */
export function valueFormatOf (format: unknown): ValueFormat | undefined {
  if (typeof format === 'string') return format;
  if (typeof format !== 'object' || format === null) return undefined;
  const { pattern, groupSeparator, decimalSeparator } = format as Record<string, unknown>;
  if (typeof pattern !== 'string') return undefined;
  if (groupSeparator !== undefined && !GROUP_SEPARATORS.includes(groupSeparator as string)) return undefined;
  if (decimalSeparator !== undefined && !DECIMAL_SEPARATORS.includes(decimalSeparator as string)) return undefined;
  return {
    pattern,
    ...(groupSeparator !== undefined ? { groupSeparator: groupSeparator as ',' | '.' | ' ' } : {}),
    ...(decimalSeparator !== undefined ? { decimalSeparator: decimalSeparator as ',' | '.' } : {}),
  };
}

/**
 * A pattern's parts, in their order: a currency before, the integer part, the decimals, a percent
 * or a scale, a currency or unit after. The whole pattern must match, so a pattern with a part this
 * doesn't know (a conditional section, a date pattern) isn't read as something else.
 */
const PATTERN = /^(\[\$[^\]]+\])?(#+(?:,#+)*)?(0*(?:\.0*)?)(%|\\%|,"\\?K"|,,"\\?M"|,,,"\\?B"|"\\?A")?(\s?\[\$[^\]]+\])?$/;

const SCALES: Record<string, number> = { K: 3, M: 6, B: 9 };

/** The value as a decimal string times 10^shift, so formatting it rounds the decimal, not a binary fraction near it. */
function shifted (value: number, shift: number): string {
  const [digits, exponent = '0'] = String(value).split('e');
  return `${digits}e${Number(exponent) + shift}`;
}

/**
 * A function that writes a number in the format, or undefined when its pattern isn't one this
 * reads: the caller then writes the number its own way, rather than in a format the modeler didn't
 * mean. Read once, for every value written in it.
 *
 * As Holistics writes them: every number has its thousands grouped; a pattern with no integer part
 * or decimals has two decimals; a percent shows no currency; and a negative number has its sign
 * before the currency (`-$1,234`). A caller that writes the sign itself writes the absolute value.
 */
export function numberFormatter (format: ValueFormat): ((value: number) => string) | undefined {
  const { pattern, groupSeparator = ',', decimalSeparator = '.' } = typeof format === 'string' ? { pattern: format } : format;
  const separators = (parts: Intl.NumberFormatPart[]) => parts.map((part) => (part.type === 'group' ? groupSeparator : part.type === 'decimal' ? decimalSeparator : part.value)).join('');
  if (pattern.trim() === 'none') {
    const plain = new Intl.NumberFormat('en-US', { useGrouping: false, maximumFractionDigits: 20 });
    return (value) => separators(plain.formatToParts(shifted(value, 0) as Intl.StringNumericLiteral));
  }
  const match = PATTERN.exec(pattern);
  if (!match) return undefined;
  const [, before, integer, decimals, style, after] = match;
  if (!before && !integer && !decimals && !style && !after) return undefined;
  const places = integer || decimals ? (decimals.split('.')[1]?.length ?? 0) : 2;
  const digits = new Intl.NumberFormat('en-US', { minimumFractionDigits: places, maximumFractionDigits: places });
  const percent = style === '%' || style === '\\%';
  const letter = style && !percent ? style.replace(/[,"\\]/g, '') : '';
  const prefix = percent ? '' : (before?.slice(2, -1) ?? '');
  // A currency or unit after the number goes after the scale's letter, as Holistics writes it: "1.2K €".
  const unit = after ? after.replace('[$', '').slice(0, -1) : '';
  return (value) => {
    if (!Number.isFinite(value)) return String(value);
    const magnitude = Math.abs(value);
    let shift = style === '%' ? 2 : 0;
    let shownLetter = letter;
    if (letter === 'A') {
      // The scale the value's size calls for, the next one up when rounding takes it to 1,000.
      const tiers = ['', 'K', 'M', 'B'];
      let tier = magnitude >= 1e9 ? 3 : magnitude >= 1e6 ? 2 : magnitude >= 1e3 ? 1 : 0;
      if (tier < 3 && Number(digits.format(shifted(magnitude, -3 * tier) as Intl.StringNumericLiteral).replace(/,/g, '')) >= 1000) tier += 1;
      shift = -3 * tier;
      shownLetter = tiers[tier];
    } else if (letter) {
      shift = -SCALES[letter];
    }
    const text = separators(digits.formatToParts(shifted(magnitude, shift) as Intl.StringNumericLiteral));
    return `${value < 0 ? '-' : ''}${prefix}${text}${percent ? '%' : shownLetter + unit}`;
  };
}
