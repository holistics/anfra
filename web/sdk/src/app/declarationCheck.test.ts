import {
  afterEach, beforeEach, describe, expect, it, vi,
} from 'vitest';
import type { DeclarationJson } from '../common/types';
import { flush, testFrame } from './testFrame';

const wait = () => new Promise((resolve) => { setTimeout(resolve, 80); });
const revenue = { dataset: 'sales', aql: 'explore { measures { orders.revenue } }' };

let warn: ReturnType<typeof vi.spyOn>;
beforeEach(() => { warn = vi.spyOn(console, 'warn').mockImplementation(() => {}); });
afterEach(() => { vi.restoreAllMocks(); });
const warnings = () => warn.mock.calls.map(([message]: unknown[]) => String(message));

/** A page that declares `revenue`, and the declaration the server read from it. */
function page () {
  const frame = testFrame();
  const app = frame.anfra.createApp();
  const query = app.createQuery('revenue', revenue);
  const declared: DeclarationJson = JSON.parse(JSON.stringify({ apps: [app.toJSON()], problems: [] }));
  return { frame, app, query, declared };
}

describe('the check against the server\'s declaration', () => {
  it('says nothing of a page that creates only what it declares', async () => {
    const { frame, query, declared } = page();
    frame.emit('anfra.declaration', declared);
    await wait();
    query.update({ pageSize: 10 });
    await wait();
    expect(warnings()).toEqual([]);
  });

  it('warns once of what is created beyond it, and not of its mappings apart', async () => {
    const { frame, app, declared } = page();
    frame.emit('anfra.declaration', declared);
    await flush();
    const kpis = app.createQuery('kpis', revenue);
    const period = app.createDateDrill('period');
    app.mapControl(period, kpis, { field: 'orders.created_at' });
    await wait();
    expect(warnings()).toHaveLength(1);
    expect(warnings()[0]).toContain('can\'t use `kpis`, `period`, because the page doesn\'t create them as it loads.');

    kpis.remove();
    app.createQuery('kpis', revenue);
    await wait();
    expect(warnings()).toHaveLength(1);
  });

  it('warns of a mapping between what is declared', async () => {
    const { frame, app, query } = page();
    const period = app.createDateDrill('period');
    const declared = JSON.parse(JSON.stringify({ apps: [app.toJSON()], problems: [] }));
    app.mapControl(period, query, { field: 'orders.created_at' });
    frame.emit('anfra.declaration', declared);
    await wait();
    expect(warnings()[0]).toContain('can\'t use `period → revenue on orders.created_at`');
  });

  it('warns of a query whose AQL changed', async () => {
    const { frame, query, declared } = page();
    frame.emit('anfra.declaration', declared);
    await flush();
    query.update({ aql: 'explore { measures { orders.count } }' });
    await wait();
    expect(warnings()).toHaveLength(1);
    expect(warnings()[0]).toContain('can\'t run `revenue`, because the page changed its dataset or AQL');
  });

  it('warns of an app the declaration doesn\'t have', async () => {
    const { frame, declared } = page();
    frame.emit('anfra.declaration', declared);
    await flush();
    frame.anfra.createApp().createQuery('late', revenue);
    await wait();
    expect(warnings()[0]).toContain('`late`');
  });

  it('says only why, when the declaration couldn\'t be read in full', async () => {
    const { frame } = page();
    frame.emit('anfra.declaration', { apps: [], problems: [{ kind: 'script_error', message: 'TypeError: x is undefined', line: 12 }] });
    await wait();
    expect(warnings()).toEqual([expect.stringContaining('can\'t run any of this Data App\'s queries, because reading what it declares failed at line 12: TypeError: x is undefined')]);
  });
});
