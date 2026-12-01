/**
 * The Anomalies tab: what detection found on a chart. A header (the measure, the dates checked and
 * the filters applied), the count as the one focal point, and a row per unusual bucket with a gauge
 * of how many usual swings it is from its expected value. Opened at a query by the chart's count (a
 * reveal), it shows that one chart, as the design has it: another chart's count opens another.
 * Opened any other way, it shows the chart checked last. When the reader clears the chart it shows,
 * the panel closes.
 *
 * A row opens its bucket's details: a back link to the list, the bucket with a pager through the
 * list (and ← →), its value against its expected range, and two ways into the numbers: Details (how
 * it was flagged) and Query & data, modals the plugin's frame half opens over the app.
 *
 * Under it, "What's behind the change?": Break down opens a picker of the dataset's fields (the frame
 * half's modal), and each field picked compares the bucket with the one before it, one field per
 * page. The picks are kept by dataset. Each field shows its values in the two buckets; how the change
 * splits across them is the analyze-contribution skill's, not drawn yet.
 */
import type { TabContext } from '../../host/contributions';
import {
  h, drawTab, icon, popover, tip, type Children,
} from '../inspect/view';
import { isActive, queryInputs } from '../inspect/model/inputs';
import { withTokenFallbacks } from '../inspect/components';
import type { Comparison } from './breakdown';
import {
  contributionOf, keyFinding, netChange, shareLabel, type FieldContribution, type NetChange, type ValueChange,
} from './contribution';
import type { Grain } from './detect';
import {
  formatValue, grainWord, periodLabel, statusLabel, swingMultiple, type Findings, type ReportedBucket,
} from './findings';
import {
  findingsKey, loadPicks, savePicks, stateOf, type Breakdown, type Sort,
} from './state';

