import {
  afterEach, describe, expect, it, vi,
} from 'vitest';
import { tooltips } from '../inspect/view';
import type { Explanation } from './explain';
import { explainView, niceTicks } from './explainView';
import { measureFormat } from './findings';

/** A weekly bucket's date, `weeks` after 5 Jan 2026. */
const week = (weeks: number) => new Date(Date.UTC(2026, 0, 5 + 7 * weeks)).toISOString().slice(0, 10);

/** Revenue explained at its 5th week, of `total` in the history, the last `drawn` of them drawn. */
function explanationOf (drawn: number, total: number): Explanation {
  const values = Array.from({ length: drawn }, (_, i) => ({ at: week(i), value: 100000 + 10000 * i }));
  values[drawn - 1].value = 260000;
  const changes = values.slice(1).map((v, i) => ({ at: v.at, change: v.value - values[i].value }));
  return {
    at: values[drawn - 1].at, grain: 'week', measureLabel: 'Revenue', format: measureFormat('[$$]#,###0'), k: 3,
    actual: 260000, previousAt: values[drawn - 2].at, previous: values[drawn - 2].value, averageChange: 10000, expected: values[drawn - 2].value + 10000, swing: 5000,
    lower: 125000, upper: 155000, delta: 120000, swings: 24, nonNegative: true,
    values, changes, totals: { values: total, changes: total - 1 },
  };
}

const mounted: (() => void)[] = [];
afterEach(() => {
  mounted.splice(0).forEach((unmount) => unmount());
  vi.useRealTimers();
});

function mount (explanation: Explanation, step: number) {
  const host = document.createElement('div');
  document.body.append(host);
  const root = host.attachShadow({ mode: 'open' });
  const tips = tooltips(root);
  root.append(explainView(document, explanation, step, () => {}));
  mounted.push(() => { tips.dispose(); host.remove(); });
  return root;
}

const texts = (root: ParentNode, selector: string) => [...root.querySelectorAll(selector)].map((element) => element.textContent);
const shown = (root: ShadowRoot) => root.querySelector('.cd-panel[data-on="true"]')!;

describe('niceTicks', () => {
  it('steps by 1, 2, 2.5 or 5 times a power of ten, from at or below the lowest to at or above the highest', () => {
    expect(niceTicks(0, 278322)).toEqual([0, 100000, 200000, 300000]);
    expect(niceTicks(-12, 37)).toEqual([-20, 0, 20, 40]);
    expect(niceTicks(0.2, 0.9)).toEqual([0.2, 0.4, 0.6, 0.8, 1]);
  });

  it('gives a flat series room either side', () => {
    expect(niceTicks(49, 49)).toEqual([0, 25, 50, 75, 100]);
  });
});

describe('Details\' step charts', () => {
  it('label the axis in the measure\'s format, from zero for a measure that can\'t go below it, and name the first and last buckets', () => {
    const root = mount(explanationOf(5, 5), 0);
    const chart = shown(root).querySelector('.chart')!;
    expect(chart.querySelector('.chart-title')?.textContent).toBe('Revenue over time, up to this week');
    expect(texts(chart, '.y-tick')).toEqual(['$0', '$100,000', '$200,000', '$300,000']);
    expect(texts(chart, '.x-axis span')).toEqual(['5 Jan 2026', '2 Feb 2026']);
    // A gridline a value, and a dot for the previous week and this one.
    expect(chart.querySelectorAll('svg line')).toHaveLength(4);
    expect(chart.querySelectorAll('.pt')).toHaveLength(2);
  });

  it('label the changes with their sign, and draw a bar and a column to point at for each', () => {
    const root = mount(explanationOf(5, 5), 1);
    const chart = shown(root).querySelector('.chart')!;
    expect(chart.querySelector('.chart-title')?.textContent).toBe('The 3 week-to-week changes before this week');
    expect(texts(chart, '.y-tick')).toContain('+$100,000');
    expect(texts(chart, '.y-tick')).toContain('$0');
    expect(chart.querySelectorAll('svg rect')).toHaveLength(4);
    expect(chart.querySelectorAll('.hit')).toHaveLength(4);
  });

  it('say in the title when they draw only the last part of the history', () => {
    const root = mount(explanationOf(5, 300), 0);
    expect(shown(root).querySelector('.chart-title')?.textContent).toBe('Revenue over the last 5 weeks, up to this week');
    const changes = mount(explanationOf(5, 300), 1);
    expect(shown(changes).querySelector('.chart-title')?.textContent).toBe('The last 3 of 298 week-to-week changes before this week');
  });

  it('show a bucket\'s name and number in the measure\'s format on hover', () => {
    vi.useFakeTimers();
    const root = mount(explanationOf(5, 5), 1);
    const hit = shown(root).querySelectorAll('.hit')[3];
    hit.dispatchEvent(new MouseEvent('pointerover', { bubbles: true, composed: true }));
    vi.advanceTimersByTime(300);
    const box = root.querySelector<HTMLElement>('.tooltip')!;
    expect(box.hidden).toBe(false);
    expect(box.textContent).toBe('2 Feb 2026+$130,000');
  });
});
