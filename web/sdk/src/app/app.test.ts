import { describe, expect, it, vi } from 'vitest';
import { createSdk } from './sdk';
import { ValidationError } from '../common/errors';
import { numberTypes, salesDataset, stubBackend, testUser, textTypes } from './testSupport';
import type { AppDeclaration, Backend, BackendExportRequest, BackendQueryRequest, WeekStartDay } from '../common/types';
import type { App } from './app';

function sdk () {
  return createSdk({
    datasets: { sales: salesDataset },
    user: testUser,
    backend: stubBackend().backend,
  });
}

function monthlyRevenue (app: App) {
  return app.createQuery('revenue', {
    dataset: 'sales',
    aql: `
      explore {
        dimensions { month: date_trunc(orders.created_at, "month") }
        measures { total: orders | sum(orders.amount) }
      }
    `,
  });
}

describe('declaration', () => {
  it('requires a dataset and an AQL body — nothing else is validated client-side', () => {
    const app = sdk().createApp();

    // A query is a raw AQL body now: the SDK has no client-side field knowledge, so a syntax or
    // field error surfaces at execute as `query_invalid`, not here.
    expect(() => app.createQuery('q', { dataset: 'sales', aql: '' }))
      .toThrowError(/declares no AQL/);
    expect(() => app.createQuery('q', {} as never)).toThrow();
  });

  it("creates queries and filters on a dataset the reader can't see, and runs the app's others", async () => {
    const stub = stubBackend();
    const hr = { id: 'hr', name: 'hr', data_models: [], metrics: [], permissions: { read: 'none' as const, can_query: false } };
    const app = createSdk({ datasets: { sales: salesDataset, hr }, user: testUser, backend: stub.backend }).createApp();
    const staff = app.createQuery('staff', { dataset: 'hr', aql: 'explore { measures { n: count(staff.id) } }' });
    const team = app.createFilter('team', { dataset: 'hr', field: 'staff.team' });
    expect(team.type).toBe('string');
    app.mapControl(team, staff, { field: 'staff.team' });
    await monthlyRevenue(app).execute();

    // One the page wasn't given stops it, and the error says where to list it.
    expect(() => app.createQuery('other', { dataset: 'finance', aql: 'x' })).toThrowError(/Unknown dataset 'finance'\..*<meta name="anfra-datasets"/);
  });

  it('pages only a query that declares a whole-number page size', () => {
    const app = sdk().createApp();
    const aql = 'explore { measures { n: count(orders.id) } }';

    expect(() => app.createQuery('zero', { dataset: 'sales', aql, pageSize: 0 }))
      .toThrowError(/pageSize 0.*whole number of at least 1/);
    expect(() => app.createQuery('frac', { dataset: 'sales', aql, pageSize: 2.5 })).toThrow(ValidationError);
    expect(app.createQuery('big', { dataset: 'sales', aql, pageSize: 5000 }).pageSize).toBe(5000);
    expect(app.createQuery('all', { dataset: 'sales', aql }).pageSize).toBeUndefined();
  });

  it('refuses a cache duration the server would refuse, naming who declared it', () => {
    const aql = 'explore { measures { n: count(orders.id) } }';
    expect(() => sdk().createApp({ query: { default: { cache: { duration: '1 hour' } } } }))
      .toThrowError('The app declares query.default.cache.duration "1 hour", which isn\'t a duration. Use one such as 30s, 10m or 2h.');
    const app = sdk().createApp();
    expect(() => app.createQuery('q', { dataset: 'sales', aql, cache: { duration: '1d' } }))
      .toThrowError(/Query 'q' declares cache.duration "1d", which isn't a duration/);
    expect(() => app.createQuery('q', { dataset: 'sales', aql, cache: { duration: '169h' } }))
      .toThrowError('Query \'q\' declares cache.duration "169h", which is over 168h (7 days), the longest a result can be cached.');
    expect(app.createQuery('q', { dataset: 'sales', aql, cache: { duration: '0s' } }).cacheDuration).toBe('0s');
  });

  it('rejects duplicate entity names across queries and controls', () => {
    const app = sdk().createApp();
    monthlyRevenue(app);

    expect(() => app.createFilter('revenue', { type: 'string' }))
      .toThrowError(/'revenue' is already declared/);
  });

  it('requires a type for a manual filter and infers one for a field-backed filter', () => {
    const app = sdk().createApp();

    expect(() => app.createFilter('freeform', {})).toThrowError(/needs a `type`/);
    expect(app.createFilter('region', { field: 'users.region' }).type).toBe('string');
    expect(app.createFilter('when', { field: 'orders.created_at' }).type).toBe('date');
  });

  it('distinguishes field-backed from manual filters', () => {
    const app = sdk().createApp();

    expect(app.createFilter('region', { field: 'users.region' }).isFieldBacked).toBe(true);
    expect(app.createFilter('label', { type: 'string', suggestedOptions: [{ value: 'a' }, { value: 'b' }] }).isFieldBacked).toBe(false);
    expect(app.createFilter('label2', { type: 'string' }).suggestedOptions).toEqual([]);
  });
});

describe('mapping', () => {
  it('is always explicit, and carries the field verbatim — the SDK does not resolve it', () => {
    // A query is a raw AQL body now, so the SDK has no client-side way to check whether
    // `options.field` resolves to anything on the target query. A typo surfaces as `query_invalid`
    // at execute, not here. See docs/adr/0001.
    const app = sdk().createApp();
    const query = monthlyRevenue(app);
    const region = app.createFilter('region', { field: 'users.region' });

    const mapping = app.mapControl(region, query, { field: 'users.region' });
    expect(mapping.id).toBe('region.revenue.users.region');
    expect(mapping.field).toBe('users.region');
  });

  it('includes the field in the id, so two fields between one pair do not collide', () => {
    const app = sdk().createApp();
    const query = monthlyRevenue(app);
    const control = app.createFilter('anything', { type: 'string' });

    const first = app.mapControl(control, query, { field: 'users.region' });
    const second = app.mapControl(control, query, { field: 'orders.status' });

    expect(first.id).not.toBe(second.id);
  });

  it('rejects a duplicate mapping', () => {
    const app = sdk().createApp();
    const query = monthlyRevenue(app);
    const region = app.createFilter('region', { field: 'users.region' });

    app.mapControl(region, query, { field: 'users.region' });
    expect(() => app.mapControl(region, query, { field: 'users.region' }))
      .toThrowError(/is already declared/);
  });

  // An aggregated filter conditions `sum(orders.amount)` rather than the column. The edge carries
  // the aggregation, not the control: the same control could condition a raw column on one query
  // and an aggregate on another.
  it('carries an aggregation on the edge', () => {
    const app = sdk().createApp();
    const query = monthlyRevenue(app);
    const control = app.createFilter('big', { type: 'number' });

    const mapping = app.mapControl(control, query, { field: 'orders.amount', aggregation: 'sum' });

    expect(mapping.aggregation).toBe('sum');
    expect(mapping.toJSON()).toMatchObject({ field: 'orders.amount', aggregation: 'sum' });
  });

  // `running *` are window functions, and the compiler discards such a condition in silence — the
  // rows come back unfiltered with no error anywhere. This rejection is the only visible failure,
  // and it needs no field resolution to check: it is a plain enum membership test.
  it('rejects a windowed aggregation, which the compiler would silently drop', () => {
    const app = sdk().createApp();
    const query = monthlyRevenue(app);
    const control = app.createFilter('big', { type: 'number' });

    expect(() => app.mapControl(control, query, {
      field: 'orders.amount',
      aggregation: 'running sum' as never,
    })).toThrowError(/Invalid filter aggregation 'running sum'/);
  });

  it("refuses a JS number for a number filter's value, which may have lost digits", () => {
    const app = sdk().createApp();
    const big = app.createFilter('big', { type: 'number' });

    expect(() => big.setCondition({ operator: 'is', values: [9007199254740992] }))
      .toThrowError(/give its values as strings.*"9007199254740992", not 9007199254740992/);
    expect(() => big.setCondition({ operator: 'is', values: ['9007199254740993'] })).not.toThrow();
    expect(() => app.createFilter('tiers', { type: 'number', suggestedOptions: [{ value: 10 }, { value: 20 }] })).toThrowError(/filters numbers/);
    expect(() => app.createFilter('first', { type: 'number', default: { operator: 'is', values: [1] } })).toThrowError(/filters numbers/);
    // Another filter's numbers are not a number field's: a relative date's count of periods.
    const recent = app.createFilter('recent', { type: 'date' });
    expect(() => recent.setCondition({ operator: 'last', values: [7], modifier: 'day' })).not.toThrow();
  });

  it('rejects a control that belongs to another app', () => {
    const shared = sdk();
    const a = shared.createApp();
    const b = shared.createApp({ name: 'other' });
    const query = monthlyRevenue(a);
    const stray = b.createFilter('region', { field: 'users.region' });

    expect(() => a.mapControl(stray, query, { field: 'users.region' }))
      .toThrowError(/belongs to a different app/);
  });

  it('allows a control with no mappings', () => {
    const app = sdk().createApp();
    app.createFilter('unused', { type: 'string' });
    expect(app.mappings).toHaveLength(0);
  });

  it('cross-filter does not check for a selectable column upfront — that is only known once the source has a result', () => {
    // A query is a raw AQL body, so whether it has any real (non-adhoc, non-measure) dimension is
    // unknowable until it has run. `mapCrossFilter` no longer refuses this at declaration time; see
    // `deriveSelection` in selection.ts for where the check actually happens. See docs/adr/0001.
    const app = sdk().createApp();
    const from = monthlyRevenue(app);
    const to = app.createQuery('other', { dataset: 'sales', aql: 'explore { measures { n: 1 } }' });

    expect(() => app.mapCrossFilter(from, to)).not.toThrow();
  });
});

describe('names', () => {
  it('refuses a second app without a name, saying how to give it one', () => {
    const page = sdk();
    page.createApp();
    expect(() => page.createApp()).toThrowError(/Anfra\.createApp\(\{ name: 'builder' \}\)/);
    expect(page.apps).toHaveLength(1);
    expect(page.createApp({ name: 'builder' }).name).toBe('builder');
  });

  const refused = ['revenue by month', 'sales/trend', 'sales.trend', '2026_revenue', '_tmp', 'doanh_thu_tháng', 'a'.repeat(101), 'trend\n'];

  it.each(refused)('refuses %j as a name', (name) => {
    const app = sdk().createApp();
    const query = { dataset: 'sales', aql: 'explore { measures { n: orders | count() } }' };
    expect(() => sdk().createApp({ name: name })).toThrowError(/can't be an app's name\. Start with a letter/);
    expect(() => app.createQuery(name, query)).toThrowError(/can't be the name of a .*Start with a letter/s);
    expect(() => app.createFilter(name, { type: 'string' })).toThrowError(/Start with a letter/);
    expect(() => app.createDateDrill(name)).toThrowError(/Start with a letter/);
  });

  it.each(['revenue', 'byDept', 'revenue_by_month', 'revenue-2026', 'a'.repeat(100)])('takes %j', (name) => {
    expect(sdk().createApp({ name: name }).createFilter(name, { type: 'string' }).name).toBe(name);
  });
});

describe('toJSON', () => {
  it('carries the declaration and nothing about the environment or the reader', () => {
    const app = sdk().createApp({ title: 'Sales', timezone: 'Asia/Singapore' });
    const query = monthlyRevenue(app);
    const region = app.createFilter('region', { field: 'users.region' });
    app.createDateDrill('grain', { default: 'month' });
    app.mapControl(region, query, { field: 'users.region' });

    region.setCondition({ operator: 'is', values: ['APAC'] });

    const json = app.toJSON();

    expect(json.title).toBe('Sales');
    expect(json.timezone).toBe('Asia/Singapore');
    expect(Object.keys(json.queries)).toEqual(['revenue']);
    expect(Object.keys(json.dateDrills)).toEqual(['grain']);
    expect(JSON.stringify(json)).not.toContain('APAC');
    expect(JSON.stringify(json)).not.toContain('42');
  });

  it('serialises edges generically, so cross-filtering later is not a migration', () => {
    const app = sdk().createApp();
    const query = monthlyRevenue(app);
    const region = app.createFilter('region', { field: 'users.region' });
    app.mapControl(region, query, { field: 'users.region' });

    expect(app.toJSON().mappings[0]).toEqual({
      kind: 'control',
      id: 'region.revenue.users.region',
      from: { kind: 'filter', name: 'region' },
      to: { kind: 'query', name: 'revenue' },
      field: 'users.region',
    });
  });

  it('declares its query defaults only when it has them', () => {
    expect(sdk().createApp({ title: 'Sales' }).toJSON().query).toBeUndefined();
    expect(sdk().createApp({ query: { default: { input: { weekStartDay: 'sunday' } } } }).toJSON().query)
      .toEqual({ default: { input: { weekStartDay: 'sunday' } } });
  });

  it('round-trips: rebuilding from JSON produces identical JSON', () => {
    const instance = sdk();
    const app = instance.createApp({
      name: 'sales',
      title: 'Sales',
      timezone: 'UTC',
      query: { default: { input: { timezone: 'Asia/Singapore', weekStartDay: 'sunday' }, cache: { duration: '5m' } } },
    });
    const query = monthlyRevenue(app);
    const byRegion = app.createQuery('byRegion', {
      dataset: 'sales',
      aql: `
        explore {
          dimensions { region: users.region }
          measures { total: orders | sum(orders.amount) }
        }
      `,
    });
    const region = app.createFilter('region', { field: 'users.region', dataset: 'sales' });
    app.mapControl(region, query, { field: 'users.region' });
    app.mapCrossFilter(byRegion, query);

    const json = app.toJSON();

    const rebuilt = sdk().createApp({ name: json.name, title: json.title, timezone: json.timezone, query: json.query });
    Object.entries(json.queries).forEach(([name, declaration]) => rebuilt.createQuery(name, declaration));
    Object.entries(json.filters).forEach(([name, declaration]) => rebuilt.createFilter(name, declaration));
    json.mappings.forEach((edge) => {
      // The tag is what makes one list rebuildable: no guessing the kind from which fields are set.
      if (edge.kind === 'crossFilter') {
        rebuilt.mapCrossFilter(rebuilt.queries[edge.from.name], rebuilt.queries[edge.to.name]);
      } else {
        rebuilt.mapControl(
          rebuilt.controls[edge.from.name],
          rebuilt.queries[edge.to.name],
          { field: edge.field },
        );
      }
    });

    expect(rebuilt.toJSON()).toEqual(json);
  });
});

describe('controls', () => {
  it('hands on the values the backend suggests', async () => {
    const stub = stubBackend({ fieldSuggestions: ['APAC', 2, true] });
    const app = createSdk({ datasets: { sales: salesDataset }, user: testUser, backend: stub.backend }).createApp();
    const region = app.createFilter('region', { field: 'users.region', dataset: 'sales' });

    expect(await region.loadSuggestedOptions()).toEqual([{ value: 'APAC' }, { value: 2 }, { value: true }]);
    expect(region.suggestedOptions).toEqual([{ value: 'APAC' }, { value: 2 }, { value: true }]);
  });

  it('spells the date drill so the author never writes a transform operator', () => {
    const app = sdk().createApp();

    expect(app.createDateDrill('grain', { default: 'month' }).condition)
      .toEqual({ operator: 'transform_date_drill', values: ['datetrunc month'] });
    // No grain means no drill, rather than a grain the author did not ask for.
    expect(app.createDateDrill('off').condition).toEqual({ operator: 'none' });
  });

  it('is not dirty before the first execution, so a URL-set value is not an unapplied change', () => {
    const app = sdk().createApp();
    const region = app.createFilter('region', { field: 'users.region' });

    region.setCondition({ operator: 'is', values: ['APAC'] });

    expect(region.isDirty).toBe(false);
    expect(app.hasChanges).toBe(false);
  });

  it('rejects an unknown grain by name', () => {
    const app = sdk().createApp();
    expect(() => app.createDateDrill('g', { default: 'fortnight' as never }))
      .toThrowError(ValidationError);
  });
});

describe('environment', () => {
  it('refuses to build without datasets, naming what the host must do', () => {
    expect(() => createSdk({ user: testUser } as never))
      .toThrowError(/The host must call createSdk\(\{ datasets \}\)/);
  });

  it('builds with no datasets, for a viewer entitled to none', () => {
    const empty = createSdk({ datasets: {}, user: testUser, backend: stubBackend().backend });

    expect(empty.datasets).toEqual({});
  });

  it('does not offer an empty list of datasets to pick from', () => {
    const app = createSdk({ datasets: {}, user: testUser, backend: stubBackend().backend }).createApp();

    expect(() => app.createFilter('region', { field: 'users.region' }))
      .toThrowError(/the environment has no datasets/);
  });

  it('blames the app, not the host, when it declares a query against no datasets', () => {
    const app = createSdk({ datasets: {}, user: testUser, backend: stubBackend().backend }).createApp();

    expect(() => app.createQuery('revenue', { dataset: 'sales', aql: 'explore {}' }))
      .toThrowError(/Unknown dataset 'sales'/);
  });

  it('exposes datasets so an agent can check a field before writing it', () => {
    expect(Object.keys(sdk().datasets)).toEqual(['sales']);
  });

  it('refuses to build without a user, naming what the host must do', () => {
    expect(() => createSdk({ datasets: { sales: salesDataset } } as never))
      .toThrowError(/The host must call createSdk\(\{ user \}\)/);
  });

  it('refuses to build without a backend, naming what the host must do', () => {
    expect(() => createSdk({ datasets: { sales: salesDataset }, user: testUser } as never))
      .toThrowError(/The host must call createSdk\(\{ backend \}\)/);
  });

  it('exposes the user so an app can greet them without awaiting anything', () => {
    expect(sdk().user.name).toBe('Ada Lovelace');
    expect(sdk().user.permissions.canViewGeneratedSql).toBe(true);
  });

  it('freezes permissions, so author code cannot grant itself a capability', () => {
    const { user } = sdk();
    expect(() => {
      (user.permissions as { canViewGeneratedSql: boolean }).canViewGeneratedSql = false;
    }).toThrow();
    expect(user.permissions.canViewGeneratedSql).toBe(true);
  });

  it('fills in each dataset\'s permissions, so readers need no defaults of their own', () => {
    const { datasets } = sdk();
    expect(datasets.sales.permissions).toEqual({ read: 'full', can_query: true });
    expect(() => {
      (datasets.sales.permissions as { can_query: boolean }).can_query = false;
    }).toThrow();
  });

  it('keeps the user out of the declaration, which is what gets persisted', () => {
    const app = sdk().createApp({ title: 'Sales' });
    expect(app.toJSON()).not.toHaveProperty('user');
  });
});

describe('loadSuggestedOptions', () => {
  it('asks the backend for the field\'s values by dataset, model and field name, saying which filter they are for', async () => {
    const stub = stubBackend({ fieldSuggestions: ['APAC', 'EMEA'] });
    const app = createSdk({ datasets: { sales: salesDataset }, user: testUser, backend: stub.backend }).createApp();
    const region = app.createFilter('region', { field: 'users.region' });

    expect(await region.loadSuggestedOptions('AP')).toEqual([{ value: 'APAC' }, { value: 'EMEA' }]);
    expect(stub.calls).toHaveLength(1);
    expect(stub.calls[0]).toMatchObject({
      method: 'fieldSuggestions',
      // Names, not descriptor ids: the backend resolves the field the same way AQL does.
      request: {
        dataset: 'sales', model: 'users', field: 'region', q: 'AP', filter: { app: '', name: 'region' },
      },
    });
    expect(stub.calls[0].signal).toBeInstanceOf(AbortSignal);
    expect(region.suggestedOptions).toEqual([{ value: 'APAC' }, { value: 'EMEA' }]);
  });

  it('passes the caller\'s signal, so a stale lookup can be cancelled', async () => {
    const stub = stubBackend({
      fieldSuggestions: (_request, signal) => new Promise((_resolve, reject) => {
        signal.addEventListener('abort', () => reject(Object.assign(new Error('Aborted'), { name: 'AbortError' })));
      }),
    });
    const app = createSdk({ datasets: { sales: salesDataset }, user: testUser, backend: stub.backend }).createApp();
    const region = app.createFilter('region', { field: 'users.region' });
    const controller = new AbortController();

    const loading = region.loadSuggestedOptions('A', controller.signal);
    controller.abort();

    await expect(loading).rejects.toMatchObject({ name: 'AbortError' });
    expect(stub.calls[0].signal.aborted).toBe(true);
  });

  it('asks nothing for a filter on a metric, which has no values to suggest', async () => {
    const stub = stubBackend({ fieldSuggestions: ['x'] });
    const app = createSdk({ datasets: { sales: salesDataset }, user: testUser, backend: stub.backend }).createApp();
    const aov = app.createFilter('aov', { field: 'aov', type: 'number' });

    expect(await aov.loadSuggestedOptions()).toEqual([]);
    expect(stub.calls).toHaveLength(0);
  });
});

describe('a filter\'s deprecated options', () => {
  it('turns declared `options` into `suggestedOptions`, warning once', () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const app = sdk().createApp();
    const status = app.createFilter('status', { type: 'string', options: ['a', 'b'] });
    app.createFilter('kind', { type: 'string', options: ['x'] });
    status.update({ options: ['c'] });

    expect(status.suggestedOptions).toEqual([{ value: 'c' }]);
    expect(status.toJSON()).toEqual({ type: 'string', suggestedOptions: [{ value: 'c' }] });
    expect(warn.mock.calls.filter(([text]) => String(text).includes('`options`'))).toHaveLength(1);
    warn.mockRestore();
  });

  it('answers values from `options` and `loadOptions()`, as before', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const stub = stubBackend({ fieldSuggestions: ['APAC', 'EMEA'] });
    const app = createSdk({ datasets: { sales: salesDataset }, user: testUser, backend: stub.backend }).createApp();
    const region = app.createFilter('region', { field: 'users.region' });

    expect(await region.loadOptions()).toEqual(['APAC', 'EMEA']);
    expect(region.options).toEqual(['APAC', 'EMEA']);
    warn.mockRestore();
  });

  it('refuses both names at once, and suggested options that aren\'t `{ value }` objects', () => {
    const app = sdk().createApp();
    expect(() => app.createFilter('a', { type: 'string', options: ['x'], suggestedOptions: [{ value: 'x' }] }))
      .toThrowError(/both `options` and `suggestedOptions`/);
    expect(() => app.createFilter('b', { type: 'string', suggestedOptions: ['x'] as never }))
      .toThrowError(/list of `\{ value \}` objects/);
  });
});

