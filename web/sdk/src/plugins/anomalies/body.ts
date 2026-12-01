// `anomalies`' frame body: the panel (./panel.ts) and the modals it opens, built as their own
// script (`anfra-sdk:body/anomalies`), which a frame runs the first time a reader opens the panel.
// - "How this week was flagged": the three steps with this bucket's own numbers, a step list on
//   the left and the selected step's working on the right, with a small chart in a slot of fixed
//   size, so switching steps never resizes the modal.
// - "Query & data": the check's rows, its AQL and its SQL (coloured as the panel's code blocks are,
//   with a copy button), in tabs.
// - "Break down by fields": the fields to break a change down by, the dataset's models as a folded
//   tree with a search, and Clear, Cancel and Break down.
// Framework-free DOM on the host's `--anfra-*` tokens; the charts are plain SVG.
import { ICONS } from '@holistics/anfra-design/icons';
import { COMPONENT_STYLES, withTokenFallbacks } from '../inspect/components';
import { TOKEN_STYLES, tokenize, type Lang } from '../inspect/model/highlight';
import type { FieldGroup } from './breakdown';
import type { Explanation } from './explain';
import { formatValue, grainWord, periodLabel, swingMultiple } from './findings';
import { drawPanel } from './panel';

const FG = 'var(--anfra-color-fg, oklch(0.201 0.022 301.1))';
const WEAK = 'var(--anfra-color-fg-weak, oklch(0.392 0.021 304.3))';
const MUTED = 'var(--anfra-color-muted, oklch(0.485 0.022 306.3))';
const BORDER = 'var(--anfra-color-border, oklch(0.201 0.022 301.1 / 0.12))';
const SUNKEN = 'var(--anfra-color-bg-sunken, oklch(0.973 0.005 95.1))';
const ACCENT = 'var(--anfra-color-accent, oklch(0.565 0.194 300.3))';
const DANGER = 'var(--anfra-color-danger, oklch(0.549 0.199 27.1))';
const SELECTED = 'var(--anfra-color-selected, oklch(0.946 0.027 304.8))';

