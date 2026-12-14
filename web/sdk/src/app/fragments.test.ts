import { describe, expect, it } from 'vitest';
import { createSdk, type Sdk } from './sdk';
import { ValidationError } from '../common/errors';
import { salesDataset, stubBackend, testUser } from './testSupport';
import type { AqlFragment } from './fragments';

const sdk = (): Sdk => createSdk({
  datasets: { sales: salesDataset, crm: { ...salesDataset, id: 43, name: 'crm' } },
  user: testUser,
  backend: stubBackend().backend,
});

const Anfra = sdk();
const { aql } = Anfra;

let queries = 0;
function written (fragment: AqlFragment): string {
  queries += 1;
  return Anfra.createApp().createQuery(`q${queries}`, { dataset: 'sales', aql: fragment }).declaration.aql;
}

describe('Anfra.aql', () => {
  it('keeps the text as the source has it', () => {
    expect(written(aql`orders | select(orders.id)`)).toBe('orders | select(orders.id)');
    expect(written(aql`orders.status == "a\"b"`)).toBe('orders.status == "a\\"b"');
  });

  it('writes a string hole as a quoted AQL string, escaping what AQL needs', () => {
    expect(written(aql`orders.status == ${'completed'}`)).toBe('orders.status == "completed"');
    expect(written(aql`x == ${'say "hi"\\ok\n'}`)).toBe('x == "say \\"hi\\"\\\\ok\\n"');
    const separators = `a${String.fromCharCode(0x2028)}b${String.fromCharCode(0x2029)}c`;
    expect(written(aql`x == ${separators}`)).toBe('x == "a\\u2028b\\u2029c"');
  });

  it('writes numbers, booleans and null as AQL literals', () => {
    expect(written(aql`orders.amount > ${100.5} and ${-3}`)).toBe('orders.amount > 100.5 and -3');
    expect(written(aql`${true}, ${false}, ${null}`)).toBe('true, false, null');
  });

  it('writes a list as an AQL list of literals', () => {
    expect(written(aql`orders.status in ${['a', 'b"c']}`)).toBe('orders.status in ["a", "b\\"c"]');
    expect(written(aql`orders.id in ${[1, 2, null]}`)).toBe('orders.id in [1, 2, null]');
  });

  it('splices a fragment hole as AQL, however deep', () => {
    const status = aql`orders.status`;
    const completed = aql`${status} == ${'completed'}`;
    expect(written(aql`orders | where(${completed}) | select(${status})`))
      .toBe('orders | where(orders.status == "completed") | select(orders.status)');
  });

  it('refuses a value that has no AQL literal', () => {
    const refuses = (hole: unknown, message: RegExp) => expect(
      () => aql`x == ${hole as string}`,
    ).toThrow(message);
    refuses(undefined, /hole 1 is undefined/);
    refuses(Number.NaN, /hole 1 is NaN/);
    refuses(Infinity, /hole 1 is Infinity/);
    refuses({ a: 1 }, /hole 1 is a object/);
    refuses(new Date(0), /aql\.date, aql\.datetime or aql\.dateRange/);
    refuses(Anfra.dataset('sales'), /dataset handle 'sales'/);
    refuses([['a']], /item 0 is a list/);
    refuses([aql`x`], /item 0 is a fragment/);
  });

  it('refuses being called as a function', () => {
    expect(() => (aql as unknown as (text: string) => AqlFragment)('orders.status')).toThrow(/template tag/);
  });

  it("can't be written into a plain string", () => {
    expect(() => `${aql`orders.status`}`).toThrow(ValidationError);
  });
});

