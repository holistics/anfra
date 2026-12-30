import { afterEach, expect, it, vi } from 'vitest';
import { mount, unmountAll } from '@/test/mount';
import App from './App.vue';

afterEach(() => {
  unmountAll();
  vi.unstubAllGlobals();
  window.history.replaceState(null, '', '/');
});

it('only says that it loads until it knows the Data Apps', async () => {
  vi.stubGlobal('fetch', () => new Promise(() => {})); // the server has yet to answer
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener: () => {}, removeEventListener: () => {} }));
  window.history.replaceState(null, '', '/apps/sales?platform=desktop');
  const { host } = await mount(App);
  expect(host.querySelector('[data-slot="empty-state"]')).toBeNull();
  expect(host.querySelector('[data-testid="loading"]')).not.toBeNull();
});