const STYLES = `
:host { display: block; color: ${FG}; font: var(--anfra-type-body); }
* { box-sizing: border-box; }
[hidden] { display: none !important; }
button { font: inherit; color: inherit; cursor: pointer; }
/* The context line under the modal's title, on the same 12px rhythm as the plugins' other modals (view underlying data). */
.sub { margin: 0; padding: 12px 16px; color: ${MUTED}; }
.cd { display: grid; grid-template-columns: 264px minmax(0, 1fr); height: 440px; border-top: 1px solid ${BORDER}; }
.cd-nav { display: grid; align-content: start; gap: 4px; padding: 12px; border-right: 1px solid ${BORDER}; background: ${SUNKEN}; }
.cd-item { display: flex; gap: 10px; align-items: flex-start; width: 100%; padding: 8px; border: 0; border-radius: var(--anfra-radius-lg); background: none; text-align: left; }
.cd-item:hover { background: var(--anfra-color-hover, oklch(0.201 0.022 301.1 / 0.05)); }
.cd-item[aria-selected="true"] { background: var(--anfra-color-bg, #fff); box-shadow: 0 0 0 1px ${BORDER}; }
.num { flex: none; display: inline-grid; place-items: center; width: 20px; height: 20px; border-radius: var(--anfra-radius-pill); border: 1px solid ${BORDER}; background: var(--anfra-color-bg, #fff); font: var(--anfra-type-caption); font-weight: 500; }
.cd-item-t { display: block; font-weight: 500; }
.cd-item-v { display: block; color: ${MUTED}; font: var(--anfra-type-caption); }
.cd-pane { overflow: auto; padding: 16px 20px; }
.cd-panel[data-on="false"] { display: none; }
.cd-panel h3 { margin: 0 0 4px; font: var(--anfra-type-heading); }
.cd-panel p { margin: 0 0 12px; color: ${FG}; }
.chart-title { margin: 0 0 8px; font: var(--anfra-type-caption); font-weight: 500; }
.calc { display: grid; gap: 2px; margin-bottom: 16px; font-variant-numeric: tabular-nums; }
.calc-row { display: grid; grid-template-columns: 20px minmax(0, 1fr) auto; gap: 8px; padding: 4px 0; }
.calc-row.result { border-top: 1px solid ${BORDER}; font-weight: 600; }
.calc-row.strong { font-weight: 600; }
.op { color: ${MUTED}; text-align: center; }
.chart { height: 170px; }
.chart svg { display: block; width: 100%; height: 140px; overflow: visible; }
.legend { display: flex; flex-wrap: wrap; gap: 4px 14px; color: ${MUTED}; font: var(--anfra-type-caption); }
.key { display: inline-flex; align-items: center; gap: 6px; }
.key i { display: inline-block; width: 10px; height: 10px; border-radius: 2px; background: var(--key); }
.key.dot i { border-radius: var(--anfra-radius-pill); }
.key.line i { height: 2px; }
.key.dash i { height: 0; border-top: 2px dashed var(--key); background: none; }
.key b { color: ${FG}; font-weight: 500; }
.qd { display: flex; flex-direction: column; height: 480px; }
.qd-body { flex: 1; min-height: 0; overflow: auto; contain: paint; margin: 0 16px; border: 1px solid ${BORDER}; border-radius: var(--anfra-radius-lg); }
table { width: max-content; min-width: 100%; border-collapse: separate; border-spacing: 0; font: var(--anfra-type-body); font-variant-numeric: tabular-nums; }
th, td { padding: 9px 12px; text-align: right; white-space: nowrap; border-bottom: 1px solid ${BORDER}; }
th { padding-top: 6px; padding-bottom: 6px; font: var(--anfra-type-caption); }
.ran { margin: 8px 16px 12px; color: ${MUTED}; font: var(--anfra-type-caption); }
th:first-child, td:first-child { text-align: left; }
/* The header stays on top as the rows scroll under it. A band of its colour above it covers the rows Chrome can
   paint just above a sticky header when the modal sits on a half pixel. */
th { position: sticky; top: 0; z-index: 1; background: linear-gradient(${SUNKEN}, ${SUNKEN}), var(--anfra-color-bg, #fff); box-shadow: 0 -12px 0 0 ${SUNKEN}; color: ${WEAK}; font-weight: 500; }
tr.on td { background: ${SELECTED}; }
pre { margin: 0; padding: 12px; font: var(--anfra-type-mono-label); line-height: 18px; white-space: pre; }
.empty { padding: 12px; color: ${MUTED}; }
.fp { display: flex; flex-direction: column; height: 440px; border-top: 1px solid ${BORDER}; }
.fp-search { margin: 12px 16px 8px; }
.fp-list { flex: 1; min-height: 0; overflow: auto; padding: 0 8px 8px; }
.fp-group summary { display: flex; align-items: center; gap: 6px; padding: 6px 8px; border-radius: var(--anfra-radius-md); font-weight: 500; cursor: pointer; list-style: none; }
.fp-group summary::-webkit-details-marker { display: none; }
.fp-group summary::before { content: '›'; display: inline-block; width: 10px; color: ${MUTED}; transition: transform 0.1s; }
.fp-group[open] summary::before { transform: rotate(90deg); }
.fp-group summary:hover { background: var(--anfra-color-hover, oklch(0.201 0.022 301.1 / 0.05)); }
.fp-count { margin-left: auto; color: ${MUTED}; font: var(--anfra-type-caption); font-variant-numeric: tabular-nums; }
.fp-field { display: flex; align-items: center; gap: 8px; padding: 5px 8px 5px 26px; border-radius: var(--anfra-radius-md); cursor: pointer; }
.fp-field:hover { background: var(--anfra-color-hover, oklch(0.201 0.022 301.1 / 0.05)); }
.fp-field input { margin: 0; accent-color: ${ACCENT}; }
.fp-field[data-fixed] { cursor: default; color: ${MUTED}; }
.fp-field .why { margin-left: auto; font: var(--anfra-type-caption); }
.fp-foot { display: flex; align-items: center; gap: 8px; padding: 12px 16px; border-top: 1px solid ${BORDER}; }
.fp-foot .picked { color: ${MUTED}; }
.fp-none { padding: 12px 8px; color: ${MUTED}; }
.fp-foot .gap { flex: 1; }
.fp-count:empty { display: none; }
.fp-count { padding: 0 6px; border-radius: var(--anfra-radius-pill); background: ${SUNKEN}; }
.qd-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin: 0 16px 12px; }
.fp-search .a-input { font: var(--anfra-type-body); }
`;

