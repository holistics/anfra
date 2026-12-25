import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { afterEach, describe, expect, expectTypeOf, it, vi } from 'vitest';
import type { AppJson, DatasetDescriptor, MappingJson } from '../common/types';
import type { DeclaredApp, DeclaredQuery } from './loadApp';
import { ValidationError } from '../common/errors';
import { createSdk } from './sdk';
import { salesDataset, stubBackend, testUser } from './testSupport';

/** A definition and what each reader makes of it: the engine's test reads the same file (internal/appdeclaration). */
interface TextCase {
  name: string;
  html?: string[];
  script?: string[];
  crlf?: boolean;
  want: 'none' | 'error' | 'app';
  /** What the page gets when JSON.parse can't tell what the server refuses. */
  page?: 'app';
  app?: AppJson;
}

const TESTDATA = resolve(__dirname, '../../../../internal/appdeclaration/testdata');
const cases = JSON.parse(readFileSync(resolve(TESTDATA, 'text.json'), 'utf8')) as TextCase[];

const SCRIPT = '<script type="application/anfra-app">';

/** An SDK in a page whose document is `html`, as a browser parses it. */
function pageOf (html: string, datasets: Record<string, DatasetDescriptor> = { sales: salesDataset, hr: { ...salesDataset, name: 'hr' } }) {
  vi.stubGlobal('document', new DOMParser().parseFromString(html, 'text/html'));
  const stub = stubBackend();
  return { sdk: createSdk({ datasets, user: testUser, backend: stub.backend }), stub };
}

const declaring = (declaration: object, extra = '') => pageOf(`${SCRIPT}${JSON.stringify(declaration)}</script>${extra}`);

/** `json` with its mappings by id: their order means nothing, and the readers' differ. */
function sorted (json: AppJson): AppJson {
  return { ...json, mappings: [...json.mappings].sort((a: MappingJson, b: MappingJson) => (a.id < b.id ? -1 : 1)) };
}

afterEach(() => { vi.unstubAllGlobals(); });

describe('Anfra.loadApp() reads the app declaration as the server does', () => {
  it.each(cases)('$name', (c) => {
    const lines = c.script ? [SCRIPT, ...c.script, '</script>'] : c.html!;
    const { sdk } = pageOf(lines.join(c.crlf ? '\r\n' : '\n'));
    if ((c.page ?? c.want) === 'app') {
      expect(sorted((sdk.loadApp()).toJSON())).toEqual(sorted(c.app!));
      return;
    }
    expect(() => sdk.loadApp()).toThrow(ValidationError);
    if (c.want === 'none') expect(() => sdk.loadApp()).toThrow('found no <script type="application/anfra-app"> above the script that calls it');
    // A declaration that isn't right leaves no part of an app behind.
    expect(sdk.apps).toEqual([]);
  });
});

const DECLARED = {
  title: 'Sales',
  queries: {
    byRegion: { dataset: 'sales', aql: 'explore { dimensions { region: users.region } }', pageSize: 50 },
    trend: { dataset: 'sales', aql: 'explore { dimensions { month: orders.created_at } }' },
  },
  filters: { region: { dataset: 'sales', field: 'users.region', appliesTo: { byRegion: 'users.region' } } },
  dateDrills: { grain: { default: 'month', appliesTo: { trend: 'orders.created_at' } } },
  crossFilters: { byRegion: { trend: true } },
};

