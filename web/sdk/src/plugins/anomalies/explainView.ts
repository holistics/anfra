/**
 * Details, a tab of a bucket's page: how the bucket was flagged, in three steps with its own
 * numbers. The steps sit on a vertical line on the left, the open one's working on the right,
 * with a small chart of fixed height, so switching steps never resizes the page. The charts are SVG
 * marks under HTML axes, dots and hover columns.
 */
import { h, tip, type Children } from '../inspect/view';
import type { Explanation } from './explain';
import {
  grainWord, periodLabel, swingMultiple,
} from './findings';

// Colours an SVG attribute reads: each a theme token, with anfra's own value when the theme has none.
const FG = 'var(--anfra-color-fg, oklch(0.201 0.022 301.1))';
const MUTED = 'var(--anfra-color-muted, oklch(0.485 0.022 306.3))';
const ACCENT = 'var(--anfra-color-accent, oklch(0.565 0.194 300.3))';
const DANGER = 'var(--anfra-color-danger, oklch(0.549 0.199 27.1))';
const BG = 'var(--anfra-color-bg, oklch(1 0 0))';
/** The axis's gridlines: the border's colour, under every mark. */
const GRID = 'var(--anfra-color-border, oklch(0.201 0.022 301.1 / 0.12))';
/** The changes before this bucket: the violet, light and solid, so its key in the legend is the same colour as its bars. */
const ACCENT_LIGHT = `color-mix(in srgb, ${ACCENT} 30%, ${BG})`;