/** anfra-design's class layer (buttons, tabs, inputs, badges), then the modals' own styles, each token falling back to the theme's. */
const STYLESHEET = COMPONENT_STYLES + withTokenFallbacks(STYLES) + TOKEN_STYLES;

function h (doc: Document, tag: string, attributes: Record<string, string> = {}, ...children: (Node | string | false | undefined)[]): HTMLElement {
  const element = doc.createElement(tag);
  for (const [name, value] of Object.entries(attributes)) element.setAttribute(name, value);
  for (const child of children) if (child !== false && child !== undefined) element.append(child);
  return element;
}

const SVG = 'http://www.w3.org/2000/svg';
function s (doc: Document, tag: string, attributes: Record<string, string | number>): SVGElement {
  const element = doc.createElementNS(SVG, tag);
  for (const [name, value] of Object.entries(attributes)) element.setAttribute(name, String(value));
  return element;
}

const signed = (value: number) => `${value < 0 ? '−' : '+'}${formatValue(Math.abs(value))}`;

function legend (doc: Document, keys: [kind: string, color: string, label: string, value?: string][]): HTMLElement {
  return h(doc, 'div', { class: 'legend' }, ...keys.map(([kind, color, label, value]) => {
    const key = h(doc, 'span', { class: `key ${kind}`, style: `--key: ${color}` }, h(doc, 'i'), label);
    if (value) key.append(' ', h(doc, 'b', {}, value));
    return key;
  }));
}

/** A grain's change, as a word: "the average weekly change". */
const ADVERB: Record<Explanation['grain'], string> = {
  day: 'daily', week: 'weekly', month: 'monthly', quarter: 'quarterly', year: 'yearly',
};

const W = 480;
const H = 140;
const PAD = 6;

/** The Expected value step's chart: the series up to this bucket, the previous value and this one dotted, the expected value dashed. */
function valuesChart (doc: Document, e: Explanation): HTMLElement {
  const svg = s(doc, 'svg', { viewBox: `0 0 ${W} ${H}`, role: 'img', 'aria-label': `${e.measureLabel} up to ${periodLabel(e.at, e.grain)}` });
  const all = [...e.values.map((v) => v.value), e.expected];
  const low = Math.min(...all);
  const high = Math.max(...all);
  const y = (value: number) => PAD + (1 - (value - low) / (high - low || 1)) * (H - 2 * PAD);
  const x = (index: number) => PAD + (index / Math.max(1, e.values.length - 1)) * (W - 2 * PAD);
  svg.append(s(doc, 'polyline', {
    points: e.values.map((v, i) => `${x(i)},${y(v.value)}`).join(' '), fill: 'none', stroke: MUTED, 'stroke-width': 1.5,
  }));
  const last = e.values.length - 1;
  svg.append(s(doc, 'line', {
    x1: x(Math.max(0, last - 1)), x2: x(last), y1: y(e.expected), y2: y(e.expected), stroke: FG, 'stroke-dasharray': '4 3', 'stroke-width': 1.5,
  }));
  if (last >= 1) svg.append(s(doc, 'circle', { cx: x(last - 1), cy: y(e.previous), r: 5, fill: MUTED, stroke: 'var(--anfra-color-bg, #fff)', 'stroke-width': 2 }));
  svg.append(s(doc, 'circle', { cx: x(last), cy: y(e.actual), r: 5, fill: DANGER, stroke: 'var(--anfra-color-bg, #fff)', 'stroke-width': 2 }));
  const one = grainWord(e.grain);
  return h(doc, 'div', { class: 'chart' }, h(doc, 'p', { class: 'chart-title' }, `${e.measureLabel} over time, up to this ${grainWord(e.grain)}`), svg as unknown as Node, legend(doc, [
    ['dot', MUTED, `Previous ${one}`, formatValue(e.previous)],
    ['dash', FG, 'Expected value', formatValue(e.expected)],
    ['dot', DANGER, `This ${one}`, formatValue(e.actual)],
  ]));
}

