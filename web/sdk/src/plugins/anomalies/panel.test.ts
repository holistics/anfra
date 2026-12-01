import { afterEach, describe, expect, it, vi } from 'vitest';
import { salesApp } from '../inspect/tabs/testSupport';
import { anomaliesPlugin } from '.';
import { drawPanel, filtersOf, gaugeReach } from './panel';
import type { Findings } from './findings';
import { panelState, type Breakdown } from './state';
import type { Comparison } from './breakdown';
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
function mountPanel (initial: Findings | undefined) {
  let current = initial;
  const listeners = new Set<() => void>();
  const state = panelState();
  const asked = {
    highlight: [] as (string | null)[], explain: [] as string[], queryData: [] as string[], breakDown: [] as string[], run: [] as [string, string[]][], close: 0,
  };
  const host = document.createElement('div');
  document.body.append(host);
  const root = host.attachShadow({ mode: 'open' });
  const changed = () => listeners.forEach((listener) => listener());
  const dispose = drawPanel(root, {
    findings: () => current,
    chart: { query: 'revenue', timeField: undefined },
    app: () => undefined,
    state,
    subscribe: (listener) => {
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
    highlight: (at) => { asked.highlight.push(at); },
    explain: (at) => { asked.explain.push(at); },
    queryData: (at) => { asked.queryData.push(at); },
    breakDown: (at) => { asked.breakDown.push(at); },
    run: (at, fields) => { asked.run.push([at, fields]); },
    close: () => { asked.close += 1; },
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
      changed();
    },
    /** Start a breakdown as the frame half does, each field loading. */
    breakdown: (at: string, fields: string[]): Breakdown => {
      const breakdown: Breakdown = {
        findings: current!, at, fields, page: 0, results: new Map(fields.map((field) => [field, { status: 'loading' }])), controller: new AbortController(),
      };
      state.breakdown = breakdown;
      changed();
      return breakdown;
    },
  };
}

const text = (root: ShadowRoot, selector: string) => [...root.querySelectorAll(selector)].map((element) => element.textContent?.trim());

const mounted: (() => void)[] = [];
afterEach(() => {
  mounted.splice(0).forEach((unmount) => unmount());
  vi.restoreAllMocks();
});

describe('the Anomalies panel', () => {
  it('shows the chart\'s findings: the series, the counts, and a card per unusual week', () => {
    const { root } = mountPanel(findings('revenue'));
    expect(text(root, '.headline')).toEqual(['3 unusual weeks']);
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

    expect(root.querySelector('.sort')?.textContent).toBe('By date');
    (root.querySelector('.sort') as HTMLButtonElement).click();
    expect(text(root, '.bucket .when')).toEqual(['12 Jan 2026', '1 Jun 2026', '19 Jan 2026Rebound']);
    expect(root.querySelector('.sort')?.textContent).toBe('By most unusual');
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
    const { root } = mountPanel(findings('revenue', {
      unusual: [], unjudged: 'history', assessed: 0, notAssessed: 3,
    }));
    expect(text(root, '.headline')).toEqual(['Not enough history']);
    expect(text(root, '.line')).toEqual(['Detection needs at least 7 weeks in a row, and the chart has 3. Widen its date range to check it.']);
    expect(root.textContent).not.toMatch(/0 unusual/);
  });

  it('says nothing was unusual, with Method & limits by the label', () => {
    const { root } = mountPanel(findings('orders', { unusual: [] }));
    expect(text(root, '.headline')).toEqual(['Nothing unusual']);
    expect(text(root, '.line')).toEqual(['Every week moved in line with the trend']);
    expect(root.querySelector('.counts, .rows')).toBeNull();
    expect(root.querySelector('.label-row .a-badge')?.textContent).toBe('Method & limits');
  });

  it('notes an unfinished week and weeks with no data, and puts the conditional limits in Method & limits', () => {
    const { root } = mountPanel(findings('revenue', {
      inProgress: '2026-11-23', missing: 2, firstMissing: '2026-04-06', widenedBy: '2026-01-12', assessedFrom: '2025-12-15',
    }));
    expect(text(root, '.notes p')).toEqual([
      'Checked Revenue from 15 Dec 2025 onward. The weeks before it had too little history behind them.',
      '23 Nov 2026 isn\'t over yet, so it\'s left out',
      '2 weeks have no data, the first in 6 Apr 2026. The change across each gap counts as one step.',
    ]);
    expect(root.querySelector('.list-head .a-badge')?.textContent).toBe('Method & limits');
  });

  it('closes from its own button, on the list and on a bucket', () => {
    const { root, asked } = mountPanel(findings('revenue'));
    (root.querySelector('.label-row [data-key="close"]') as HTMLButtonElement).click();
    expect(asked.close).toBe(1);
    (root.querySelector('.bucket') as HTMLElement).click();
    (root.querySelector('.back-row [data-key="close"]') as HTMLButtonElement).click();
    expect(asked.close).toBe(2);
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
      expect([...root.querySelectorAll('.bucket-actions button')].map((button) => button.textContent)).toEqual(['Details', 'Query & data']);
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

    it('asks the frame half for Details and Query & data, about the bucket shown', () => {
      const { root, asked } = mountPanel(findings('revenue'));
      press(root, '.bucket');
      press(root, '[data-key="explain"]');
      press(root, '[data-key="query"]');
      expect(asked.explain).toEqual(['2026-01-12']);
      expect(asked.queryData).toEqual(['2026-01-12']);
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

    it('opens at the bucket its state names, as after a modal or showDetails({ at })', () => {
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

    it('states the change from the week before, then breaks it down by the fields picked, one per page', () => {
      const panel = mountPanel(withPrevious());
      const { root, asked } = panel;
      press(root, '.bucket');
      expect(root.querySelector('.behind > summary')?.textContent).toBe('What\'s behind the change?');
      expect(text(root, '.finding p')).toEqual(['↑ 21.9% week over week', 'Revenue increased from 228,322 to 278,322 between the week of 5 Jan 2026 and the week of 12 Jan 2026']);
      expect(root.querySelector('.behind .behind-body > .prompt')?.textContent).toBe('Break down by fields to see what drove it, against the previous week');

      press(root, '[data-key="break-down"]');
      expect(asked.breakDown).toEqual(['2026-01-12']);
      const breakdown = panel.breakdown('2026-01-12', ['orders.region', 'orders.status']);
      expect(root.querySelector('.behind .behind-body > .prompt')?.textContent).toBe('Comparing…');
      breakdown.results.set('orders.region', { status: 'ready', comparison: regions });
      panel.changed();
      expect(root.querySelector('.field-head .name')?.textContent).toBe('By Region');
      // Ranked by their change, as the skill ranks a rise: the biggest rise first, the offset last.
      expect(text(root, '.bar-name')).toEqual(['North', 'South', 'East']);
      expect(text(root, '.bar-delta')).toEqual(['+40,000', '+15,000', '−5,000']);
      expect([...root.querySelectorAll('.bar-row')].map((row) => row.getAttribute('data-impact'))).toEqual(['driver', 'driver', 'offset']);
      expect(root.querySelector('.finding .key')?.textContent).toBe('North accounts for 80% of the increase');
      expect(text(root, '.field-notes li')).toEqual(['East moved the other way, offsetting part of the increase']);
      expect(root.querySelector('.field-head .info')).toBeNull();
      expect(root.querySelector('.field-head .count')?.textContent).toBe('1/2');

      press(root, '[data-key="field:1"]');
      expect(root.querySelector('.field-head .count')?.textContent).toBe('2/2');
      expect(root.querySelector('.behind .behind-body > .prompt')?.textContent).toBe('Comparing…');
      breakdown.results.set('orders.status', { status: 'ready', comparison: statuses });
      panel.changed();
      expect(root.querySelectorAll('.bar-row')).toHaveLength(4);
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
      expect(root.querySelectorAll('.bar-row')).toHaveLength(10);
      expect(root.querySelector('.show-all')?.textContent).toBe('Show top 4');
      press(root, '.show-all');
      expect(root.querySelectorAll('.bar-row')).toHaveLength(4);
      // The section folds shut, and stays shut as the view redraws.
      press(root, '.behind > summary');
      expect(root.querySelector('.behind')?.hasAttribute('open')).toBe(false);
      panel.changed();
      expect(root.querySelector('.behind')?.hasAttribute('open')).toBe(false);

      press(root, '[data-key="change-fields"]');
      expect(asked.breakDown).toEqual(['2026-01-12', '2026-01-12']);
    });

    it('says why a field couldn\'t be compared', () => {
      const panel = mountPanel(withPrevious());
      press(panel.root, '.bucket');
      const breakdown = panel.breakdown('2026-01-12', ['orders.region']);
      breakdown.results.set('orders.region', { status: 'failed', message: 'Couldn\'t compare by this field. The query failed.' });
      panel.changed();
      expect(panel.root.querySelector('.behind .behind-body > .prompt')?.textContent).toBe('Couldn\'t compare by this field. The query failed.');
    });

    it('has nothing to break down when the value didn\'t change, or has no week before', () => {
      const flat = withPrevious();
      const { root } = mountPanel({ ...flat, unusual: [{ ...flat.unusual[0], previous: flat.unusual[0].actual }, { ...findings('revenue').unusual[1] }] });
      press(root, '.bucket');
      expect(root.querySelector('.behind .behind-body > .prompt')?.textContent).toBe('Revenue did not change between the week of 5 Jan 2026 and the week of 12 Jan 2026, so there is nothing to break down');
      expect(root.querySelector('[data-key="break-down"]')).toBeNull();
      press(root, '[data-key="pager:1"]');
      expect(root.querySelector('.behind .behind-body > .prompt')?.textContent).toBe('This is the series\' first week, so there\'s no week before it to compare with');
    });

    it('breaks the bucket down afresh when a new check still finds it unusual', async () => {
      const panel = mountPanel(withPrevious());
      press(panel.root, '.bucket');
      const breakdown = panel.breakdown('2026-01-12', ['orders.region']);
      breakdown.results.set('orders.region', { status: 'ready', comparison: regions });
      panel.changed();
      expect(panel.root.querySelector('.value-changes')).not.toBeNull();

      // A new check: the findings are new, though they say the same.
      panel.report(withPrevious());
      await settle();
      expect(panel.asked.run).toEqual([['2026-01-12', ['orders.region']]]);
    });
  });
});

describe('the host half', () => {
  it('keeps the reader\'s picks of fields by dataset, in the host page\'s storage', () => {
    localStorage.removeItem('anfra-anomalies-fields:sales');
    const picks = anomaliesPlugin().host!.calls!.picks as { handler: (request: unknown, call: never) => unknown };
    expect(picks.handler({ dataset: 'sales' }, {} as never)).toEqual([]);
    expect(picks.handler({ dataset: 'sales', fields: ['orders.region', 'orders.status'] }, {} as never)).toEqual(['orders.region', 'orders.status']);
    expect(picks.handler({ dataset: 'sales' }, {} as never)).toEqual(['orders.region', 'orders.status']);
    expect(picks.handler({ dataset: 'other' }, {} as never)).toEqual([]);
    expect(() => picks.handler({ dataset: '' }, {} as never)).toThrow(/needs dataset/);
    expect(() => picks.handler({ dataset: 'sales', fields: [1] }, {} as never)).toThrow(/needs fields/);
  });
});
