import { afterEach, describe, expect, it, vi } from 'vitest';
import { salesApp } from '../inspect/tabs/testSupport';
import { anomaliesPlugin } from '.';
import { drawPanel, filtersOf, gaugeReach } from './panel';
import type { AnomalyStatus } from '../../common/types';
import type { Findings } from './findings';
import { panelState, type Breakdown } from './state';
import type { Comparison } from './breakdown';
import type { Explanation } from './explain';
import type { QueryData } from './queryView';

/** How a bucket was flagged, as the frame half works it out for Details. */
const explanationOf = (at: string): Explanation => ({
  at, grain: 'week', measureLabel: 'Revenue', k: 3, actual: 140, previousAt: '2026-01-05', previous: 100, averageChange: 4, expected: 104, swing: 5,
  lower: 89, upper: 119, delta: 36, swings: 7.2, nonNegative: true,
  values: [{ at: '2026-01-05', value: 100 }, { at, value: 140 }],
  changes: [{ at: '2026-01-05', change: 10 }, { at, change: 40 }],
  totals: { values: 2, changes: 2 },
});

/** The check's query and rows, as the frame half hands them to Query & data. */
const queryDataOf = (at: string): QueryData => ({
  measureLabel: 'Revenue',
  at,
  columns: [{ name: 'bucket', label: 'Week' }, { name: 'actual', label: 'Revenue' }, { name: 'verdict', label: 'Verdict' }],
  rows: [['2026-01-05', 100, 'normal'], [at, 140, 'unusual']],
  aql: `explore { revenue at ${at} }`,
  sql: 'SELECT 1',
  label: (bucket) => bucket,
  ran: 'Ran at 4:48 PM · 2 rows · 0.1 s',
});
const findings = (query: string, overrides: Partial<Findings> = {}): Findings => ({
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
    {
      at: '2026-01-12', actual: 278322, expected: 230000, lower: 205000, upper: 255000, z: 5.6, verdict: 'unusual', direction: 'above', rebound: false,
    },
    {
      at: '2026-01-19', actual: 226341, expected: 270000, lower: 245000, upper: 295000, z: -3.8, verdict: 'unusual', direction: 'below', rebound: true,
    },
    {
      at: '2026-06-01', actual: 176828, expected: 240000, lower: 215000, upper: 265000, z: -4.2, verdict: 'unusual', direction: 'below', rebound: false,
    },
  ],
  ...overrides,
});