const STYLES = `
.anomalies { display: grid; gap: 16px; padding-top: 12px; font: var(--anfra-type-body); }
.label-row { display: flex; align-items: center; gap: 8px; }
.label-row .mark { flex: none; width: 16px; height: 16px; }
.panel-label { font: var(--anfra-type-mono-label); letter-spacing: 0.025em; text-transform: uppercase; color: var(--anfra-color-muted); margin: 0; }
.period { display: flex; align-items: center; gap: 4px; margin: 0; font-weight: 500; color: var(--anfra-color-fg); }
.label-row + .period { margin-top: 20px; }
.info { display: inline-flex; padding: 2px; border: 0; background: none; color: var(--anfra-color-muted); border-radius: var(--anfra-radius-md); }
.info:hover { color: var(--anfra-color-fg); }
.headline { margin: 0; font: var(--anfra-type-title); color: var(--anfra-color-fg); }
.line { margin: 4px 0 0; color: var(--anfra-color-muted); }
.counts { display: flex; flex-wrap: wrap; margin: 4px 0 0; padding: 0; list-style: none; font-weight: 500; color: var(--anfra-color-muted); }
.counts li + li { border-left: 1px solid var(--anfra-color-border); margin-left: 12px; padding-left: 12px; }
.notes { display: grid; gap: 4px; }
.notes p { margin: 0; color: var(--anfra-color-muted); }
.list-head { display: flex; align-items: center; gap: 8px; }
.list-head h3 { margin: 0; font: var(--anfra-type-label); }
.list-head .sort { margin-left: auto; }
.rows { display: grid; gap: 8px; margin: 0; padding: 0; list-style: none; }
.bucket { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 6px 12px; padding: 10px 12px; border-radius: var(--anfra-radius-lg); background: var(--subtle); }
.bucket .when { display: flex; align-items: center; gap: 8px; font-weight: 500; }
.bucket .value { text-align: right; font-weight: 600; font-variant-numeric: tabular-nums; }
.bucket .swing { text-align: right; white-space: nowrap; color: var(--anfra-color-muted); font: var(--anfra-type-caption); font-variant-numeric: tabular-nums; }
.gauge { position: relative; align-self: center; height: 12px; }
.gauge .track { position: absolute; left: 0; right: 0; top: 5px; height: 2px; border-radius: var(--anfra-radius-pill); background: color-mix(in srgb, var(--anfra-color-fg) 12%, transparent); }
.gauge .range { position: absolute; top: 4px; height: 4px; border-radius: var(--anfra-radius-pill); background: color-mix(in srgb, var(--anfra-color-fg) 22%, transparent); }
.gauge .expected { position: absolute; top: 1px; width: 1px; height: 10px; background: var(--anfra-color-fg-weak); }
.gauge .actual { position: absolute; top: 2px; width: 8px; height: 8px; margin-left: -4px; border-radius: var(--anfra-radius-pill); background: var(--anfra-color-fg); }
.bucket { cursor: pointer; border: 1px solid transparent; }
.bucket:hover { border-color: var(--anfra-color-border-strong, var(--anfra-color-border)); }
.bucket:focus-visible { outline: 2px solid var(--anfra-color-accent); outline-offset: 1px; }
.back { display: inline-flex; align-items: center; gap: 4px; padding: 0; border: 0; background: none; color: var(--anfra-color-fg-weak); font-weight: 500; }
.back:hover { color: var(--anfra-color-fg); }
.week-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.week { display: flex; align-items: center; gap: 8px; font-weight: 500; }
.week-block { margin-top: 20px; }
.pager { display: inline-flex; align-items: center; gap: 2px; font: var(--anfra-type-caption); color: var(--anfra-color-fg-weak); font-variant-numeric: tabular-nums; }
.pager button { display: inline-grid; place-items: center; width: 24px; height: 24px; padding: 0; border: 0; border-radius: var(--anfra-radius-md); background: none; color: var(--anfra-color-fg-weak); font-size: 16px; }
.pager button:hover:not(:disabled) { background: var(--anfra-color-hover); color: var(--anfra-color-fg); }
.pager button:disabled { color: var(--anfra-color-muted); opacity: 1; cursor: default; }
.pager .count { padding: 0 2px; border-radius: var(--anfra-radius-md); font-weight: 500; }
.hero { margin: 0; font: var(--anfra-type-title); font-variant-numeric: tabular-nums; }
.verdict { margin: 2px 0 0; color: var(--anfra-color-fg); }
.verdict b { font-weight: 500; }
.value-gauge { position: relative; height: 52px; margin: 8px 6px 0; }
.value-gauge .track { position: absolute; left: 0; right: 0; top: 23px; height: 2px; border-radius: var(--anfra-radius-pill); background: color-mix(in srgb, var(--anfra-color-fg) 12%, transparent); }
.value-gauge .range { position: absolute; top: 20px; height: 8px; border-radius: var(--anfra-radius-pill); background: color-mix(in srgb, var(--anfra-color-fg) 18%, transparent); }
.value-gauge .tick { position: absolute; top: 16px; width: 1px; height: 16px; background: var(--anfra-color-fg-weak); }
.value-gauge .dot { position: absolute; top: 18px; width: 12px; height: 12px; margin-left: -6px; border-radius: var(--anfra-radius-pill); background: var(--anfra-color-danger); box-shadow: 0 0 0 2px var(--anfra-color-bg); }
.value-gauge .edge { position: absolute; top: 34px; transform: translateX(-50%); font: var(--anfra-type-caption); color: var(--anfra-color-muted); font-variant-numeric: tabular-nums; white-space: nowrap; }
.value-gauge .mid { position: absolute; top: 0; transform: translateX(-50%); font: var(--anfra-type-caption); color: var(--anfra-color-muted); white-space: nowrap; }
.finding-card { display: grid; gap: 0; padding: 16px; border-radius: var(--anfra-radius-xl); background: var(--subtle); }
.bucket-actions { display: flex; gap: 16px; margin-top: 24px; }
.bucket-actions .a-button[data-variant] { padding-left: 0; padding-right: 0; color: var(--anfra-color-fg); }
.bucket-actions .a-button[data-variant]:hover { background: none; color: var(--anfra-color-fg); }
.rebound-tag { color: var(--anfra-color-muted); font: var(--anfra-type-caption); }
.list-head { margin-top: 24px; }
.pager .tip-wrap { display: inline-flex; }
.behind { display: grid; gap: 8px; margin-top: 16px; }
.behind > summary { display: flex; align-items: center; gap: 6px; list-style: none; cursor: pointer; font: var(--anfra-type-label); }
.behind > summary::-webkit-details-marker { display: none; }
.behind > summary::after { content: '›'; color: var(--anfra-color-muted); transition: transform 0.1s; }
.behind[open] > summary::after { transform: rotate(90deg); }
.behind > .behind-body { display: grid; gap: 8px; margin-top: 8px; }
.bar-tip caption { padding-bottom: 4px; text-align: left; font-weight: 600; }
.bar-tip tr.rule th, .bar-tip tr.rule td { padding-top: 4px; border-top: 1px solid var(--anfra-color-border); }
.behind .prompt { margin: 0; color: var(--anfra-color-muted); }
.behind .start { justify-self: start; }
.field-head { display: flex; align-items: center; gap: 8px; }
.field-head .name { font-weight: 600; }
.field-head .change { margin-left: auto; }
.finding { display: grid; gap: 2px; padding: 2px 0 2px 12px; border-left: 2px solid var(--anfra-color-accent); }
.finding p { margin: 0; }
.finding .change { font-weight: 600; font-variant-numeric: tabular-nums; }
.finding .sentence { color: var(--anfra-color-fg); }
.finding .key { margin-top: 6px; font-weight: 600; }
.finding .key b { font-weight: 600; }
.field-notes { display: grid; gap: 4px; margin: 0; padding-left: 16px; color: var(--anfra-color-fg-weak); }
.value-changes { display: grid; gap: 2px; margin: 0; padding: 0; list-style: none; }
.bar-row { display: grid; grid-template-columns: minmax(0, 2fr) minmax(0, 3fr) auto; align-items: center; gap: 8px; padding: 4px 6px; border-radius: var(--anfra-radius-md); }
.bar-row:hover, .bar-row:focus-visible { background: var(--anfra-color-hover); outline: none; }
.bar-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.bar-track { position: relative; height: 12px; }
.bar-track::before { content: ''; position: absolute; left: 50%; top: -2px; bottom: -2px; width: 1px; background: var(--anfra-color-border); }
.change-bar { position: absolute; top: 2px; height: 8px; min-width: 1px; border-radius: var(--anfra-radius-pill); background: var(--anfra-color-fg-weak); }
.bar-row[data-impact="offset"] .change-bar { background: color-mix(in srgb, var(--anfra-color-fg) 28%, transparent); }
.bar-delta { min-width: 64px; text-align: right; font-variant-numeric: tabular-nums; color: var(--anfra-color-fg-weak); }
.bar-tip { border-collapse: collapse; font-variant-numeric: tabular-nums; }
.bar-tip th { padding: 1px 12px 1px 0; text-align: left; font-weight: 400; color: var(--anfra-color-muted); }
.bar-tip td { padding: 1px 0; text-align: right; }
.show-all { justify-self: start; }
.method { display: grid; gap: 8px; max-width: 320px; }
.method p, .method ul { margin: 0; }
.method ul { padding-left: 16px; display: grid; gap: 4px; }
.method h4 { margin: 0; font: var(--anfra-type-caption); font-weight: 500; }
.filters { display: grid; gap: 4px; max-width: 280px; }
.filters ul { margin: 0; padding-left: 16px; }
`;

const DATE_RANGE_SEPARATOR = ' – ';

/** How far the gauges reach, in usual swings either side of the expected value: one scale for every row. */
export function gaugeReach (findings: Pick<Findings, 'k' | 'unusual'>): number {
  // At least twice the range's half-width, so the range never fills more than half the gauge.
  const furthest = Math.max(0, ...findings.unusual.map((bucket) => Math.abs(bucket.z)));
  return Math.max(2 * findings.k, Math.ceil(furthest + 0.5));
}

/** Where `swings` sits on a gauge reaching `reach` either side, as a percentage of its width. */
const at = (swings: number, reach: number) => `${(((swings + reach) / (2 * reach)) * 100).toFixed(2)}%`;

