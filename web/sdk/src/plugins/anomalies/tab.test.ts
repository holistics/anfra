import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  inspect, salesApp, salesSnapshot, type Harness,
} from '../inspect/tabs/testSupport';
import { anomaliesPlugin } from '.';
import { filtersOf, gaugeReach } from './tab';
import type { Findings } from './findings';

const TAB = 'anomalies.details';

const findings = (query: string, overrides: Partial<Findings> = {}): Findings => ({
  app: 0,
  query,
  title: query === 'revenue' ? 'Revenue over time' : 'Orders',
  measure: query,
  measureLabel: query === 'revenue' ? 'Revenue' : 'Orders',
  grain: 'week',
  from: '2025-11-24',
  to: '2026-11-16',
  k: 3,
  assessed: 48,
  notAssessed: 3,
  nonNegative: true,
  missing: 0,
  unusual: [
    { at: '2026-01-12', actual: 278322, expected: 230000, lower: 205000, upper: 255000, z: 5.6, rebound: false },
    { at: '2026-01-19', actual: 226341, expected: 270000, lower: 245000, upper: 295000, z: -3.8, rebound: true },
    { at: '2026-06-01', actual: 176828, expected: 240000, lower: 215000, upper: 265000, z: -4.2, rebound: false },
  ],
  ...overrides,
});

let harness: Harness | undefined;
afterEach(() => {
  harness?.unmount();
  harness = undefined;
  vi.restoreAllMocks();
});

const text = (root: ShadowRoot, selector: string) => [...root.querySelectorAll(selector)].map((element) => element.textContent?.trim());