export const EXPLAIN_STYLES = `
.cd { display: grid; grid-template-columns: 160px minmax(0, 1fr); gap: 20px; }
.cd-nav { display: flex; flex-direction: column; gap: 4px; padding-right: 12px; border-right: 1px solid var(--anfra-color-border); }
.cd-item { position: relative; display: flex; gap: 8px; align-items: flex-start; width: 100%; padding: 8px 0; border: 0; border-radius: 0; background: none; color: inherit; font: inherit; text-align: left; cursor: pointer; }
/* The line joining the steps' numbers. */
.cd-item:not(:last-child)::before { content: ''; position: absolute; left: 9px; top: 28px; bottom: -12px; width: 2px; background: var(--anfra-color-border); }
/* A step's number on the line's colour, so the two read as one rail. */
.num { position: relative; z-index: 1; flex: none; display: inline-grid; place-items: center; width: 20px; height: 20px; border-radius: var(--anfra-radius-pill); background: var(--anfra-color-border); color: var(--anfra-color-fg-weak); font: var(--anfra-type-caption); font-weight: 500; }
.cd-item-t { display: block; color: var(--anfra-color-muted); font: var(--anfra-type-label); }
.cd-item-v { display: block; color: var(--anfra-color-muted); font: var(--anfra-type-caption); }
.cd-item:hover .cd-item-t { color: var(--anfra-color-fg); }
.cd-item[aria-selected="true"] .num { background: var(--anfra-color-accent); color: var(--anfra-color-bg); }
.cd-item[aria-selected="true"] .cd-item-t { color: var(--anfra-color-fg); }
.cd-item:focus-visible { outline: 2px solid var(--anfra-color-accent); outline-offset: 1px; }
.cd-pane { min-width: 0; padding-top: 8px; }
.cd-panel[data-on="false"] { display: none; }
.cd-panel h3 { margin: 0 0 4px; font: var(--anfra-type-heading); }
/* The step's explanation, muted, with two lines kept for it, so every step's sum starts at the same height. */
.cd-panel > p { min-height: 40px; margin: 0; color: var(--anfra-color-muted); }
.cd-panel > p b { color: var(--anfra-color-fg); font-weight: 600; }
.chart-title { margin: 0 0 8px; font: var(--anfra-type-caption); font-weight: 500; }
.calc { display: grid; margin: 12px 0 20px; font-variant-numeric: tabular-nums; }
/* A sum's line: its operator and label muted, its value in the default ink. */
.calc-row { display: grid; grid-template-columns: 12px minmax(0, 1fr) auto; column-gap: 12px; padding: 4px 0; color: var(--anfra-color-muted); }
.calc-row > :last-child { color: var(--anfra-color-fg); text-align: right; }
.op { text-align: center; }
/* The sum's answer, under its rule, and a line that follows from it: at the heading's weight. */
.calc-row.result { margin-top: 4px; padding-top: 8px; border-top: 1px solid var(--anfra-color-border); }
.calc-row.result + .calc-row { margin-top: 4px; }
.calc-row.result, .calc-row.strong { color: var(--anfra-color-fg); font-weight: 600; }
.chart { min-height: 180px; }
/* The axis's values on the left, as wide as the widest, then the plot; the first and last buckets under it. */
/* Room above for the top value's label, which sits across its gridline. */
.plot { display: grid; grid-template-columns: max-content minmax(0, 1fr); column-gap: 8px; padding-top: 8px; color: var(--anfra-color-muted); font: var(--anfra-type-caption); font-variant-numeric: tabular-nums; }
/* Every value in one cell, so the column takes the widest's width, each moved to its gridline. */
.y-axis { display: grid; height: 140px; }
.y-tick { grid-area: 1 / 1; align-self: start; position: relative; transform: translateY(-50%); text-align: right; white-space: nowrap; }
.plot-area { position: relative; height: 140px; }
.plot-area svg { position: absolute; inset: 0; display: block; width: 100%; height: 100%; overflow: visible; }
.x-axis { grid-column: 2; display: flex; justify-content: space-between; gap: 8px; margin-top: 4px; white-space: nowrap; }
.pt { position: absolute; width: 10px; height: 10px; border-radius: var(--anfra-radius-pill); background: var(--key); transform: translate(-50%, -50%); pointer-events: none; }
/* A bucket's column: its tooltip on hover, and a light fill to show which. */
.hit { position: absolute; top: 0; bottom: 0; transition: background var(--anfra-t-hover, 160ms) var(--anfra-ease-out, ease-out); }
.hit:hover { background: var(--anfra-color-hover); }
/* Under the chart, clear of its lowest point, two keys a line. A key's kind is key-*, as the panel's
   shared styles already use .dot and .line for other things. */
.legend { display: grid; grid-template-columns: repeat(2, max-content); gap: 8px 24px; margin-top: 16px; color: var(--anfra-color-muted); font: var(--anfra-type-caption); }
.key { display: inline-flex; align-items: center; gap: 6px; white-space: nowrap; }
.key i { flex: none; display: inline-block; background: var(--key); }
.key-dot i { width: 8px; height: 8px; border-radius: var(--anfra-radius-pill); }
.key-bar i { width: 8px; height: 10px; border-radius: 2px 2px 0 0; }
.key-line i { width: 12px; height: 0; border-top: 1.5px solid var(--key); background: none; }
.key-dash i { width: 12px; height: 0; border-top: 1.5px dashed var(--key); background: none; }
.key b { color: var(--anfra-color-fg); font-weight: 500; font-variant-numeric: tabular-nums; }
`;

const SVG = 'http://www.w3.org/2000/svg';
/** An SVG element of the step charts, with its attributes. */
function svgElement (doc: Document, tag: string, attributes: Record<string, string | number>): SVGElement {
  const element = doc.createElementNS(SVG, tag);
  for (const [name, value] of Object.entries(attributes)) element.setAttribute(name, String(value));
  return element;
}

function legend (doc: Document, keys: [kind: string, color: string, label: string, value?: string][]): HTMLElement {
  return h(doc, 'div', { class: 'legend' }, ...keys.map(([kind, color, label, value]) => {
    const key = h(doc, 'span', { class: kind ? `key key-${kind}` : 'key', style: `--key: ${color}` }, h(doc, 'i'), label);
    if (value) key.append(' ', h(doc, 'b', {}, value));
    return key;
  }));
}

/** A grain's change, as a word: "the average weekly change". */
const ADVERB: Record<Explanation['grain'], string> = {
  day: 'daily', week: 'weekly', month: 'monthly', quarter: 'quarterly', year: 'yearly',
};

/**
 * Round values for a chart's axis, from at or below `low` to at or above `high`, about `count`
 * steps apart: each step 1, 2, 2.5 or 5 times a power of ten. A chart's scale runs from the first to the last.
 */
