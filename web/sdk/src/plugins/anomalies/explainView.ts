/**
 * Details, a tab of a bucket's page: how the bucket was flagged, in three steps with its own
 * numbers. The steps sit on a vertical line on the left, the open one's working on the right,
 * with a small chart of fixed size, so switching steps never resizes the page. Plain SVG.
 */
import { h } from '../inspect/view';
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
.chart svg { display: block; width: 100%; height: 140px; overflow: visible; }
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

/** The step charts' drawing box, and the margin inside it: room for a dot's radius and its ring at the edges. */
const CHART_WIDTH = 480;
const CHART_HEIGHT = 140;
const PAD = 10;

/** The Expected value step's chart: the series up to this bucket in violet, the previous value and this one dotted. */
function valuesChart (doc: Document, explanation: Explanation): HTMLElement {
  const svg = svgElement(doc, 'svg', { viewBox: `0 0 ${CHART_WIDTH} ${CHART_HEIGHT}`, role: 'img', 'aria-label': `${explanation.measureLabel} up to ${periodLabel(explanation.at, explanation.grain)}` });
  const all = explanation.values.map((v) => v.value);
  const low = Math.min(...all);
  const high = Math.max(...all);
  const y = (value: number) => PAD + (1 - (value - low) / (high - low || 1)) * (CHART_HEIGHT - 2 * PAD);
  const x = (index: number) => PAD + (index / Math.max(1, explanation.values.length - 1)) * (CHART_WIDTH - 2 * PAD);
  svg.append(svgElement(doc, 'polyline', {
    points: explanation.values.map((v, i) => `${x(i)},${y(v.value)}`).join(' '), fill: 'none', stroke: ACCENT, 'stroke-width': 2, 'stroke-linejoin': 'round',
  }));
  const last = explanation.values.length - 1;
  if (last >= 1) svg.append(svgElement(doc, 'circle', { cx: x(last - 1), cy: y(explanation.previous), r: 5, fill: MUTED }));
  svg.append(svgElement(doc, 'circle', { cx: x(last), cy: y(explanation.actual), r: 5, fill: DANGER }));
  const one = grainWord(explanation.grain);
  return h(doc, 'div', { class: 'chart' }, h(doc, 'p', { class: 'chart-title' }, `${explanation.measureLabel} over time, up to this ${one}`), svg as unknown as Node, legend(doc, [
    ['dot', MUTED, `Previous ${one}`, explanation.format.value(explanation.previous)],
    ['dot', DANGER, `This ${one}`, explanation.format.value(explanation.actual)],
  ]));
}

/** The Expected range step's chart: each bucket's change, this one's in red, the average change, and ± k usual swings around it. */
function changesChart (doc: Document, explanation: Explanation): HTMLElement {
  const svg = svgElement(doc, 'svg', { viewBox: `0 0 ${CHART_WIDTH} ${CHART_HEIGHT}`, role: 'img', 'aria-label': `Each ${grainWord(explanation.grain)}'s change up to ${periodLabel(explanation.at, explanation.grain)}` });
  const top = explanation.averageChange + explanation.k * explanation.swing;
  const bottom = explanation.averageChange - explanation.k * explanation.swing;
  const all = [...explanation.changes.map((c) => c.change), top, bottom, 0];
  const low = Math.min(...all);
  const high = Math.max(...all);
  const y = (value: number) => PAD + (1 - (value - low) / (high - low || 1)) * (CHART_HEIGHT - 2 * PAD);
  const slot = (CHART_WIDTH - 2 * PAD) / Math.max(1, explanation.changes.length);
  explanation.changes.forEach((c, i) => {
    const y0 = y(0);
    const y1 = y(c.change);
    svg.append(svgElement(doc, 'rect', {
      x: PAD + i * slot + slot * 0.2, width: Math.max(1, slot * 0.6), y: Math.min(y0, y1), height: Math.max(1, Math.abs(y1 - y0)), rx: 1,
      style: `fill: ${i === explanation.changes.length - 1 ? DANGER : ACCENT_LIGHT}`,
    }));
  });
  const rule = (value: number, dashed: boolean) => svgElement(doc, 'line', {
    x1: PAD, x2: CHART_WIDTH - PAD, y1: y(value), y2: y(value), stroke: dashed ? MUTED : FG, 'stroke-width': 1, ...(dashed ? { 'stroke-dasharray': '4 3' } : {}),
  });
  svg.append(rule(explanation.averageChange, false), rule(top, true), rule(bottom, true));
  const one = grainWord(explanation.grain);
  const before = explanation.changes.length - 1;
  return h(doc, 'div', { class: 'chart' }, h(doc, 'p', { class: 'chart-title' }, `The ${before} ${one}-to-${one} ${before === 1 ? 'change' : 'changes'} before this ${one}`), svg as unknown as Node, legend(doc, [
    ['bar', ACCENT_LIGHT, `Each ${one}'s change`],
    ['bar', DANGER, `This ${one}'s change`],
    ['line', FG, 'Average change'],
    ['dash', MUTED, `± ${explanation.k} usual swings`],
  ]));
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