/** The panel drawn with a stand-in for the frame half: what it was asked, and a way to report a new check. */
function mountPanel (initial: Findings | undefined, measures: { measure: string, label: string }[] = [{ measure: 'revenue', label: 'Revenue' }]) {
  let current = initial;
  let status: { status: AnomalyStatus, message?: string } = { status: 'ready' };
  const listeners = new Set<() => void>();
  const state = panelState();
  const asked = {
    highlight: [] as (string | null)[], explanation: [] as string[], queryData: [] as string[], breakDown: [] as [string, string[]][], breakDownAgain: [] as [string, string[]][], showMeasure: [] as string[],
  };
  const host = document.createElement('div');
  document.body.append(host);
  const root = host.attachShadow({ mode: 'open' });
  const changed = () => listeners.forEach((listener) => listener());
  const dispose = drawPanel(root, {
    findings: () => current,
    status: () => status,
    chart: { query: 'revenue', timeField: undefined },
    app: () => undefined,
    state,
    subscribe: (listener) => {
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
    highlight: (at) => { asked.highlight.push(at); },
    explanation: (at) => {
      asked.explanation.push(at);
      return explanationOf(at);
    },
    queryData: (at) => {
      asked.queryData.push(at);
      return queryDataOf(at);
    },
    fields: () => ({
      dataset: 'Sales',
      catalog: [
        { model: 'orders', label: 'Orders', fields: [{ id: 'orders.region', label: 'Region' }, { id: 'orders.status', label: 'Status' }] },
        { model: 'customers', label: 'Customers', fields: [{ id: 'customers.city', label: 'City' }] },
      ],
      picked: ['orders.region'],
    }),
    breakDown: (at, fields) => { asked.breakDown.push([at, fields]); },
    breakDownAgain: (at, fields) => { asked.breakDownAgain.push([at, fields]); },
    measures: () => measures,
    showMeasure: (measure) => { asked.showMeasure.push(measure); },
  });
  mounted.push(() => { dispose(); host.remove(); });
  return {
    root,
    host,
    state,
    asked,
    changed,
    report: (next: Findings | undefined) => {
      current = next;
      status = { status: 'ready' };
      changed();
    },
    /** The check running again, or failed, as the frame half reports it: the findings stay the last check's. */
    reportStatus: (next: { status: AnomalyStatus, message?: string }) => {
      status = next;
      changed();
    },
    /** Start a breakdown as the frame half does, each field loading. */
    breakdown: (at: string, fields: string[]): Breakdown => {
      const breakdown: Breakdown = {
        findings: current!, at, fields, results: new Map(fields.map((field) => [field, { status: 'loading' }])), controller: new AbortController(),
      };
      state.breakdown = breakdown;
      changed();
      return breakdown;
    },
  };
}

/** Let the panel's queued redraws settle. */
const flush = () => new Promise((resolve) => { setTimeout(resolve, 0); });

const text = (root: ShadowRoot, selector: string) => [...root.querySelectorAll(selector)].map((element) => element.textContent?.trim());

const mounted: (() => void)[] = [];
afterEach(() => {
  mounted.splice(0).forEach((unmount) => unmount());
  vi.restoreAllMocks();
});

describe('the Anomalies panel', () => {
  it('shows the chart\'s findings: the series, the counts, and a card per unusual week', () => {
    const { root } = mountPanel(findings('revenue'));
    expect(text(root, '.headline')).toEqual(['3 unusual weeks of Revenue']);
    // One measure: it names it, with no menu.
    expect(root.querySelector('.headline button.metric')).toBeNull();
    expect(root.querySelector('.period')?.textContent).toBe('24 Nov 2025 – 16 Nov 2026');
    expect(root.querySelector('[data-key="method"]')?.textContent).toBe('See method & limitations');
    expect(root.querySelectorAll('.label-row svg.mark rect')).toHaveLength(9);
    // Type and radii come from anfra-design's tokens, each with a fallback for hosts without them.
    const css = [...root.querySelectorAll('style')].map((style) => style.textContent).join('');
    expect(css).toContain('font: var(--anfra-type-label, ');
    expect(css).toContain('border-radius: var(--anfra-radius-lg, ');
    expect(root.querySelector('.list-head h3')?.textContent).toBe('All unusual weeks');
    expect(text(root, '.bucket .when')).toEqual(['12 Jan 2026', '19 Jan 2026Rebound', '1 Jun 2026']);
    // One line a week: the date, the gauge, the value. How far out it is, in usual swings, is said by its label.
    expect([...root.querySelectorAll('.bucket')].map((bucket) => [...bucket.children].map((child) => child.className))).toEqual(Array(3).fill(['when', 'gauge', 'value']));
    expect(root.querySelector('.bucket')?.getAttribute('aria-label')).toContain('5.6 times the usual swing above');

    // Sort is an icon with a menu of the two orders.
    const sort = () => root.querySelector('[data-key="sort"]') as HTMLButtonElement;
    expect(sort().getAttribute('aria-label')).toBe('Sort: By date');
    sort().click();
    expect(sort().getAttribute('aria-expanded')).toBe('true');
    expect(text(root, '.menu [role="menuitemradio"]')).toEqual(['By date', 'By most unusual']);
    expect(root.querySelector('.menu [aria-checked="true"]')?.textContent).toBe('By date');
    (root.querySelector('[data-key="sort:size"]') as HTMLButtonElement).click();
    expect(root.querySelector('.menu')).toBeNull();
    expect(text(root, '.bucket .when')).toEqual(['12 Jan 2026', '1 Jun 2026', '19 Jan 2026Rebound']);
    expect(sort().getAttribute('aria-label')).toBe('Sort: By most unusual');
  });

  it('draws every row\'s gauge on one scale, in usual swings, with the range k swings either side', () => {
    const { root } = mountPanel(findings('revenue'));
    expect(root.querySelectorAll('.gauge')).toHaveLength(3);
    const reach = gaugeReach(findings('revenue'));
    expect(reach).toBe(7);
    expect(gaugeReach({ k: 3, unusual: [{ ...findings('revenue').unusual[0], z: 3.4 }] })).toBe(6);
    const ranges = [...root.querySelectorAll<HTMLElement>('.gauge .range')].map((range) => range.style.left);
    expect(new Set(ranges).size).toBe(1);
    const dots = [...root.querySelectorAll<HTMLElement>('.gauge .actual')].map((dot) => parseFloat(dot.style.left));
    expect(dots[0]).toBeCloseTo(((5.6 + reach) / (2 * reach)) * 100, 1);
    expect(dots[1]).toBeLessThan(50);
  });

  it('explains why nothing was judged, with no count', () => {
    const { root, report } = mountPanel(findings('revenue', {
      unusual: [], unjudged: 'history', assessed: 0, notAssessed: 3,
    }));
    expect(text(root, '.headline')).toEqual(['Not enough history in Revenue']);
    expect(text(root, '.line')).toEqual(["The first 6 weeks of the data aren't checked, because there is too little history before them"]);
    expect(root.textContent).not.toMatch(/0 unusual/);
    // Only this week is in the chart's dates, however long the series is.
    report(findings('revenue', {
      unusual: [], unjudged: 'history', assessed: 0, notAssessed: 1, inProgress: { from: '2026-11-23', count: 1 },
    }));
    expect(text(root, '.line')).toEqual(['The chart shows no finished week to check yet']);
  });

  it('says nothing was unusual, with Method & limitations still at its foot', () => {
    const { root } = mountPanel(findings('orders', { unusual: [] }));
    expect(text(root, '.headline')).toEqual(['No unusual weeks of Orders']);
    expect(text(root, '.line')).toEqual(['Every week moved in line with the trend']);
    expect(root.querySelector('.list-head, .rows')).toBeNull();
    expect(root.querySelector('[data-key="method"]')?.textContent).toBe('See method & limitations');
  });

  it('filters the list by kind from the filter menu, with each kind\'s count; the title and the pager follow', () => {
    const { root, state } = mountPanel(findings('revenue'));
    const filter = () => root.querySelector('[data-key="filter"]') as HTMLButtonElement;
    expect(filter().hasAttribute('data-on')).toBe(false);
    filter().click();
    const entries = [...root.querySelectorAll<HTMLButtonElement>('.menu [role="menuitemradio"]')];
    expect(entries.map((entry) => [entry.querySelector('.entry')?.textContent, entry.querySelector('.n')?.textContent])).toEqual([
      ['All unusual weeks', '3'], ['Weeks above range', '1'], ['Weeks below range', '1'], ['Rebound weeks', '1'],
    ]);
    (root.querySelector('[data-key="filter:below"]') as HTMLButtonElement).click();
    expect(state.filter).toBe('below');
    expect(text(root, '.headline')).toEqual(['1 unusual week of Revenue, below range']);
    expect(root.querySelector('.list-head h3')?.textContent).toBe('Weeks below range');
    expect(text(root, '.bucket .when')).toEqual(['1 Jun 2026']);
    expect(filter().hasAttribute('data-on')).toBe(true);
    // The pager walks the filtered list.
    (root.querySelector('.bucket') as HTMLElement).click();
    expect(root.querySelector('.pager .count')?.textContent).toBe('1/1');
    (root.querySelector('.back') as HTMLButtonElement).click();

    // A kind with none can't be picked, and rebounds aren't offered when there are none.
    const plain = mountPanel(findings('revenue', { unusual: findings('revenue').unusual.filter((bucket) => !bucket.rebound && bucket.z > 0) }));
    (plain.root.querySelector('[data-key="filter"]') as HTMLButtonElement).click();
    expect([...plain.root.querySelectorAll<HTMLButtonElement>('.menu button')].map((entry) => [entry.dataset.key, entry.disabled])).toEqual([
      ['filter:all', false], ['filter:above', false], ['filter:below', true],
    ]);
    // A press outside it shuts the menu; so does Escape.
    plain.root.querySelector('.headline')!.dispatchEvent(new Event('pointerdown', { bubbles: true, composed: true }));
    expect(plain.root.querySelector('.menu')).toBeNull();
    (plain.root.querySelector('[data-key="filter"]') as HTMLButtonElement).click();
    const escape = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, composed: true, cancelable: true });
    plain.root.querySelector('[data-key="filter"]')!.dispatchEvent(escape);
    expect(escape.defaultPrevented).toBe(true);
    expect(plain.root.querySelector('.menu')).toBeNull();
  });

  it('names the measure in the title, which offers the chart\'s other measures', () => {
    const { root, asked } = mountPanel(findings('revenue'), [{ measure: 'revenue', label: 'Revenue' }, { measure: 'orders', label: 'Orders' }]);
    const metric = root.querySelector('.headline button.metric') as HTMLButtonElement;
    expect(metric.textContent).toBe('Revenue');
    metric.click();
    expect(text(root, '.menu .entry')).toEqual(['Revenue', 'Orders']);
    expect(root.querySelector('.menu [aria-checked="true"] .entry')?.textContent).toBe('Revenue');
    // Its entries stack: the menu takes no class another part of the panel styles.
    expect(root.querySelector('.headline .menu')?.className).toBe('menu align-start');
    (root.querySelector('[data-key="metric:orders"]') as HTMLButtonElement).click();
    expect(asked.showMeasure).toEqual(['orders']);
  });

  it('notes the weeks that aren\'t over, and those the chart shows otherwise, in the list and on the week\'s page', () => {
    const { root, report } = mountPanel(findings('revenue', { inProgress: { from: '2026-11-23', count: 3 }, differs: ['2026-01-12', '2026-01-26'] }));
    expect(text(root, '.notes p')).toEqual([
      '23 Nov 2026 and the 2 weeks after it aren\'t over yet, so they\'re left out',
      'The chart shows other values than the ones checked for 2 weeks, the first 12 Jan 2026. The check may not cover the same rows as the chart, so read what it found with care.',
    ]);
    (root.querySelector('.bucket') as HTMLElement).click();
    expect(text(root, '.notes p')).toEqual(['The chart shows another value for this week. The check may not cover the same rows as the chart, so read this with care.']);
    report(findings('revenue', { inProgress: { from: '2026-11-23', count: 2 } }));
    expect(text(root, '.notes p')).toEqual([]);
  });

  it('notes an unfinished week and weeks with no data, and puts the conditional limits in Limitations', () => {
    const { root } = mountPanel(findings('revenue', {
      inProgress: { from: '2026-11-23', count: 1 }, missing: 2, firstMissing: '2026-04-06', widenedBy: '2026-01-12',
    }));
    expect(text(root, '.notes p')).toEqual([
      '23 Nov 2026 isn\'t over yet, so it\'s left out',
      '2 weeks have no data, the first in 6 Apr 2026. The change across each gap counts as one step.',
    ]);
    (root.querySelector('[data-key="method"]') as HTMLButtonElement).click();
    (root.querySelector('[data-key="method:limitations"]') as HTMLButtonElement).click();
    expect(text(root, '.side .limit-t')).toEqual(['Early data points', 'The whole history', 'A widened range', 'No seasonality', 'Not the cause']);
    expect(root.querySelector('.side .limits')?.textContent).toContain('The flag in 12 Jan 2026 widened the expected range');
  });

  it('opens Method & limitations beside the list, on two tabs, and shuts it from its link or with Escape', () => {
    const { root, state } = mountPanel(findings('revenue'));
    expect(root.querySelector('.side')).toBeNull();
    (root.querySelector('[data-key="method"]') as HTMLButtonElement).click();
    // On the list's left, before it, so the popover widens to the left.
    expect(root.querySelector('.anomalies')?.firstElementChild?.className).toBe('side');
    expect(root.querySelector('.side h2')?.textContent).toBe('How weeks are flagged');
    expect(text(root, '.side .a-tab')).toEqual(['Method', 'Limitations']);
    expect(root.querySelector('.side .a-tab[aria-selected="true"]')?.textContent).toBe('Method');
    expect(text(root, '.side .method-step-t')).toEqual(['Expected value', 'Expected range', 'Flag']);
    expect(root.querySelector('[data-key="method"]')?.textContent).toBe('Close method & limitations');
    expect(root.querySelector('[data-key="method"]')?.getAttribute('aria-expanded')).toBe('true');

    (root.querySelector('[data-key="method:limitations"]') as HTMLButtonElement).click();
    expect(state.method).toBe('limitations');
    expect(root.querySelector('.side .method-steps')).toBeNull();
    (root.querySelector('[data-key="method"]') as HTMLButtonElement).click();
    expect(root.querySelector('.side')).toBeNull();

    // Escape inside the popover shuts the side panel, and keeps the key from the kernel, which would close the popover.
    (root.querySelector('[data-key="method"]') as HTMLButtonElement).click();
    const escape = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, composed: true, cancelable: true });
    root.querySelector('[data-key="method"]')!.dispatchEvent(escape);
    expect(escape.defaultPrevented).toBe(true);
    expect(root.querySelector('.side')).toBeNull();
    const again = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, composed: true, cancelable: true });
    root.querySelector('[data-key="method"]')!.dispatchEvent(again);
    expect(again.defaultPrevented).toBe(false);

    // A bucket's page and the side panel never show together.
    (root.querySelector('[data-key="method"]') as HTMLButtonElement).click();
    (root.querySelector('.bucket') as HTMLElement).click();
    expect(root.querySelector('.side')).toBeNull();
    expect(state.method).toBeUndefined();
  });

  it('says detection is off once the chart\'s detection stopped', () => {
    const panel = mountPanel(findings('revenue'));
    panel.report(undefined);
    expect(text(panel.root, '.line')).toEqual(['Detection is off for this chart']);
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
    const filters = filtersOf(app, { query: 'revenue', timeField: undefined });
    expect(filters).toHaveLength(1);
    expect(filters[0]).toMatch(/^region .*EU/);
    expect(filtersOf(app, { query: 'gone', timeField: undefined })).toEqual([]);
    expect(filtersOf(undefined, { query: 'revenue', timeField: undefined })).toEqual([]);
    // A filter on the series' own dates sets the chart's window, not the check: it isn't listed.
    expect(filtersOf(app, { query: 'revenue', timeField: 'orders.region' })).toEqual([]);
  });

  describe('a bucket\'s details', () => {
    const press = (root: ShadowRoot, selector: string) => (root.querySelector(selector) as HTMLElement).click();
    const settle = () => new Promise((resolve) => { setTimeout(resolve, 0); });

    it('opens from a row: back to the list, the week with its pager, the value against its range', () => {
      const { root } = mountPanel(findings('revenue'));
      press(root, '.bucket');
      expect(root.querySelector('.back')?.textContent).toBe('‹ All unusual weeks');
      expect(root.querySelector('.week')?.textContent).toContain('12 Jan 2026');
      expect(root.querySelector('.pager .count')?.textContent).toBe('1/3');
      expect(root.querySelector('.pager .count')?.getAttribute('data-tip')).toBe('3 unusual weeks in this range');
      expect(root.querySelector('.hero')?.textContent).toBe('278,322');
      expect(root.querySelector('.verdict')?.textContent).toBe('↑ 23,322 above the expected range');
      expect([...root.querySelectorAll('.value-gauge .edge')].map((edge) => edge.textContent)).toEqual(['205,000', '255,000']);
      expect(text(root, '.bucket-tabs .a-tab')).toEqual(['Breakdown', 'Details', 'Query & data']);
      expect(root.querySelector('.bucket-tabs [aria-selected="true"]')?.textContent).toBe('Breakdown');
      expect(root.querySelector('.bucket-page')).not.toBeNull();
      expect((root.querySelector('[data-key="pager:-1"]') as HTMLButtonElement).disabled).toBe(true);

      press(root, '.back');
      expect(root.querySelectorAll('.bucket')).toHaveLength(3);
    });

    it('steps through the list with the pager and the arrow keys, in the list\'s order', () => {
      const { root, host } = mountPanel(findings('revenue'));
      press(root, '.bucket');
      press(root, '[data-key="pager:1"]');
      expect(root.querySelector('.week')?.textContent).toContain('19 Jan 2026');
      expect(root.querySelector('.week .a-badge')?.textContent).toBe('Rebound');
      expect(root.querySelector('.verdict')?.textContent).toBe('↓ 18,659 below the expected range');
      host.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true, composed: true }));
      expect(root.querySelector('.pager .count')?.textContent).toBe('3/3');
      expect((root.querySelector('[data-key="pager:1"]') as HTMLButtonElement).disabled).toBe(true);
      host.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true, composed: true }));
      expect(root.querySelector('.pager .count')?.textContent).toBe('2/3');
      // Keys pressed on the page, outside the panel, are the page's.
      document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true }));
      expect(root.querySelector('.pager .count')?.textContent).toBe('2/3');
    });

    it('keeps focus in the popover when a redraw removes or disables what had it, so the arrow keys go on working', () => {
      const { root, host } = mountPanel(findings('revenue'));
      host.tabIndex = -1; // as the kernel's popover is
      const key = (name: string) => (document.activeElement as HTMLElement).dispatchEvent(new KeyboardEvent('keydown', { key: name, bubbles: true, composed: true }));
      const row = root.querySelector('.bucket') as HTMLElement;
      row.focus();
      row.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, composed: true }));
      expect(document.activeElement).toBe(host);
      key('ArrowRight');
      expect(root.querySelector('.pager .count')?.textContent).toBe('2/3');
      // The last step disables the button pressed.
      const next = root.querySelector('[data-key="pager:1"]') as HTMLElement;
      next.focus();
      next.click();
      expect(root.querySelector('.pager .count')?.textContent).toBe('3/3');
      expect(document.activeElement).toBe(host);
      key('ArrowLeft');
      expect(root.querySelector('.pager .count')?.textContent).toBe('2/3');
    });

    it('shows Details and Query & data as tabs under the card, about the bucket shown', () => {
      const panel = mountPanel(findings('revenue'));
      const { root, asked, state } = panel;
      press(root, '.bucket');
      press(root, '[data-key="tab:details"]');
      expect(asked.explanation).toEqual(['2026-01-12']);
      expect(root.querySelector('.bucket-tabs [aria-selected="true"]')?.textContent).toBe('Details');
      expect(text(root, '.cd-item')).toEqual(['1. Expected value', '2. Expected range', '3. Flag']);
      // The steps are one row, a chevron between each two, and each tab says which step it is.
      expect(root.querySelector('.cd-nav')?.getAttribute('aria-orientation')).toBe('horizontal');
      expect(root.querySelectorAll('.cd-nav .cd-chevron')).toHaveLength(2);
      expect(root.querySelector('.cd-item')?.getAttribute('aria-label')).toBe('Step 1: Expected value');
      // The legend's keys take no class the panel's shared styles give a size to (.dot, .line): they'd squash and overlap.
      expect(root.querySelectorAll('.legend .key')).not.toHaveLength(0);
      expect(root.querySelectorAll('.legend :is(.dot, .line, .dash)')).toHaveLength(0);
      // The step open stays open as the page draws again.
      press(root, '[data-key="step:2"]');
      panel.changed();
      expect(root.querySelector('.cd-item[aria-selected="true"]')?.textContent).toBe('3. Flag');
      expect(state.step).toBe(2);

      press(root, '[data-key="tab:query"]');
      expect(asked.queryData).toEqual(['2026-01-12']);
      expect(root.querySelector('.qd-code')?.textContent).toBe('explore { revenue at 2026-01-12 }');
      expect(root.querySelector('.qd-rows tr.on')?.textContent).toContain('2026-01-12');
      expect(root.querySelector('.ran')?.textContent).toBe('Ran at 4:48 PM · 2 rows · 0.1 s');
      press(root, '[data-key="code:sql"]');
      expect(root.querySelector('.qd-code')?.textContent).toBe('SELECT 1');
      // Stepping keeps the tab, for the next bucket.
      press(root, '[data-key="pager:1"]');
      expect(root.querySelector('.qd-code')?.textContent).toBe('SELECT 1');
      press(root, '[data-key="code:aql"]');
      expect(root.querySelector('.qd-code')?.textContent).toBe('explore { revenue at 2026-01-19 }');
      // Back on the list, a bucket opens on its breakdown again.
      press(root, '.back');
      press(root, '.bucket');
      expect(root.querySelector('.bucket-tabs [aria-selected="true"]')?.textContent).toBe('Breakdown');
    });

    it('tells the frame half which bucket is open, so the chart highlights it, and none on the way back', async () => {
      const { root, asked } = mountPanel(findings('revenue'));
      await settle();
      expect(asked.highlight).toEqual([null]);
      press(root, '.bucket');
      await settle();
      expect(asked.highlight.at(-1)).toBe('2026-01-12');
      press(root, '[data-key="pager:1"]');
      await settle();
      expect(asked.highlight.at(-1)).toBe('2026-01-19');
      press(root, '.back');
      await settle();
      expect(asked.highlight).toEqual([null, '2026-01-12', '2026-01-19', null]);
    });

    it('has the chart highlight the list row under the pointer or focus, and none once it leaves', async () => {
      const { root, asked } = mountPanel(findings('revenue'));
      await settle();
      const rows = () => root.querySelectorAll<HTMLElement>('.bucket');
      rows()[1].dispatchEvent(new Event('pointerenter'));
      expect(asked.highlight.at(-1)).toBe('2026-01-19');
      rows()[1].dispatchEvent(new Event('pointerleave'));
      expect(asked.highlight.at(-1)).toBeNull();
      rows()[2].dispatchEvent(new FocusEvent('focus'));
      expect(asked.highlight.at(-1)).toBe('2026-06-01');
      rows()[2].dispatchEvent(new FocusEvent('blur'));
      expect(asked.highlight.at(-1)).toBeNull();
      // A row's leave after its click opened it keeps the open bucket highlighted.
      const row = rows()[0];
      row.dispatchEvent(new Event('pointerenter'));
      row.click();
      row.dispatchEvent(new Event('pointerleave'));
      await settle();
      expect(asked.highlight.at(-1)).toBe('2026-01-12');
    });

    it('opens at the bucket its state names, as showDetails({ at }) sets it', () => {
      const panel = mountPanel(undefined);
      panel.state.selected = '2026-06-01';
      panel.report(findings('revenue'));
      expect(panel.root.querySelector('.week')?.textContent).toContain('1 Jun 2026');
    });

    it('goes back to the list when a new check no longer finds the bucket unusual', () => {
      const panel = mountPanel(findings('revenue'));
      press(panel.root, '.bucket');
      expect(panel.root.querySelector('.hero')).not.toBeNull();
      panel.report(findings('revenue', { unusual: findings('revenue').unusual.slice(1) }));
      expect(panel.root.querySelectorAll('.bucket')).toHaveLength(2);
      expect(panel.root.querySelector('.hero')).toBeNull();
      expect(panel.state.selected).toBeUndefined();
    });

    it('says the chart is being checked again instead of showing the last check, and comes back to the bucket open', async () => {
      const panel = mountPanel(findings('revenue'));
      press(panel.root, '.bucket');
      panel.reportStatus({ status: 'checking' });
      // The last check's weeks don't match the chart any more: none shows, and the chart highlights none.
      expect(panel.root.querySelector('.hero')).toBeNull();
      expect(panel.root.querySelector('.bucket')).toBeNull();
      expect(panel.root.querySelector('[role="status"]')?.textContent).toBe('Detecting… The chart changed, so it is being checked again');
      await Promise.resolve();
      expect(panel.asked.highlight.at(-1)).toBeNull();
      // The new check still flags the week: its page opens again.
      panel.report(findings('revenue'));
      expect(panel.root.querySelector('.week')?.textContent).toContain('12 Jan 2026');
      expect(panel.root.querySelector('[role="status"]')).toBeNull();
    });

    it('says it is detecting, not that detection is off, while other measures are checked for the first time', () => {
      const panel = mountPanel(findings('revenue'));
      panel.report(undefined);
      panel.reportStatus({ status: 'checking' });
      expect(panel.root.querySelector('[role="status"]')?.textContent).toBe('Detecting…');
      panel.reportStatus({ status: 'failed', message: 'This chart can\'t be checked for anomalies.' });
      expect(panel.root.querySelector('[role="alert"]')?.textContent).toBe("Couldn't detect anomalies. This chart can't be checked for anomalies.");
    });

    it('says why the check failed instead of showing the last check\'s findings', () => {
      const panel = mountPanel(findings('revenue'));
      panel.reportStatus({ status: 'failed', message: 'The query timed out.' });
      expect(panel.root.querySelector('.bucket')).toBeNull();
      expect(panel.root.querySelector('[role="alert"]')?.textContent).toBe("Couldn't detect anomalies. The query timed out.");
      panel.report(findings('revenue'));
      expect(panel.root.querySelectorAll('.bucket')).toHaveLength(3);
    });

    it('closes the field picker when the chart is checked again', async () => {
      const panel = mountPanel(findings('revenue', { unusual: findings('revenue').unusual.map((bucket, at) => (at === 0 ? { ...bucket, previousAt: '2026-01-05', previous: 228322 } : bucket)) }));
      press(panel.root, '.bucket');
      press(panel.root, '[data-key="break-down"]');
      await flush();
      expect(panel.root.querySelector('.fp')).not.toBeNull();
      panel.reportStatus({ status: 'checking' });
      expect(panel.root.querySelector('.fp')).toBeNull();
    });

    // 12 Jan 2026 rose by 50,000 from the week before: North drove 80% of it, South 30%, and East offset 10%.
    const regions: Comparison = {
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
    const statuses: Comparison = {
      field: 'orders.status',
      label: 'Status',
      previousAt: '2026-01-05',
      at: '2026-01-12',
      segments: Array.from({ length: 10 }, (_, at) => ({
        value: `Status ${at}`, previous: at === 0 ? null : 100, current: at === 9 ? null : 100 + at,
      })),
    };
    const withPrevious = (overrides: Partial<Findings> = {}) => {
      const base = findings('revenue', overrides);
      return {
        ...base,
        unusual: base.unusual.map((bucket, at) => (at === 0 ? { ...bucket, previousAt: '2026-01-05', previous: 228322 } : bucket)),
      };
    };

    it('names the three values that offset the change most, largest first, then how many more', async () => {
      const panel = mountPanel(withPrevious());
      const { root } = panel;
      press(root, '.bucket');
      press(root, '[data-key="break-down"]');
      await flush();
      press(root, '.fp .a-button[data-variant="default"]');
      const breakdown = panel.breakdown('2026-01-12', ['orders.region']);
      // A rise of 50,000 in A, against five values that fell by 1,000 to 5,000.
      breakdown.results.set('orders.region', {
        status: 'ready',
        comparison: {
          ...regions,
          segments: [
            { value: 'A', previous: 100000, current: 165000 },
            ...[['B', 1000], ['C', 5000], ['D', 2000], ['E', 4000], ['F', 3000]].map(([value, fall]) => ({ value: String(value), previous: 10000, current: 10000 - Number(fall) })),
          ],
        },
      });
      panel.changed();
      press(root, '[data-key="field:orders.region"]');
      expect(text(root, '.field-notes li')[0]).toBe('C, E, F and 2 more moved the other way, offsetting part of the increase');
    });

    it('says rises and falls offset each other only when some value did move the other way', () => {
      const panel = mountPanel(withPrevious());
      const { root } = panel;
      press(root, '.bucket');
      const breakdown = panel.breakdown('2026-01-12', ['orders.region']);
      const show = (segments: Comparison['segments']) => {
        breakdown.results.set('orders.region', { status: 'ready', comparison: { ...regions, segments } });
        panel.changed();
      };
      // A rate: North rose by more than the whole, and nothing fell.
      show([{ value: 'North', previous: 100000, current: 200000 }, { value: 'South', previous: 100000, current: 101000 }]);
      press(root, '[data-key="field:orders.region"]');
      expect(root.querySelector('.main-driver')?.textContent).toBe('North moved 2× the net increase');
      expect(root.querySelector('.field-notes')).toBeNull();
      show([{ value: 'North', previous: 100000, current: 200000 }, { value: 'South', previous: 100000, current: 50000 }]);
      expect(text(root, '.field-notes li').at(-1)).toContain("some values' drops and rises offset each other");
    });

    it('names at most three new and three gone values, then how many more', () => {
      const panel = mountPanel(withPrevious());
      const { root } = panel;
      press(root, '.bucket');
      const breakdown = panel.breakdown('2026-01-12', ['orders.region']);
      breakdown.results.set('orders.region', {
        status: 'ready',
        comparison: {
          ...regions,
          segments: [
            { value: 'Old', previous: 1000, current: null },
            ...Array.from({ length: 500 }, (_, at) => ({ value: `N${at}`, previous: null, current: 1000 - at })),
          ],
        },
      });
      panel.changed();
      press(root, '[data-key="field:orders.region"]');
      const notes = text(root, '.field-notes li').filter((note) => note?.includes('rows in'));
      expect(notes).toEqual([
        'N0, N1, N2 and 497 more have rows in 12 Jan 2026 only, so they\'re new, not a change in rate',
        'Old has rows in 5 Jan 2026 only, so it left the data',
      ]);
    });

    it('says a field with one value has no other values, rather than opening on nothing', async () => {
      const panel = mountPanel(withPrevious());
      const { root } = panel;
      press(root, '.bucket');
      press(root, '[data-key="break-down"]');
      await flush();
      press(root, '.fp .a-button[data-variant="default"]');
      const breakdown = panel.breakdown('2026-01-12', ['orders.region']);
      breakdown.results.set('orders.region', {
        status: 'ready', comparison: { ...regions, segments: [{ value: 'North', previous: 228322, current: 278322 }] },
      });
      panel.changed();
      press(root, '[data-key="field:orders.region"]');
      expect(root.querySelector('.field-body .only-value')?.textContent).toBe('This field has no other values');
      expect(root.querySelector('.field-body .value-changes')).toBeNull();
    });

    it('states the change from the week before, then breaks it down by the fields picked, a row each', async () => {
      const panel = mountPanel(withPrevious());
      const { root, asked } = panel;
      press(root, '.bucket');
      expect(root.querySelector('.behind')?.getAttribute('role')).toBe('tabpanel');
      // One sentence, so no full stop.
      expect(text(root, '.finding p')).toEqual(['↑ 21.9% week over week', 'Revenue increased from 228,322 to 278,322 between the week of 5 Jan 2026 and the week of 12 Jan 2026']);
      expect(root.querySelector('.start .prompt')?.textContent).toBe('Break down by fields to see what drove the change from the week before');

      press(root, '[data-key="break-down"]');
      await flush();
      press(root, '.fp .a-button[data-variant="default"]');
      expect(asked.breakDown).toEqual([['2026-01-12', ['orders.region']]]);
      const breakdown = panel.breakdown('2026-01-12', ['orders.region', 'orders.status']);
      expect(root.querySelector('.fields-head')?.textContent).toBe('Break down by 2 fields');
      expect(text(root, '.field-cols span')).toEqual(['Field', 'Value', 'Contribution']);
      expect(text(root, '.field-row.note')).toEqual(['regionComparing…', 'statusComparing…']);
      breakdown.results.set('orders.region', { status: 'ready', comparison: regions });
      panel.changed();
      // A row per field: its top value and that value's share of the change, as the skill ranks a rise.
      expect(text(root, '.field-head .field-name')).toEqual(['Region']);
      expect(text(root, '.field-head .field-top')).toEqual(['North']);
      expect(text(root, '.field-head .field-share')).toEqual(['80%']);
      expect(root.querySelector<HTMLElement>('.field-head .share-bar')?.style.width).toBe('80%');
      expect(root.querySelector('.key-finding .main-driver')?.textContent).toBe('North accounts for 80% of the increase');
      // The key finding takes the sentence's place, on the change's violet line.
      expect(root.querySelector('.finding .sentence')).toBeNull();
      expect(text(root, '.finding > .change')).toEqual(['↑ 21.9% week over week']);
      expect(root.querySelector('.finding > .key-finding')).not.toBeNull();
      expect(root.querySelector('.fields-head .info')).toBeNull();
      // Closed until the reader opens it: then the values after the top one, which the row's head
      // shows, ranked, the offset last and in grey.
      expect(root.querySelector('.bar-row')).toBeNull();
      press(root, '[data-key="field:orders.region"]');
      expect(root.querySelector('[data-key="field:orders.region"]')?.getAttribute('aria-expanded')).toBe('true');
      expect(text(root, '.bar-name')).toEqual(['South', 'East']);
      expect([...root.querySelectorAll('.bar-row')].map((row) => row.getAttribute('data-impact'))).toEqual(['driver', 'offset']);
      expect(root.querySelectorAll('.bar-row .share-bar.off')).toHaveLength(1);
      expect(text(root, '.field-notes li')).toEqual(['East moved the other way, offsetting part of the increase']);

      breakdown.results.set('orders.status', { status: 'ready', comparison: statuses });
      panel.changed();
      // The other fields' top values join the key finding.
      expect(root.querySelector('.key-finding .main-driver')?.textContent).toBe('North accounts for 80% of the increase');
      expect(root.querySelector('.key-finding .also')?.textContent).toMatch(/^Also concentrated in status Status 0 \(/);
      // An average's values don't add up to its total: the caveat sits behind an (i) by the heading.
      expect(root.querySelector('.fields-head .info')?.getAttribute('aria-label')).toBe('Shares are approximate');
      press(root, '[data-key="field:orders.status"]');
      const statusRows = () => root.querySelectorAll('.field-row')[1].querySelectorAll('.bar-row');
      // The top 4 with the head's value: 3 rows under it, then all 10 but the head's.
      expect(statusRows()).toHaveLength(3);
      press(root, '[data-key="show-all:orders.status"]');
      expect(statusRows()).toHaveLength(9);
      expect(root.querySelector('[data-key="show-all:orders.status"]')?.textContent).toBe('Show top 4');
      press(root, '[data-key="show-all:orders.status"]');
      expect(statusRows()).toHaveLength(3);
      // Rows stay open as the view redraws, and close again.
      panel.changed();
      expect(root.querySelectorAll('.field-row[data-open]')).toHaveLength(2);
      press(root, '[data-key="field:orders.region"]');
      expect(root.querySelectorAll('.field-row[data-open]')).toHaveLength(1);
      // The count of fields opens the picker again, under itself.
      press(root, '[data-key="change-fields"]');
      await flush();
      expect(root.querySelector('[data-key="change-fields"]')?.getAttribute('aria-expanded')).toBe('true');
      expect(root.querySelector('.fp')).not.toBeNull();
    });

    it('picks the fields in a popover under the button, which keeps the reader\'s ticks until it closes', async () => {
      const { root, asked, changed } = mountPanel(withPrevious());
      press(root, '.bucket');
      const picker = () => root.querySelector<HTMLElement>('.fp');
      const box = (id: string) => root.querySelector<HTMLInputElement>(`.fp input[value="${id}"]`)!;
      press(root, '[data-key="break-down"]');
      await flush();
      expect(picker()?.getAttribute('role')).toBe('dialog');
      expect(root.querySelector('[data-key="break-down"]')?.getAttribute('aria-expanded')).toBe('true');
      expect(text(root, '.fp-head')).toEqual(['Break down bySales']);
      // Outside the panel's .anomalies, it sets the body role itself, not the shared stylesheet's 13px.
      expect([...root.querySelectorAll('style')].map((style) => style.textContent).join('')).toMatch(/\.fp \{[^}]*font: var\(--anfra-type-body, /);
      // Its search shows focus on its border only, as anfra-design's text fields do: no outline as well.
      expect([...root.querySelectorAll('style')].map((style) => style.textContent).join('')).toContain('.a-input:focus-visible, .a-input :focus-visible { outline: none; }');
      // Ticked as the reader last picked, the model of a ticked field open, with its count.
      expect(box('orders.region').checked).toBe(true);
      expect(text(root, '.fp-count')).toEqual(['1', '']);
      expect(text(root, '.fp-foot .picked')).toEqual(['1 selected']);
      expect(picker()?.style.top).not.toBe('');
      expect(root.activeElement).toBe(root.querySelector('.fp input[type="search"]'));

      // A redraw keeps it, and the ticks; a second press on its button shuts it.
      box('customers.city').click();
      changed();
      expect(box('customers.city').checked).toBe(true);
      press(root, '[data-key="break-down"]');
      expect(picker()).toBeNull();
      expect(root.querySelector('[data-key="break-down"]')?.getAttribute('aria-expanded')).toBe('false');

      // Escape shuts the picker and leaves the panel be; so does a press outside it.
      press(root, '[data-key="break-down"]');
      await flush();
      const escape = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, composed: true, cancelable: true });
      box('orders.region').dispatchEvent(escape);
      expect(escape.defaultPrevented).toBe(true);
      expect(picker()).toBeNull();
      expect(root.activeElement).toBe(root.querySelector('[data-key="break-down"]'));
      press(root, '[data-key="break-down"]');
      await flush();
      document.body.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, composed: true }));
      expect(picker()).toBeNull();

      // Clear unticks every field; Break down waits for one.
      press(root, '[data-key="break-down"]');
      await flush();
      press(root, '.fp-clear');
      expect(text(root, '.fp-foot .picked')).toEqual(['0 selected']);
      expect(root.querySelector<HTMLButtonElement>('.fp .a-button[data-variant="default"]')?.disabled).toBe(true);
      box('orders.status').click();
      box('customers.city').click();
      press(root, '.fp .a-button[data-variant="default"]');
      expect(asked.breakDown).toEqual([['2026-01-12', ['orders.status', 'customers.city']]]);
      expect(picker()).toBeNull();

      // It belongs to its bucket's Breakdown: another tab shuts it.
      press(root, '[data-key="break-down"]');
      await flush();
      press(root, '[data-key="tab:details"]');
      expect(picker()).toBeNull();
    });

    it('takes the breakdown off when the reader clears every field, by the button or a press outside', async () => {
      const { root, asked, breakdown } = mountPanel(withPrevious());
      const button = () => root.querySelector<HTMLButtonElement>('.fp .a-button[data-variant="default"]')!;
      press(root, '.bucket');
      breakdown('2026-01-12', ['orders.region']);
      press(root, '[data-key="change-fields"]');
      await flush();
      expect(button().textContent).toBe('Break down');
      press(root, '.fp-clear');
      expect(button().textContent).toBe('Remove breakdown');
      expect(button().disabled).toBe(false);
      press(root, '.fp .a-button[data-variant="default"]');
      expect(asked.breakDown).toEqual([['2026-01-12', []]]);
      expect(root.querySelector('.fp')).toBeNull();

      // Cleared, then a press outside: the clear stands.
      press(root, '[data-key="change-fields"]');
      await flush();
      press(root, '.fp-clear');
      document.body.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, composed: true }));
      expect(root.querySelector('.fp')).toBeNull();
      expect(asked.breakDown).toEqual([['2026-01-12', []], ['2026-01-12', []]]);

      // Other changes to the ticks go with a press outside, as before.
      press(root, '[data-key="change-fields"]');
      await flush();
      root.querySelector<HTMLInputElement>('.fp input[value="orders.status"]')!.click();
      document.body.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, composed: true }));
      expect(asked.breakDown).toHaveLength(2);
    });

    it('says why a field couldn\'t be compared', () => {
      const panel = mountPanel(withPrevious());
      press(panel.root, '.bucket');
      const breakdown = panel.breakdown('2026-01-12', ['orders.region']);
      breakdown.results.set('orders.region', { status: 'failed', message: 'Couldn\'t compare by this field. The query failed.' });
      panel.changed();
      expect(panel.root.querySelector('.field-row.note .field-note')?.textContent).toBe('Couldn\'t compare by this field. The query failed.');
    });

    it('has nothing to break down when the value didn\'t change, or has no week before', () => {
      const flat = withPrevious();
      const { root } = mountPanel({ ...flat, unusual: [{ ...flat.unusual[0], previous: flat.unusual[0].actual }, { ...findings('revenue').unusual[1] }] });
      press(root, '.bucket');
      expect(root.querySelector('.behind > .prompt')?.textContent).toBe('Revenue did not change between the week of 5 Jan 2026 and the week of 12 Jan 2026, so there is nothing to break down');
      expect(root.querySelector('[data-key="break-down"]')).toBeNull();
      press(root, '[data-key="pager:1"]');
      expect(root.querySelector('.behind > .prompt')?.textContent).toBe('This is the series\' first week, so there\'s no week before it to compare with');
    });

    it('breaks the bucket down afresh when a new check still finds it unusual', async () => {
      const panel = mountPanel(withPrevious());
      press(panel.root, '.bucket');
      const breakdown = panel.breakdown('2026-01-12', ['orders.region']);
      breakdown.results.set('orders.region', { status: 'ready', comparison: regions });
      panel.changed();
      expect(panel.root.querySelector('.field-head')).not.toBeNull();

      // A new check: the findings are new, though they say the same.
      panel.report(withPrevious());
      await settle();
      expect(panel.asked.breakDownAgain).toEqual([['2026-01-12', ['orders.region']]]);
    });
  });
});

describe('the host half', () => {
  it('runs the check\'s and the breakdown\'s queries as exploratory ones', async () => {
    const call = vi.fn(() => Promise.resolve('answer'));
    const { signal } = new AbortController();
    const request = { dataset: 'sales', aql: 'explore {}', input: {} };
    const { calls } = anomaliesPlugin().host!;
    expect(Object.keys(calls!)).toEqual(['runQuery']);
    const { frame, handler } = calls!.runQuery as { frame: boolean, handler: (request: unknown, context: never) => unknown };
    expect(frame).toBe(true);
    await expect(handler(request, { call, signal } as never)).resolves.toBe('answer');
    expect(call).toHaveBeenCalledWith('core.submitQuery', request, { signal, exploratory: true });
  });
});