describe('the Anomalies tab', () => {
  it('shows what the frame reported: the series, the counts, and a card per unusual week', async () => {
    harness = await inspect({ tab: TAB, plugins: [anomaliesPlugin()] });
    await harness.frameCall('anomalies.report', { app: 0, query: 'revenue', findings: findings('revenue') });
    const { root } = await harness.tab(TAB);
    await vi.waitFor(() => expect(text(root, '.headline')).toEqual(['3 unusual weeks']));
    expect(root.querySelector('.period')?.textContent).toBe('Revenue: 24 Nov 2025 – 16 Nov 2026');
    expect(root.querySelector('.list-head .a-badge')?.textContent).toBe('Method & limits');
    expect(root.querySelectorAll('.label-row svg.mark rect')).toHaveLength(9);
    // Type and radii come from anfra-design's tokens, each with a fallback for hosts without them.
    const css = [...root.querySelectorAll('style')].map((style) => style.textContent).join('');
    expect(css).toContain('font: var(--anfra-type-label, ');
    expect(css).toContain('border-radius: var(--anfra-radius-lg, ');
    expect(text(root, '.counts li')).toEqual(['1 above range', '1 below range', '1 rebound']);
    expect(text(root, '.bucket .when')).toEqual(['12 Jan 2026', '19 Jan 2026Rebound', '1 Jun 2026']);
    expect(text(root, '.bucket .swing')).toEqual(['↑ 5.6× usual swing', '↓ 3.8× usual swing', '↓ 4.2× usual swing']);

    expect(root.querySelector('.headline')?.getAttribute('style')).toBeNull();
    expect(root.querySelector('.sort')?.textContent).toBe('By date');
    (root.querySelector('.sort') as HTMLButtonElement).click();
    await vi.waitFor(() => expect(text(root, '.bucket .when')[0]).toBe('12 Jan 2026'));
    expect(text(root, '.bucket .when')).toEqual(['12 Jan 2026', '1 Jun 2026', '19 Jan 2026Rebound']);
    expect(root.querySelector('.sort')?.textContent).toBe('By most unusual');
  });

  it('draws every row\'s gauge on one scale, in usual swings, with the range k swings either side', async () => {
    harness = await inspect({ tab: TAB, plugins: [anomaliesPlugin()] });
    await harness.frameCall('anomalies.report', { app: 0, query: 'revenue', findings: findings('revenue') });
    const { root } = await harness.tab(TAB);
    await vi.waitFor(() => expect(root.querySelectorAll('.gauge')).toHaveLength(3));
    const reach = gaugeReach(findings('revenue'));
    expect(reach).toBe(7);
    expect(gaugeReach({ k: 3, unusual: [{ ...findings('revenue').unusual[0], z: 3.4 }] })).toBe(6);
    const ranges = [...root.querySelectorAll<HTMLElement>('.gauge .range')].map((range) => range.style.left);
    expect(new Set(ranges).size).toBe(1);
    const dots = [...root.querySelectorAll<HTMLElement>('.gauge .actual')].map((dot) => parseFloat(dot.style.left));
    expect(dots[0]).toBeCloseTo(((5.6 + reach) / (2 * reach)) * 100, 1);
    expect(dots[1]).toBeLessThan(50);
  });

  it('explains why nothing was judged, with no count', async () => {
    harness = await inspect({ tab: TAB, plugins: [anomaliesPlugin()] });
    await harness.frameCall('anomalies.report', {
      app: 0, query: 'revenue', findings: findings('revenue', { unusual: [], unjudged: 'history', assessed: 0, notAssessed: 3 }),
    });
    const { root } = await harness.tab(TAB);
    await vi.waitFor(() => expect(text(root, '.headline')).toEqual(['Not enough history']));
    expect(text(root, '.line')).toEqual(['Detection needs at least 4 weeks in a row, and the chart has 3. Widen its date range to check it.']);
    expect(root.textContent).not.toMatch(/0 unusual/);
  });

  it('notes an unfinished week and weeks with no data, and puts the conditional limits in Method & limits', async () => {
    harness = await inspect({ tab: TAB, plugins: [anomaliesPlugin()] });
    await harness.frameCall('anomalies.report', {
      app: 0,
      query: 'revenue',
      findings: findings('revenue', {
        inProgress: '2026-11-23', missing: 2, firstMissing: '2026-04-06', widenedBy: '2026-01-12', assessedFrom: '2025-12-15',
      }),
    });
    const { root } = await harness.tab(TAB);
    await vi.waitFor(() => expect(text(root, '.notes p')).toEqual([
      'Checked Revenue from 15 Dec 2025 onward. The weeks before it had too little history behind them.',
      '23 Nov 2026 isn\'t over yet, so it\'s left out',
      '2 weeks have no data, the first in 6 Apr 2026. The change across each gap counts as one step.',
    ]));
    expect(root.querySelector('.list-head .a-badge')?.textContent).toBe('Method & limits');
  });

  it('closes the panel when the reader clears the chart it shows', async () => {
    harness = await inspect({ tab: TAB, plugins: [anomaliesPlugin()] });
    await harness.frameCall('anomalies.report', { app: 0, query: 'revenue', findings: findings('revenue') });
    const { root } = await harness.tab(TAB);
    await vi.waitFor(() => expect(text(root, '.headline')).toEqual(['3 unusual weeks']));
    expect(harness.mounted.panel.open).toBe(true);
    await harness.frameCall('anomalies.report', { app: 0, query: 'revenue', findings: null, cleared: true });
    expect(harness.mounted.panel.open).toBe(false);
  });

  it('keeps the panel open when detection stops without the reader clearing it', async () => {
    harness = await inspect({ tab: TAB, plugins: [anomaliesPlugin()] });
    await harness.frameCall('anomalies.report', { app: 0, query: 'revenue', findings: findings('revenue') });
    await harness.tab(TAB);
    await harness.frameCall('anomalies.report', { app: 0, query: 'revenue', findings: null });
    expect(harness.mounted.panel.open).toBe(true);
  });

  it('shows the one chart a reveal names, else the one checked last, with no switcher', async () => {
    harness = await inspect({ tab: TAB, plugins: [anomaliesPlugin()] });
    await harness.frameCall('anomalies.report', { app: 0, query: 'revenue', findings: findings('revenue') });
    await harness.frameCall('anomalies.report', { app: 0, query: 'orders', findings: findings('orders', { unusual: [] }) });
    const { root } = await harness.tab(TAB);
    await vi.waitFor(() => expect(text(root, '.headline')).toEqual(['Nothing unusual']));
    expect(text(root, '.line')).toEqual(['Every week moved in line with the trend']);
    expect(root.querySelector('.counts, .rows')).toBeNull();

    harness.mounted.panel.show(TAB, { entity: 'query', app: 0, name: 'revenue' });
    await vi.waitFor(() => expect(text(root, '.headline')).toEqual(['3 unusual weeks']));

    expect(root.querySelector('.a-tab')).toBeNull();
    harness.mounted.panel.show(TAB, { entity: 'query', app: 0, name: 'orders' });
    await vi.waitFor(() => expect(text(root, '.headline')).toEqual(['Nothing unusual']));
  });

  it('forgets a chart whose detection was cleared', async () => {
    harness = await inspect({ tab: TAB, plugins: [anomaliesPlugin()] });
    await harness.frameCall('anomalies.report', { app: 0, query: 'revenue', findings: findings('revenue') });
    await harness.frameCall('anomalies.report', { app: 0, query: 'revenue', findings: null });
    const { root } = await harness.tab(TAB);
    await vi.waitFor(() => expect(root.querySelector('.note')?.textContent).toBe('Press Detect anomalies on a chart over time to check it for unusual values'));
  });

  it('refuses a report it can\'t read', async () => {
    harness = await inspect({ tab: TAB, plugins: [anomaliesPlugin()] });
    await expect(harness.frameCall('anomalies.report', { app: 0, query: 'revenue', findings: { title: 'x' } }))
      .rejects.toMatchObject({ code: 'invalid_request' });
    await expect(harness.frameCall('anomalies.report', { app: -1, query: 'revenue', findings: null }))
      .rejects.toMatchObject({ code: 'invalid_request' });
  });

  it('lists the filters the chart ran with, and leaves out a date drill, which narrows nothing', () => {
    const base = salesApp();
    const app = salesApp({
      declaration: {
        ...base.declaration,
        mappings: [
          ...base.declaration.mappings,
          { kind: 'control', id: 'm2', from: { kind: 'dateDrill', name: 'month' }, to: { kind: 'query', name: 'revenue' }, field: 'orders.created_at' },
        ],
      } as typeof base.declaration,
      controls: {
        ...base.controls,
        month: { kind: 'dateDrill', condition: { operator: 'transform_date_drill', values: ['datetrunc week'] }, appliedCondition: { operator: 'transform_date_drill', values: ['datetrunc week'] }, isDirty: false },
      } as typeof base.controls,
    });
    const panel = { snapshot: salesSnapshot([app]) } as never;
    const filters = filtersOf({ panel }, { app: 0, query: 'revenue' });
    expect(filters).toHaveLength(1);
    expect(filters[0]).toMatch(/^region .*EU/);
    expect(filtersOf({ panel }, { app: 0, query: 'gone' })).toEqual([]);
    // A filter on the series' own dates sets the chart's window, not the check: it isn't listed.
    expect(filtersOf({ panel }, { app: 0, query: 'revenue', timeField: 'orders.region' })).toEqual([]);
  });

  describe('a bucket\'s details', () => {
    const open = async () => {
      harness = await inspect({ tab: TAB, plugins: [anomaliesPlugin()] });
      await harness.frameCall('anomalies.report', { app: 0, query: 'revenue', findings: findings('revenue') });
      const tab = await harness.tab(TAB);
      await vi.waitFor(() => expect(tab.root.querySelectorAll('.bucket')).toHaveLength(3));
      return tab.root;
    };
    const press = (root: ShadowRoot, selector: string) => (root.querySelector(selector) as HTMLElement).click();

    it('opens from a row: back to the list, the week with its pager, the value against its range', async () => {
      const root = await open();
      press(root, '.bucket');
      await vi.waitFor(() => expect(root.querySelector('.back')?.textContent).toBe('‹ All unusual weeks'));
      expect(root.querySelector('.week')?.textContent).toContain('12 Jan 2026');
      expect(root.querySelector('.pager .count')?.textContent).toBe('1/3');
      expect(root.querySelector('.pager .count')?.getAttribute('data-tip')).toBe('3 unusual weeks in this range');
      expect(root.querySelector('.hero')?.textContent).toBe('278,322');
      expect(root.querySelector('.verdict')?.textContent).toBe('↑ 23,322 above the expected range');
      expect([...root.querySelectorAll('.value-gauge .edge')].map((edge) => edge.textContent)).toEqual(['205,000', '255,000']);
      expect([...root.querySelectorAll('.bucket-actions button')].map((button) => button.textContent)).toEqual(['Details', 'Query & data']);
      expect((root.querySelector('[data-key="pager:-1"]') as HTMLButtonElement).disabled).toBe(true);

      press(root, '.back');
      await vi.waitFor(() => expect(root.querySelectorAll('.bucket')).toHaveLength(3));
    });

    it('steps through the list with the pager and the arrow keys, in the list\'s order', async () => {
      const root = await open();
      press(root, '.bucket');
      await vi.waitFor(() => expect(root.querySelector('.pager .count')?.textContent).toBe('1/3'));
      press(root, '[data-key="pager:1"]');
      await vi.waitFor(() => expect(root.querySelector('.week')?.textContent).toContain('19 Jan 2026'));
      expect(root.querySelector('.week .a-badge')?.textContent).toBe('Rebound');
      expect(root.querySelector('.verdict')?.textContent).toBe('↓ 18,659 below the expected range');
      (root.host as HTMLElement).dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true }));
      await vi.waitFor(() => expect(root.querySelector('.pager .count')?.textContent).toBe('3/3'));
      expect((root.querySelector('[data-key="pager:1"]') as HTMLButtonElement).disabled).toBe(true);
      (root.host as HTMLElement).dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true }));
      await vi.waitFor(() => expect(root.querySelector('.pager .count')?.textContent).toBe('2/3'));
    });

    it('asks the frame for Details and Query & data, about the bucket shown', async () => {
      const root = await open();
      press(root, '.bucket');
      await vi.waitFor(() => expect(root.querySelector('[data-key="explain"]')).not.toBeNull());
      press(root, '[data-key="explain"]');
      press(root, '[data-key="query"]');
      await vi.waitFor(() => expect(harness!.posted.filter((message) => message.type === 'anfra:call' && message.name.startsWith('anomalies.') && message.name !== 'anomalies.highlight')
        .map((message) => message.type === 'anfra:call' && [message.name, message.request])).toEqual([
        ['anomalies.explain', { app: 0, query: 'revenue', at: '2026-01-12' }],
        ['anomalies.queryData', { app: 0, query: 'revenue', at: '2026-01-12' }],
      ]));
    });

    it('tells the app which bucket is open, so its chart highlights it, and clears it on the way back and on close', async () => {
      const root = await open();
      const highlights = () => harness!.posted.filter((message) => message.type === 'anfra:call' && message.name === 'anomalies.highlight')
        .map((message) => message.type === 'anfra:call' && message.request);
      press(root, '.bucket');
      await vi.waitFor(() => expect(highlights()).toEqual([{ app: 0, query: 'revenue', at: '2026-01-12' }]));
      press(root, '[data-key="pager:1"]');
      await vi.waitFor(() => expect(highlights().at(-1)).toEqual({ app: 0, query: 'revenue', at: '2026-01-19' }));
      press(root, '.back');
      await vi.waitFor(() => expect(highlights().at(-1)).toEqual({ app: 0, query: 'revenue', at: null }));
      press(root, '.bucket');
      await vi.waitFor(() => expect(highlights().at(-1)).toEqual({ app: 0, query: 'revenue', at: '2026-01-12' }));
      harness!.mounted.panel.hide();
      await vi.waitFor(() => expect(highlights().at(-1)).toEqual({ app: 0, query: 'revenue', at: null }));
    });

    it('goes back to the list when a new check no longer finds the bucket unusual', async () => {
      const root = await open();
      press(root, '.bucket');
      await vi.waitFor(() => expect(root.querySelector('.hero')).not.toBeNull());
      await harness!.frameCall('anomalies.report', {
        app: 0, query: 'revenue', findings: findings('revenue', { unusual: findings('revenue').unusual.slice(1) }),
      });
      await vi.waitFor(() => expect(root.querySelectorAll('.bucket')).toHaveLength(2));
      expect(root.querySelector('.hero')).toBeNull();
    });

    it('opens at the bucket the app names (showDetails({ at })), but at the list from the count', async () => {
      harness = await inspect({ tab: TAB, plugins: [anomaliesPlugin()] });
      await harness.frameCall('anomalies.report', { app: 0, query: 'revenue', findings: findings('revenue') });
      const { root } = await harness.tab(TAB);
      harness.event('anomalies.select', { app: 0, query: 'revenue', at: '2026-06-01' });
      harness.mounted.panel.show(TAB, { entity: 'query', app: 0, name: 'revenue' });
      await vi.waitFor(() => expect(root.querySelector('.week')?.textContent).toContain('1 Jun 2026'));

      harness.mounted.panel.show(TAB, { entity: 'query', app: 0, name: 'revenue' });
      await vi.waitFor(() => expect(root.querySelectorAll('.bucket')).toHaveLength(3));
    });
    /** Answer the panel's next call to the frame named `name`, as the frame does; the request it made. */
    const answerFrame = async (name: string, result: unknown) => {
      const call = await vi.waitFor(() => {
        const found = harness!.posted.find((message) => message.type === 'anfra:call' && message.name === name && !answered.has(message.id));
        if (!found || found.type !== 'anfra:call') throw new Error(`no ${name} yet`);
        return found;
      });
      answered.add(call.id);
      window.dispatchEvent(new MessageEvent('message', {
        data: {
          type: 'anfra:result', id: call.id, ok: true, result,
        },
        source: harness!.mounted.frame.contentWindow,
      }));
      return call.request;
    };
    const answered = new Set<number>();
    // 12 Jan 2026 rose by 50,000 from the week before: North drove 80% of it, South 30%, and East offset 10%.
    const regions = {
      field: 'orders.region',
      label: 'Region',
      previousAt: '2026-01-05',
      at: '2026-01-12',
      segments: [
        { value: 'East', previous: 40000, current: 35000 },
        { value: 'North', previous: 128322, current: 168322 },
        { value: 'South', previous: 60000, current: 75000 },
      ],
    };
    // An average by status: ten values whose amounts don't add up to the total, one new and one gone.
    const statuses = {
      field: 'orders.status',
      label: 'Status',
      previousAt: '2026-01-05',
      at: '2026-01-12',
      segments: Array.from({ length: 10 }, (_, at) => ({
        value: `Status ${at}`, previous: at === 0 ? null : 100, current: at === 9 ? null : 100 + at,
      })),
    };
    const withPrevious = (overrides: Partial<Findings> = {}) => {
      const base = findings('revenue', { dataset: 'sales', ...overrides });
      return {
        ...base,
        unusual: base.unusual.map((bucket, at) => (at === 0 ? { ...bucket, previousAt: '2026-01-05', previous: 228322 } : bucket)),
      };
    };

    it('states the change from the week before, then breaks it down by the fields picked, one per page, and keeps the picks by dataset', async () => {
      localStorage.removeItem('anfra-anomalies-fields:sales');
      harness = await inspect({ tab: TAB, plugins: [anomaliesPlugin()] });
      answered.clear();
      await harness.frameCall('anomalies.report', { app: 0, query: 'revenue', findings: withPrevious() });
      const { root } = await harness.tab(TAB);
      await vi.waitFor(() => expect(root.querySelectorAll('.bucket')).toHaveLength(3));
      press(root, '.bucket');
      await vi.waitFor(() => expect(root.querySelector('.behind > summary')?.textContent).toBe('What\'s behind the change?'));
      expect(text(root, '.finding p')).toEqual(['↑ 21.9% week over week', 'Revenue increased from 228,322 to 278,322 between the week of 5 Jan 2026 and the week of 12 Jan 2026']);
      expect(root.querySelector('.behind .behind-body > .prompt')?.textContent).toBe('Break down by fields to see what drove it, against the previous week');

      press(root, '[data-key="break-down"]');
      expect(await answerFrame('anomalies.pickFields', ['orders.region', 'orders.status'])).toEqual({
        app: 0, query: 'revenue', at: '2026-01-12', picked: [],
      });
      expect(JSON.parse(localStorage.getItem('anfra-anomalies-fields:sales')!)).toEqual(['orders.region', 'orders.status']);
      await vi.waitFor(() => expect(root.querySelector('.behind .behind-body > .prompt')?.textContent).toBe('Comparing…'));
      expect(await answerFrame('anomalies.compare', regions)).toEqual({
        app: 0, query: 'revenue', at: '2026-01-12', field: 'orders.region',
      });
      await vi.waitFor(() => expect(root.querySelector('.field-head .name')?.textContent).toBe('By Region'));
      // Ranked by their change, as the skill ranks a rise: the biggest rise first, the offset last.
      expect(text(root, '.bar-name')).toEqual(['North', 'South', 'East']);
      expect(text(root, '.bar-delta')).toEqual(['+40,000', '+15,000', '−5,000']);
      expect([...root.querySelectorAll('.bar-row')].map((row) => row.getAttribute('data-impact'))).toEqual(['driver', 'driver', 'offset']);
      expect(root.querySelector('.finding .key')?.textContent).toBe('North accounts for 80% of the increase');
      expect(text(root, '.field-notes li')).toEqual(['East moved the other way, offsetting part of the increase']);
      expect(root.querySelector('.field-head .info')).toBeNull();
      expect(root.querySelector('.field-head .count')?.textContent).toBe('1/2');

      press(root, '[data-key="field:1"]');
      await vi.waitFor(() => expect(root.querySelector('.field-head .count')?.textContent).toBe('2/2'));
      expect(root.querySelector('.behind .behind-body > .prompt')?.textContent).toBe('Comparing…');
      await answerFrame('anomalies.compare', statuses);
      await vi.waitFor(() => expect(root.querySelectorAll('.bar-row')).toHaveLength(4));
      expect(text(root, '.field-notes li')).toEqual([
        'Status 9 moved the other way, offsetting part of the increase',
        'Status 0 has rows in 12 Jan 2026 only: it\'s new, not a change in rate',
        'Status 9 has rows in 5 Jan 2026 only: it left the data',
      ]);
      // The key finding is the field whose top value drives the most, whichever page is shown.
      expect(root.querySelector('.finding .key')?.textContent).toBe('North accounts for 80% of the increase');
      // An average's values don't add up to its total: the caveat sits behind an (i) by the field.
      expect(root.querySelector('.field-head .info')?.getAttribute('aria-label')).toBe('Shares are approximate');
      press(root, '.show-all');
      await vi.waitFor(() => expect(root.querySelectorAll('.bar-row')).toHaveLength(10));
      expect(root.querySelector('.show-all')?.textContent).toBe('Show top 4');
      press(root, '.show-all');
      await vi.waitFor(() => expect(root.querySelectorAll('.bar-row')).toHaveLength(4));
      // The section folds shut, and stays shut as the view redraws.
      press(root, '.behind > summary');
      await vi.waitFor(() => expect(root.querySelector('.behind')?.hasAttribute('open')).toBe(false));

      // Picked before: the picker opens with them.
      press(root, '[data-key="change-fields"]');
      expect(await answerFrame('anomalies.pickFields', null)).toMatchObject({ picked: ['orders.region', 'orders.status'] });
    });

    it('says why a field couldn\'t be compared', async () => {
      harness = await inspect({ tab: TAB, plugins: [anomaliesPlugin()] });
      answered.clear();
      await harness.frameCall('anomalies.report', { app: 0, query: 'revenue', findings: withPrevious() });
      const { root } = await harness.tab(TAB);
      await vi.waitFor(() => expect(root.querySelectorAll('.bucket')).toHaveLength(3));
      press(root, '.bucket');
      await vi.waitFor(() => expect(root.querySelector('[data-key="break-down"]')).not.toBeNull());
      press(root, '[data-key="break-down"]');
      await answerFrame('anomalies.pickFields', ['orders.region']);
      const call = await vi.waitFor(() => {
        const found = harness!.posted.find((message) => message.type === 'anfra:call' && message.name === 'anomalies.compare' && !answered.has(message.id));
        if (!found || found.type !== 'anfra:call') throw new Error('no compare yet');
        return found;
      });
      answered.add(call.id);
      window.dispatchEvent(new MessageEvent('message', {
        data: {
          type: 'anfra:result', id: call.id, ok: false, error: { code: 'query_failed', scope: 'server', message: 'The query failed.' },
        },
        source: harness!.mounted.frame.contentWindow,
      }));
      await vi.waitFor(() => expect(root.querySelector('.behind .behind-body > .prompt')?.textContent).toBe('Couldn\'t compare by this field. The query failed.'));
    });

    it('has nothing to break down when the value didn\'t change, or has no week before', async () => {
      harness = await inspect({ tab: TAB, plugins: [anomaliesPlugin()] });
      const flat = withPrevious();
      flat.unusual[0] = { ...flat.unusual[0], previous: flat.unusual[0].actual };
      flat.unusual[1] = { ...flat.unusual[1], previousAt: undefined, previous: undefined };
      await harness.frameCall('anomalies.report', { app: 0, query: 'revenue', findings: { ...flat, unusual: [flat.unusual[0], { ...findings('revenue').unusual[1] }] } });
      const { root } = await harness.tab(TAB);
      await vi.waitFor(() => expect(root.querySelectorAll('.bucket')).toHaveLength(2));
      press(root, '.bucket');
      await vi.waitFor(() => expect(root.querySelector('.behind .behind-body > .prompt')?.textContent).toBe('Revenue did not change between the week of 5 Jan 2026 and the week of 12 Jan 2026, so there is nothing to break down'));
      expect(root.querySelector('[data-key="break-down"]')).toBeNull();
      press(root, '[data-key="pager:1"]');
      await vi.waitFor(() => expect(root.querySelector('.behind .behind-body > .prompt')?.textContent).toBe('This is the series\' first week, so there\'s no week before it to compare with'));
    });

    it('breaks the bucket down afresh when a new check still finds it unusual', async () => {
      harness = await inspect({ tab: TAB, plugins: [anomaliesPlugin()] });
      answered.clear();
      await harness.frameCall('anomalies.report', { app: 0, query: 'revenue', findings: withPrevious() });
      const { root } = await harness.tab(TAB);
      await vi.waitFor(() => expect(root.querySelectorAll('.bucket')).toHaveLength(3));
      press(root, '.bucket');
      await vi.waitFor(() => expect(root.querySelector('[data-key="break-down"]')).not.toBeNull());
      press(root, '[data-key="break-down"]');
      await answerFrame('anomalies.pickFields', ['orders.region']);
      await answerFrame('anomalies.compare', regions);
      await vi.waitFor(() => expect(root.querySelector('.value-changes')).not.toBeNull());

      await harness.frameCall('anomalies.report', { app: 0, query: 'revenue', findings: withPrevious({ title: 'Revenue in VN' }) });
      await vi.waitFor(() => expect(root.querySelector('.behind .behind-body > .prompt')?.textContent).toBe('Comparing…'));
      expect(await answerFrame('anomalies.compare', regions)).toMatchObject({ field: 'orders.region', at: '2026-01-12' });
      await vi.waitFor(() => expect(root.querySelector('.value-changes')).not.toBeNull());
    });
  });
});
