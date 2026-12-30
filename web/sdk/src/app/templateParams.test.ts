import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { afterEach, describe, expect, expectTypeOf, it, vi } from 'vitest';
import { ValidationError } from '../common/errors';
import type { TemplateParams } from './templateParams';
import { createSdk } from './sdk';
import { salesDataset, stubBackend, testUser } from './testSupport';

/** A definition and what each reader makes of its template params block: Go's test reads the same file (shared/repoformat). */
interface ParamsCase {
  name: string;
  html?: string[];
  script?: string[];
  crlf?: boolean;
  want: 'none' | 'error' | 'params';
  /** What the page gets when it can't tell what the server's reader refuses. */
  page?: 'params';
  params?: Omit<TemplateParams, 'values'> & { values: Record<string, { field: string, value: string }> };
}

const cases = JSON.parse(
  readFileSync(resolve(__dirname, '../../../../shared/repoformat/testdata/templateparams.json'), 'utf8'),
) as ParamsCase[];

const SCRIPT = '<script type="application/anfra-template-params">';

/** An SDK in a page whose document is `html`, as a browser parses it. */
function pageOf (html: string) {
  vi.stubGlobal('document', new DOMParser().parseFromString(html, 'text/html'));
  const stub = stubBackend();
  return { sdk: createSdk({ datasets: { sales: salesDataset }, user: testUser, backend: stub.backend }), stub };
}

afterEach(() => { vi.unstubAllGlobals(); });

describe('Anfra.templateParams() reads the template params block as the server does', () => {
  it.each(cases)('$name', (c) => {
    const lines = c.script ? [SCRIPT, ...c.script, '</script>'] : c.html!;
    const { sdk } = pageOf(lines.join(c.crlf ? '\r\n' : '\n'));
    if ((c.page ?? c.want) === 'params') {
      const { datasets, models, fields, values } = sdk.templateParams();
      expect([datasets, models, fields, values].map((section) => Object.entries(section))).toEqual([
        Object.entries(c.params!.datasets), Object.entries(c.params!.models), Object.entries(c.params!.fields),
        Object.entries(c.params!.values).map(([key, { value }]) => [key, value]),
      ]);
      return;
    }
    expect(() => sdk.templateParams()).toThrow(ValidationError);
    if (c.want === 'none') expect(() => sdk.templateParams()).toThrow('found no <script type="application/anfra-template-params"> above the script that calls it');
  });
});

const BLOCK = `${SCRIPT}{
  "datasets": { "shop": "sales" },
  "models": { "people": "users" },
  "fields": { "region": "users.region", "ordered": "orders.created_at" },
  "values": { "home": { "field": "region", "value": "APAC" } }
}</script>`;

describe('the params Anfra.templateParams() gives', () => {
  it('throw when code reads a key the block lacks, naming the section and the key', () => {
    const { datasets, models, fields, values } = pageOf(BLOCK).sdk.templateParams();
    expect(() => datasets.store).toThrow(ValidationError);
    expect(() => datasets.store).toThrow("The template params block has no 'store' in datasets");
    expect(() => models.users).toThrow("no 'users' in models");
    expect(() => fields.regoin).toThrow("no 'regoin' in fields. Did you mean 'region'?");
    expect(() => values.away).toThrow("no 'away' in values");
  });

  it("throw for a key that only JavaScript's objects have, and for any key of a section left out", () => {
    const { fields, models } = pageOf(`${SCRIPT}{ "fields": { "a": "x" } }</script>`).sdk.templateParams();
    expect(() => fields.constructor).toThrow("no 'constructor' in fields");
    expect(() => fields.toString).toThrow("no 'toString' in fields");
    expect(() => models.orders).toThrow("no 'orders' in models");
  });

  it('can be serialized and awaited, which look up keys of their own', async () => {
    const names = pageOf(BLOCK).sdk.templateParams();
    expect(JSON.parse(JSON.stringify(names))).toEqual({
      datasets: { shop: 'sales' }, models: { people: 'users' },
      fields: { region: 'users.region', ordered: 'orders.created_at' }, values: { home: 'APAC' },
    });
    expect(await Promise.resolve(names.fields)).toBe(names.fields);
    const { fields } = pageOf(`${SCRIPT}{ "fields": { "then": "orders.then", "toJSON": "orders.json" } }</script>`).sdk.templateParams();
    expect([fields.then, fields.toJSON]).toEqual(['orders.then', 'orders.json']);
  });

  it("can't be changed", () => {
    const names = pageOf(BLOCK).sdk.templateParams();
    expect(() => { (names.fields as Record<string, string>).region = 'other'; }).toThrow(TypeError);
    expect(() => { (names.fields as Record<string, string>).added = 'other'; }).toThrow(TypeError);
    expect(() => { (names as { fields: object }).fields = {}; }).toThrow(TypeError);
    expect(names.fields.region).toBe('users.region');
    expectTypeOf(names.values).toEqualTypeOf<Readonly<Record<string, string>>>();
  });
});

it('gives an app built from its names what the same app with them in its code has', async () => {
  const build = (sdk: ReturnType<typeof pageOf>['sdk'], dataset: string, model: string, region: string, ordered: string, home: string) => {
    const app = sdk.createApp({ title: 'Sales' });
    const byRegion = app.createQuery('byRegion', { dataset, aql: `explore { dimensions { r: ${region} } measures { n: count(${model}.id) } }` });
    const trend = app.createQuery('trend', { dataset, aql: `explore { dimensions { d: ${ordered} } filters { ${region} is '${home}' } }` });
    const filter = app.createFilter('region', { dataset, field: region, default: { operator: 'is', values: [home] } });
    app.mapControl(filter, byRegion, { field: region });
    app.mapCrossFilter(byRegion, trend);
    return app;
  };
  const named = pageOf(BLOCK);
  const { datasets: D, models: M, fields: F, values: V } = named.sdk.templateParams();
  const fromNames = build(named.sdk, D.shop, M.people, F.region, F.ordered, V.home);
  const plain = pageOf('');
  const written = build(plain.sdk, 'sales', 'users', 'users.region', 'orders.created_at', 'APAC');

  expect(fromNames.toJSON()).toEqual(written.toJSON());
  await fromNames.execute();
  await written.execute();
  expect(named.stub.queries).toHaveLength(2);
  expect(named.stub.queries).toEqual(plain.stub.queries);
});

it('loads beside an app declaration, in either order', () => {
  const app = '<script type="application/anfra-app">{ "queries": { "q": { "dataset": "sales", "aql": "x" } } }</script>';
  [BLOCK + app, app + BLOCK].forEach((html) => {
    const { sdk } = pageOf(html);
    expect(sdk.templateParams().datasets.shop).toBe('sales');
    expect(Object.keys(sdk.loadApp().queries)).toEqual(['q']);
    expect(sdk.templateParams().fields.region).toBe('users.region');
  });
});
