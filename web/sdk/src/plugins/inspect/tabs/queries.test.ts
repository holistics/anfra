import {
  afterEach, describe, expect, it, vi,
} from 'vitest';
import {
  byTestId, inspect, REVENUE_AQL, REVENUE_STAMP, revenueResult, salesApp, salesSnapshot, type Harness,
} from './testSupport';
import { lineagePlugin } from '../../lineage';
import { exportPlugin } from '../../export';

const QUERIES = 'inspect.queries';

let harness: Harness | undefined;

afterEach(() => {
  harness?.unmount();
  harness = undefined;
  vi.restoreAllMocks();
});

/** Click a collapsible's summary, as a reader does, and wait for it to toggle. */
const toggle = async (details: HTMLElement | null) => {
  const toggled = new Promise((resolve) => details!.addEventListener('toggle', resolve, { once: true }));
  details!.querySelector('summary')!.click();
  await toggled;
  return details!;
};

const open = async (details: HTMLElement | null) => ((details as HTMLDetailsElement).open ? details! : toggle(details));

const count = (section: HTMLElement | null) => section?.querySelector('summary .count')?.textContent;

const search = (root: ShadowRoot, text: string) => {
  const input = byTestId<HTMLInputElement>(root, 'queries-search')!;
  input.value = text;
  input.dispatchEvent(new Event('input'));
};