describe('aql.date, aql.datetime, aql.dateRange', () => {
  it('writes a date literal from a string or a Date, in UTC', () => {
    expect(written(aql.date('2024-03-31'))).toBe('@2024-03-31');
    expect(written(aql.date('2024-03-31 18:30:00'))).toBe('@2024-03-31');
    expect(written(aql.date(new Date(Date.UTC(2024, 2, 31, 23, 59))))).toBe('@2024-03-31');
  });

  it('writes a datetime literal', () => {
    expect(written(aql.datetime('2024-03-31T18:30'))).toBe('@2024-03-31 18:30:00');
    expect(written(aql.datetime('2024-03-31'))).toBe('@2024-03-31 00:00:00');
    expect(written(aql.datetime(new Date(Date.UTC(2024, 2, 31, 1, 2, 3))))).toBe('@2024-03-31 01:02:03');
  });

  it('writes an end-exclusive range, with times only when either end has one', () => {
    expect(written(aql`orders.created_at matches ${aql.dateRange('2024-01-01', '2024-02-01')}`))
      .toBe('orders.created_at matches @(2024-01-01 until 2024-02-01)');
    expect(written(aql.dateRange(new Date(Date.UTC(2024, 0, 1)), '2024-01-01 12:00:00')))
      .toBe('@(2024-01-01 00:00:00 until 2024-01-01 12:00:00)');
  });

  it('refuses what is not a date', () => {
    expect(() => aql.date('2024-02-30')).toThrow(/aql\.date was given "2024-02-30"/);
    expect(() => aql.date('31/03/2024')).toThrow(ValidationError);
    expect(() => aql.datetime('2024-03-31 25:00')).toThrow(ValidationError);
    expect(() => aql.date(new Date(Number.NaN))).toThrow(/invalid Date/);
    expect(() => aql.dateRange('2024-01-01', 5 as unknown as string)).toThrow(ValidationError);
  });
});

describe('aql.join and aql.raw', () => {
  it('joins fragments and values with a separator, a comma by default', () => {
    const columns = aql.join([aql`sum(orders.amount)`, aql`count(orders.id)`]);
    expect(written(aql`orders | select(${columns})`)).toBe('orders | select(sum(orders.amount), count(orders.id))');
    expect(written(aql.join([aql`a > ${1}`, aql`b`], ' and '))).toBe('a > 1 and b');
    expect(written(aql.join([1, 'x'], aql` or `))).toBe('1 or "x"');
    expect(written(aql`x${aql.join([])}`)).toBe('x');
  });

  it('writes raw text as it is', () => {
    expect(written(aql`orders.amount > ${aql.raw('100')}`)).toBe('orders.amount > 100');
    expect(() => aql.raw(5 as unknown as string)).toThrow(/aql\.raw takes a string/);
  });
});

describe('the entry points', () => {
  const fragmentApp = (strict: boolean) => {
    const app = Anfra.createApp({ title: 'Sales', strict });
    const sales = Anfra.dataset('sales');
    const revenue = app.createQuery('revenue', {
      dataset: sales,
      aql: aql`orders | select(orders.status, total: sum(orders.amount)) | where(orders.status in ${['paid', 'sent']})`,
    });
    const detail = app.createQuery('detail', { dataset: sales, aql: aql`orders | select(orders.id)`, pageSize: 10 });
    const status = app.createFilter('status', { dataset: sales, field: aql`orders.status`, label: 'Status' });
    const region = app.createFilter('region', { dataset: Anfra.dataset('crm'), field: aql`users.region` });
    app.mapControl(status, revenue, { field: aql`orders.status` });
    app.mapControl(region, detail, { field: aql`users.region` });
    return app;
  };

  const stringApp = () => {
    const app = Anfra.createApp({ title: 'Sales' });
    const revenue = app.createQuery('revenue', {
      dataset: 'sales',
      aql: 'orders | select(orders.status, total: sum(orders.amount)) | where(orders.status in ["paid", "sent"])',
    });
    const detail = app.createQuery('detail', { dataset: 'sales', aql: 'orders | select(orders.id)', pageSize: 10 });
    const status = app.createFilter('status', { dataset: 'sales', field: 'orders.status', label: 'Status' });
    const region = app.createFilter('region', { dataset: 'crm', field: 'users.region' });
    app.mapControl(status, revenue, { field: 'orders.status' });
    app.mapControl(region, detail, { field: 'users.region' });
    return app;
  };

  it('declare a fragment-built app as the same app written with strings', () => {
    expect(fragmentApp(false).toJSON()).toEqual(stringApp().toJSON());
    expect(fragmentApp(true).toJSON()).toEqual(stringApp().toJSON());
  });

  it('take fragments and handles in query.update and filter.update', () => {
    const app = Anfra.createApp({ strict: true });
    const query = app.createQuery('q', { dataset: Anfra.dataset('sales'), aql: aql`orders | select(orders.id)` });
    query.update({ dataset: Anfra.dataset('crm'), aql: aql`users | select(users.id)` });
    expect(query.declaration).toEqual({ dataset: 'crm', aql: 'users | select(users.id)' });

    const filter = app.createFilter('f', { dataset: Anfra.dataset('sales'), field: aql`orders.status` });
    filter.update({ dataset: Anfra.dataset('crm'), field: aql`users.region` });
    expect(filter.declaration).toEqual({ dataset: 'crm', field: 'users.region' });
    filter.update({ label: 'Region' });
    expect(filter.declaration).toEqual({ dataset: 'crm', field: 'users.region', label: 'Region' });
  });

  it('keep taking plain strings in an app that is not strict', () => {
    const json = stringApp().toJSON();
    expect(json.queries.revenue).toMatchObject({ dataset: 'sales' });
    expect(json.filters.status).toEqual({ dataset: 'sales', field: 'orders.status', label: 'Status' });
    expect(json.mappings).toHaveLength(2);
  });
});