export function niceTicks (low: number, high: number, count = 4): number[] {
  let from = Math.min(low, high);
  let to = Math.max(low, high);
  if (from === to) {
    const pad = Math.abs(from) || 1;
    from -= pad;
    to += pad;
  }
  const raw = (to - from) / count;
  const power = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 2.5, 5, 10].map((multiple) => multiple * power).find((candidate) => candidate >= raw)!;
  const first = Math.floor(from / step);
  const last = Math.ceil(to / step);
  return Array.from({ length: last - first + 1 }, (_, i) => Number(((first + i) * step).toPrecision(12)));
}

/** A chart's scale: where a bucket and a value fall, in percent of its plot, left to right and top to bottom. */
interface Scale {
  x: (index: number) => number;
  y: (value: number) => number;
}

/**
 * A step chart's frame: its title, the axis's values on the left with a gridline each, the plot,
 * and the first and last buckets' names under it. `draw` adds the marks; each bucket has a column
 * that shows `tipOf` its index on hover. The SVG stretches to the plot, so its lines keep their
 * width, and its dots are HTML, so they stay round.
 */
function stepChart (doc: Document, explanation: Explanation, chart: {
  title: string;
  label: string;
  ats: readonly string[];
  span: [low: number, high: number];
  tick: (value: number) => string;
  draw: (svg: SVGElement, area: HTMLElement, scale: Scale) => void;
  tipOf: (index: number) => Children;
  legend: HTMLElement;
}): HTMLElement {
  const ticks = niceTicks(...chart.span);
  const low = ticks[0];
  const high = ticks[ticks.length - 1];
  const count = Math.max(1, chart.ats.length);
  const scale: Scale = {
    x: (index) => ((index + 0.5) / count) * 100,
    y: (value) => (1 - (value - low) / (high - low || 1)) * 100,
  };
  const svg = svgElement(doc, 'svg', { viewBox: '0 0 100 100', preserveAspectRatio: 'none', 'aria-hidden': 'true' });
  ticks.forEach((tick) => svg.append(svgElement(doc, 'line', {
    x1: 0, x2: 100, y1: scale.y(tick), y2: scale.y(tick), stroke: GRID, 'stroke-width': 1, 'vector-effect': 'non-scaling-stroke',
  })));
  const area = h(doc, 'div', { class: 'plot-area', role: 'img', 'aria-label': chart.label }, svg as unknown as Node);
  chart.draw(svg, area, scale);
  chart.ats.forEach((_, index) => area.append(tip(h(doc, 'span', {
    class: 'hit', style: `left: ${(index / count) * 100}%; width: ${100 / count}%`, 'data-at': chart.ats[index],
  }), () => chart.tipOf(index))));
  const first = chart.ats[0];
  const last = chart.ats[chart.ats.length - 1];
  return h(doc, 'div', { class: 'chart' },
    h(doc, 'p', { class: 'chart-title' }, chart.title),
    h(doc, 'div', { class: 'plot' },
      h(doc, 'div', { class: 'y-axis', 'aria-hidden': 'true' }, ticks.map((tick) => h(doc, 'span', { class: 'y-tick', style: `top: ${scale.y(tick)}%` }, chart.tick(tick)))),
      area,
      h(doc, 'div', { class: 'x-axis', 'aria-hidden': 'true' },
        h(doc, 'span', {}, first === undefined ? '' : periodLabel(first, explanation.grain)),
        h(doc, 'span', {}, last === undefined || last === first ? '' : periodLabel(last, explanation.grain)))),
    chart.legend);
}

/** A dot on a step chart, in HTML so it stays round as the plot stretches. */
const dot = (doc: Document, scale: Scale, index: number, value: number, color: string) => h(doc, 'span', {
  class: 'pt', style: `left: ${scale.x(index)}%; top: ${scale.y(value)}%; --key: ${color}`,
});

/** A bucket's tooltip on a step chart: its name, and its number. */
const chartTip = (doc: Document, explanation: Explanation, at: string, number: string): Children => [
  h(doc, 'div', { class: 'chart-tip-at' }, periodLabel(at, explanation.grain)), h(doc, 'b', {}, number),
];