/** The Expected range step's chart: each bucket's change, this one's in red, the average change, and ± k usual swings around it. */
function changesChart (doc: Document, e: Explanation): HTMLElement {
  const svg = s(doc, 'svg', { viewBox: `0 0 ${W} ${H}`, role: 'img', 'aria-label': `Each ${grainWord(e.grain)}'s change up to ${periodLabel(e.at, e.grain)}` });
  const top = e.averageChange + e.k * e.swing;
  const bottom = e.averageChange - e.k * e.swing;
  const all = [...e.changes.map((c) => c.change), top, bottom, 0];
  const low = Math.min(...all);
  const high = Math.max(...all);
  const y = (value: number) => PAD + (1 - (value - low) / (high - low || 1)) * (H - 2 * PAD);
  const slot = (W - 2 * PAD) / Math.max(1, e.changes.length);
  e.changes.forEach((c, i) => {
    const y0 = y(0);
    const y1 = y(c.change);
    svg.append(s(doc, 'rect', {
      x: PAD + i * slot + slot * 0.2, width: Math.max(1, slot * 0.6), y: Math.min(y0, y1), height: Math.max(1, Math.abs(y1 - y0)), rx: 1,
      fill: i === e.changes.length - 1 ? DANGER : ACCENT, 'fill-opacity': i === e.changes.length - 1 ? 1 : 0.35,
    }));
  });
  const rule = (value: number, dashed: boolean) => s(doc, 'line', {
    x1: PAD, x2: W - PAD, y1: y(value), y2: y(value), stroke: dashed ? MUTED : FG, 'stroke-width': 1, ...(dashed ? { 'stroke-dasharray': '4 3' } : {}),
  });
  svg.append(rule(e.averageChange, false), rule(top, true), rule(bottom, true));
  const one = grainWord(e.grain);
  return h(doc, 'div', { class: 'chart' }, h(doc, 'p', { class: 'chart-title' }, `Each ${grainWord(e.grain)}'s change, up to this ${grainWord(e.grain)}`), svg as unknown as Node, legend(doc, [
    ['', ACCENT, `Each ${one}'s change`],
    ['', DANGER, `This ${one}'s change`],
    ['line', FG, 'Average change'],
    ['dash', MUTED, `± ${e.k} usual swings`],
  ]));
}

/** A step's sum, written out: an operator column (+ − × ÷ =), then the label and the value. */
function calc (doc: Document, rows: [op: string, label: string, value: string, kind?: 'result' | 'strong'][]): HTMLElement {
  return h(doc, 'div', { class: 'calc' }, ...rows.map(([op, label, value, kind]) => h(doc, 'div', { class: `calc-row ${kind ?? ''}`.trim() },
    h(doc, 'span', { class: 'op' }, op), h(doc, 'span', {}, label), h(doc, 'span', {}, value))));
}

