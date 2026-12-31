import { describe, expect, it } from 'vitest';
import type { DatasetDescriptor, QueryRequest } from '../../common/types';
import {
  comparisonOf, fieldCatalog, findField, isMeasureField,
} from './breakdown';

const field = (name: string, type: string, extra: Record<string, unknown> = {}) => ({
  name, label: name[0].toUpperCase() + name.slice(1), type, is_custom_measure: false, ...extra,
});
const dataset = {
  id: 'sales',
  name: 'sales',
  data_models: [
    {
      id: 'orders',
      name: 'orders',
      label: 'Orders',
      fields: [field('ordered_at', 'date'), field('country', 'text'), field('status', 'text'), field('amount', 'number'),
        field('secret', 'text', { is_hidden: true }), field('region_param', 'text', { is_param: true }), field('total', 'text', { is_custom_measure: true })],
    },
    { id: 'products', name: 'products', fields: [field('id', 'number')] },
    { id: 'customers', name: 'customers', label: 'Customers', fields: [field('segment', 'text')] },
    { id: 'regions', name: 'regions', label: 'Regions', fields: [field('region', 'text')] },
    { id: 'tickets', name: 'tickets', label: 'Tickets', fields: [field('priority', 'text')] },
  ],
  metrics: [],
  relationships: [
    { from: 'orders.customer_id', to: 'customers.id', type: 'many_to_one', active: true, direction: 'one_way' },
    { from: 'customers.region_id', to: 'regions.id', type: 'many_to_one', active: true, direction: 'one_way' },
    { from: 'tickets.customer_id', to: 'customers.id', type: 'many_to_one', active: false, direction: 'one_way' },
  ],
} as DatasetDescriptor;
const input = (filters: QueryRequest['input']['filters'] = []): QueryRequest['input'] => ({
  filters, conditions: [], sorts: [], dateDrills: [],
});

describe('isMeasureField', () => {
  it('is a metric of the dataset, or a measure of one of its models', () => {
    expect(['revenue', 'orders.total', 'orders.country', 'gone.field'].map((id) => isMeasureField(dataset, id))).toEqual([true, true, false, false]);
  });
});

describe('fieldCatalog', () => {
  it('lists each model\'s text dimensions a reader can see, and holds a field the chart narrows to one value', () => {
    const catalog = fieldCatalog(dataset, { time: 'orders.ordered_at', input: input([{ field: 'orders.status', operator: 'is', values: ['paid'] }]) });
    expect(catalog).toEqual([
      {
        model: 'orders',
        label: 'Orders',
        fields: [{ id: 'orders.country', label: 'Country' }, { id: 'orders.status', label: 'Status', fixed: 'The chart shows paid only' }],
      },
      { model: 'customers', label: 'Customers', fields: [{ id: 'customers.segment', label: 'Segment' }] },
      // Joined through customers. Tickets' relationship is inactive, so its fields aren't offered.
      { model: 'regions', label: 'Regions', fields: [{ id: 'regions.region', label: 'Region' }] },
    ]);
    expect(findField(catalog, 'customers.segment')?.label).toBe('Segment');
    expect(findField(catalog, 'orders.amount')).toBeUndefined();
  });

  it('holds no field to one value through a cross-filter\'s "or"', () => {
    const catalog = fieldCatalog(dataset, { time: 'orders.ordered_at', input: input([{ or: [{ filters: [{ field: 'orders.status', operator: 'is', values: ['paid'] }] }] }]) });
    expect(findField(catalog, 'orders.status')?.fixed).toBeUndefined();
  });

  it('is empty without the dataset', () => {
    expect(fieldCatalog(undefined, { time: 'orders.ordered_at', input: input() })).toEqual([]);
  });
});

describe('comparisonOf', () => {
  it('pairs each value\'s measure in the bucket before and in the bucket, keeping a value either one lacks', () => {
    const answer = {
      columns: [{ name: 'bucket' }, { name: 'segment' }, { name: 'value' }],
      values: [
        ['2026-09-07T00:00:00Z', 'Vietnam', '40000'],
        ['2026-08-31T00:00:00Z', 'Vietnam', '24000'],
        ['2026-09-07T00:00:00Z', 'Singapore', '15000'],
        ['2026-08-31T00:00:00Z', 'Singapore', '15500'],
        ['2026-08-31T00:00:00Z', 'Thailand', '9000'],
        ['2026-09-07T00:00:00Z', null, '10'],
      ],
    } as never;
    expect(comparisonOf(answer, {
      field: 'orders.country', label: 'Country', previousAt: '2026-08-31', at: '2026-09-07',
    })).toEqual({
      field: 'orders.country',
      label: 'Country',
      previousAt: '2026-08-31',
      at: '2026-09-07',
      segments: [
        { value: 'Vietnam', previous: 24000, current: 40000 },
        { value: 'Singapore', previous: 15500, current: 15000 },
        { value: null, previous: null, current: 10 },
        { value: 'Thailand', previous: 9000, current: null },
      ],
    });
  });
});
