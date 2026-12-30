import { expect, it } from 'vitest';
import { formatWhen } from './formatWhen';

it('says the time today, then the day', () => {
  const now = new Date(2026, 11, 25, 9, 30);
  expect(formatWhen(new Date(2026, 11, 25, 0, 5), now)).toBe('00:05');
  expect(formatWhen(new Date(2026, 11, 24, 23, 59), now)).toBe('Yesterday');
  expect(formatWhen(new Date(2026, 11, 3, 12, 0), now)).toBe('3 Dec');
});