/** A row's gauge: the expected range (k swings either side), the expected value, and the bucket's value, in usual swings. */
function gauge (doc: Document, findings: Findings, bucket: ReportedBucket, reach: number): HTMLElement {
  const lower = findings.nonNegative ? Math.max(0, bucket.lower) : bucket.lower;
  const range = `${formatValue(lower)} to ${formatValue(bucket.upper)}`;
  const side = bucket.z > 0 ? 'above' : 'below';
  return tip(h(doc, 'div', {
    class: 'gauge',
    role: 'img',
    'aria-label': `${swingMultiple(bucket.z)} times the usual swing ${side} the expected value, outside the expected range of ${range}`,
  },
  h(doc, 'span', { class: 'track' }),
  h(doc, 'span', { class: 'range', style: `left: ${at(-findings.k, reach)}; right: calc(100% - ${at(findings.k, reach)})` }),
  h(doc, 'span', { class: 'expected', style: `left: ${at(0, reach)}` }),
  h(doc, 'span', { class: 'actual', style: `left: ${at(bucket.z, reach)}` })),
  () => [`Expected range ${range}, around ${formatValue(bucket.expected)}`]);
}

function row (doc: Document, findings: Findings, bucket: ReportedBucket, reach: number, open: (at: string) => void): HTMLElement {
  const arrow = bucket.z > 0 ? '↑' : '↓';
  return h(doc, 'li', {
    class: 'bucket',
    'data-key': `bucket:${bucket.at}`,
    role: 'button',
    tabindex: 0,
    'aria-label': `${periodLabel(bucket.at, findings.grain)}: ${formatValue(bucket.actual)}, ${swingMultiple(bucket.z)} times the usual swing ${bucket.z > 0 ? 'above' : 'below'}. Show details`,
    onclick: (event: Event) => {
      if (!(event.target as Element).closest('.rebound-tag')) open(bucket.at);
    },
    onkeydown: (event: Event) => {
      const { key } = event as KeyboardEvent;
      if (key !== 'Enter' && key !== ' ') return;
      event.preventDefault();
      open(bucket.at);
    },
  },
    h(doc, 'div', { class: 'when' },
      periodLabel(bucket.at, findings.grain),
      bucket.rebound && tip(h(doc, 'span', { class: 'rebound-tag', tabindex: 0 }, 'Rebound'),
        () => [`A swing back after the unusual ${grainWord(findings.grain)} before it. The method measures change, so the return looks like a jump too.`])),
    h(doc, 'div', { class: 'value' }, formatValue(bucket.actual)),
    gauge(doc, findings, bucket, reach),
    h(doc, 'div', { class: 'swing' }, `${arrow} ${swingMultiple(bucket.z)}× usual swing`));
}

/** How the method works, and its limits: the general ones, and those this chart's findings raise. */
function method (doc: Document, findings: Findings): Children {
  const one = grainWord(findings.grain);
  const many = grainWord(findings.grain, 2);
  const label = (at: string) => periodLabel(at, findings.grain);
  return h(doc, 'div', { class: 'method' },
    h(doc, 'h4', {}, 'Method'),
    h(doc, 'p', {}, `Each ${one} is compared with the ${one} before it. Its expected value is the previous value plus the average change so far. Its expected range spans ${findings.k} times the usual swing either side. A ${one} outside its range is unusual.`),
    h(doc, 'h4', {}, 'Limits'),
    h(doc, 'ul', {},
      h(doc, 'li', {}, `The baseline reaches back to the first ${one} of the series. The chart's date range sets only which ${many} are shown.`),
      h(doc, 'li', {}, `The first 3 ${many} of the series have no range, because there is too little history before them`),
      findings.widenedBy && h(doc, 'li', {}, `The flag in ${label(findings.widenedBy)} widened the expected range for every ${one} after it, so milder changes later may not be flagged`),
      findings.seasonal
        ? h(doc, 'li', {}, `Flags fall in ${findings.seasonal} of different years. There is no seasonal term, so this may be a yearly pattern rather than a surprise.`)
        : h(doc, 'li', {}, 'There is no seasonal term, so a peak that repeats every year can be flagged'),
      h(doc, 'li', {}, 'It finds which values are unusual, not why')));
}

/**
 * The filters the check ran with, from the panel's snapshot: the chart's controls and cross-filters
 * with a value. A control that transforms the query instead (a date drill to week or month, a
 * period comparison) narrows nothing, so it isn't one. Nor is a control on the series' dates: it
 * sets the chart's window, not the check, whose baseline reaches back to the start of the series.
 */
export function filtersOf (context: Pick<TabContext, 'panel'>, findings: Pick<Findings, 'app' | 'query' | 'timeField'>): string[] {
  const app = context.panel.snapshot?.apps[findings.app];
  if (!app || !Object.hasOwn(app.queries, findings.query)) return [];
  const transforms = (control: string) => app.controls[control]?.appliedCondition?.operator.startsWith('transform_') ?? false;
  return queryInputs(app, findings.query)
    .filter((input) => input.kind !== 'declared' && isActive(input))
    .filter((input) => input.kind !== 'control' || !transforms(input.source))
    .filter((input) => findings.timeField === undefined || input.field !== findings.timeField)
    .map((input) => `${input.source} ${input.value}`);
}

function filtersTip (doc: Document, filters: readonly string[]): Children {
  return h(doc, 'div', { class: 'filters' },
    filters.length
      ? [h(doc, 'span', {}, 'Filters applied'), h(doc, 'ul', {}, filters.map((filter) => h(doc, 'li', {}, filter)))]
      : h(doc, 'span', {}, 'Filters applied: all'));
}

/** What isn't judged, said under the summary: an unfinished last bucket, and buckets with no data. */
function notes (doc: Document, findings: Findings): Children {
  const many = grainWord(findings.grain, 2);
  const lines: string[] = [];
  if (findings.assessedFrom) {
    lines.push(`Checked ${findings.measureLabel} from ${periodLabel(findings.assessedFrom, findings.grain)} onward. The ${many} before it had too little history behind them.`);
  }
  if (findings.inProgress) lines.push(`${periodLabel(findings.inProgress, findings.grain)} isn't over yet, so it's left out`);
  if (findings.missing === 1 && findings.firstMissing) {
    lines.push(`${periodLabel(findings.firstMissing, findings.grain)} has no data, so the change across it counts as one step`);
  } else if (findings.missing > 1 && findings.firstMissing) {
    lines.push(`${findings.missing} ${many} have no data, the first in ${periodLabel(findings.firstMissing, findings.grain)}. The change across each gap counts as one step.`);
  }
  return lines.length > 0 && h(doc, 'div', { class: 'notes' }, lines.map((line) => h(doc, 'p', {}, line)));
}