/** "How this week was flagged": the three steps, the first selected. */
export function explainView (root: ShadowRoot, e: Explanation): void {
  const doc = root.ownerDocument;
  const one = grainWord(e.grain);
  const many = grainWord(e.grain, 2);
  const m = e.measureLabel.toLowerCase();
  const lower = e.nonNegative ? Math.max(0, e.lower) : e.lower;
  const allowed = e.k * e.swing;
  const nav = h(doc, 'div', { class: 'cd-nav', role: 'tablist', 'aria-orientation': 'vertical' });
  const pane = h(doc, 'div', { class: 'cd-pane' });
  const items: { button: HTMLElement, panel: HTMLElement }[] = [];
  const pick = (index: number) => items.forEach((item, at) => {
    item.button.setAttribute('aria-selected', String(at === index));
    item.panel.dataset.on = String(at === index);
  });
  const step = (title: string, summary: string, ...body: Node[]) => {
    const index = items.length;
    const button = h(doc, 'button', { type: 'button', class: 'cd-item', role: 'tab' },
      h(doc, 'span', { class: 'num' }, String(index + 1)),
      h(doc, 'span', {}, h(doc, 'span', { class: 'cd-item-t' }, title), h(doc, 'span', { class: 'cd-item-v' }, summary)));
    button.addEventListener('click', () => pick(index));
    const panel = h(doc, 'div', { class: 'cd-panel', role: 'tabpanel' }, h(doc, 'h3', {}, title), ...body);
    nav.append(button);
    pane.append(panel);
    items.push({ button, panel });
  };
  step('Expected value', `Where this ${one} should land`,
    h(doc, 'p', {}, `The previous ${one}'s ${m} plus the average ${ADVERB[e.grain]} change`),
    calc(doc, [
      ['', `Previous ${one}'s ${m}`, formatValue(e.previous)],
      [e.averageChange < 0 ? '−' : '+', `Average ${ADVERB[e.grain]} change`, formatValue(Math.abs(e.averageChange))],
      ['=', 'Expected value', formatValue(e.expected), 'result'],
    ]),
    valuesChart(doc, e));
  step('Expected range', `How far ${many} usually move`,
    h(doc, 'p', {}, `The expected value ± ${e.k} usual swings. A usual swing (standard deviation) is how far ${many} usually land from the expected value.`),
    calc(doc, [
      ['', 'Usual swing', `± ${formatValue(e.swing)}`],
      ['×', String(e.k), ''],
      ['=', 'Allowed', `± ${formatValue(allowed)}`, 'result'],
      ['', 'Expected range', `${formatValue(lower)} to ${formatValue(e.upper)}`, 'strong'],
    ]),
    changesChart(doc, e));
  step('Flag', `How far off this ${one} landed`,
    h(doc, 'p', {}, `A usual ${one} is off by about ${formatValue(e.swing)} from expected. This ${one} was `, h(doc, 'b', {}, `${swingMultiple(e.swings)}×`), ' that'),
    calc(doc, [
      ['', 'Actual', formatValue(e.actual)],
      ['−', 'Expected value', formatValue(e.expected)],
      ['=', 'Delta', signed(e.delta), 'result'],
      ['÷', 'Usual swing', formatValue(e.swing)],
      ['=', 'Usual swings off', `${swingMultiple(e.swings)}×`, 'result'],
    ]));
  pick(0);
  root.append(
    h(doc, 'style', {}, STYLESHEET),
    h(doc, 'p', { class: 'sub' }, `${e.measureLabel} · ${periodLabel(e.at, e.grain)}`),
    h(doc, 'div', { class: 'cd' }, nav, pane),
  );
}

export interface QueryData {
  measureLabel: string;
  /** The bucket the panel shows, as the check's rows name it: its row is highlighted. */
  at: string;
  /** What the check's rows hold, by column, and the rows. */
  columns: { name: string, label: string }[];
  rows: unknown[][];
  aql: string;
  sql?: string;
  /** How a bucket is labelled, for the row headers. */
  label: (at: string) => string;
  /** When the check ran, its rows and how long it took: "Ran at 4:48 PM · 104 rows · 0.1 s". */
  ran: string;
}

/** An anfra-design icon (lucide's path data), drawn as the panel draws them. */
function icon (doc: Document, name: 'copy' | 'check', size = 14): SVGElement {
  const svg = s(doc, 'svg', {
    viewBox: '0 0 24 24', width: size, height: size, fill: 'none', stroke: 'currentColor', 'stroke-width': 2, 'stroke-linecap': 'round', 'stroke-linejoin': 'round', 'aria-hidden': 'true',
  });
  svg.append(s(doc, 'path', { d: ICONS[name] }));
  return svg;
}

/** Code with its tokens coloured as the panel's code blocks colour them: text spans, never markup. */
function codeView (doc: Document, code: string, lang: Lang): HTMLElement {
  return h(doc, 'pre', { class: 'code' }, h(doc, 'code', {}, ...tokenize(code, lang).map((token) => (token.kind ? h(doc, 'span', { class: `tok-${token.kind}` }, token.text) : token.text))));
}

/**
 * Copy `text`, from a click. A Data App's frame may not use the Clipboard API (the host's frame
 * has no clipboard-write permission), so it copies as a selection does. Whether it copied.
 */
export function copyText (doc: Document, text: string): boolean {
  const area = doc.createElement('textarea');
  area.value = text;
  area.setAttribute('readonly', '');
  area.style.cssText = 'position: fixed; top: 0; left: 0; opacity: 0; pointer-events: none;';
  const focused = doc.activeElement as HTMLElement | null;
  doc.body.append(area);
  area.select();
  let copied = false;
  try {
    copied = doc.execCommand('copy');
  } catch {
    copied = false;
  }
  area.remove();
  focused?.focus?.();
  return copied;
}