describe('the date drill toggle', () => {
  function appWith (features?: { dateDrill?: boolean }) {
    return createSdk({
      datasets: { sales: salesDataset },
      user: testUser,
      backend: stubBackend().backend,
      ...(features ? { features } : {}),
    }).createApp();
  }

  it('refuses the control when the host says date drill is off', () => {
    // Without this the control declares fine, the `transform_date_drill` condition goes on the
    // wire, the server ignores it, and every query succeeds at the declared grain — a feature that
    // silently does nothing rather than one that says it is unavailable.
    const app = appWith({ dateDrill: false });

    expect(() => app.createDateDrill('grain', { default: 'month' }))
      .toThrowError(ValidationError);
    expect(() => app.createDateDrill('grain2', { default: 'month' }))
      .toThrowError(/interactive_control:date_drill/);
  });

  it('allows it when the host said nothing', () => {
    // Absent means the host did not say; only an explicit false blocks.
    expect(() => appWith().createDateDrill('grain', { default: 'month' })).not.toThrow();
  });

  it('allows it when the host says it is on', () => {
    expect(() => appWith({ dateDrill: true }).createDateDrill('grain', {})).not.toThrow();
  });
});

describe('superseding a run', () => {
  /** A backend whose nth query hangs until released, so a later run can overtake an in-flight one. */
  function gatedBackend (hangOnCall: number): Backend & { release: () => void } {
    let release: () => void = () => {};
    const gate = new Promise<void>((resolve) => { release = resolve; });
    let calls = 0;

    return {
      async submitQuery () {
        calls += 1;
        if (calls === hangOnCall) await gate;
        return {
          values: [['2026-01-01', 30]],
          columns: [{
            name: 'month', fieldName: 'month', label: 'month', adhoc: false, isMeasure: false, ...textTypes,
          }],
          meta: { page: 1, pageSize: 1000, numRows: 1 },
        };
      },
      async fieldSuggestions () { return []; },
      release: () => release(),
    };
  }

  it('lands the result of a run a later execute left alone', async () => {
    const backend = gatedBackend(2);
    const app = createSdk({
      datasets: { sales: salesDataset },
      user: testUser,
      backend,
    }).createApp();
    const revenue = monthlyRevenue(app);

    await app.execute();

    // `refresh()` forces a re-run of a query nothing has dirtied, and that request hangs.
    const forced = app.refresh();
    expect(revenue.state).toBe('executing');

    // Nothing changed since the first run, so this execute has no targets: it neither re-runs the
    // query nor aborts it, and the hanging request is still the only one that can resolve it.
    await app.execute();

    backend.release();
    await forced;

    // The whole point: a run counter would have called this superseded and dropped the result,
    // stranding the query as `executing` with nothing in flight to move it.
    expect(revenue.state).toBe('success');
    expect(revenue.result?.rows).toHaveLength(1);
  });
});

