import { describe, expect, it } from 'vitest';
import type { DatasetDescriptor } from '../../common/types';
import {
  acceptedKinds, addOf, allowanceOf, appliedAql, breakdownsOf, canAdd, canRemove, changeNote, changeTo, EXCLUDED, hopsFrom, newHistory, pickerOptions,
  offered, redone, removalOf, undone, withChange, type FieldOption,
} from './model';
import { exploreDimensions } from '../../app/aqlText';

const field = (name: string, type: string, extra: object = {}) => ({
  name, label: name[0].toUpperCase() + name.slice(1), type, is_custom_measure: false, ...extra,
});

const dataset: DatasetDescriptor = {
  id: 1,
  name: 'sales',
  data_models: [
    {
      id: 1,
      name: 'orders',
      label: 'Orders',
      fields: [
        field('id', 'number'), field('status', 'text'), field('created_at', 'datetime'), field('amount', 'number'),
        field('total', 'number', { is_custom_measure: true }), field('secret', 'text', { is_hidden: true }),
      ],
    },
    { id: 2, name: 'users', label: 'Users', fields: [field('country', 'text'), field('city', 'text'), field('vip', 'truefalse')] },
    { id: 3, name: 'products', label: 'Products', fields: [field('category', 'text')] },
    { id: 4, name: 'islands', label: 'Islands', fields: [field('name', 'text')] },
  ],
  metrics: [],
  relationships: [
    { from: 'orders.user_id', to: 'users.id', type: 'many_to_one', active: true, direction: 'one_way' },
    { from: 'orders.product_id', to: 'products.id', type: 'many_to_one', active: true, direction: 'one_way' },
    { from: 'orders.island_id', to: 'islands.id', type: 'many_to_one', active: false, direction: 'one_way' },
  ],
};

const aql = 'explore {\n  dimensions { country: users.country }\n  measures { total: sum(orders.amount) }\n}';
const option = (model: string, name: string, type = 'text', label = name[0].toUpperCase() + name.slice(1)): FieldOption => ({
  ref: { model, field: name }, label, modelLabel: model[0].toUpperCase() + model.slice(1), type,
});

describe('breakdownsOf', () => {
  it('labels a field from the dataset, and an expression by the result column', () => {
    const breakdowns = breakdownsOf('explore { dimensions { country: users.country, users.city, m: date_trunc(orders.created_at, "month") } measures { n: count(orders.id) } }', dataset, [{ name: 'm', label: 'Month', semantic_type: 'date' }]);
    expect(breakdowns).toEqual([
      {
        name: 'country', expression: 'users.country', field: { model: 'users', field: 'country' }, label: 'Country', modelLabel: 'Users', kind: 'category',
      },
      {
        name: 'city', expression: 'users.city', field: { model: 'users', field: 'city' }, label: 'City', modelLabel: 'Users', kind: 'category',
      },
      {
        name: 'm', expression: 'date_trunc(orders.created_at, "month")', label: 'Month', kind: 'date',
      },
    ]);
  });
});

describe('changes and history', () => {
  const [country] = breakdownsOf(aql, dataset)!;

  it('keeps the column name when a breakdown changes, so the chart keeps reading it', () => {
    const history = withChange(newHistory(aql), changeTo(country, option('users', 'city')));
    expect(exploreDimensions(appliedAql(history))).toEqual([{ alias: 'country', expression: 'users.city' }]);
    expect(history.applied[0]).toMatchObject({ label: 'Breakdown changed: City', description: 'Changed Users Country to Users City' });
  });

  it('adds under a free name, removes, and skips a change whose breakdown is gone', () => {
    let history = withChange(newHistory(aql), addOf(option('products', 'category'), new Set(['country'])));
    expect(exploreDimensions(appliedAql(history))!.map((entry) => entry.alias)).toEqual(['country', 'category']);
    history = withChange(history, removalOf(country));
    history = withChange(history, changeTo(country, option('users', 'city')));
    expect(exploreDimensions(appliedAql(history))).toEqual([{ alias: 'category', expression: 'products.category' }]);
  });

  it('steps back and forward, and a new change drops what was undone', () => {
    const one = changeTo(country, option('users', 'city'));
    const two = changeTo(country, option('products', 'category'));
    let history = withChange(withChange(newHistory(aql), one), two);
    history = undone(history, 2);
    expect(history.applied).toEqual([]);
    expect(history.undone).toEqual([one, two]);
    expect(appliedAql(history)).toBe(aql);
    history = redone(history);
    expect(history.applied).toEqual([one]);
    history = withChange(history, two);
    expect(history.undone).toEqual([]);
  });
});

describe('changeNote', () => {
  const read = (dimensions: string) => breakdownsOf(`explore { dimensions { ${dimensions} } measures { n: count(orders.id) } }`, dataset)!;

  it('says what the changes come to, not each step', () => {
    const written = read('place: users.country, kind: products.category');
    expect(changeNote(written, read('place: users.city, kind: products.category'))).toBe('By City instead of Country');
    expect(changeNote(written, read('place: users.city, kind: orders.status'))).toBe('By City instead of Country, by Status instead of Category');
    expect(changeNote(written, written)).toBeUndefined();
  });

  it('names the models of two fields that read the same, and what was added or removed', () => {
    const [name] = read('n: islands.name');
    expect(changeNote([name], [{ ...name, expression: 'users.name', modelLabel: 'Users' }])).toBe('By Users Name instead of Islands Name');
    expect(changeNote(read('a: users.country'), read('b: users.city'))).toBe('Without Country, also by City');
  });
});

