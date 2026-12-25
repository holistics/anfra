import { describe, expect, it } from 'vitest';
import {
  ORDERS_AQL, REVENUE_AQL, column, salesApp, salesSnapshot,
} from '../tabs/testSupport';
import { changesOf } from './changes';
import { dedent, formatAgo, formatIn, formatSelectionCondition } from './format';
import { declaredFilters, isActive, queryInputs } from './inputs';
import { problemsOf, queryCounts, runtimeProblem } from './problems';
import { attributeRequests, createRequestLog, type RequestEntry } from './requests';
import { appTrust, queryTrust } from './trust';

const entry = (id: number, aql: string, extra: Partial<RequestEntry> = {}): RequestEntry => ({
  id, call: 'core.submitQuery', caller: 'frame', at: '2026-10-27T00:00:00Z', status: 'ok', dataset: 'sales', aql, ...extra,
});

describe('trust', () => {
  it('rates a query by its dataset, its state and its ad hoc fields', () => {
    const app = salesApp();
    expect(queryTrust(undefined, app.queries.revenue)).toMatchObject({ level: 1 });
    expect(queryTrust(app.declaration.queries.orders, app.queries.orders)).toMatchObject({ level: 2, text: 'On the semantic layer, but failed' });
    expect(queryTrust(app.declaration.queries.revenue, app.queries.revenue)).toEqual({ level: 3, tone: 'ok', text: 'Semantic layer verified' });
    const adhoc = { ...app.queries.revenue, columns: [column('x', false, { adhoc: true })] };
    expect(queryTrust(app.declaration.queries.revenue, adhoc).text).toBe('Semantic layer verified · 1 ad hoc field');
  });

  it("rates an app by its lowest query, or 1 with none", () => {
    expect(appTrust(salesApp())).toMatchObject({ level: 2, text: '1 of 2 queries failed' });
    expect(appTrust(salesApp({ queries: {} }))).toMatchObject({ level: 1, text: 'No queries found' });
  });
});

describe('inputs', () => {
  it("lists a query's controls and cross-filters, with what it last ran with", () => {
    const inputs = queryInputs(salesApp(), 'revenue');
    expect(inputs).toEqual([
      expect.objectContaining({ kind: 'control', source: 'region', field: 'orders.region', value: 'is EU' }),
      expect.objectContaining({ kind: 'crossFilter', source: 'orders', value: 'no selection' }),
    ]);
    expect(inputs.filter(isActive).map((input) => input.source)).toEqual(['region']);
  });

  it("reads the filters a query's own AQL declares", () => {
    expect(declaredFilters(ORDERS_AQL)).toEqual([expect.objectContaining({ kind: 'declared', field: 'orders.status', value: "!= 'void'", type: 'text' })]);
    expect(declaredFilters(REVENUE_AQL)).toEqual([]);
  });
});

describe('changes', () => {
  it('lists the controls set away from what the declaration starts with', () => {
    expect(changesOf([salesApp()])).toEqual([{ app: '', name: 'region', kind: 'filter', from: 'no value', to: 'is EU' }]);
  });
});

describe('problems', () => {
  it('lists failed queries, then wiring warnings and markup problems', () => {
    const problems = problemsOf(salesSnapshot());
    expect(problems.map((problem) => problem.level)).toEqual(['error', 'warn', 'warn']);
    expect(problems[0]).toMatchObject({ message: 'orders failed: Unknown field orders.status', target: { entity: 'query', app: '', name: 'orders' } });
    expect(problems[2]).toMatchObject({ target: { node: '1' } });
  });

  it('points a runtime error at its query, and only at a query the app has', () => {
    const at = (entity: string) => runtimeProblem({ event: { kind: 'app.uncaught', message: 'x', entity, at: '', mount: 1 }, count: 1 }, salesSnapshot());
    expect(at('orders').target).toEqual({ entity: 'query', app: '', name: 'orders' });
    expect(at('constructor').target).toBeUndefined();
    expect(at('toString').target).toBeUndefined();
  });

  it('counts queries by state, and what is dirty', () => {
    expect(queryCounts([salesApp()])).toMatchObject({ success: 1, error: 1, total: 2, dirty: 0, dirtyControls: 0 });
  });
});

