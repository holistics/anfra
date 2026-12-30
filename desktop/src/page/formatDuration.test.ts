import { expect, it } from 'vitest';
import { formatDuration } from './formatDuration';

it('says a duration in its two largest units', () => {
  expect([200, 12_900, 185_000, 3_725_000].map(formatDuration)).toEqual(['1s', '12s', '3m 05s', '1h 02m']);
});