/** Under the headline: why nothing was judged, that nothing was unusual, or the counts by kind. */
function summaryLine (doc: Document, findings: Findings): Children {
  const one = grainWord(findings.grain);
  const many = grainWord(findings.grain, 2);
  if (findings.unjudged === 'history') {
    return h(doc, 'p', { class: 'line' }, `Detection needs at least 4 ${many} in a row, and the chart has ${findings.assessed + findings.notAssessed}. Widen its date range to check it.`);
  }
  if (findings.unjudged === 'flat') {
    const value = findings.flatValue !== undefined ? ` at ${formatValue(findings.flatValue)}` : '';
    return h(doc, 'p', { class: 'line' }, `${findings.measureLabel} stayed${value} every ${one}, so there is no usual swing to compare with`);
  }
  if (findings.unusual.length === 0) return h(doc, 'p', { class: 'line' }, `Every ${one} moved in line with the trend`);
  const { unusual } = findings;
  const above = unusual.filter((bucket) => !bucket.rebound && bucket.z > 0).length;
  const below = unusual.filter((bucket) => !bucket.rebound && bucket.z < 0).length;
  const rebounds = unusual.filter((bucket) => bucket.rebound).length;
  return h(doc, 'ul', { class: 'counts' },
    h(doc, 'li', {}, `${above} above range`),
    h(doc, 'li', {}, `${below} below range`),
    rebounds > 0 && h(doc, 'li', {}, `${rebounds} ${rebounds === 1 ? 'rebound' : 'rebounds'}`));
}

/** The unusual buckets in the list's order: by date, or the most unusual first. The pager walks the same order. */
const ordered = (findings: Findings, sort: Sort) => (sort === 'size' ? [...findings.unusual].sort((a, b) => Math.abs(b.z) - Math.abs(a.z)) : findings.unusual);

/** The chart's header: its measure and the dates checked, with the filters applied behind an (i). */
function header (doc: Document, context: TabContext, findings: Findings): HTMLElement {
  const range = `${periodLabel(findings.from, findings.grain)}${DATE_RANGE_SEPARATOR}${periodLabel(findings.to, findings.grain)}`;
  return h(doc, 'p', { class: 'period' }, `${findings.measureLabel}: ${range}`, filtersButton(doc, filtersOf(context, findings)));
}

const SVG_NS = 'http://www.w3.org/2000/svg';

/**
 * The feature's mark, beside the panel's label: a 3 by 3 grid of buckets, three of them flagged in
 * the accent. The same grid as the Detect anomalies button apps draw.
 */
function mark (doc: Document): SVGSVGElement {
  const svg = doc.createElementNS(SVG_NS, 'svg');
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('class', 'mark');
  svg.setAttribute('aria-hidden', 'true');
  for (let cell = 0; cell < 9; cell += 1) {
    const lit = cell === 1 || cell === 5 || cell === 6;
    const rect = doc.createElementNS(SVG_NS, 'rect');
    for (const [name, value] of Object.entries({
      x: 1.75 + (cell % 3) * 7.5, y: 1.75 + Math.floor(cell / 3) * 7.5, width: 5.5, height: 5.5, rx: 1,
    })) rect.setAttribute(name, String(value));
    rect.setAttribute('style', lit ? 'fill: var(--anfra-color-accent); fill-opacity: 0.6' : 'fill: var(--anfra-color-muted); fill-opacity: 0.2');
    svg.append(rect);
  }
  return svg;
}

/** A bucket as its own line names it: "Week of 7 Sep 2026", or the period for other grains. */
const bucketName = (at: string, grain: Grain | undefined) => (grain === 'week' ? `Week of ${periodLabel(at, grain)}` : periodLabel(at, grain));

const filtersButton = (doc: Document, filters: readonly string[]) => popover(doc, icon(doc, 'info', 14), () => filtersTip(doc, filters), { class: 'info pop-trigger', 'aria-label': 'Filters applied' });

function listView (doc: Document, context: TabContext, findings: Findings, sort: Sort, onSort: (sort: Sort) => void, open: (at: string) => void, badge: Children): Children {
  const many = grainWord(findings.grain, 2);
  const { unusual } = findings;
  const sorted = ordered(findings, sort);
  const reach = gaugeReach(findings);
  return [
    header(doc, context, findings),
    h(doc, 'div', {},
      h(doc, 'p', { class: 'headline' }, statusLabel(unusual.length, findings.grain, findings.unjudged)),
      summaryLine(doc, findings)),
    notes(doc, findings),
    unusual.length > 0 && h(doc, 'div', { class: 'list-head' },
      h(doc, 'h3', {}, `All unusual ${many}`),
      badge,
      unusual.length > 1 && h(doc, 'button', {
        type: 'button',
        class: 'a-button sort',
        'data-variant': 'ghost',
        'data-size': 'xs',
        'data-key': 'sort',
        'data-tip': sort === 'date' ? 'Sort by most unusual' : 'Sort by date',
        onclick: () => onSort(sort === 'date' ? 'size' : 'date'),
      }, sort === 'date' ? 'By date' : 'By most unusual')),
    unusual.length > 0 && h(doc, 'ol', { class: 'rows' }, sorted.map((bucket) => row(doc, findings, bucket, reach, open))),
  ];
}

/** Where `value` sits on a gauge from `from` to `to`, as a percentage of its width. */
const along = (value: number, from: number, to: number) => (((value - from) / (to - from || 1)) * 100);

/**
 * A bucket's value against its expected range, in the measure's own values: the range as a band
 * with its edges named, the expected value as a tick, the value as a dot.
 */