describe('request attribution', () => {
  const stamped = (id: number, aql: string, query: string, app = '') => entry(id, aql, { stamp: { app, query } });

  it('gives each query the requests stamped with its name, newest first, and keeps the rest apart', () => {
    const { byQuery, other } = attributeRequests(
      [stamped(1, REVENUE_AQL, 'revenue'), entry(2, REVENUE_AQL), stamped(3, REVENUE_AQL, 'revenue')],
      [salesApp()],
    );
    expect(byQuery.get('/revenue')?.map((item) => item.entry.id)).toEqual([3, 1]);
    expect(other.map((item) => item.id)).toEqual([2]);
  });

  it('keeps a query\'s history across edits of its AQL, and apart from a query declared alike', () => {
    const app = salesApp();
    app.declaration.queries.copy = { dataset: 'sales', aql: REVENUE_AQL };
    const { byQuery } = attributeRequests([stamped(1, 'explore old {}', 'revenue'), stamped(2, REVENUE_AQL, 'revenue')], [app]);
    expect(byQuery.get('/revenue')?.map((item) => item.entry.id)).toEqual([2, 1]);
    expect(byQuery.get('/copy')).toBeUndefined();
  });

  it('keeps a removed query\'s requests under its name, marked removed', () => {
    const { byQuery, removed } = attributeRequests([stamped(1, REVENUE_AQL, 'gone'), stamped(2, REVENUE_AQL, 'revenue')], [salesApp()]);
    expect(byQuery.get('/gone')).toBeUndefined();
    expect(removed.map(({ app, name, requests }) => ({ app, name, ids: requests.map((item) => item.entry.id) })))
      .toEqual([{ app: '', name: 'gone', ids: [1] }]);
  });

  it('starts a query created again by its name afresh: the earlier one\'s requests go under removed', () => {
    const app = salesApp();
    app.queries.revenue = { ...app.queries.revenue!, id: 2 };
    const withId = (id: number, query: number) => entry(id, REVENUE_AQL, { stamp: { app: '', query: 'revenue', id: query } });
    const { byQuery, removed } = attributeRequests([withId(1, 1), withId(2, 1), withId(3, 2)], [app]);
    expect(byQuery.get('/revenue')?.map((item) => item.entry.id)).toEqual([3]);
    expect(removed.map(({ name, requests }) => [name, requests.map((item) => item.entry.id)])).toEqual([['revenue', [2, 1]]]);
  });

  it('falls back to the name when the stamp or the snapshot has no id', () => {
    const app = salesApp();
    app.queries.revenue = { ...app.queries.revenue!, id: 2 };
    const { byQuery, removed } = attributeRequests([stamped(1, REVENUE_AQL, 'revenue'), entry(2, REVENUE_AQL, { stamp: { app: '', query: 'orders', id: 9 } })], [app]);
    expect(byQuery.get('/revenue')?.map((item) => item.entry.id)).toEqual([1]);
    expect(byQuery.get('/orders')?.map((item) => item.entry.id)).toEqual([2]);
    expect(removed).toEqual([]);
  });
});

describe('the request log', () => {
  it('keeps the query a frame\'s call was stamped with', async () => {
    const { log, record } = createRequestLog();
    const context = {
      name: 'core.submitQuery', caller: { kind: 'frame' }, chain: [{ kind: 'frame' }], origin: { kind: 'frame' }, signal: new AbortController().signal, trace: ['inspect'], stamp: { app: '', query: 'revenue' },
    } as const;
    await record({ dataset: 'sales', aql: REVENUE_AQL }, context, async () => ({ columns: [], values: [] }));
    expect(log.entries()[0]?.stamp).toEqual({ app: '', query: 'revenue' });
    await record({ dataset: 'sales', aql: REVENUE_AQL }, { ...context, stamp: { app: '', query: 'revenue', variant: 'underlying' } }, async () => ({ columns: [], values: [] }));
    expect(log.entries()[1]?.stamp).toEqual({ app: '', query: 'revenue', variant: 'underlying' });
  });
});

describe('dedent', () => {
  it('strips the indent of the lines after the first', () => {
    expect(dedent('explore {\n    a\n      b\n  }')).toBe('explore {\n  a\n    b\n}');
  });
});

describe('times', () => {
  const now = Date.parse('2026-11-16T10:00:00Z');
  it('counts back to a time, and on to one ahead, in the same units', () => {
    expect(formatAgo('2026-11-16T07:00:00Z', now)).toBe('3h ago');
    expect(formatIn('2026-11-16T10:57:30Z', now)).toBe('in 57m');
    expect(formatIn('2026-11-16T10:00:30Z', now)).toBe('in < 1m');
    expect(formatIn('2026-11-18T10:00:00Z', now)).toBe('in 2d');
    expect(formatIn('2026-11-16T09:59:59Z', now)).toBe('expired');
  });
});

describe('formatSelectionCondition', () => {
  it('writes a condition with its field, and an `or` as its groups in brackets', () => {
    expect(formatSelectionCondition({ field: 'users.region', operator: 'is', values: ['APAC', 'EMEA'] }))
      .toBe('users.region is APAC EMEA');
    expect(formatSelectionCondition({
      or: [
        { filters: [{ field: 'users.region', operator: 'is', values: ['APAC'] }, { field: 'orders.status', operator: 'is_null', values: [] }] },
        { filters: [{ field: 'users.region', operator: 'is', values: ['EMEA'] }] },
      ],
    })).toBe('(users.region is APAC and orders.status is_null) or (users.region is EMEA)');
  });
});
