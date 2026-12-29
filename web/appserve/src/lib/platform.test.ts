import { expect, it } from 'vitest';
import { platformOf } from './platform';

it('is the web unless the address says the desktop app', () => {
  expect(platformOf('?platform=desktop').sidebar).toBe(false);
  expect(platformOf('').sidebar).toBe(true);
  expect(platformOf('?platform=toString').sidebar).toBe(true);
});
