import { describe, expect, it, vi } from 'vitest';
import { coreClient } from './client';
import { loadDatasets, toDescriptor } from './datasets';
import type { components } from './schema';

type ShowDataset = components['schemas']['ShowDataset'];

const sales: ShowDataset = {
  kind: 'dataset',
  fqn: 'shop.sales',
  name: 'sales',
  label: 'Sales',
  models: [{
    fqn: 'shop.orders',
    name: 'orders',
    label: 'Orders',
    fields: [
      { fqn: 'shop.orders.status', name: 'status', label: 'Status', role: 'dimension', type: 'text', hidden: false },
      { fqn: 'shop.orders.total', name: 'total', role: 'measure', type: 'number', aggregation: 'sum', hidden: false },
      { fqn: 'shop.sales.big', name: 'big', role: 'dimension', type: 'truefalse', hidden: false, definedInDataset: true },
    ],
  }],
  metrics: [{ fqn: 'shop.sales.revenue', name: 'revenue', label: 'Revenue', role: 'metric', type: 'number', hidden: false }],
  relationships: [
    { name: 'buyer', from: 'shop.orders.user_id', to: 'shop.users.id', type: 'many_to_one', active: true, direction: 'one_way' },
    { from: 'shop.orders.id', to: 'shop.refunds.order_id', type: 'one_to_one', active: false, direction: 'two_way' },
  ],
};

describe('toDescriptor', () => {
  it('names a dataset and its models by fqn, as queries do', () => {
    expect(toDescriptor(sales)).toEqual({
      id: 'shop.sales',
      name: 'shop.sales',
      label: 'Sales',
      data_models: [{
        id: 'shop.orders',
        name: 'shop.orders',
        label: 'Orders',
        fields: [
          { name: 'status', label: 'Status', type: 'text', is_custom_measure: false },
          { name: 'total', type: 'number', is_custom_measure: true },
          { name: 'big', type: 'truefalse', is_custom_measure: false, defined_in_dataset: true },
        ],
      }],
      metrics: [{ name: 'revenue', label: 'Revenue', type: 'number' }],
      relationships: [
        { name: 'buyer', from: 'shop.orders.user_id', to: 'shop.users.id', type: 'many_to_one', active: true, direction: 'one_way' },
        { from: 'shop.orders.id', to: 'shop.refunds.order_id', type: 'one_to_one', active: false, direction: 'two_way' },
      ],
    });
  });

  it('marks a hidden field and a param', () => {
    const [model] = sales.models!;
    const descriptor = toDescriptor({
      ...sales,
      models: [{
        ...model,
        fields: [
          { fqn: 'shop.orders.secret', name: 'secret', role: 'dimension', type: 'text', hidden: true },
          { fqn: 'shop.orders.cutoff', name: 'cutoff', role: 'param', type: 'date', hidden: false },
        ],
      }],
    });
    expect(descriptor.data_models[0].fields).toEqual([
      { name: 'secret', type: 'text', is_custom_measure: false, is_hidden: true },
      { name: 'cutoff', type: 'date', is_custom_measure: false, is_param: true },
    ]);
  });

  it('keeps a field\'s and a metric\'s format, a pattern or the full form, and drops one of another shape', () => {
    const [model] = sales.models!;
    const descriptor = toDescriptor({
      ...sales,
      models: [{
        ...model,
        fields: [
          { fqn: 'shop.orders.total', name: 'total', role: 'measure', type: 'number', hidden: false, format: { pattern: '#,###0.00', groupSeparator: '.', decimalSeparator: ',' } },
          { fqn: 'shop.orders.rate', name: 'rate', role: 'dimension', type: 'number', hidden: false, format: 42 },
        ],
      }],
      metrics: [{ fqn: 'shop.sales.revenue', name: 'revenue', role: 'metric', type: 'number', hidden: false, format: '[$$]#,###0' }],
    });
    expect(descriptor.data_models[0].fields).toEqual([
      { name: 'total', type: 'number', is_custom_measure: true, format: { pattern: '#,###0.00', groupSeparator: '.', decimalSeparator: ',' } },
      { name: 'rate', type: 'number', is_custom_measure: false },
    ]);
    expect(descriptor.metrics).toEqual([{ name: 'revenue', type: 'number', format: '[$$]#,###0' }]);
  });
});

describe('toDescriptor permissions', () => {
  it('keeps the mark of a dataset the host cut down, and adds none otherwise', () => {
    expect(toDescriptor({ ...sales, permissions: { read: 'partial', can_query: false } }).permissions)
      .toEqual({ read: 'partial', can_query: false });
    expect('permissions' in toDescriptor(sales)).toBe(false);
  });
});

describe('loadDatasets', () => {
  function api (status: number, body: unknown) {
    const sent: unknown[] = [];
    const fetchImpl = vi.fn(async (input: Request) => {
      sent.push(await input.clone().json());
      return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
    });
    return { client: coreClient('http://host/api', fetchImpl as unknown as typeof fetch), sent };
  }

  it('shows the repo once, and keys its datasets by fqn', async () => {
    const { client, sent } = api(200, {
      object: { kind: 'repo', datasets: [sales] },
      diagnostics: [{ filePath: 'x.aml', message: 'broken' }],
    });
    const loaded = await loadDatasets(client);
    expect(sent).toEqual([{}]);
    expect(Object.keys(loaded.datasets)).toEqual(['shop.sales']);
    expect(loaded.diagnostics).toEqual([{ filePath: 'x.aml', message: 'broken' }]);
  });

  it.each(['partial', 'none'] as const)('keeps a dataset marked %s, even with no models', async (read) => {
    const cut: ShowDataset = { kind: 'dataset', fqn: 'shop.hr', name: 'hr', permissions: { read, can_query: false } };
    const { client } = api(200, { object: { kind: 'repo', datasets: [cut] }, diagnostics: [] });
    const loaded = await loadDatasets(client);
    expect(loaded.datasets['shop.hr']).toMatchObject({ name: 'shop.hr', data_models: [], permissions: { read } });
  });

  it('names the Data App it loads for, only when told', async () => {
    const { client, sent } = api(200, { object: { kind: 'repo', datasets: [sales] }, diagnostics: [] });
    await loadDatasets(client, undefined, { dataApp: { id: 'apps/sales.html' } });
    await loadDatasets(client);
    expect(sent).toEqual([{ call_origin: { data_app: { id: 'apps/sales.html' } } }, {}]);
  });

  it('leaves out a dataset shown only in outline, whose diagnostic says why', async () => {
    const why = { message: 'Dataset "shop.broken" can\'t be shown in full: boom' };
    const { client } = api(200, {
      object: { kind: 'repo', datasets: [sales, { kind: 'dataset', fqn: 'shop.broken', name: 'broken' }] },
      diagnostics: [why],
    });
    const loaded = await loadDatasets(client);
    expect(Object.keys(loaded.datasets)).toEqual(['shop.sales']);
    expect(loaded.diagnostics).toEqual([why]);
  });

  it('fails as the API does', async () => {
    const { client } = api(500, { error: { code: 'internal_server_error', scope: 'server', message: 'Something went wrong.' } });
    await expect(loadDatasets(client)).rejects.toThrow('Something went wrong.');
  });
});
