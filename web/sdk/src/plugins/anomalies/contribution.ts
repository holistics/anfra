/**
 * How a bucket's change splits across a field's values, by the analyze-contribution skill
 * (skills: native-skills/system/holistics-common/analyze-contribution, with its null-safety rules):
 *
 * - The net change is the measure's own, from a query without the field (the check's), never the
 *   sum of the values' changes: `delta = current - previous`, and the % change is `|delta| /
 *   previous` (0 when there is no previous value).
 * - Each value's change is `current - previous`, a missing value counting as 0, and its share is its
 *   change over the net change. Values are ranked by their change, not its size: the biggest drops
 *   first for a drop, the biggest rises first for a rise. No weighting by volume.
 * - A value moving with the net change drives it; one moving against it offsets it.
 * - A share over 100% reads as "N× the net change".
 * - A value with rows in one bucket only is new, or gone.
 * - Shares of a measure that isn't a sum (a rate, an average) add up only roughly.
 * Pure.
 */
import { LEFTOVER } from './findings';
import type { Comparison } from './breakdown';

/** The measure's change from the bucket before to the bucket, from the check's own query. */
export interface NetChange {
  previous: number;
  current: number;
  delta: number;
  /** The change as a share of the previous value, unsigned, in percent; 0 when there was none. */
  percent: number;
}

/** One value of a field, with its change and its share of the net change. */
export interface ValueChange {
  value: string | null;
  /** As the query answered: null where the value has no rows. */
  previous: number | null;
  current: number | null;
  delta: number;
  /** Its change over the net change, in percent: positive for a driver, negative for an offset. */
  share: number;
  impact: 'driver' | 'offset' | 'neutral';
  /** It has rows in the bucket but not the one before; or the other way round. */
  isNew: boolean;
  gone: boolean;
}

/** A field's values ranked by their change, its top driver, and whether the shares add up. */
export interface FieldContribution {
  field: string;
  label: string;
  values: ValueChange[];
  /** The value driving the net change most, if any value drives it. */
  top?: ValueChange;
  /** Its values add up to the measure's total in both buckets, so their shares do too. */
  additive: boolean;
}

const orZero = (value: number | null | undefined) => value ?? 0;

/** The net change from `previous` to `current`, a missing value counting as 0. */
export function netChange (previous: number | null | undefined, current: number | null | undefined): NetChange {
  const before = orZero(previous);
  const now = orZero(current);
  const delta = now - before;
  return {
    previous: before, current: now, delta, percent: before === 0 ? 0 : (Math.abs(delta) / Math.abs(before)) * 100,
  };
}

/** How much a sum may miss the total by and still count as adding up: rounding in the warehouse. */
const ADDS_UP = 0.005;

/** Whether `parts` add up to `total`. A total of about 0 allows for what adding up its largest part leaves over. */
function addsUp (parts: readonly number[], total: number): boolean {
  const sum = parts.reduce((so, part) => so + part, 0);
  const largest = parts.reduce((so, part) => Math.max(so, Math.abs(part)), 0);
  return Math.abs(sum - total) <= Math.max(ADDS_UP * Math.abs(total), LEFTOVER * Math.max(largest, 1));
}

/** The field's values ranked by their change against `net`. Undefined when the net change is 0, which has nothing to split. */
export function contributionOf (comparison: Comparison, net: NetChange): FieldContribution | undefined {
  if (net.delta === 0) return undefined;
  const rising = net.delta > 0;
  const values = comparison.segments.map((segment): ValueChange => {
    const delta = orZero(segment.current) - orZero(segment.previous);
    return {
      value: segment.value,
      previous: segment.previous,
      current: segment.current,
      delta,
      share: (delta / net.delta) * 100,
      impact: delta === 0 ? 'neutral' : (delta > 0) === rising ? 'driver' : 'offset',
      isNew: segment.previous === null && segment.current !== null,
      gone: segment.current === null && segment.previous !== null,
    };
  });
  values.sort((a, b) => (rising ? b.delta - a.delta : a.delta - b.delta));
  const top = values[0]?.impact === 'driver' ? values[0] : undefined;
  return {
    field: comparison.field,
    label: comparison.label,
    values,
    ...(top ? { top } : {}),
    additive: addsUp(values.map((value) => orZero(value.previous)), net.previous) && addsUp(values.map((value) => orZero(value.current)), net.current),
  };
}

/** A share as the skill shows it: "85%", or "2.3× the net change" past 100%. */
export function shareLabel (share: number): { percent: string } | { times: string } {
  const size = Math.abs(share);
  // Rounded as it is shown, so a sum's last digits don't make a share of 100% a multiple.
  if (Math.round(size) > 100) return { times: `${(Math.round(size / 10) / 10).toLocaleString('en-US')}×` };
  return { percent: `${size.toLocaleString('en-US', { maximumFractionDigits: size < 10 ? 1 : 0 })}%` };
}

/** The field whose top driver drives the most of the net change, as the skill ranks fields. */
export function keyFinding (fields: readonly FieldContribution[]): FieldContribution | undefined {
  let best: FieldContribution | undefined;
  for (const field of fields) {
    if (field.top && (!best?.top || field.top.share > best.top.share)) best = field;
  }
  return best;
}