function valueGauge (doc: Document, findings: Findings, bucket: ReportedBucket): HTMLElement {
  const lower = findings.nonNegative ? Math.max(0, bucket.lower) : bucket.lower;
  const low = Math.min(lower, bucket.actual);
  const high = Math.max(bucket.upper, bucket.actual);
  const pad = (high - low) * 0.16 || Math.abs(high) * 0.1 || 1;
  const [from, to] = [low - pad, high + pad];
  const left = along(lower, from, to);
  const right = along(bucket.upper, from, to);
  const side = bucket.actual < lower ? 'below' : 'above';
  return h(doc, 'div', {
    class: 'value-gauge',
    role: 'img',
    'aria-label': `${formatValue(bucket.actual)} is ${side} the expected range of ${formatValue(lower)} to ${formatValue(bucket.upper)}`,
  },
  right - left > 24 && h(doc, 'span', { class: 'mid', style: `left: ${(left + right) / 2}%` }, `Expected ${formatValue(bucket.expected)}`),
  h(doc, 'span', { class: 'track' }),
  h(doc, 'span', { class: 'range', style: `left: ${left}%; width: ${right - left}%` }),
  h(doc, 'span', { class: 'tick', style: `left: ${along(bucket.expected, from, to)}%` }),
  h(doc, 'span', { class: 'dot', style: `left: ${along(bucket.actual, from, to)}%` }),
  h(doc, 'span', { class: 'edge', style: `left: ${left}%` }, formatValue(lower)),
  h(doc, 'span', { class: 'edge', style: `left: ${right}%` }, formatValue(bucket.upper)));
}

interface BehindNav {
  breakDown: () => void;
  page: (delta: number) => void;
  /** Show every value of the field, or only the first again. */
  showAll: (field: string, all: boolean) => void;
  /** The section folded open or shut. */
  open: boolean;
  fold: (open: boolean) => void;
}

/** The most values a field's breakdown lists before Show all. */
const FIRST_VALUES = 4;

const OVER: Record<Grain, string> = {
  day: 'day over day', week: 'week over week', month: 'month over month', quarter: 'quarter over quarter', year: 'year over year',
};

const signed = (value: number) => `${value < 0 ? '−' : '+'}${formatValue(Math.abs(value))}`;
const valueName = (value: ValueChange) => value.value ?? 'No value';

/** A share of the net change as words: "85% of the increase", or "2.3× the net increase". */
function shareWords (share: number, change: string): string {
  const label = shareLabel(share);
  return 'times' in label ? `${label.times} the net ${change}` : `${label.percent} of the ${change}`;
}

/** A value's share in its numbers: "85%", "−12%" for an offset, "2.3×" past 100%. */
function shareCell (share: number): string {
  if (share === 0) return 'None';
  const label = shareLabel(share);
  return `${share < 0 ? '−' : ''}${'times' in label ? label.times : label.percent}`;
}

/** Names, at most three, then how many more: "A, B and 2 more". */
function names (values: readonly ValueChange[]): string {
  const shown = values.slice(0, 3).map(valueName);
  const rest = values.length - shown.length;
  if (rest > 0) return `${shown.join(', ')} and ${rest} more`;
  return shown.length > 1 ? `${shown.slice(0, -1).join(', ')} and ${shown.at(-1)}` : shown[0] ?? '';
}

/** The field's results the panel has, worked out against the net change: those compared so far. */
export function contributionsOf (breakdown: Breakdown | undefined, net: NetChange): FieldContribution[] {
  if (!breakdown) return [];
  return breakdown.fields.flatMap((field) => {
    const result = breakdown.results.get(field);
    if (result?.status !== 'ready' || result.comparison.fixed) return [];
    const contribution = contributionOf(result.comparison, net);
    return contribution ? [contribution] : [];
  });
}

/** One field's values as bars of their change, from a middle line, each with its numbers on hover. */
function valueBars (doc: Document, findings: Findings, contribution: FieldContribution, comparison: { previousAt: string, at: string }, all: boolean, change: string): HTMLElement {
  const values = all ? contribution.values : contribution.values.slice(0, FIRST_VALUES);
  const reach = Math.max(...contribution.values.map((value) => Math.abs(value.delta)), 1);
  const cell = (value: number | null) => (value === null ? 'No rows' : formatValue(value));
  return h(doc, 'ol', { class: 'value-changes' }, values.map((value) => {
    const width = (Math.abs(value.delta) / reach) * 50;
    const item = h(doc, 'li', { class: 'bar-row', 'data-impact': value.impact, tabindex: 0 },
      h(doc, 'span', { class: 'bar-name' }, valueName(value)),
      h(doc, 'span', { class: 'bar-track' },
        h(doc, 'span', { class: 'change-bar', style: `${value.delta < 0 ? 'right: 50%' : 'left: 50%'}; width: ${width}%` })),
      h(doc, 'span', { class: 'bar-delta' }, signed(value.delta)));
    return tip(item, () => h(doc, 'table', { class: 'bar-tip' }, h(doc, 'caption', {}, valueName(value)), h(doc, 'tbody', {},
      h(doc, 'tr', {}, h(doc, 'th', {}, periodLabel(comparison.previousAt, findings.grain)), h(doc, 'td', {}, cell(value.previous))),
      h(doc, 'tr', {}, h(doc, 'th', {}, periodLabel(comparison.at, findings.grain)), h(doc, 'td', {}, cell(value.current))),
      h(doc, 'tr', { class: 'rule' }, h(doc, 'th', {}, 'Change'), h(doc, 'td', {}, signed(value.delta))),
      h(doc, 'tr', {}, h(doc, 'th', {}, `Share of the ${change}`), h(doc, 'td', {}, shareCell(value.share))))));
  }));
}

/** The skill's notes on a field, each when it applies: offsets, new or gone values, and a net change smaller than one value's. */
function fieldNotes (doc: Document, findings: Findings, contribution: FieldContribution, comparison: { previousAt: string, at: string }, change: string): HTMLElement | undefined {
  const { values } = contribution;
  const drivers = values.filter((value) => value.impact === 'driver');
  const offsets = values.filter((value) => value.impact === 'offset');
  const notes: string[] = [];
  if (offsets.length) notes.push(`${names(offsets)} moved the other way, offsetting part of the ${change}`);
  for (const value of values.filter((v) => v.isNew)) notes.push(`${valueName(value)} has rows in ${periodLabel(comparison.at, findings.grain)} only: it's new, not a change in rate`);
  for (const value of values.filter((v) => v.gone)) notes.push(`${valueName(value)} has rows in ${periodLabel(comparison.previousAt, findings.grain)} only: it left the data`);
  const top = contribution.top;
  if (top && Math.abs(top.share) > 100) {
    notes.push(`${valueName(top)} moved ${shareWords(top.share, change)}. The net change is small because some values' drops and rises offset each other, not because things were stable`);
  }
  return notes.length > 0 ? h(doc, 'ul', { class: 'field-notes' }, notes.map((note) => h(doc, 'li', {}, note))) : undefined;
}