/** "Query & data": the check's rows (this bucket's highlighted, and scrolled to), its AQL and its SQL. */
export function queryView (root: ShadowRoot, data: QueryData): void {
  const doc = root.ownerDocument;
  const body = h(doc, 'div', { class: 'qd-body' });
  const tabs = h(doc, 'div', { class: 'a-tabs', 'data-size': 'sm', role: 'tablist' });
  const table = (): Node => {
    const head = h(doc, 'tr', {}, ...data.columns.map((column) => h(doc, 'th', {}, column.label)));
    const rows = data.rows.map((row) => {
      const on = String(row[0]) === data.at;
      return h(doc, 'tr', on ? { class: 'on' } : {}, ...row.map((cell, at) => h(doc, 'td', {},
        cell === null || cell === undefined ? ''
          : data.columns[at]?.name === 'verdict' ? h(doc, 'span', { class: 'a-badge verdict', 'data-variant': String(cell) === 'unusual' ? 'destructive' : 'secondary', 'data-verdict': String(cell) }, String(cell))
            : at === 0 ? data.label(String(cell)) : typeof cell === 'number' || /^-?\d+(\.\d+)?(e[-+]?\d+)?$/i.test(String(cell)) ? formatValue(Number(cell)) : String(cell))));
    });
    return h(doc, 'table', {}, h(doc, 'thead', {}, head), h(doc, 'tbody', {}, ...rows));
  };
  // Each tab: what it shows, and the code its copy button copies (none for the rows).
  const views: [string, () => Node, string | undefined][] = [
    ['Data', table, undefined],
    ['AQL', () => codeView(doc, data.aql, 'aql'), data.aql],
    ['SQL', () => (data.sql ? codeView(doc, data.sql, 'sql') : h(doc, 'p', { class: 'empty' }, "The server didn't return the SQL for this check")), data.sql],
  ];
  const copy = h(doc, 'button', { type: 'button', class: 'a-button copy', 'data-variant': 'ghost', 'data-size': 'icon-sm' }) as HTMLButtonElement;
  let shown = 0;
  let reset: ReturnType<typeof setTimeout> | undefined;
  const idle = () => {
    const label = `Copy the ${views[shown][0]}`;
    copy.replaceChildren(icon(doc, 'copy'));
    copy.setAttribute('aria-label', label);
    copy.title = label;
  };
  copy.addEventListener('click', () => {
    const code = views[shown][2];
    if (!code || !copyText(doc, code)) return;
    clearTimeout(reset);
    copy.replaceChildren(icon(doc, 'check'));
    copy.setAttribute('aria-label', 'Copied');
    copy.title = 'Copied';
    reset = setTimeout(idle, 1500);
  });
  const show = (index: number) => {
    shown = index;
    [...tabs.children].forEach((tab, at) => tab.setAttribute('aria-selected', String(at === index)));
    copy.hidden = !views[index][2];
    clearTimeout(reset);
    idle();
    body.replaceChildren(views[index][1]());
    // Scroll only the table's own box to the bucket's row: scrollIntoView would move the modal's boxes too.
    const on = body.querySelector<HTMLElement>('tr.on');
    body.scrollTop = on ? Math.max(0, on.offsetTop - body.clientHeight / 2 + on.offsetHeight / 2) : 0;
  };
  views.forEach(([label], index) => {
    const tab = h(doc, 'button', { type: 'button', class: 'a-tab', role: 'tab' }, label);
    tab.addEventListener('click', () => show(index));
    tabs.append(tab);
  });
  root.append(
    h(doc, 'style', {}, STYLESHEET),
    h(doc, 'p', { class: 'sub' }, `${data.measureLabel} · ${data.label(data.at)}`),
    h(doc, 'div', { class: 'qd' }, h(doc, 'div', { class: 'qd-head' }, tabs, copy), body, h(doc, 'p', { class: 'ran' }, data.ran)),
  );
  show(0);
}

/** What the field picker draws: the fields by model, those picked, and where its answer goes. */
export interface FieldPickerInput {
  catalog: FieldGroup[];
  /** The fields picked before, in the order they were ticked. */
  picked: string[];
  /** The picks, in the order they were ticked; null when the reader cancels. */
  done: (fields: string[] | null) => void;
}