describe('Queries', () => {
  it("draws each app's line, its sections and a row per query and control", async () => {
    harness = await inspect({ tab: QUERIES });
    const { root } = await harness.tab(QUERIES);
    expect(byTestId(root, 'app-line')?.textContent).toBe('Sales · Asia/Singapore · no unapplied changes');
    expect(count(byTestId(root, 'section-queries-0'))).toBe('2');
    expect(count(byTestId(root, 'section-controls-0'))).toBe('2');
    expect(byTestId(root, 'query-0/revenue')?.querySelector('.rows')?.textContent).toBe('2');
    expect(byTestId(root, 'control-0/region')).not.toBeNull();
    expect(byTestId(root, 'section-selection-0')).toBeNull();
    expect(byTestId(root, 'queries-filter-errors')?.textContent).toBe('Errors (1)');
  });

  it("shows a query's error on its line, closed or not", async () => {
    harness = await inspect({ tab: QUERIES });
    const { root } = await harness.tab(QUERIES);
    const row = byTestId<HTMLDetailsElement>(root, 'query-0/orders')!;
    expect(row.open).toBe(false);
    expect(byTestId(row, 'query-error')?.textContent).toBe('query_invalid (user): Unknown field orders.status');
  });

  it('narrows by search and filter, and keeps both across a remount of the tab', async () => {
    harness = await inspect({ tab: QUERIES });
    const first = await harness.tab(QUERIES);
    search(first.root, 'rev');
    expect(byTestId(first.root, 'query-0/orders')).toBeNull();
    expect(count(byTestId(first.root, 'section-queries-0'))).toBe('1 of 2');
    expect(byTestId(first.root, 'section-controls-0')?.querySelector('.note')?.textContent).toBe('No controls match "rev".');
    first.unmount();

    const { root } = await harness.tab(QUERIES);
    expect(byTestId<HTMLInputElement>(root, 'queries-search')?.value).toBe('rev');
    expect(byTestId(root, 'query-0/orders')).toBeNull();
    search(root, '');
    byTestId(root, 'queries-filter-errors')!.click();
    expect(byTestId(root, 'queries-filter-errors')?.getAttribute('aria-pressed')).toBe('true');
    expect(byTestId(root, 'query-0/revenue')).toBeNull();
    expect(byTestId(root, 'query-0/orders')).not.toBeNull();
    expect(byTestId(root, 'section-controls-0')?.querySelector('.note')?.textContent).toBe('Controls have no error state.');
    expect(harness.state.queries.filter).toBe('errors');
  });

  it('opens a row to its general facts and keeps it open across a snapshot', async () => {
    harness = await inspect({ tab: QUERIES });
    const { root } = await harness.tab(QUERIES);
    await open(byTestId(root, 'query-0/revenue'));
    expect(harness.state.queries.open.has('query:0/revenue')).toBe(true);
    const general = byTestId(byTestId(root, 'query-0/revenue')!, 'general')!;
    expect(general.textContent).toContain('sales');
    expect(general.textContent).toContain('In 1 place');
    expect(general.textContent).toContain('Cross-filtersNo query');
    harness.post(salesSnapshot());
    expect(byTestId<HTMLDetailsElement>(root, 'query-0/revenue')?.open).toBe(true);
  });

  it('forgets what it kept of a query the app removed, so one made again by its name starts closed', async () => {
    harness = await inspect({ tab: QUERIES });
    const { root } = await harness.tab(QUERIES);
    await open(byTestId(root, 'query-0/revenue'));
    harness.state.data.open.add('0/revenue');
    harness.mounted.panel.show(QUERIES, { entity: 'query', app: 0, name: 'revenue' });
    const app = salesApp();
    delete app.queries.revenue;
    delete app.declaration.queries.revenue;

    harness.post(salesSnapshot([app]));

    expect(harness.state.queries.open.has('query:0/revenue')).toBe(false);
    expect(harness.state.data.open.has('0/revenue')).toBe(false);
    harness.post(salesSnapshot());
    expect(byTestId<HTMLDetailsElement>(root, 'query-0/revenue')?.open).toBe(false);
  });

  it('shows the code a query declared and ran, a tab at a time', async () => {
    harness = await inspect({ tab: QUERIES });
    const { root } = await harness.tab(QUERIES);
    const row = await open(byTestId(root, 'query-0/revenue'));
    const code = await open(byTestId(row, 'code'));
    const tabs = [...code.querySelectorAll<HTMLButtonElement>('.code-tab')];
    expect(tabs.map((t) => t.textContent)).toEqual(['Declared AQL', 'Executed AQL', 'Executed SQL', 'Signature']);
    expect(tabs[1]?.getAttribute('aria-selected')).toBe('true');
    expect(code.querySelector('.code-text')?.textContent).toBe('explore sales { ... }');
    tabs[2]!.click();
    expect(code.querySelector('.code-text')?.textContent).toBe('SELECT region, SUM(amount) FROM orders GROUP BY 1');
    tabs[0]!.click();
    expect(code.querySelector('.code-text')?.textContent).toBe(REVENUE_AQL);
  });

  it('says what a reader changed, and keeps the AQL the author wrote as the declared one', async () => {
    harness = await inspect({ tab: QUERIES });
    const app = salesApp();
    app.queries.revenue.readerChange = { aql: 'explore { written }', note: 'By City instead of Region' };
    harness.post({ ...salesSnapshot(), apps: [app] });
    const { root } = await harness.tab(QUERIES);
    const row = await open(byTestId(root, 'query-0/revenue'));
    expect(row.textContent).toContain('Changed by the readerBy City instead of Region');
    const code = await open(byTestId(row, 'code'));
    code.querySelectorAll<HTMLButtonElement>('.code-tab')[0]!.click();
    expect(code.querySelector('.code-text')?.textContent).toBe('explore { written }');
  });

  it("shows a JSON signature as the Declaration shows JSON, its AQL across its lines", async () => {
    const signature = JSON.stringify({ declaration: { dataset: 'sales', aql: REVENUE_AQL }, conditions: [] });
    const app = salesApp();
    app.queries.revenue.signature = signature;
    harness = await inspect({ tab: QUERIES, snapshot: salesSnapshot([app]) });
    const { root } = await harness.tab(QUERIES);
    const row = await open(byTestId(root, 'query-0/revenue'));
    const code = await open(byTestId(row, 'code'));
    code.querySelectorAll<HTMLButtonElement>('.code-tab')[3]!.click();
    const text = code.querySelector('.code-text')!;
    // The text is the JSON, pretty-printed; the AQL's line breaks are drawn, not in it.
    expect(text.textContent).toBe(JSON.stringify(JSON.parse(signature), null, 2));
    expect([...text.querySelectorAll('.tok-key')].map((key) => key.textContent)).toContain('"aql"');
    expect(text.querySelectorAll('.json-br')).toHaveLength(REVENUE_AQL.split('\n').length - 1);
  });

  it("lists a query's filters, active first, with a link to the control", async () => {
    harness = await inspect({ tab: QUERIES });
    const { root } = await harness.tab(QUERIES);
    const row = await open(byTestId(root, 'query-0/revenue'));
    const filters = byTestId(row, 'filters')!;
    // `region` is set; `orders` selects nothing, so its cross-filter is inactive.
    expect(byTestId(filters, 'filters-active')?.textContent).toBe('Active (1)');
    expect(byTestId(filters, 'filter-list')?.children).toHaveLength(1);
    byTestId(filters, 'filters-all')!.click();
    expect(byTestId(byTestId(root, 'query-0/revenue')!, 'filter-list')?.children).toHaveLength(2);
    byTestId(byTestId(root, 'query-0/revenue')!, 'filter-source')!.click();
    expect(byTestId<HTMLDetailsElement>(root, 'control-0/region')?.open).toBe(true);
  });

  it('lists the requests made for a query, opened to their rows', async () => {
    harness = await inspect({ tab: QUERIES });
    const { root } = await harness.tab(QUERIES);
    await harness.frameCall('core.submitQuery', { dataset: 'sales', aql: REVENUE_AQL, input: {} }, REVENUE_STAMP);
    const row = await open(byTestId(root, 'query-0/revenue'));
    expect(byTestId(row, 'general')?.textContent).toMatch(/database · \d+ ms/);
    const requests = await open(byTestId(row, 'requests'));
    expect(requests.querySelector('summary .count')?.textContent).toBe('· 1');
    const request = requests.querySelector<HTMLElement>('[data-testid^="request-"]')!;
    expect(request.querySelector('summary')?.textContent).toContain('database · 2 rows');
    await open(request);
    expect(byTestId(request, 'request-preview')?.querySelectorAll('tbody tr')).toHaveLength(2);
    expect(byTestId(root, 'section-other')).toBeNull();
  });

  it('lists a plugin\'s variant of a query under it, labelled, and never times it as the last run', async () => {
    harness = await inspect({ tab: QUERIES });
    const { root } = await harness.tab(QUERIES);
    await harness.frameCall('core.submitQuery', { dataset: 'sales', aql: 'explore orders {}', input: {} }, { ...REVENUE_STAMP, variant: 'underlying' });
    const row = await open(byTestId(root, 'query-0/revenue'));
    expect(byTestId(row, 'general')?.textContent).not.toMatch(/\d+ ms/);
    const requests = await open(byTestId(row, 'requests'));
    const request = requests.querySelector<HTMLElement>('[data-testid^="request-"]')!;
    expect(request.querySelector('summary')?.textContent).toContain('underlying · database · 2 rows');
  });

  it('keeps a removed query\'s requests under its name, marked removed', async () => {
    harness = await inspect({ tab: QUERIES });
    const { root } = await harness.tab(QUERIES);
    await harness.frameCall('core.submitQuery', { dataset: 'sales', aql: REVENUE_AQL, input: {} }, { app: 0, query: 'gone' });
    const removed = byTestId(root, 'section-removed-0')!;
    expect(count(removed)).toBe('1');
    const row = byTestId(removed, 'removed-0/gone')!;
    expect(row.querySelector('summary')?.textContent).toContain('gone');
    expect(row.querySelector('summary')?.textContent).toContain('removed');
    await open(row);
    expect(row.querySelectorAll('[data-testid^="request-"]')).toHaveLength(1);
    expect(byTestId(root, 'section-other')).toBeNull();
  });

  it('starts a query created again by its name with no requests, the earlier one\'s under removed', async () => {
    const app = salesApp();
    app.queries.revenue = { ...app.queries.revenue!, id: 2 };
    harness = await inspect({ tab: QUERIES, snapshot: salesSnapshot([app]) });
    const { root } = await harness.tab(QUERIES);
    await harness.frameCall('core.submitQuery', { dataset: 'sales', aql: REVENUE_AQL, input: {} }, { ...REVENUE_STAMP, id: 1 });
    const row = await open(byTestId(root, 'query-0/revenue'));
    expect(byTestId(row, 'requests')).toBeNull();
    expect(byTestId(row, 'general')?.textContent).not.toMatch(/\d+ ms/);
    const removed = byTestId(root, 'section-removed-0')!;
    expect(byTestId(removed, 'removed-0/revenue')?.querySelector('summary')?.textContent).toContain('1 request');
  });

  // What the cache did: on the query's line, a hit's badge, or a warning's when it ran without the
  // cache it asked for; opened, a line saying when its rows were read and expire, with its key.
  it('shows what the cache did for a query: a hit, when its rows were read and expire, its key', async () => {
    const at = (minutes: number) => new Date(Date.now() + minutes * 60_000);
    const app = salesApp();
    app.queries.revenue.debug = { fromCache: true, cache: { hit: true, key: 'k1:abc', cachedAt: at(-181), expiresAt: at(57.5) } };
    harness = await inspect({ tab: QUERIES, snapshot: salesSnapshot([app]) });
    const { root } = await harness.tab(QUERIES);
    const row = byTestId(root, 'query-0/revenue')!;
    expect(row.querySelector('summary .a-badge')?.textContent).toBe('cache');
    await open(row);
    expect(byTestId(byTestId(row, 'general')!, 'cache')?.textContent).toBe('Hit · read 3h ago · expires in 57m');
    expect(byTestId(row, 'copy-cache-key')).not.toBeNull();
  });

  it("shows why a query ran without the cache: the warning's, or no duration", async () => {
    const message = "The query ran without the cache, because the cache isn't working. The server's log says why.";
    const app = salesApp();
    app.queries.revenue.debug = { fromCache: false, cache: { hit: false, key: 'k1:abc', warning: { code: 'cache_unavailable', message } } };
    harness = await inspect({ tab: QUERIES, snapshot: salesSnapshot([app]) });
    const { root } = await harness.tab(QUERIES);
    const row = byTestId(root, 'query-0/revenue')!;
    const badge = row.querySelector<HTMLElement>('summary .a-badge')!;
    expect([badge.textContent, badge.dataset.tip]).toEqual(['no cache', message]);
    await open(row);
    expect(byTestId(row, 'general')?.textContent).toContain(`CacheNot used: ${message}`);

    harness.post(salesSnapshot());
    expect(byTestId(root, 'query-0/revenue')?.querySelector(':scope > summary .a-badge')).toBeNull();
    expect(byTestId(root, 'general')?.textContent).toContain('CacheNot used');
  });

  it('shows the repo turning the cache off as its own choice: muted, with no badge', async () => {
    const message = 'The query ran without the cache, because the repo turns it off (query.cache.enabled: false).';
    const app = salesApp();
    app.queries.revenue.debug = { fromCache: false, cache: { hit: false, warning: { code: 'cache_disabled', message } } };
    harness = await inspect({ tab: QUERIES, snapshot: salesSnapshot([app]) });
    const { root } = await harness.tab(QUERIES);
    const row = byTestId(root, 'query-0/revenue')!;
    expect(row.querySelector(':scope > summary .a-badge')).toBeNull();
    await open(row);
    const line = Array.from(byTestId(row, 'general')!.querySelectorAll('dd')).find((dd) => dd.textContent?.startsWith('Not used'));
    expect(line?.querySelector('.muted')?.textContent).toBe(`Not used: ${message}`);
  });

  // A refresh says so on its request, and a later page shows the bound it sent.
  it("shows a request's refresh, its cache, and a later page's bound", async () => {
    const cachedAt = new Date();
    harness = await inspect({
      tab: QUERIES,
      submitQuery: () => ({ ...revenueResult, debug: { fromCache: false, cache: { hit: false, key: 'k1:abc', cachedAt, expiresAt: new Date(cachedAt.getTime() + 3_630_000) } } }),
    });
    const { root } = await harness.tab(QUERIES);
    await harness.frameCall('core.submitQuery', { dataset: 'sales', aql: REVENUE_AQL, input: {}, bustCache: true }, REVENUE_STAMP);
    await harness.frameCall('core.submitQuery', { dataset: 'sales', aql: REVENUE_AQL, input: { pagination: { page: 2, pageSize: 2 } }, minCachedAt: cachedAt.toISOString() }, REVENUE_STAMP);
    const row = await open(byTestId(root, 'query-0/revenue'));
    const [later, refreshed] = Array.from((await open(byTestId(row, 'requests'))).querySelectorAll<HTMLElement>('[data-testid^="request-"]'));
    expect(refreshed.querySelector('summary')?.textContent).toContain('refresh · database · 2 rows');
    expect(byTestId(await open(refreshed), 'cache')?.textContent).toBe('Refreshed · read < 1m ago · expires in 1h');
    await open(later);
    expect(byTestId(later, 'cache')?.textContent).toMatch(/^Miss · read/);
    expect(later.textContent).toContain(`"minCachedAt": "${cachedAt.toISOString()}"`);
  });

  it("shows what the cache did for an export's query", async () => {
    const exportQuery = async () => ({
      url: 'u', filename: 'revenue.csv', format: 'csv', rowCount: 2, expiresAt: new Date(),
      cache: { hit: true, key: 'k1:abc', cachedAt: new Date(Date.now() - 181 * 60_000), expiresAt: new Date(Date.now() + 57.5 * 60_000) },
    });
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {}); // the plugin saves the file through a link
    harness = await inspect({ tab: QUERIES, plugins: [exportPlugin({ exportQuery })] });
    const { root } = await harness.tab(QUERIES);
    await harness.frameCall('export.query', { dataset: 'sales', aql: REVENUE_AQL, input: {}, format: 'csv' }, REVENUE_STAMP);
    const row = await open(byTestId(root, 'query-0/revenue'));
    const request = (await open(byTestId(row, 'requests'))).querySelector<HTMLElement>('[data-testid^="request-"]')!;
    expect(byTestId(await open(request), 'cache')?.textContent).toBe('Hit · read 3h ago · expires in 57m');
  });

  it('lists requests no query claims under Other requests', async () => {
    harness = await inspect({ tab: QUERIES });
    const { root } = await harness.tab(QUERIES);
    await harness.frameCall('core.submitQuery', { dataset: 'sales', aql: 'explore sales { measures { revenue } }', input: {} });
    const other = byTestId(root, 'section-other')!;
    expect(count(other)).toBe('1');
    const card = await open(other.querySelector<HTMLElement>('[data-testid^="request-"]'));
    expect(card.querySelector('.name')?.textContent).toBe('sales');
    expect(card.querySelector('dl')?.textContent).toContain('core.submitQuery');
  });

  it('opens and flashes the row a link reveals, clearing what hides it', async () => {
    harness = await inspect({ tab: QUERIES });
    const { root } = await harness.tab(QUERIES);
    search(root, 'rev');
    await toggle(byTestId(root, 'section-queries-0'));
    expect(harness.state.queries.closed.has('0:queries')).toBe(true);
    harness.mounted.panel.show(QUERIES, { entity: 'query', app: 0, name: 'orders' });
    const row = byTestId<HTMLDetailsElement>(root, 'query-0/orders')!;
    expect(row.open).toBe(true);
    expect(row.classList.contains('flash')).toBe(true);
    expect(byTestId<HTMLInputElement>(root, 'queries-search')?.value).toBe('');
  });

  it("opens a revealed control's row, and again on a repeat reveal", async () => {
    harness = await inspect({ tab: QUERIES });
    const { root } = await harness.tab(QUERIES);
    harness.mounted.panel.show(QUERIES, { entity: 'control', app: 0, name: 'region' });
    const row = byTestId<HTMLDetailsElement>(root, 'control-0/region')!;
    expect(row.open).toBe(true);
    expect(row.classList.contains('flash')).toBe(true);
    row.classList.remove('flash');
    await toggle(row);
    harness.mounted.panel.show(QUERIES, { entity: 'control', app: 0, name: 'region' });
    const again = byTestId<HTMLDetailsElement>(root, 'control-0/region')!;
    expect(again.open).toBe(true);
    expect(again.classList.contains('flash')).toBe(true);
  });

  it('selects a marked query it reveals', async () => {
    harness = await inspect({ tab: QUERIES });
    harness.mounted.panel.show(QUERIES, { entity: 'query', app: 0, name: 'revenue' });
    expect(harness.mounted.panel.selection).toBe('0.0');
  });

  it('waits for the frame', async () => {
    harness = await inspect();
    harness.mounted.panel.hide();
    harness.mounted.panel.show(QUERIES);
    const { root } = await harness.tab(QUERIES);
    expect(byTestId(root, 'inspect-waiting')).not.toBeNull();
  });

  it('shows a query in Lineage through its marker, from its summary, when lineage is installed', async () => {
    harness = await inspect({ tab: QUERIES, plugins: [lineagePlugin({ lineage: vi.fn(async () => ({ results: [] })) } as never)] });
    const { root } = await harness.tab(QUERIES);
    const row = byTestId<HTMLDetailsElement>(root, 'query-0/revenue')!;
    byTestId(row.querySelector('summary')!, 'show-in-lineage')!.click();
    // The row stays as it was: the click is the button's.
    expect(row.open).toBe(false);
    expect(harness.mounted.panel.tab).toBe('lineage.lineage');
    expect(harness.mounted.panel.selection).toBe('0.0');
    // `orders` is drawn nowhere on the page, so it can't be selected.
    const orders = byTestId<HTMLButtonElement>(byTestId(root, 'query-0/orders')!.querySelector('summary')!, 'show-in-lineage')!;
    expect(orders.disabled).toBe(true);
    expect(orders.parentElement?.dataset.tip).toContain('Not on the page');
  });

  it('offers no Lineage link without lineage', async () => {
    harness = await inspect({ tab: QUERIES });
    const { root } = await harness.tab(QUERIES);
    await open(byTestId(root, 'query-0/revenue'));
    expect(byTestId(root, 'show-in-lineage')).toBeNull();
  });
});