/**
 * "What's behind the change?": the change from the bucket before as a ruled block; before a run,
 * what Break down does; after, the field driving the most of it joins the block, and each field
 * picked gets a page: its values as bars of their change, ranked as the analyze-contribution skill
 * ranks them, with the skill's notes.
 */
function behindView (doc: Document, findings: Findings, bucket: ReportedBucket, breakdown: Breakdown | undefined, expanded: ReadonlySet<string>, nav: BehindNav): HTMLElement {
  const one = grainWord(findings.grain);
  const details = h(doc, 'details', {
    class: 'behind', 'data-key': 'behind', ...(nav.open ? { open: '' } : {}),
  }, h(doc, 'summary', { onclick: (event: Event) => { event.preventDefault(); nav.fold(!nav.open); } }, 'What\'s behind the change?'));
  const section = h(doc, 'div', { class: 'behind-body' });
  details.append(section);
  if (bucket.previousAt === undefined) {
    section.append(h(doc, 'p', { class: 'prompt' }, `This is the series' first ${one}, so there's no ${one} before it to compare with`));
    return details;
  }
  const net = netChange(bucket.previous, bucket.actual);
  const name = (at: string) => (findings.grain === 'week' ? `the week of ${periodLabel(at, findings.grain)}` : periodLabel(at, findings.grain));
  const before = name(bucket.previousAt);
  const now = name(bucket.at);
  if (net.delta === 0) {
    section.append(h(doc, 'p', { class: 'prompt' }, `${findings.measureLabel} did not change between ${before} and ${now}, so there is nothing to break down`));
    return details;
  }
  const rising = net.delta > 0;
  const change = rising ? 'increase' : 'drop';
  const over = findings.grain ? OVER[findings.grain] : `from the ${one} before`;
  const key = keyFinding(contributionsOf(breakdown, net));
  section.append(h(doc, 'div', { class: 'finding' },
    h(doc, 'p', { class: 'change' }, `${rising ? '↑' : '↓'} ${net.previous === 0 ? formatValue(Math.abs(net.delta)) : `${net.percent.toLocaleString('en-US', { minimumFractionDigits: 1, maximumFractionDigits: 1 })}%`} ${over}`),
    h(doc, 'p', { class: 'sentence' }, `${findings.measureLabel} ${rising ? 'increased' : 'dropped'} from ${formatValue(net.previous)} to ${formatValue(net.current)} between ${before} and ${now}`),
    key?.top && h(doc, 'p', { class: 'key' }, h(doc, 'b', {}, valueName(key.top)), ` ${'times' in shareLabel(key.top.share) ? 'moved' : 'accounts for'} ${shareWords(key.top.share, change)}`)));
  if (!breakdown) {
    section.append(
      h(doc, 'p', { class: 'prompt' }, `Break down by fields to see what drove it, against the previous ${one}`),
      h(doc, 'button', {
        type: 'button', class: 'a-button start', 'data-variant': 'outline', 'data-size': 'sm', 'data-key': 'break-down', onclick: nav.breakDown,
      }, 'Break down'),
    );
    return details;
  }
  const { fields, page } = breakdown;
  const field = fields[page];
  const result = breakdown.results.get(field);
  const pager = (delta: number, label: string, glyph: string) => h(doc, 'button', {
    type: 'button', 'aria-label': label, 'data-tip': label, 'data-key': `field:${delta}`, disabled: page + delta < 0 || page + delta >= fields.length, onclick: () => nav.page(delta),
  }, glyph);
  const fieldName = result?.status === 'ready' ? result.comparison.label : field.slice(field.indexOf('.') + 1);
  const approximate = result?.status === 'ready' && !result.comparison.fixed && contributionOf(result.comparison, net)?.additive === false;
  section.append(h(doc, 'div', { class: 'field-head' },
    h(doc, 'span', { class: 'name' }, `By ${fieldName}`),
    approximate && tip(h(doc, 'span', { class: 'info', tabindex: 0, 'aria-label': 'Shares are approximate' }, icon(doc, 'info', 14)),
      () => [`${findings.measureLabel} isn't a sum, so its values by ${fieldName} add up to its total only approximately, and so do their shares`]),
    fields.length > 1 && h(doc, 'div', { class: 'pager' },
      pager(-1, 'Previous field', '‹'),
      h(doc, 'span', { class: 'count', 'aria-label': `${page + 1} of ${fields.length}` }, `${page + 1}/${fields.length}`),
      pager(1, 'Next field', '›')),
    h(doc, 'button', {
      type: 'button', class: 'a-button change', 'data-variant': 'ghost', 'data-size': 'xs', 'data-key': 'change-fields', 'data-tip': 'Pick other fields to break down by', onclick: nav.breakDown,
    }, 'Change fields')));
  if (!result || result.status === 'loading') {
    section.append(h(doc, 'p', { class: 'prompt' }, 'Comparing…'));
    return details;
  }
  if (result.status === 'failed') {
    section.append(h(doc, 'p', { class: 'prompt' }, result.message));
    return details;
  }
  const { comparison } = result;
  if (comparison.fixed) {
    section.append(h(doc, 'p', { class: 'prompt' }, `${comparison.fixed}, so there's no split by ${comparison.label}`));
    return details;
  }
  const contribution = contributionOf(comparison, net);
  if (!contribution || contribution.values.length === 0) {
    section.append(h(doc, 'p', { class: 'prompt' }, `${findings.measureLabel} has no rows for this ${one} or the one before`));
    return details;
  }
  section.append(valueBars(doc, findings, contribution, comparison, expanded.has(field), change));
  if (contribution.values.length > FIRST_VALUES) {
    const all = expanded.has(field);
    section.append(h(doc, 'button', {
      type: 'button', class: 'a-button show-all', 'data-variant': 'link', 'data-size': 'sm', 'data-key': 'show-all', onclick: () => nav.showAll(field, !all),
    }, all ? `Show top ${FIRST_VALUES}` : `Show all ${contribution.values.length}`));
  }
  const notesList = fieldNotes(doc, findings, contribution, comparison, change);
  if (notesList) section.append(notesList);
  return details;
}