describe('a strict app', () => {
  const strictApp = () => {
    const app = Anfra.createApp({ strict: true });
    const sales = Anfra.dataset('sales');
    const query = app.createQuery('q', { dataset: sales, aql: aql`orders | select(orders.id)` });
    const filter = app.createFilter('f', { dataset: sales, field: aql`orders.status` });
    return {
      app, sales, query, filter,
    };
  };

  const refuses = (call: () => unknown, message: RegExp) => {
    expect(call).toThrow(ValidationError);
    expect(call).toThrow(message);
  };

  it('refuses a plain-string aql or dataset in createQuery', () => {
    const { app, sales } = strictApp();
    refuses(
      () => app.createQuery('a', { dataset: sales, aql: 'orders | select(orders.id)' }),
      /createQuery\('a'\) was given a plain string as `aql`, but the app is strict\. Write it as an Anfra\.aql literal/,
    );
    refuses(
      () => app.createQuery('b', { dataset: 'sales', aql: aql`orders | select(orders.id)` }),
      /createQuery\('b'\) was given the string 'sales' as `dataset`, but the app is strict\. Pass a handle: dataset: Anfra\.dataset\('sales'\)/,
    );
  });

  it('refuses a plain-string aql or dataset in query.update', () => {
    const { query } = strictApp();
    refuses(() => query.update({ aql: 'orders | select(orders.amount)' }), /Query 'q' update was given a plain string as `aql`/);
    refuses(() => query.update({ dataset: 'crm' }), /Query 'q' update was given the string 'crm' as `dataset`/);
    expect(query.declaration.aql).toBe('orders | select(orders.id)');
  });

  it('refuses a plain-string field or dataset in createFilter and filter.update', () => {
    const { app, sales, filter } = strictApp();
    refuses(() => app.createFilter('g', { dataset: sales, field: 'orders.status' }), /createFilter\('g'\) was given a plain string as `field`/);
    refuses(() => app.createFilter('h', { dataset: 'sales', field: aql`orders.status` }), /createFilter\('h'\) was given the string 'sales'/);
    refuses(() => filter.update({ field: 'orders.amount' }), /Filter 'f' update was given a plain string as `field`/);
    refuses(() => filter.update({ dataset: 'crm' }), /Filter 'f' update was given the string 'crm'/);
  });

  it('refuses a plain-string field in mapControl', () => {
    const { app, query, filter } = strictApp();
    refuses(() => app.mapControl(filter, query, { field: 'orders.status' }), /mapControl\('f', 'q'\) was given a plain string as `field`/);
  });

  it('takes a manual filter, which names no field or dataset', () => {
    const { app } = strictApp();
    expect(app.createFilter('m', { type: 'string' }).declaration).toEqual({ type: 'string' });
  });
});

describe('Anfra.dataset', () => {
  it('is a handle on the dataset it names', () => {
    expect(Anfra.dataset('sales').name).toBe('sales');
  });

  it('refuses what is not a name', () => {
    expect(() => Anfra.dataset('')).toThrow(ValidationError);
    expect(() => Anfra.dataset(3 as unknown as string)).toThrow(/takes a dataset's name, but was given 3/);
  });
});
