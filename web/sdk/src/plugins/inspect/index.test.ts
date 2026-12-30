import {
  afterEach, describe, expect, it, vi,
} from 'vitest';
import {
  byTestId, inspect, revenueResult, salesSnapshot, type Harness,
} from './tabs/testSupport';
import { viewUnderlyingDataPlugin } from '../view-underlying-data';

let harness: Harness | undefined;

afterEach(() => {
  harness?.unmount();
  harness = undefined;
  vi.restoreAllMocks();
});

describe('inspect', () => {
  it('opens the panel at Overview from its command, and lists its five tabs in order', async () => {
    harness = await inspect();
    expect(harness.host.tabs.map((t) => t.id)).toEqual(['inspect.overview', 'inspect.data', 'inspect.queries', 'inspect.structure', 'inspect.declaration']);
    // The SDK's Pick first, since Structure shows the selection.
    expect(harness.host.commands.map((c) => c.id)).toEqual(['panel.pick', 'core.refresh', 'inspect.toggle', 'inspect.reveal']);
    expect(harness.host.commands[2]).toMatchObject({ id: 'inspect.toggle', shortcut: 'Alt+Shift+I' });
    expect(harness.mounted.panel).toMatchObject({ open: true, tab: 'inspect.overview' });
  });

  it("logs the frame's calls with what they asked and a few rows, and not the host page's", async () => {
    harness = await inspect();
    const request = { dataset: 'sales', aql: 'explore sales {}', input: { filters: [], pagination: { page: 1, pageSize: 10 } } };
    await harness.frameCall('core.submitQuery', request);
    await harness.mounted.call('core.submitQuery', request);
    const entries = harness.state.requests.entries();
    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      call: 'core.submitQuery', caller: 'frame', status: 'ok', dataset: 'sales', aql: 'explore sales {}', input: request.input,
      numRows: 2, columns: ['region', 'revenue'], preview: revenueResult.values,
    });
  });

  it("logs a plugin's exploratory query once, as the query it runs, under the frame's stamp", async () => {
    harness = await inspect({ plugins: [viewUnderlyingDataPlugin()] });
    const request = { dataset: 'sales', aql: 'explore rows {}', input: { filters: [], pagination: { page: 1, pageSize: 10 } } };
    const stamp = { app: '', query: 'revenue', variant: 'underlying' };
    await harness.frameCall('view-underlying-data.fetchRows', request, stamp);
    await harness.frameCall('view-underlying-data.fetchRows', request, stamp);
    const entry = {
      call: 'core.submitQuery', caller: 'plugin view-underlying-data', status: 'ok', aql: 'explore rows {}', stamp, numRows: 2,
    };
    expect(harness.state.requests.entries()).toEqual([expect.objectContaining(entry), expect.objectContaining(entry)]);
  });

  it('logs a failed call as an error', async () => {
    harness = await inspect({ submitQuery: () => { throw new Error('warehouse down'); } });
    await expect(harness.frameCall('core.submitQuery', { dataset: 'sales', aql: 'x', input: {} })).rejects.toThrow();
    expect(harness.state.requests.entries()[0]).toMatchObject({ status: 'error', error: 'Error: warehouse down' });
  });

  it("counts on its command the errors the frame had while none of its tabs showed, until one does", async () => {
    harness = await inspect();
    const { mounted } = harness;
    const errors = () => mounted.commandState('inspect.toggle').errors;
    const changed = vi.fn();
    mounted.onCommandsChange(changed);
    await harness.tab('inspect.overview');
    harness.event('anfra.error', { kind: 'app.uncaught', message: 'seen as it happens' });
    expect(errors()).toBe(0);

    mounted.panel.hide();
    changed.mockClear();
    harness.event('anfra.error', { kind: 'app.uncaught', message: 'echarts is not defined' });
    harness.event('anfra.error', { kind: 'call.query', message: "apps/sales.html doesn't list dataset \"hr\"", entity: 'orders' });
    expect(errors()).toBe(2);
    expect(changed).toHaveBeenCalled();
    expect(mounted.commandState('inspect.toggle').pressed).toBe(false);

    mounted.panel.show('inspect.queries');
    expect(errors()).toBe(0);
    expect(mounted.commandState('inspect.toggle').pressed).toBe(true);
  });

  describe("the menu's Inspect", () => {
    const snapshot = salesSnapshot();
    const block = {
      kind: 'node', node: { ...snapshot.structure.nodes[0], children: [] }, ancestors: [], rect: { x: 0, y: 0, width: 1, height: 1 },
    };
    const rows = {
      kind: 'rows', app: '', query: 'orders', rows: [{ status: 'paid' }], fields: ['status'], conditions: [], node: block,
    };
    const card = (root: ShadowRoot, name: string) => byTestId(root, `table-/${name}`)!.querySelector('details')!;

    it("is offered on a chart's rows, and not on a block", async () => {
      harness = await inspect();
      expect(await harness.frameCall('anfra.menu', rows)).toEqual([{ id: 'inspect.reveal', label: 'Inspect' }]);
      expect(await harness.frameCall('anfra.menu', block)).toEqual([]);
    });

    it("reveals the rows' query on Data", async () => {
      harness = await inspect();
      harness.mounted.panel.hide();
      await harness.frameCall('anfra.run', { id: 'inspect.reveal', target: rows });
      expect(harness.mounted.panel).toMatchObject({ open: true, tab: 'inspect.data' });
      harness.post(snapshot);
      const { root } = await harness.tab('inspect.data');
      expect(card(root, 'orders').open).toBe(true);
      await vi.waitFor(() => expect(card(root, 'orders').classList.contains('flash')).toBe(true));
    });
  });
});