interface BucketNav {
  back: () => void;
  step: (delta: number) => void;
  explain: () => void;
  queryData: () => void;
  behind: HTMLElement;
}

/** One unusual bucket: back to the list, the bucket and its pager, its value against its range, and the ways into the numbers. */
function bucketView (doc: Document, context: TabContext, findings: Findings, bucket: ReportedBucket, sort: Sort, nav: BucketNav): Children {
  const one = grainWord(findings.grain);
  const many = grainWord(findings.grain, 2);
  const list = ordered(findings, sort);
  const position = list.findIndex((b) => b.at === bucket.at);
  const lower = findings.nonNegative ? Math.max(0, bucket.lower) : bucket.lower;
  const below = bucket.actual < lower;
  const gap = below ? lower - bucket.actual : bucket.actual - bucket.upper;
  // The tooltip sits on a wrapper, so a disabled arrow still shows it.
  const pagerButton = (delta: number, label: string, glyph: string) => h(doc, 'span', { class: 'tip-wrap', 'data-tip': label }, h(doc, 'button', {
    type: 'button',
    'aria-label': label,
    'data-key': `pager:${delta}`,
    disabled: position + delta < 0 || position + delta >= list.length,
    onclick: () => nav.step(delta),
  }, glyph));
  return [
    h(doc, 'button', { type: 'button', class: 'back', 'data-key': 'back', onclick: nav.back }, `‹ All unusual ${many}`),
    h(doc, 'div', { class: 'week-block' },
      h(doc, 'div', { class: 'week-row' },
        h(doc, 'div', { class: 'week' },
          bucketName(bucket.at, findings.grain),
          bucket.rebound && tip(h(doc, 'span', { class: 'a-badge', 'data-variant': 'secondary', tabindex: 0 }, 'Rebound'),
            () => [`${findings.measureLabel} swung back after the unusual ${one} before it. The method measures the change from one ${one} to the next, so the return counts as a jump too.`]),
          filtersButton(doc, filtersOf(context, findings))),
        h(doc, 'div', { class: 'pager' },
          pagerButton(-1, `Previous unusual ${one}`, '‹'),
          h(doc, 'span', {
            class: 'count',
            tabindex: 0,
            'aria-label': `${position + 1} of ${list.length}`,
            'data-tip': list.length === 1 ? `No other unusual ${many} in this range` : `${list.length} unusual ${many} in this range`,
          }, `${position + 1}/${list.length}`),
          pagerButton(1, `Next unusual ${one}`, '›')))),
    h(doc, 'div', { class: 'finding-card' },
      h(doc, 'p', { class: 'hero' }, formatValue(bucket.actual)),
      h(doc, 'p', { class: 'verdict' }, `${below ? '↓' : '↑'} `, h(doc, 'b', {}, formatValue(gap)), ` ${below ? 'below' : 'above'} the expected range`),
      valueGauge(doc, findings, bucket),
      h(doc, 'div', { class: 'bucket-actions' },
      h(doc, 'button', {
        type: 'button', class: 'a-button', 'data-variant': 'ghost', 'data-size': 'sm', 'data-key': 'explain', 'data-tip': 'See the calculation behind this flag', onclick: nav.explain,
      }, icon(doc, 'info', 14), 'Details'),
      h(doc, 'button', {
        type: 'button', class: 'a-button', 'data-variant': 'ghost', 'data-size': 'sm', 'data-key': 'query', 'data-tip': 'See the query and data behind this value', onclick: nav.queryData,
      }, icon(doc, 'code', 14), 'Query & data'))),
    nav.behind,
  ];
}