/** "Break down by fields": a search, the models as a folded tree with their counts, and Clear, Cancel and Break down. */
export function fieldPicker (root: ShadowRoot, input: FieldPickerInput): void {
  const doc = root.ownerDocument;
  const picked = [...input.picked];
  root.append(h(doc, 'style', {}, STYLESHEET));
  const search = h(doc, 'input', { type: 'search', class: 'a-input', placeholder: 'Search fields', 'aria-label': 'Search fields' }) as HTMLInputElement;
  const list = h(doc, 'div', { class: 'fp-list' });
  const count = h(doc, 'span', { class: 'picked' });
  const clear = h(doc, 'button', { type: 'button', class: 'a-button', 'data-variant': 'ghost' }, 'Clear') as HTMLButtonElement;
  const run = h(doc, 'button', { type: 'button', class: 'a-button', 'data-variant': 'default' }, 'Break down') as HTMLButtonElement;
  const counts: { group: FieldGroup, element: HTMLElement }[] = [];
  const boxes: HTMLInputElement[] = [];

  const refresh = () => {
    count.textContent = `${picked.length} selected`;
    clear.hidden = picked.length === 0;
    run.disabled = picked.length === 0;
    for (const { group, element } of counts) {
      const n = group.fields.filter((field) => picked.includes(field.id)).length;
      element.textContent = n ? String(n) : '';
    }
    for (const box of boxes) box.checked = picked.includes(box.value);
  };

  if (input.catalog.length === 0) {
    list.append(h(doc, 'p', { class: 'empty' }, "This chart's dataset has no text fields to break it down by"));
  }
  for (const [index, group] of input.catalog.entries()) {
    const countElement = h(doc, 'span', { class: 'fp-count' });
    counts.push({ group, element: countElement });
    const details = h(doc, 'details', { class: 'fp-group', 'data-model': group.model },
      h(doc, 'summary', {}, group.label, countElement));
    if (input.catalog.length === 1 || group.fields.some((field) => picked.includes(field.id))) details.setAttribute('open', '');
    for (const field of group.fields) {
      const box = h(doc, 'input', { type: 'checkbox', value: field.id }) as HTMLInputElement;
      if (field.fixed) box.disabled = true;
      box.onchange = () => {
        const at = picked.indexOf(field.id);
        if (box.checked && at < 0) picked.push(field.id);
        if (!box.checked && at >= 0) picked.splice(at, 1);
        refresh();
      };
      boxes.push(box);
      details.append(h(doc, 'label', {
        class: 'fp-field', 'data-field': field.id, 'data-text': `${group.label} ${field.label}`.toLowerCase(), ...(field.fixed ? { 'data-fixed': '', title: field.fixed } : {}),
      }, box, field.label, field.fixed ? h(doc, 'span', { class: 'why' }, field.fixed) : undefined));
    }
    list.append(details);
  }

  // A search shows the fields whose model or name holds it, and opens their models.
  const none = h(doc, 'p', { class: 'fp-none', hidden: '' }, 'No fields match');
  list.append(none);
  search.oninput = () => {
    const term = search.value.trim().toLowerCase();
    let matches = 0;
    for (const details of list.querySelectorAll<HTMLDetailsElement>('details')) {
      let shown = 0;
      for (const label of details.querySelectorAll<HTMLElement>('.fp-field')) {
        const match = !term || (label.dataset.text ?? '').includes(term);
        label.hidden = !match;
        if (match) shown += 1;
      }
      details.hidden = shown === 0;
      matches += shown;
      if (term && shown) details.open = true;
    }
    none.hidden = matches > 0 || input.catalog.length === 0;
  };
  clear.onclick = () => {
    picked.splice(0);
    refresh();
  };
  run.onclick = () => input.done([...picked]);
  const cancel = h(doc, 'button', { type: 'button', class: 'a-button', 'data-variant': 'outline' }, 'Cancel');
  cancel.onclick = () => input.done(null);

  root.append(h(doc, 'div', { class: 'fp' },
    h(doc, 'div', { class: 'fp-search' }, search),
    list,
    h(doc, 'div', { class: 'fp-foot' }, count, clear, h(doc, 'span', { class: 'gap' }), cancel, run)));
  refresh();
}

export default {
  panel: drawPanel, explainView, queryView, fieldPicker,
};
