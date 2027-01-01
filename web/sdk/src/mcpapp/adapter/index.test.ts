import { expect, it, vi } from 'vitest';
import { coreApiBackend } from '../../api/backend';
import { coreClient } from '../../api/client';
import type { Snapshot } from '../../host/snapshot';
import { createAdapter } from './index';

const path = 'apps/sales.html';
const result = { columns: [], result: { fields: [], records: [] }, has_more: false, timings: { steps: [], end_ms: 1 } };
const inspected = (name: string) => ({
  name, declaration: { queries: {}, filters: {}, dateDrills: {} }, controls: {}, queries: { revenue: { state: 'success', rowCount: 1 } },
});
const mountedWith = (...names: string[]) => ({
  onSnapshot: (listener: (s: Snapshot) => void) => {
    listener({ apps: names.map(inspected), structure: { nodes: [], usage: {} } } as unknown as Snapshot);
    return () => {};
  },
});

function chatApp (capabilities: object, structuredContent: object = result) {
  return {
    callServerTool: vi.fn(async (_call: object, options?: { signal?: AbortSignal }) => {
      options?.signal?.throwIfAborted();
      return { content: [], structuredContent: { ...structuredContent } };
    }),
    updateModelContext: vi.fn(async (_: { content?: unknown }) => ({})),
    getHostCapabilities: () => capabilities,
  };
}

it("calls the server's tools for the core API's client, and waits longer than the MCP SDK's minute", async () => {
  const app = chatApp({}, { path, title: 'Sales', definition: '<p>' });
  const { data } = await coreClient('https://anfra.invalid', createAdapter(app).fetch).POST('/core.apps.get', { body: { app: path } });
  expect(data?.definition).toBe('<p>');
  expect(app.callServerTool).toHaveBeenCalledWith({ name: 'core.apps.get', arguments: { app: path } }, { signal: expect.anything(), timeout: 600_000 });
});

it('sends the model context only to a chat app that takes it', () => {
  const without = chatApp({});
  createAdapter(without).followView(mountedWith(''), path, 'Sales');
  expect(without.updateModelContext).not.toHaveBeenCalled();

  const taking = chatApp({ updateModelContext: {} });
  createAdapter(taking).followView(mountedWith(''), path, 'Sales');
  expect(taking.updateModelContext).toHaveBeenCalledExactlyOnceWith({ content: [{ type: 'text', text: expect.stringContaining(path) }] });
});

it('gives the model the call each result came from, so that it gets the same numbers', async () => {
  const app = chatApp({ updateModelContext: {} });
  const adapter = createAdapter(app);
  const backend = coreApiBackend(coreClient('https://anfra.invalid', adapter.fetch), { dataApp: { id: path } });
  const input = { filters: [{ field: 'orders.country', operator: 'is' as const, values: ['Brazil'] }], conditions: [], sorts: [], dateDrills: [], timezone: 'Asia/Ho_Chi_Minh' };
  const run = (appName: string, aql: string, signal = new AbortController().signal) => (
    backend.submitQuery({ dataset: 'sales', aql, input, bustCache: true }, signal, { app: appName, query: 'revenue' }));
  await run('', 'the page');
  await run('builder', 'the builder');
  // Cancelled, so the result before it stays on screen.
  await expect(run('', 'cancelled', AbortSignal.abort())).rejects.toMatchObject({ name: 'AbortError' });

  adapter.followView(mountedWith('', 'builder'), path, 'Sales');
  const [{ text }] = app.updateModelContext.mock.calls[0][0].content as { text: string }[];
  const { queries } = JSON.parse(text.split('\n').at(-1)!);
  expect(queries.map((q: { call: unknown }) => q.call)).toEqual([
    { query: 'the page', dataset: 'sales', input, call_origin: { data_app: { id: path, query: 'revenue' } } },
    { query: 'the builder', dataset: 'sales', input, call_origin: { data_app: { id: path, app: 'builder', query: 'revenue' } } },
  ]);
});
