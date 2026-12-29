import { describe, expect, it } from 'vitest';
import type { DatasetDescriptor } from '../../common/types';
import {
  acceptedKinds, addOf, appliedAql, breakdownsOf, changeNote, changeTo, EXCLUDED, hopsFrom, kindRule, namedByField, newHistory, openingsIn, pickerOptions,
  placedIn, redone, removalOf, undone, withChange, type FieldOption, type Opening,
} from './model';
import { exploreDimensions } from '../../app/aqlText';
import { parseSlots } from '../../app/slots';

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

/** Room for any number of breakdowns, of any kind. */
const rows: Opening = { slot: 'rows' };

describe('breakdownsOf', () => {
  it('labels a field from the dataset, with a date\'s grain, and any other formula by the result column', () => {
    const breakdowns = breakdownsOf('explore { dimensions { country: users.country, users.city, m: date_trunc(orders.created_at, "month"), f: concat(users.city, "!") } measures { n: count(orders.id) } }', dataset, [{ name: 'f', label: 'Loud city', semantic_type: 'text' }]);
    expect(breakdowns).toEqual([
      {
        name: 'country', expression: 'users.country', field: { model: 'users', field: 'country' }, label: 'Country', modelLabel: 'Users', kind: 'category',
      },
      {
        name: 'city', expression: 'users.city', field: { model: 'users', field: 'city' }, label: 'City', modelLabel: 'Users', kind: 'category',
      },
      {
        name: 'm', expression: 'date_trunc(orders.created_at, "month")', field: { model: 'orders', field: 'created_at' }, grain: 'month', label: 'Created_at (month)', modelLabel: 'Orders', kind: 'date',
      },
      {
        name: 'f', expression: 'concat(users.city, "!")', label: 'Loud city', kind: 'category',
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
    let history = withChange(newHistory(aql), addOf(option('products', 'category'), rows, new Set(['country'])));
    expect(exploreDimensions(appliedAql(history))!.map((entry) => entry.alias)).toEqual(['country', 'category']);
    history = withChange(history, removalOf(country));
    history = withChange(history, changeTo(country, option('users', 'city')));
    expect(exploreDimensions(appliedAql(history))).toEqual([{ alias: 'category', expression: 'products.category' }]);
  });

  it('groups a date by month where there was none, and keeps the grain of the date it replaces', () => {
    const shipped = option('orders', 'shipped_at', 'datetime');
    const swap = (dimension: string) => changeTo(breakdownsOf(`explore { dimensions { d: ${dimension} } }`, dataset)![0], shipped).expression;
    expect(swap('users.country')).toBe('date_trunc(orders.shipped_at, \'month\')');
    expect(swap('date_trunc(orders.created_at, "week")')).toBe('date_trunc(orders.shipped_at, \'week\')');
    expect(swap('orders.created_at')).toBe('orders.shipped_at');
    expect(addOf(shipped, rows, new Set()).expression).toBe('date_trunc(orders.shipped_at, \'month\')');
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

describe('namedByField', () => {
  const slots = parseSlots('x: country; series?: split').slots;
  const swap = (history: ReturnType<typeof newHistory>, name: string, model: string, field: string, type?: string) => withChange(history, changeTo(breakdownsOf(appliedAql(history), dataset)!.find((b) => b.name === name)!, option(model, field, type)));
  const named = (history: ReturnType<typeof newHistory>, measures: string[] = ['total'], within = slots) => {
    const { aql: text, renamed } = namedByField(history, within, measures);
    return [exploreDimensions(text)!.map((entry) => `${entry.alias}: ${entry.expression}`), renamed];
  };

  it('names a changed or added breakdown for its field, step after step, and leaves the AQL alone at the start', () => {
    const start = newHistory(aql);
    expect(namedByField(start, slots)).toEqual({ aql, renamed: {} });
    const city = swap(start, 'country', 'users', 'city');
    expect(named(city)).toEqual([['city: users.city'], { country: 'city' }]);
    const vip = swap(city, 'country', 'users', 'vip', 'truefalse');
    expect(named(vip)).toEqual([['vip: users.vip'], { country: 'vip' }]);
    const split = withChange(vip, addOf(option('orders', 'status'), { slot: 'series', column: 'split' }, new Set()));
    expect(named(split)).toEqual([['vip: users.vip', 'status: orders.status'], { country: 'vip', split: 'status' }]);
    expect(named(undone(split, 2))).toEqual([['city: users.city'], { country: 'city' }]);
    // Back to the field it had, by picking it.
    expect(named(swap(city, 'country', 'users', 'country'))).toEqual([['country: users.country'], {}]);
  });

  it('never takes a name another column has, or had first', () => {
    const history = withChange(swap(newHistory(aql), 'country', 'users', 'city'), addOf(option('users', 'country'), { slot: 'series', column: 'split' }, new Set()));
    expect(named(history)).toEqual([['city: users.city', 'country_2: users.country'], { country: 'city', split: 'country_2' }]);
    expect(named(swap(newHistory(aql), 'country', 'orders', 'status'), ['status'])).toEqual([['status_2: orders.status'], { country: 'status_2' }]);
  });

  it('keeps the names of a chart that declares no slots, or none for the column', () => {
    const city = swap(newHistory(aql), 'country', 'users', 'city');
    expect(namedByField(city, undefined)).toEqual({ aql: appliedAql(city), renamed: {} });
    expect(named(city, [], parseSlots('series?: split').slots)).toEqual([['country: users.city'], {}]);
  });

  it('renames the query\'s sorts with it, and keeps a name anything else in the query reads', () => {
    const sorted = aql.replace('\n}', '\n  sorts { country asc, total desc }\n}');
    expect(namedByField(swap(newHistory(sorted), 'country', 'users', 'city'), slots).aql).toContain('sorts { city asc, total desc }');
    const read = `${sorted} | filter(country is not null)`;
    const kept = namedByField(swap(newHistory(read), 'country', 'users', 'city'), slots);
    expect(kept.renamed).toEqual({});
    expect(kept.aql).toContain('sorts { country asc, total desc }');
  });

  it('takes a date back to its grain as unchanged, however the definition quoted it', () => {
    const dated = newHistory(aql.replace('users.country', 'date_trunc(orders.created_at, "month")'));
    const back = swap(swap(dated, 'country', 'users', 'city'), 'country', 'orders', 'created_at', 'datetime');
    expect(named(back)).toEqual([["country: date_trunc(orders.created_at, 'month')"], {}]);
  });
});

describe('changeNote', () => {
  const read = (dimensions: string) => breakdownsOf(`explore { dimensions { ${dimensions} } measures { n: count(orders.id) } }`, dataset)!;

  it('says what the changes come to, not each step', () => {
    const written = read('place: users.country, kind: products.category');
    expect(changeNote(written, read('place: users.city, kind: products.category'))).toBe('By City instead of Country');
    expect(changeNote(written, read('place: users.city, kind: orders.status'))).toBe('By City instead of Country, by Status instead of Category');
    expect(changeNote(written, written)).toBeUndefined();
    // The same grain, however it is quoted.
    expect(changeNote(read('m: date_trunc(orders.created_at, "month")'), read('m: date_trunc(orders.created_at, \'month\')'))).toBeUndefined();
  });

  it('names the models of two fields that read the same, and what was added or removed', () => {
    const [name] = read('n: islands.name');
    expect(changeNote([name], [{ ...name, expression: 'users.name', field: { model: 'users', field: 'name' }, modelLabel: 'Users' }])).toBe('By Users Name instead of Islands Name');
    expect(changeNote(read('a: users.country'), read('b: users.city'))).toBe('Without Country, also by City');
  });
});

describe('what a chart\'s slots allow', () => {
  const read = (dimensions: string, rest = '') => {
    const query = `explore { dimensions { ${dimensions} } measures { n: count(orders.id) } ${rest} }`;
    return { query, breakdowns: breakdownsOf(query, dataset)! };
  };
  const free = { paged: false, measures: new Set(['n']) };
  const chart = parseSlots('x(category date): place; series?: split').slots;
  const table = parseSlots('rows+').slots;
  const removable = (slots: typeof chart | undefined, { query, breakdowns }: ReturnType<typeof read>) => placedIn(slots, breakdowns, query).filter((b) => b.removable).map((b) => b.name);
  const one = read('place: users.country');
  const two = read('place: users.country, split: orders.status');

  it('is only a swap where none are declared', () => {
    expect(openingsIn(undefined, one.breakdowns, free)).toEqual([]);
    expect(placedIn(undefined, two.breakdowns, two.query)).toEqual(two.breakdowns);
  });

  it('fills an empty series under the column the chart reads, and empties it again, but never x', () => {
    const openings = openingsIn(chart, one.breakdowns, free);
    expect(openings).toEqual([{ slot: 'series', column: 'split' }]);
    expect(addOf(option('orders', 'status'), openings[0], new Set(['place'])).name).toBe('split');
    expect(openingsIn(chart, two.breakdowns, free)).toEqual([]);
    expect(removable(chart, two)).toEqual(['split']);
  });

  it('leaves the series empty in a paged query, and where a measure has its name', () => {
    expect(openingsIn(chart, one.breakdowns, { ...free, paged: true })).toEqual([]);
    expect(openingsIn(chart, one.breakdowns, { ...free, measures: new Set(['split']) })).toEqual([]);
    expect(openingsIn(table, one.breakdowns, { ...free, paged: true })).toHaveLength(1);
  });

  it('adds any number of rows, and removes any but the last', () => {
    expect(openingsIn(table, two.breakdowns, free)).toEqual([{ slot: 'rows' }]);
    expect(removable(table, two)).toEqual(['place', 'split']);
    expect(removable(table, one)).toEqual([]);
  });

  it('keeps a breakdown the rest of the query names, which would fail without it', () => {
    expect(removable(table, read('place: users.country, split: orders.status', 'sorts { split asc }'))).toEqual(['place']);
  });

  it('takes any kind of field, unless the slot lists the ones it takes', () => {
    const change = (slots: typeof chart) => ({ kind: 'change' as const, breakdown: placedIn(slots, one.breakdowns, one.query)[0] });
    expect([acceptedKinds(change(chart)), kindRule(change(chart))]).toEqual([['category', 'date'], 'Country can only change to a text or true/false or date field, so the chart can still draw it']);
    expect([acceptedKinds(change(table)), kindRule(change(table))]).toEqual([undefined, undefined]);
    const [opening] = openingsIn(parseSlots('rows(date)+: place').slots, one.breakdowns, free);
    expect(kindRule({ kind: 'add', opening })).toBe('The chart can only add a date field here');
  });

  it('is told in the tag as what it does to the chart', () => {
    expect(changeNote(placedIn(chart, one.breakdowns, one.query), placedIn(chart, two.breakdowns, two.query))).toBe('Split by Status');
    expect(changeNote(placedIn(table, one.breakdowns, one.query), placedIn(table, two.breakdowns, two.query))).toBe('Also by Status');
  });
});

describe('pickerOptions', () => {
  it('leaves keys out, of any type, unless the query groups by one', () => {
    const text = (name: string) => ({ name, label: name, type: 'text', is_custom_measure: false });
    const keyed = { ...dataset, data_models: [{ id: 9, name: 'orders', label: 'Orders', fields: [text('id'), text('order_id'), text('paid')] }] };
    const names = (query: string) => pickerOptions({ kind: 'add', opening: rows }, query, [], keyed).groups.flatMap((group) => group.fields.map((option) => option.ref.field));
    expect(names('explore { dimensions { x: orders.paid } }')).toEqual(['paid']);
    expect(names('explore { dimensions { x: orders.order_id } }')).toEqual(['order_id', 'paid']);
  });

  const [country] = breakdownsOf(aql, dataset)!;

  it('lists each model\'s visible dimensions, text first, greying out those the query has', () => {
    const { groups } = pickerOptions({ kind: 'change', breakdown: country }, aql, [country], dataset);
    expect(groups.map((group) => group.model)).toEqual(['orders', 'users', 'products', 'islands']);
    expect(groups[0].fields.map((f) => f.ref.field)).toEqual(['status', 'created_at', 'amount']);
    const users = groups[1].fields;
    expect(users.find((f) => f.ref.field === 'country')?.excluded).toBe(EXCLUDED);
    expect(users.find((f) => f.ref.field === 'city')?.excluded).toBeUndefined();
  });

  it('never greys out a date, which may be wanted at another grain', () => {
    const withDate = 'explore { dimensions { day: orders.created_at } measures { n: count(orders.id) } }';
    const breakdowns = breakdownsOf(withDate, dataset)!;
    const { groups } = pickerOptions({ kind: 'add', opening: rows }, withDate, breakdowns, dataset);
    expect(groups[0].fields.find((f) => f.ref.field === 'created_at')?.excluded).toBeUndefined();
  });

  const reasons = (query: string, columns: Parameters<typeof breakdownsOf>[2] = []) => {
    const breakdowns = breakdownsOf(query, dataset, columns)!;
    const { groups } = pickerOptions({ kind: 'change', breakdown: breakdowns[0] }, query, breakdowns, dataset);
    return Object.fromEntries(groups.flatMap((group) => group.fields).map((f) => [f.ref.field, f.excluded]));
  };

  it('offers every kind of field, whatever the breakdown is now', () => {
    const text = reasons(aql);
    expect([text.city, text.vip, text.created_at]).toEqual(Array(3).fill(undefined));
    const day = reasons('explore { dimensions { day: orders.created_at } measures { n: count(orders.id) } }');
    expect([day.status, day.amount]).toEqual([undefined, undefined]);
    // A formula, even before a result says what its values are.
    expect(reasons('explore { dimensions { m: next_month(orders.created_at) } }').status).toBeUndefined();
  });

  it('offers only the kinds the slot lists, and says why not the others', () => {
    const [breakdown] = placedIn(parseSlots('x(date): country').slots, [country], aql);
    const { groups } = pickerOptions({ kind: 'change', breakdown }, aql, [breakdown], dataset);
    const orders = Object.fromEntries(groups[0].fields.map((f) => [f.ref.field, f.excluded]));
    expect(orders.created_at).toBeUndefined();
    expect(orders.status).toBe('Country can only change to a date field, so the chart can still draw it');
  });

  it('suggests the nearest fields, and those the app\'s other queries use above them', () => {
    expect([...hopsFrom('users', dataset.relationships!)]).toEqual([['users', 0], ['orders', 1], ['products', 2]]);
    const { suggested } = pickerOptions({ kind: 'change', breakdown: country }, aql, [country], dataset, new Set(['products.category']));
    expect(suggested.map((f) => `${f.ref.model}.${f.ref.field}`)).toEqual(['products.category', 'users.city', 'users.vip', 'orders.status', 'orders.created_at']);
  });

  it('suggests nothing when fewer than two fields score', () => {
    const lonely: DatasetDescriptor = { ...dataset, data_models: [dataset.data_models[1]], relationships: [] };
    const breakdowns = breakdownsOf('explore { dimensions { country: users.country, users.city } measures { n: count(users.country) } }', lonely)!;
    const { suggested } = pickerOptions({ kind: 'change', breakdown: breakdowns[0] }, 'explore { dimensions { country: users.country, users.city } }', breakdowns, lonely);
    expect(suggested).toEqual([]);
  });
});
