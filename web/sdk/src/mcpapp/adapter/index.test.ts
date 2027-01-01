import { expect, it, vi } from 'vitest';
import { coreClient } from '../../api/client';
import type { Snapshot } from '../../host/snapshot';
import { createAdapter } from './index';

const snapshot: Snapshot = { apps: [], structure: { nodes: [], usage: {} } };
const mounted = { onSnapshot: (listener: (s: Snapshot) => void) => { listener(snapshot); return () => {}; } };

function chatApp (capabilities: object) {
  return {
    callServerTool: vi.fn(async () => ({ content: [], structuredContent: { path: 'apps/sales.html', title: 'Sales', definition: '<p>' } })),
    updateModelContext: vi.fn(async () => ({})),
    getHostCapabilities: () => capabilities,
  };
}

it("calls the server's tools for the core API's client, and waits longer than the MCP SDK's minute", async () => {
  const app = chatApp({});
  const { data } = await coreClient('https://anfra.invalid', createAdapter(app).fetch).POST('/core.apps.get', { body: { app: 'apps/sales.html' } });
  expect(data?.definition).toBe('<p>');
  expect(app.callServerTool).toHaveBeenCalledWith({ name: 'core.apps.get', arguments: { app: 'apps/sales.html' } }, { signal: expect.anything(), timeout: 600_000 });
});

it('sends the model context only to a chat app that takes it', () => {
  const without = chatApp({});
  createAdapter(without).followView(mounted, 'apps/sales.html', 'Sales');
  expect(without.updateModelContext).not.toHaveBeenCalled();

  const taking = chatApp({ updateModelContext: {} });
  createAdapter(taking).followView(mounted, 'apps/sales.html', 'Sales');
  expect(taking.updateModelContext).toHaveBeenCalledExactlyOnceWith({ content: [{ type: 'text', text: expect.stringContaining('apps/sales.html') }] });
});
