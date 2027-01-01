import { describe, expect, it, vi } from 'vitest';
import type { InspectedApp } from '../../common/types';
import type { Snapshot } from '../../host/snapshot';
import { salesDataset, testUser } from '../../app/testSupport';
import { createHost } from '../../host/runtime';
import { corePlugin } from '../../plugins/core';
import { followView, viewOf } from './contextUpdates';

const country = { operator: 'is', values: ['Brazil'] };

const app = {
  name: '',
  hasChanges: true,
  declaration: {
    queries: { kpis: { dataset: 'ecommerce', aql: 'explore {}' }, trend: { dataset: 'ecommerce', aql: 'explore {}' } },
    filters: { country: { label: 'Country' } },
    dateDrills: { grain: { label: 'Grain' } },
    mappings: [],
  },
  controls: {
    country: { kind: 'filter', condition: country, isDirty: false, suggestedOptions: [{ value: 'Vietnam' }] },
    grain: { kind: 'dateDrill', condition: { operator: 'none' }, isDirty: true },
  },
  queries: {
    kpis: { state: 'success', rowCount: 1, columns: [], debug: { fromCache: false, executedAql: 'explore {} | where(country)', executedSql: 'select 1' } },
    trend: { state: 'error', rowCount: 0, columns: [], debug: { fromCache: false, executedAql: 'the last run' }, error: { message: 'No such field.', stack: 'at trend' } },
  },
  appliedSelection: { source: 'byStatus', fields: ['status'], rowCount: 1, conditions: [{ field: 'orders.status', operator: 'is', values: ['shipped'] }], lossy: false },
} as unknown as InspectedApp;
const snapshot: Snapshot = { apps: [app], structure: { nodes: [], usage: {} } };

const call = { query: 'explore {}', dataset: 'ecommerce', input: { timezone: 'Asia/Ho_Chi_Minh' }, call_origin: { data_app: { id: 'apps/sales.html', query: 'kpis' } } };
const callOf = () => call;

describe('viewOf', () => {
  it('says how the Data App is filtered, and the call behind each number', () => {
    const view = JSON.parse(JSON.stringify(viewOf('apps/sales.html', 'Sales', snapshot, callOf)));
    expect(view).toEqual({
      app: 'apps/sales.html',
      title: 'Sales',
      controls: [
        { name: 'country', label: 'Country', condition: country },
        { name: 'grain', label: 'Grain', condition: { operator: 'none' }, not_applied_yet: true },
      ],
      selections: [{ query: 'byStatus', conditions: [{ field: 'orders.status', operator: 'is', values: ['shipped'] }] }],
      queries: [
        { name: 'kpis', state: 'success', call, row_count: 1 },
        { name: 'trend', state: 'error', row_count: 0, error: 'No such field.' },
      ],
    });
  });
});

/** followView over a mounted Data App: what it told, and `report`, which posts a snapshot as the frame does. */
function follow () {
  const host = createHost({ plugins: [corePlugin({ submitQuery: vi.fn(), fieldSuggestions: vi.fn() })], frameScript: 'x' });
  const mounted = host.mount({
    container: document.body, definition: '', datasets: { sales: salesDataset }, user: testUser,
  });
  const tell = vi.fn();
  followView(mounted, 'apps/sales.html', 'Sales', callOf, tell);
  const report = (apps: InspectedApp[]) => window.dispatchEvent(new MessageEvent('message', {
    data: { type: 'anfra:event', name: 'anfra.snapshot', payload: { ...snapshot, apps } },
    source: mounted.frame.contentWindow,
  }));
  return { tell, report, panel: mounted.panel };
}

describe('followView', () => {
  it('tells each change once, without opening the panel', () => {
    const { tell, report, panel } = follow();
    expect(tell).not.toHaveBeenCalled();
    report([app]);
    report([app]);
    expect(tell).toHaveBeenCalledOnce();
    expect(tell.mock.calls[0][0]).toContain('"Brazil"');
    report([]);
    expect(tell).toHaveBeenCalledTimes(2);
    expect(panel.open).toBe(false);
  });

  it('tells a new filter at once, and its queries when they have all finished', () => {
    const { tell, report } = follow();
    const run = (value: string, kpis: string, trend: string) => report([{
      ...app,
      controls: { country: { ...app.controls.country, condition: { operator: 'is', values: [value] } } },
      queries: { kpis: { ...app.queries.kpis, state: kpis }, trend: { ...app.queries.trend, error: undefined, state: trend } },
    } as unknown as InspectedApp]);
    run('Brazil', 'success', 'success');
    tell.mockClear();

    run('Vietnam', 'executing', 'executing');
    expect(tell).toHaveBeenCalledOnce();
    expect(tell.mock.calls[0][0]).toContain('"Vietnam"');
    run('Vietnam', 'success', 'executing');
    expect(tell).toHaveBeenCalledOnce();
    run('Vietnam', 'success', 'success');
    expect(tell).toHaveBeenCalledTimes(2);

    run('Peru', 'executing', 'executing');
    run('Chile', 'executing', 'executing');
    expect(tell).toHaveBeenCalledTimes(4);
    expect(tell.mock.calls[3][0]).toContain('"Chile"');
  });
});