describe('an app from Anfra.loadApp()', () => {
  it('sends what the same app built with createApp sends, as a reader uses it', async () => {
    const loaded = declaring(DECLARED);
    const app = loaded.sdk.loadApp();
    const built = pageOf('');
    const same = built.sdk.createApp({ title: 'Sales' });
    const byRegion = same.createQuery('byRegion', DECLARED.queries.byRegion);
    const trend = same.createQuery('trend', DECLARED.queries.trend);
    const region = same.createFilter('region', { dataset: 'sales', field: 'users.region' });
    const grain = same.createDateDrill('grain', { default: 'month' });
    same.mapControl(region, byRegion, { field: 'users.region' });
    same.mapControl(grain, trend, { field: 'orders.created_at' });
    same.mapCrossFilter(byRegion, trend);

    expect(app.toJSON()).toEqual(same.toJSON());
    const use = async (used: DeclaredApp) => {
      await used.execute();
      used.controls.region.setCondition({ operator: 'is', values: ['APAC'] });
      const drill = used.controls.grain;
      if (drill.kind === 'dateDrill') drill.setGrain('week');
      used.queries.byRegion.setSort([{ field: 'region', direction: 'desc' }]);
      used.queries.byRegion.setPageSize(10);
      await used.execute();
    };
    await use(app);
    await use(same as unknown as DeclaredApp);
    expect(loaded.stub.queries).toHaveLength(4);
    expect(loaded.stub.queries).toEqual(built.stub.queries);
  });

  it('refuses every call that would change what it declares', () => {
    const { sdk } = declaring(DECLARED);
    const app = sdk.loadApp();
    const before = app.toJSON();
    const [loaded] = sdk.apps;
    const { byRegion, trend } = loaded.queries;
    const { region, grain } = loaded.controls;
    const calls: Record<string, () => unknown> = {
      'app.createQuery': () => loaded.createQuery('more', DECLARED.queries.trend),
      'app.createFilter': () => loaded.createFilter('more', { type: 'string' }),
      'app.createDateDrill': () => loaded.createDateDrill('more'),
      'app.mapControl': () => loaded.mapControl(region, trend, { field: 'users.region' }),
      'app.mapCrossFilter': () => loaded.mapCrossFilter(trend, byRegion),
      'query.update': () => trend.update({ aql: 'other' }),
      'query.remove': () => trend.remove(),
      'filter.update': () => (region as unknown as { update (changes: object): void }).update({ label: 'R' }),
      'filter.remove': () => region.remove(),
      'dateDrill.update': () => (grain as unknown as { update (changes: object): void }).update({ label: 'G' }),
      'dateDrill.remove': () => grain.remove(),
      'mapping.remove': () => loaded.mappings.find((edge) => edge.kind === 'control')!.remove(),
      'crossFilter.remove': () => loaded.crossFilters[0].remove(),
    };
    Object.entries(calls).forEach(([call, make]) => {
      expect(make, call).toThrow(expect.objectContaining({ code: 'declaration_invalid', message: expect.stringContaining(`${call} can't be used on an app from Anfra.loadApp()`) as string }));
    });
    expect(app.toJSON()).toEqual(before);
  });

  it('has none of those calls in its type', () => {
    type Refused = 'createQuery' | 'createFilter' | 'createDateDrill' | 'mapControl' | 'mapCrossFilter' | 'update' | 'remove';
    expectTypeOf<Extract<keyof DeclaredApp, Refused>>().toEqualTypeOf<never>();
    expectTypeOf<Extract<keyof DeclaredQuery, Refused>>().toEqualTypeOf<never>();
    expectTypeOf<Extract<keyof DeclaredApp['controls'][string], Refused>>().toEqualTypeOf<never>();
    expectTypeOf<Extract<keyof DeclaredApp['mappings'][number], Refused>>().toEqualTypeOf<never>();
    expectTypeOf<Extract<keyof DeclaredApp['mappings'][number]['from'], Refused>>().toEqualTypeOf<never>();
    expectTypeOf<DeclaredQuery['setPageSize']>().toEqualTypeOf<(pageSize: number) => void>();
  });

  it('leaves a second app on the page to createApp', () => {
    const { sdk } = declaring(DECLARED);
    sdk.loadApp();
    const builder = sdk.createApp({ name: 'builder', title: 'Builder' });
    const query = builder.createQuery('trend', DECLARED.queries.trend);
    query.update({ aql: 'other' });
    query.remove();
    expect(sdk.apps.map((app) => [app.name, app.title])).toEqual([['', 'Sales'], ['builder', 'Builder']]);
  });

  it('has the name its declaration gives it, which no other app on the page can take', () => {
    const { sdk } = declaring({ ...DECLARED, name: 'dashboard' });
    expect(sdk.loadApp().name).toBe('dashboard');
    expect(sdk.createApp().name).toBe('');
    expect(() => sdk.createApp({ name: 'dashboard' })).toThrow("The page already has an app named 'dashboard'.");
  });

  it('needs a name when an app without one was made first', () => {
    const { sdk } = declaring(DECLARED);
    sdk.createApp();
    expect(() => sdk.loadApp()).toThrow('In an app declaration, add "name": "dashboard".');
  });

  it('is loaded once', () => {
    const { sdk } = declaring(DECLARED);
    sdk.loadApp();
    expect(() => sdk.loadApp()).toThrow('Anfra.loadApp() was already called');
    expect(sdk.apps).toHaveLength(1);
  });

  it("takes only the page's datasets, and their fields", () => {
    expect(() => declaring({ queries: { q: { dataset: 'finance', aql: 'x' } } }).sdk.loadApp()).toThrow("Unknown dataset 'finance'");
    expect(() => declaring({ filters: { f: { dataset: 'sales', field: 'users.regoin' } } }).sdk.loadApp()).toThrow("Did you mean 'users.region'?");
  });
});

it('says why the JSON is wrong, without the line of the text it was converted to', () => {
  const { sdk } = pageOf(`${SCRIPT}{\n"queries": { "q": { "dataset": "sales", "aql": \`a\n\nb\` },\n x } }</script>`);
  const message = (() => { try { sdk.loadApp(); } catch (err) { return (err as Error).message; } return ''; })();
  expect(message).toContain("The app declaration isn't valid JSON: ");
  expect(message).not.toMatch(/position|line \d/);
});

/** The fqns and fields `json`'s filters need, as datasets. */
function datasetsOf (json: AppJson): Record<string, DatasetDescriptor> {
  const datasets: Record<string, DatasetDescriptor> = {};
  Object.values(json.queries).forEach(({ dataset }) => {
    datasets[dataset] ??= { id: dataset, name: dataset, data_models: [], metrics: [] } as unknown as DatasetDescriptor;
  });
  Object.values(json.filters as Record<string, { dataset: string, field: string }>).forEach(({ dataset, field }) => {
    const [model, name] = field.split('.');
    datasets[dataset].data_models.push({ id: model, name: model, fields: [{ name, type: 'text', is_custom_measure: false }] });
  });
  return datasets;
}

describe('a real app, rewritten with an app declaration', () => {
  it.each(['sales-dashboard', 'balance-room'])('%s declares what the original does', (name) => {
    const [original] = JSON.parse(readFileSync(resolve(TESTDATA, `apps/${name}.json`), 'utf8')) as AppJson[];
    const { sdk } = pageOf(readFileSync(resolve(TESTDATA, `declared/${name}.html`), 'utf8'), datasetsOf(original));
    expect(sorted(sdk.loadApp().toJSON())).toEqual(sorted(original));
  });
});