/** The Expected value step's chart: the series up to this bucket, the previous one and this one marked. */
function valuesChart (doc: Document, explanation: Explanation): HTMLElement {
  const { values, format } = explanation;
  const one = grainWord(explanation.grain);
  const many = grainWord(explanation.grain, 2);
  const all = values.map((v) => v.value);
  const cut = explanation.totals.values > values.length;
  return stepChart(doc, explanation, {
    title: cut
      ? `${explanation.measureLabel} over the last ${values.length} ${many}, up to this ${one}`
      : `${explanation.measureLabel} over time, up to this ${one}`,
    label: `${explanation.measureLabel} up to ${periodLabel(explanation.at, explanation.grain)}`,
    ats: values.map((v) => v.at),
    // From zero for a measure that can't go below it, so the line's height reads as its size.
    span: [explanation.nonNegative ? Math.min(0, ...all) : Math.min(...all), Math.max(...all)],
    tick: format.value,
    draw: (svg, area, { x, y }) => {
      svg.append(svgElement(doc, 'polyline', {
        points: values.map((v, i) => `${x(i)},${y(v.value)}`).join(' '), fill: 'none', stroke: ACCENT, 'stroke-width': 2, 'stroke-linejoin': 'round', 'vector-effect': 'non-scaling-stroke',
      }));
      const last = values.length - 1;
      if (last >= 1) area.append(dot(doc, { x, y }, last - 1, explanation.previous, MUTED));
      area.append(dot(doc, { x, y }, last, explanation.actual, DANGER));
    },
    tipOf: (index) => chartTip(doc, explanation, values[index].at, format.value(values[index].value)),
    legend: legend(doc, [
      ['dot', MUTED, `Previous ${one}`, format.value(explanation.previous)],
      ['dot', DANGER, `This ${one}`, format.value(explanation.actual)],
    ]),
  });
}

/** The Expected range step's chart: each bucket's change, this one's in red, the average change, and ± k usual swings around it. */
function changesChart (doc: Document, explanation: Explanation): HTMLElement {
  const { changes, format } = explanation;
  const one = grainWord(explanation.grain);
  const top = explanation.averageChange + explanation.k * explanation.swing;
  const bottom = explanation.averageChange - explanation.k * explanation.swing;
  const all = [...changes.map((c) => c.change), top, bottom, 0];
  // The changes before this bucket's: drawn, and in the whole history up to it.
  const before = changes.length - 1;
  const allBefore = explanation.totals.changes - 1;
  const kind = `${one}-to-${one} ${allBefore === 1 ? 'change' : 'changes'}`;
  return stepChart(doc, explanation, {
    title: allBefore > before ? `The last ${before} of ${allBefore} ${kind} before this ${one}` : `The ${before} ${kind} before this ${one}`,
    label: `Each ${one}'s change up to ${periodLabel(explanation.at, explanation.grain)}`,
    ats: changes.map((c) => c.at),
    span: [Math.min(...all), Math.max(...all)],
    tick: (value) => (value === 0 ? format.value(0) : format.change(value)),
    draw: (svg, _area, { x, y }) => {
      const width = 70 / Math.max(1, changes.length);
      changes.forEach((c, i) => {
        const y0 = y(0);
        const y1 = y(c.change);
        svg.append(svgElement(doc, 'rect', {
          x: x(i) - width / 2, width, y: Math.min(y0, y1), height: Math.max(0.5, Math.abs(y1 - y0)),
          style: `fill: ${i === changes.length - 1 ? DANGER : ACCENT_LIGHT}`,
        }));
      });
      const rule = (value: number, dashed: boolean) => svgElement(doc, 'line', {
        x1: 0, x2: 100, y1: y(value), y2: y(value), stroke: dashed ? MUTED : FG, 'stroke-width': 1, 'vector-effect': 'non-scaling-stroke', ...(dashed ? { 'stroke-dasharray': '4 3' } : {}),
      });
      svg.append(rule(explanation.averageChange, false), rule(top, true), rule(bottom, true));
    },
    tipOf: (index) => chartTip(doc, explanation, changes[index].at, format.change(changes[index].change)),
    legend: legend(doc, [
      ['bar', ACCENT_LIGHT, `Each ${one}'s change`],
      ['bar', DANGER, `This ${one}'s change`],
      ['line', FG, 'Average change'],
      ['dash', MUTED, `± ${explanation.k} usual swings`],
    ]),
  });
}