describe('what a chart allows', () => {
  const two = breakdownsOf('explore { dimensions { a: users.country, b: users.city } measures { n: count(orders.id) } }', dataset)!;
  const one = two.slice(0, 1);

  it('is change only with no attribute, nothing with off, and add and remove up to a number', () => {
    expect(allowanceOf(null)).toEqual({ enabled: true });
    expect(allowanceOf('off')).toEqual({ enabled: false });
    expect(allowanceOf('2')).toEqual({ enabled: true, max: 2 });
    expect(canAdd(allowanceOf(null), one)).toBe(false);
    expect(canRemove(allowanceOf(null), two)).toBe(false);
    expect(canAdd(allowanceOf('2'), one)).toBe(true);
    expect(canAdd(allowanceOf('2'), two)).toBe(false);
    expect(canRemove(allowanceOf('2'), two)).toBe(true);
    expect(canRemove(allowanceOf('2'), one)).toBe(false);
  });

  it('offers nothing on a query with no breakdown, unless one can be added', () => {
    expect(offered(allowanceOf(null), [])).toBe(false);
    expect(offered(allowanceOf(null), one)).toBe(true);
    expect(offered(allowanceOf('2'), [])).toBe(true);
    expect(offered(allowanceOf('off'), one)).toBe(false);
  });
});

describe('pickerOptions', () => {
  it('leaves text keys out, unless the query groups by one', () => {
    const text = (name: string) => ({ name, label: name, type: 'text', is_custom_measure: false });
    const keyed = { ...dataset, data_models: [{ id: 9, name: 'orders', label: 'Orders', fields: [text('id'), text('order_id'), text('paid')] }] };
    const names = (query: string) => pickerOptions({ kind: 'add' }, query, [], keyed).groups.flatMap((group) => group.fields.map((option) => option.ref.field));
    expect(names('explore { dimensions { x: orders.paid } }')).toEqual(['paid']);
    expect(names('explore { dimensions { x: orders.order_id } }')).toEqual(['order_id', 'paid']);
  });

  const [country] = breakdownsOf(aql, dataset)!;

  it('lists each model\'s visible dimensions, text first, greying out those the query has', () => {
    const { groups } = pickerOptions({ kind: 'change', breakdown: country }, aql, [country], dataset);
    expect(groups.map((group) => group.model)).toEqual(['orders', 'users', 'products', 'islands']);
    expect(groups[0].fields.map((f) => f.ref.field)).toEqual(['status', 'created_at', 'id', 'amount']);
    const users = groups[1].fields;
    expect(users.find((f) => f.ref.field === 'country')?.excluded).toBe(EXCLUDED);
    expect(users.find((f) => f.ref.field === 'city')?.excluded).toBeUndefined();
  });

  it('never greys out a date, which may be wanted at another grain', () => {
    const withDate = 'explore { dimensions { day: orders.created_at } measures { n: count(orders.id) } }';
    const breakdowns = breakdownsOf(withDate, dataset)!;
    const { groups } = pickerOptions({ kind: 'add' }, withDate, breakdowns, dataset);
    expect(groups[0].fields.find((f) => f.ref.field === 'created_at')?.excluded).toBeUndefined();
  });

  const reasons = (query: string, columns: Parameters<typeof breakdownsOf>[2] = []) => {
    const breakdowns = breakdownsOf(query, dataset, columns)!;
    const { groups } = pickerOptions({ kind: 'change', breakdown: breakdowns[0] }, query, breakdowns, dataset);
    return Object.fromEntries(groups.flatMap((group) => group.fields).map((f) => [f.ref.field, f.excluded]));
  };

  it('offers only fields of the breakdown\'s kind, text and true/false being one, and says why not', () => {
    const text = reasons(aql);
    expect([text.city, text.vip, text.status]).toEqual([undefined, undefined, undefined]);
    expect(text.created_at).toBe('Country can only change to a text or true/false field, so the chart can still draw it');
    expect(text.id).toBe(text.created_at);
    const day = reasons('explore { dimensions { day: orders.created_at } measures { n: count(orders.id) } }');
    expect(day.status).toBe('Created_at can only change to a date field, so the chart can still draw it');
  });

  it('takes a formula\'s kind from its result column, and offers nothing while that isn\'t known', () => {
    const month = 'explore { dimensions { m: date_trunc(orders.created_at, "month") } measures { n: count(orders.id) } }';
    const known = reasons(month, [{ name: 'm', label: 'Month', semantic_type: 'datetime' }]);
    expect(known.created_at).toBeUndefined();
    expect(known.status).toContain('a date field');
    expect([...acceptedKinds(breakdownsOf(month, dataset)![0])]).toEqual([]);
    expect([reasons(month).created_at, reasons(month).status]).toEqual(Array(2).fill('m can\'t be changed, because the type of its values isn\'t known'));
  });

  it('suggests the nearest fields, and those the app\'s other queries use above them', () => {
    expect([...hopsFrom('users', dataset.relationships!)]).toEqual([['users', 0], ['orders', 1], ['products', 2]]);
    const { suggested } = pickerOptions({ kind: 'change', breakdown: country }, aql, [country], dataset, new Set(['products.category']));
    expect(suggested.map((f) => `${f.ref.model}.${f.ref.field}`)).toEqual(['products.category', 'users.city', 'users.vip', 'orders.status']);
  });

  it('suggests nothing when fewer than two fields score', () => {
    const lonely: DatasetDescriptor = { ...dataset, data_models: [dataset.data_models[1]], relationships: [] };
    const breakdowns = breakdownsOf('explore { dimensions { country: users.country, users.city } measures { n: count(users.country) } }', lonely)!;
    const { suggested } = pickerOptions({ kind: 'change', breakdown: breakdowns[0] }, 'explore { dimensions { country: users.country, users.city } }', breakdowns, lonely);
    expect(suggested).toEqual([]);
  });
});