export default function anomaliesTab (root: ShadowRoot, context: TabContext): () => void {
  const doc = context.document;
  const state = stateOf(context.mount);
  root.append(h(doc, 'style', {}, withTokenFallbacks(STYLES)));
  /** The chart the tab shows now, by key: clearing it closes the panel. */
  let displayed: string | undefined;

  const methodBadge = (findings: Findings | undefined) => findings && popover(doc, 'Method & limits', () => method(doc, findings), {
    class: 'a-badge pop-trigger', 'data-variant': 'secondary', 'aria-label': 'Method and limits',
  });

  let current: { findings: Findings, bucket: ReportedBucket } | undefined;

  /** Open a bucket's details, and bring its chart into view beside the panel. */
  const open = (at: string) => {
    state.selected = at;
    const shown = displayed ? state.findings.get(displayed) : undefined;
    if (shown) context.panel.locate({ app: shown.app, kind: 'query', name: shown.query });
    state.changed();
  };
  const back = () => {
    state.selected = undefined;
    state.changed();
  };
  const step = (delta: number) => {
    if (!current) return;
    const list = ordered(current.findings, state.sort);
    const next = list[list.findIndex((b) => b.at === current!.bucket.at) + delta];
    if (next) open(next.at);
  };
  const win = context.document.defaultView;
  const warn = (what: string, err: unknown) => win?.console.warn(`anfra: anomalies: ${what} failed:`, err);
  /** The fields whose comparison lists every value. */
  const expanded = new Set<string>();
  /** "What's behind the change?" is folded open until the reader folds it. */
  let behindOpen = true;

  /** Compare the bucket with the one before it by each field, one query each. */
  const run = (findings: Findings, at: string, fields: string[]) => {
    const key = findingsKey(findings.app, findings.query);
    state.breakdowns.get(key)?.controller.abort();
    const controller = new AbortController();
    const breakdown: Breakdown = {
      findings, at, fields, page: 0, results: new Map(fields.map((field) => [field, { status: 'loading' }])), controller,
    };
    state.breakdowns.set(key, breakdown);
    expanded.clear();
    state.changed();
    for (const field of fields) {
      context.call<Comparison>('anomalies.compare', {
        app: findings.app, query: findings.query, at, field,
      }, { signal: controller.signal }).then(
        (comparison) => { breakdown.results.set(field, { status: 'ready', comparison }); },
        (err: unknown) => {
          const message = err instanceof Error && err.message ? err.message : 'The comparison failed.';
          breakdown.results.set(field, { status: 'failed', message: `Couldn't compare by this field. ${message}` });
        },
      ).finally(() => {
        if (!controller.signal.aborted) state.changed();
      });
    }
  };
  /** Break down: pick the fields in the frame half's modal, then run them. */
  const breakDown = () => {
    if (!current) return;
    const { findings, bucket } = current;
    context.call<string[] | null>('anomalies.pickFields', {
      app: findings.app, query: findings.query, at: bucket.at, picked: loadPicks(win, findings.dataset),
    }).then((fields) => {
      if (!fields || fields.length === 0) return;
      savePicks(win, findings.dataset, fields);
      run(findings, bucket.at, fields);
    }, (err: unknown) => warn('the field picker', err));
  };
  const behindOf = (findings: Findings, bucket: ReportedBucket) => {
    const key = findingsKey(findings.app, findings.query);
    let breakdown = state.breakdowns.get(key);
    if (breakdown && breakdown.at !== bucket.at) breakdown = undefined;
    // The check ran again (the filters changed) and the bucket is still unusual: break it down afresh.
    if (breakdown && breakdown.findings !== findings) {
      const { fields } = breakdown;
      breakdown.controller.abort();
      state.breakdowns.delete(key);
      queueMicrotask(() => run(findings, bucket.at, fields));
      breakdown = undefined;
    }
    return behindView(doc, findings, bucket, breakdown, expanded, {
      breakDown,
      page: (delta) => {
        if (!breakdown) return;
        breakdown.page = Math.max(0, Math.min(breakdown.fields.length - 1, breakdown.page + delta));
        state.changed();
      },
      showAll: (field, all) => {
        if (all) expanded.add(field);
        else expanded.delete(field);
        state.changed();
      },
      open: behindOpen,
      fold: (open) => {
        behindOpen = open;
        state.changed();
      },
    });
  };

  /**
   * The bucket the app was last told to highlight: the one open here, while the panel shows this
   * tab. Each change tells the frame half, which tells the app (`query.anomalies.selected`).
   */
  let highlighted: { key: string, app: number, query: string, at: string } | undefined;
  const tellHighlight = (target: { app: number, query: string }, at: string | null) => {
    context.call('anomalies.highlight', { app: target.app, query: target.query, at }).catch((err: unknown) => warn('the highlight', err));
  };
  const highlight = (next: typeof highlighted) => {
    if (highlighted && highlighted.key !== next?.key) tellHighlight(highlighted, null);
    if (next && (highlighted?.key !== next.key || highlighted.at !== next.at)) tellHighlight(next, next.at);
    highlighted = next;
  };

  const ask = (name: 'explain' | 'queryData') => {
    if (!current) return;
    const { findings, bucket } = current;
    context.call(`anomalies.${name}`, { app: findings.app, query: findings.query, at: bucket.at })
      .catch((err: unknown) => warn(name, err));
  };

  const draw = (): Children => {
    // A reveal from a chart's count shows that chart's list, once per reveal; one the app asked
    // for with a bucket (showDetails({ at })) shows that bucket.
    const { revealed } = context.panel;
    if (revealed?.entity === 'query' && revealed.nonce !== state.revealed && revealed.tab === context.tab) {
      state.revealed = revealed.nonce;
      const key = findingsKey(revealed.app, revealed.name);
      if (state.selectedBy !== key) state.selected = undefined;
      state.selectedBy = undefined;
      state.shown = key;
    }
    const all = [...state.findings.values()];
    const shown = (state.shown && state.findings.get(state.shown)) || all[all.length - 1];
    displayed = shown ? findingsKey(shown.app, shown.query) : undefined;
    // A bucket no longer unusual (a filter changed the check) goes back to the list.
    const bucket = shown?.unusual.find((b) => b.at === state.selected);
    if (!bucket) state.selected = undefined;
    current = shown && bucket ? { findings: shown, bucket } : undefined;
    const onScreen = context.panel.open && context.panel.tab === context.tab;
    const next = onScreen && current ? {
      key: findingsKey(current.findings.app, current.findings.query), app: current.findings.app, query: current.findings.query, at: current.bucket.at,
    } : undefined;
    queueMicrotask(() => highlight(next));
    return h(doc, 'div', { class: 'anomalies' },
      !bucket && h(doc, 'div', { class: 'label-row' }, mark(doc), h(doc, 'p', { class: 'panel-label' }, 'Anomaly detection'), shown && shown.unusual.length === 0 && methodBadge(shown)),
      !shown && h(doc, 'p', { class: 'note' }, 'Press Detect anomalies on a chart over time to check it for unusual values'),
      shown && bucket && bucketView(doc, context, shown, bucket, state.sort, {
        back, step, explain: () => ask('explain'), queryData: () => ask('queryData'), behind: behindOf(shown, bucket),
      }),
      shown && !bucket && listView(doc, context, shown, state.sort, (sort) => {
        state.sort = sort;
        state.changed();
      }, open, methodBadge(shown)));
  };

  // ← and → step through the buckets while one is shown, unless a field or a dialog has the keys.
  const host = root.host as HTMLElement;
  const onKey = (event: KeyboardEvent) => {
    if (!current || event.altKey || event.ctrlKey || event.metaKey || (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight')) return;
    const target = event.composedPath()[0] as Element | undefined;
    if (target?.closest?.('input, textarea, select, [contenteditable], dialog')) return;
    event.preventDefault();
    step(event.key === 'ArrowLeft' ? -1 : 1);
  };
  host.addEventListener('keydown', onKey);

  // Clearing the chart the tab shows closes the panel, as the chart's Clear anomalies says.
  const stopClosing = state.onCleared((key) => {
    if (key === displayed && context.panel.open && context.panel.tab === context.tab) context.panel.hide();
  });
  const tab = drawTab(root, context, draw, { also: [state.subscribe] });
  return () => {
    highlight(undefined);
    host.removeEventListener('keydown', onKey);
    stopClosing();
    tab.dispose();
  };
}