/** A step's sum, written out: an operator column (+ − × ÷ =), then the label and the value. */
function calc (doc: Document, rows: [op: string, label: string, value: string, kind?: 'result' | 'strong'][]): HTMLElement {
  return h(doc, 'div', { class: 'calc' }, ...rows.map(([op, label, value, kind]) => h(doc, 'div', { class: `calc-row ${kind ?? ''}`.trim() },
    h(doc, 'span', { class: 'op' }, op), h(doc, 'span', {}, label), h(doc, 'span', {}, value))));
}

/** Details: the three steps, `step` open; `onStep` hears the reader open another. */
export function explainView (doc: Document, explanation: Explanation, step: number, onStep: (step: number) => void): HTMLElement {
  const one = grainWord(explanation.grain);
  const many = grainWord(explanation.grain, 2);
  const measure = explanation.measureLabel.toLowerCase();
  const { format } = explanation;
  const lower = explanation.nonNegative ? Math.max(0, explanation.lower) : explanation.lower;
  const allowed = explanation.k * explanation.swing;
  const nav = h(doc, 'div', { class: 'cd-nav', role: 'tablist', 'aria-orientation': 'vertical', 'aria-label': `How this ${one} was flagged` });
  const pane = h(doc, 'div', { class: 'cd-pane' });
  const items: { button: HTMLElement, panel: HTMLElement }[] = [];
  const pick = (index: number) => items.forEach((item, at) => {
    item.button.setAttribute('aria-selected', String(at === index));
    item.panel.dataset.on = String(at === index);
  });
  const addStep = (title: string, summary: string, ...body: Node[]) => {
    const index = items.length;
    const button = h(doc, 'button', {
      type: 'button', class: 'cd-item', role: 'tab', 'data-key': `step:${index}`,
    },
    h(doc, 'span', { class: 'num' }, String(index + 1)),
    h(doc, 'span', {}, h(doc, 'span', { class: 'cd-item-t' }, title), h(doc, 'span', { class: 'cd-item-v' }, summary)));
    button.addEventListener('click', () => {
      pick(index);
      onStep(index);
    });
    const panel = h(doc, 'div', { class: 'cd-panel', role: 'tabpanel' }, h(doc, 'h3', {}, title), ...body);
    nav.append(button);
    pane.append(panel);
    items.push({ button, panel });
  };
  addStep('Expected value', `Where this ${one} should land`,
    h(doc, 'p', {}, `The previous ${one}'s ${measure} plus the average ${ADVERB[explanation.grain]} change`),
    calc(doc, [
      ['', `Previous ${one}'s ${measure}`, format.value(explanation.previous)],
      [explanation.averageChange < 0 ? '−' : '+', `Average ${ADVERB[explanation.grain]} change`, format.value(Math.abs(explanation.averageChange))],
      ['=', 'Expected value', format.value(explanation.expected), 'result'],
    ]),
    valuesChart(doc, explanation));
  addStep('Expected range', `How far ${many} usually move`,
    h(doc, 'p', {}, `Expected value ± ${explanation.k} usual swings. A usual swing (standard deviation) is how far ${many} usually land from expected.`),
    calc(doc, [
      ['', 'Usual swing', `± ${format.value(explanation.swing)}`],
      ['×', String(explanation.k), ''],
      ['=', 'Allowed', `± ${format.value(allowed)}`, 'result'],
      ['', 'Expected range', `${format.value(lower)} to ${format.value(explanation.upper)}`, 'strong'],
    ]),
    changesChart(doc, explanation));
  addStep('Flag', `How far off this ${one} landed`,
    h(doc, 'p', {}, `A usual ${one} is off by about ${format.value(explanation.swing)} from expected. This ${one} was `,
      h(doc, 'b', {}, `${swingMultiple(explanation.swings)}×`), ` that, outside the allowed expected range of ${explanation.k}×.`),
    calc(doc, [
      ['', 'Actual', format.value(explanation.actual)],
      ['−', 'Expected value', format.value(explanation.expected)],
      ['=', 'Delta', format.change(explanation.delta), 'result'],
      ['÷', 'Usual swing', format.value(explanation.swing)],
      ['=', 'Usual swings off', `${swingMultiple(explanation.swings)}×`, 'result'],
    ]));
  pick(Math.max(0, Math.min(items.length - 1, step)));
  return h(doc, 'div', { class: 'cd' }, nav, pane);
}