describe('listeners', () => {
  it("keeps a listener's bug out of the queries and the other listeners", async () => {
    const app = createSdk({
      datasets: { sales: salesDataset },
      user: testUser,
      backend: stubBackend({
        submitQuery: { values: [['1']], columns: [{ name: 'total', fieldName: 'total', label: 'Total', adhoc: true, isMeasure: true, ...numberTypes }], meta: { page: 1, pageSize: 1000, numRows: 1 } },
      }).backend,
    }).createApp();
    const revenue = monthlyRevenue(app);
    const error = vi.spyOn(console, 'error').mockImplementation(() => {});
    let seen = 0;
    app.subscribe(() => { throw new Error('echarts is not defined'); });
    app.subscribe(() => { seen += 1; });

    const summary = await app.execute();

    expect(revenue.state).toBe('success');
    expect(summary.failed).toEqual([]);
    expect(seen).toBeGreaterThan(0);
    expect(error).toHaveBeenCalledWith('anfra: a subscribe() listener threw; the queries carry on.', expect.any(Error));
    error.mockRestore();
  });
});

describe('retry', () => {
  it('reruns only the failed queries on execute(), even after a refresh failed with nothing changed', async () => {
    let failing = false;
    const submitQuery = vi.fn(async () => {
      if (failing) throw new Error('warehouse down');
      return { values: [['1']], columns: [{ name: 'total', fieldName: 'total', label: 'Total', adhoc: true, isMeasure: true, ...numberTypes }], meta: { page: 1, pageSize: 1000, numRows: 1 } };
    });
    const app = createSdk({ datasets: { sales: salesDataset }, user: testUser, backend: { submitQuery, fieldSuggestions: async () => [] } as Backend }).createApp();
    const revenue = monthlyRevenue(app);
    await app.execute();
    failing = true;
    await app.refresh();
    expect(revenue.state).toBe('error');

    failing = false;
    submitQuery.mockClear();
    expect(await app.execute()).toEqual({ succeeded: ['revenue'], failed: [] });
    expect(submitQuery).toHaveBeenCalledTimes(1);
    expect(revenue.state).toBe('success');
    submitQuery.mockClear();
    await app.execute();
    expect(submitQuery).not.toHaveBeenCalled();
  });

  // A run's seeds (the time it ran as of) come back with its result. Its next page and its export
  // send them, so they continue the result on screen; a run of its own sends none, so it is as of now.
  it('continues a result as of its run: the next page and an export send its seeds, a new run none', async () => {
    let run = 0;
    const submitQuery = vi.fn(async (request: BackendQueryRequest) => {
      const page = request.input.pagination?.page;
      if (page === 1) run += 1;
      return {
        values: [['1'], ['2']],
        columns: [{ name: 'total', fieldName: 'total', label: 'Total', adhoc: true, isMeasure: true, ...numberTypes }],
        meta: { page, pageSize: 2, numRows: 2 },
        // As the query ran: its seeds filled in, the first page's kept by the next.
        input: { ...request.input, seeds: request.input.seeds ?? { referenceTime: `run ${run}` } },
      };
    });
    const app = createSdk({ datasets: { sales: salesDataset }, user: testUser, backend: { submitQuery, fieldSuggestions: async () => [] } as Backend }).createApp();
    const revenue = app.createQuery('revenue', { dataset: 'sales', aql: 'explore { measures { total: orders | sum(orders.amount) } }', pageSize: 2 });

    await app.execute();
    await revenue.fetchMore();
    const send = vi.fn(async (_request: BackendExportRequest) => ({ url: 'u', filename: 'f', format: 'csv', rowCount: 4, expiresAt: new Date() }));
    await app.exportQuery(revenue, {}, send);
    await app.refresh();

    const sent = submitQuery.mock.calls.map(([request]) => [request.input.pagination?.page, request.input.seeds]);
    expect(sent).toEqual([[1, undefined], [2, { referenceTime: 'run 1' }], [1, undefined]]);
    expect(send.mock.calls[0][0].input).toMatchObject({ seeds: { referenceTime: 'run 1' } });
    expect(send.mock.calls[0][0].input).not.toHaveProperty('pagination');
    expect(revenue.run?.input.seeds).toEqual({ referenceTime: 'run 2' });
  });

  // A run's first page says when its rows were read. Its next page and its export send that time,
  // so neither is older than the first page; a run sends none, and sets it again; a run whose
  // answer has no cache leaves none.
  it('holds a run\'s later pages and its export to its first page\'s time: a run sends none, and sets it', async () => {
    const cachedAt = ['2026-11-16T08:00:00.123Z', '2026-11-16T09:30:00.456Z'];
    let run = 0;
    let cached = true;
    const submitQuery = vi.fn(async (request: BackendQueryRequest) => {
      const page = request.input.pagination?.page;
      if (page === 1) run += 1;
      return {
        values: [['1'], ['2']],
        columns: [{ name: 'total', fieldName: 'total', label: 'Total', adhoc: true, isMeasure: true, ...numberTypes }],
        meta: { page, pageSize: 2, numRows: 2 },
        debug: { fromCache: page === 1 && run === 1, ...(cached ? { cache: { hit: page === 1 && run === 1, cachedAt: new Date(cachedAt[run - 1]) } } : {}) },
      };
    });
    const app = createSdk({ datasets: { sales: salesDataset }, user: testUser, backend: { submitQuery, fieldSuggestions: async () => [] } as Backend }).createApp();
    const revenue = app.createQuery('revenue', { dataset: 'sales', aql: 'explore { measures { total: orders | sum(orders.amount) } }', pageSize: 2 });
    const send = vi.fn(async (_request: BackendExportRequest) => ({ url: 'u', filename: 'f', format: 'csv', rowCount: 4, expiresAt: new Date() }));

    await app.execute(); // a hit, read at 08:00
    await revenue.fetchMore();
    await app.exportQuery(revenue, {}, send);
    await app.refresh(); // read now: 09:30
    await revenue.fetchMore();
    cached = false;
    await app.execute({ force: true });
    await revenue.fetchMore();

    const sent = submitQuery.mock.calls.map(([request]) => [request.input.pagination?.page, request.bustCache, request.minCachedAt]);
    expect(sent).toEqual([
      [1, undefined, undefined],
      [2, undefined, cachedAt[0]],
      [1, true, undefined],
      [2, undefined, cachedAt[1]],
      [1, undefined, undefined],
      [2, undefined, undefined],
    ]);
    expect(send.mock.calls[0][0].minCachedAt).toBe(cachedAt[0]);
  });

  // A query's cache duration is its own, or its app's default, or none, for the backend's; every
  // request of its run sends it: the run, its next page, its export.
  it("sends each query's cache duration with its run, its next page and its export", async () => {
    const submitQuery = vi.fn(async (request: BackendQueryRequest) => ({
      values: [['1'], ['2']],
      columns: [{ name: 'total', fieldName: 'total', label: 'Total', adhoc: true, isMeasure: true, ...numberTypes }],
      meta: { page: request.input.pagination?.page, pageSize: 2, numRows: 2 },
    }));
    const backend = { submitQuery, fieldSuggestions: async () => [] } as Backend;
    const aql = 'explore { measures { total: orders | sum(orders.amount) } }';
    const app = createSdk({ datasets: { sales: salesDataset }, user: testUser, backend }).createApp({ query: { default: { cache: { duration: '5m' } } } });
    const revenue = app.createQuery('revenue', { dataset: 'sales', aql, pageSize: 2 });
    app.createQuery('targets', { dataset: 'sales', aql, cache: { duration: '1h' } });
    app.createQuery('live', { dataset: 'sales', aql, cache: { duration: '0s' } });
    const send = vi.fn(async (_request: BackendExportRequest) => ({ url: 'u', filename: 'f', format: 'csv', rowCount: 4, expiresAt: new Date() }));

    await app.execute();
    await revenue.fetchMore();
    await app.exportQuery(revenue, {}, send);

    // The three runs, then revenue's next page; the queries share their AQL, so only revenue is paged.
    const sent = submitQuery.mock.calls.map(([r]) => [r.input.pagination?.page, r.cacheDuration]);
    expect(sent.slice(0, 3).sort()).toEqual([[undefined, '0s'], [undefined, '1h'], [1, '5m']]);
    expect(sent[3]).toEqual([2, '5m']);
    expect(send.mock.calls[0][0].cacheDuration).toBe('5m');

    const plain = createSdk({ datasets: { sales: salesDataset }, user: testUser, backend }).createApp();
    plain.createQuery('q', { dataset: 'sales', aql });
    submitQuery.mockClear();
    await plain.execute();
    expect(submitQuery.mock.calls[0][0]).not.toHaveProperty('cacheDuration');
  });

  it('refuses a week start day the server would refuse, suggesting the one meant', () => {
    expect(() => sdk().createApp({ weekStartDay: 'Monday' as WeekStartDay }))
      .toThrowError('The app declares weekStartDay "Monday". Did you mean "monday"?');
    expect(() => sdk().createApp({ query: { default: { input: { weekStartDay: 'weekend' as WeekStartDay } } } }))
      .toThrowError('The app declares query.default.input.weekStartDay "weekend". Use one of: "monday", "tuesday", "wednesday", "thursday", "friday", "saturday", or "sunday".');
    const app = sdk().createApp();
    expect(() => app.setWeekStartDay('sundy' as WeekStartDay)).toThrowError('The app sets weekStartDay to "sundy". Did you mean "sunday"?');
    expect(app.weekStartDay).toBeUndefined();
  });

  // A query's timezone and week start day are its app's query.default.input, or else the app's
  // own, or else none, for the backend's default; every request of its run sends them. The app's
  // own stay what its UI reads.
  it("sends the app's timezone and week start day, query.default.input over the app's own", async () => {
    const submitQuery = vi.fn(async (request: BackendQueryRequest) => ({
      values: [['1']],
      columns: [{ name: 'total', fieldName: 'total', label: 'Total', adhoc: true, isMeasure: true, ...numberTypes }],
      meta: { page: request.input.pagination?.page, pageSize: 1, numRows: 1 },
    }));
    const backend = { submitQuery, fieldSuggestions: async () => [] } as Backend;
    const aql = 'explore { measures { total: orders | sum(orders.amount) } }';
    const create = (declaration: AppDeclaration) => {
      const app = createSdk({ datasets: { sales: salesDataset }, user: testUser, backend }).createApp(declaration);
      app.createQuery('q', { dataset: 'sales', aql });
      return app;
    };
    const sent = async (app: ReturnType<typeof create>) => {
      submitQuery.mockClear();
      await app.execute({ force: true });
      const { timezone, weekStartDay } = submitQuery.mock.calls[0][0].input;
      return { timezone, weekStartDay };
    };

    expect(await sent(create({}))).toEqual({ timezone: undefined, weekStartDay: undefined });
    const own = create({ timezone: 'Europe/London', weekStartDay: 'sunday' });
    expect(await sent(own)).toEqual({ timezone: 'Europe/London', weekStartDay: 'sunday' });
    own.setWeekStartDay('tuesday');
    expect(own.queries.q.isDirty).toBe(true);
    expect(await sent(own)).toEqual({ timezone: 'Europe/London', weekStartDay: 'tuesday' });

    const both = create({ timezone: 'Europe/London', weekStartDay: 'sunday', query: { default: { input: { timezone: 'Asia/Singapore', weekStartDay: 'monday' } } } });
    expect(await sent(both)).toEqual({ timezone: 'Asia/Singapore', weekStartDay: 'monday' });
    expect([both.timezone, both.weekStartDay]).toEqual(['Europe/London', 'sunday']);
    // The app's own reaches no query while query.default.input sets it.
    both.setWeekStartDay('friday');
    expect(both.queries.q.isDirty).toBe(false);
    expect(await sent(both)).toEqual({ timezone: 'Asia/Singapore', weekStartDay: 'monday' });
  });

  // A pivot's page is rows of its grid, with the header rows and a rolled-up grand total on
  // every page: fetchMore adds the next grid rows only, and the result says how big the grid is.
  it("adds a pivot's next grid rows, without the rows every page repeats", async () => {
    const pivotColumn = (name: string) => ({ name, fieldName: name, label: name, adhoc: true, isMeasure: false, ...numberTypes });
    const pages: Record<number, unknown[][]> = {
      1: [['0', null], ['0', null], ['1', '9'], ['2', '4'], ['3', '3']],
      2: [['0', null], ['0', null], ['1', '9'], ['4', '2']],
    };
    const submitQuery = vi.fn(async (request: BackendQueryRequest) => {
      const page = request.input.pagination?.page ?? 1;
      return {
        values: pages[page],
        columns: [pivotColumn('__pivot_row__'), pivotColumn('n')],
        meta: { page, pageSize: 2, numRows: pages[page].length, hasMore: page === 1, pivot: { rows: 3, columns: 2 } },
      };
    });
    const app = createSdk({ datasets: { sales: salesDataset }, user: testUser, backend: { submitQuery, fieldSuggestions: async () => [] } as Backend }).createApp();
    const grid = app.createQuery('grid', { dataset: 'sales', aql: 'explore { dimensions { rows { rollup(r: orders.status) } } measures { n: count(orders.id) } }', pageSize: 2 });

    await app.execute();
    await grid.fetchMore();

    expect(grid.result?.rows.map((row) => row.__pivot_row__)).toEqual(['0', '0', '1', '2', '3', '4']);
    expect(grid.result?.meta).toMatchObject({ pivot: { rows: 3, columns: 2 }, numRows: 6 });
    expect(grid.hasMore).toBe(false);
  });

  it('keeps the loaded pages when a fetchMore failed: execute() does not rerun it', async () => {
    let failing = false;
    const submitQuery = vi.fn(async () => {
      if (failing) throw new Error('warehouse down');
      return { values: [['1'], ['2']], columns: [{ name: 'total', fieldName: 'total', label: 'Total', adhoc: true, isMeasure: true, ...numberTypes }], meta: { page: 1, pageSize: 2, numRows: 2 } };
    });
    const app = createSdk({ datasets: { sales: salesDataset }, user: testUser, backend: { submitQuery, fieldSuggestions: async () => [] } as Backend }).createApp();
    const revenue = app.createQuery('revenue', { dataset: 'sales', aql: 'explore { measures { total: orders | sum(orders.amount) } }', pageSize: 2 });
    await app.execute();
    await revenue.fetchMore();
    expect(revenue.result?.rows).toHaveLength(4);
    failing = true;
    await expect(revenue.fetchMore()).rejects.toThrow();
    expect(revenue.state).toBe('error');

    failing = false;
    submitQuery.mockClear();
    await app.execute();
    expect(submitQuery).not.toHaveBeenCalled();
    expect(revenue.result?.rows).toHaveLength(4);
  });
});
