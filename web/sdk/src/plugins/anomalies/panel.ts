/**
 * The Anomalies panel: what detection found in one measure of a chart, in a popover beside the
 * chart that the reader drags by its grip, which the frame half opens (`showDetails()`).
 *
 * The list: a header (the measure, the dates checked and the filters applied), the count as the
 * one focal point, and a row per unusual bucket with a gauge of how many usual swings it is from
 * its expected value. At its foot, "See method & limitations" opens a side panel on its left, with
 * a Method tab and a Limitations tab.
 *
 * A row opens its bucket's page, wider than the list: a back link, the bucket with a pager through
 * the list (and ← →), its value against its expected range in a card, then three tabs:
 * - Breakdown: the change from the bucket before. Break down opens a picker of the dataset's fields
 *   (./fieldPicker.ts), a popover under the button, and each field picked compares the two buckets:
 *   a row per field, its values as bars of their change, ranked as the analyze-contribution skill
 *   ranks them, with the skill's notes.
 * - Details: how the bucket was flagged, step by step (./explainView.ts).
 * - Query & data: the check's AQL and SQL, and its rows (./queryView.ts).
 *
 * Drawn in the frame body, so a frame loads it only once a reader opens the panel.
 */
import type { AnomalyStatus, InspectedApp } from '../../common/types';
import {
  h, icon, popover, replace, tip, tooltips, STYLES as SHARED_STYLES, type Children,
} from '../inspect/view';
import { isActive, queryInputs } from '../inspect/model/inputs';
import { withTokenFallbacks } from '../inspect/components';
import {
  contributionOf, keyFinding, netChange, shareLabel, type FieldContribution, type NetChange, type ValueChange,
} from './contribution';
import { LEAD_IN, shownLower, type FlaggedBucket, type Grain } from './detect';
import type { Explanation } from './explain';
import { EXPLAIN_STYLES, explainView } from './explainView';
import {
  formatChange, formatValue, grainWord, periodLabel, statusLabel, swingMultiple, type Findings,
} from './findings';
import { METHOD_STYLES, methodView } from './methodView';
import { QUERY_STYLES, queryView, type QueryData } from './queryView';
import { FIELD_PICKER_STYLES, fieldPicker, type FieldChoice } from './fieldPicker';
import type {
  Breakdown, BucketTab, ListFilter, PanelState, Sort,
} from './state';

const STYLES = `
:host { height: auto; background: none; }
/* One height for the list and a bucket's page, whatever they hold: each scrolls inside. The side
   panel opens on the list's left, and the bucket's page is wider than the list: the kernel keeps
   the popover's right edge, so both widen it to the left. The 44px are the grip's 28 and the kernel's margins. */
.anomalies { display: flex; align-items: stretch; height: min(520px, calc(100vh - 44px)); max-width: calc(100vw - 18px); font: var(--anfra-type-body); }
/* Each part is a fixed 20px frame around the content that scrolls, so scrolled content never runs to
   the popover's edges. Of the 20px, the scrolling body keeps 8px at the sides and 2px at the top and
   bottom, for what reaches past the text's edge: the field table's rows, focus rings. */
.page, .side { display: flex; flex-direction: column; min-width: 0; min-height: 0; padding: 18px 12px; }
.part-body { flex: 1; display: flex; flex-direction: column; gap: 12px; min-height: 0; overflow: auto; padding: 2px 8px; }
.page { flex: 0 1 420px; width: 420px; }
.page.bucket-page { flex-basis: 520px; width: 520px; }
/* A bucket's page keeps its head (back to the list, the bucket, its pager) in place while the rest
   scrolls under it, with the scrolling body's 8px at the sides. */
.bucket-head { display: grid; gap: 12px; padding: 2px 8px 10px; }
.side { flex: 0 1 420px; width: 420px; border-right: 1px solid var(--anfra-color-border); }
.part-body > * { flex: none; }
.label-row { display: flex; align-items: center; gap: 8px; min-height: 28px; }
.back-row { display: flex; align-items: center; gap: 8px; }
/* At the list's foot: its last rows, or the bottom of the popover when the list is short. */
.method-link { display: inline-flex; align-items: center; gap: 4px; align-self: flex-start; margin-top: auto; padding: 0; border: 0; background: none; color: var(--anfra-color-muted); font: var(--anfra-type-label); cursor: pointer; }
.method-link:hover, .method-link[aria-expanded="true"] { color: var(--anfra-color-fg); }
.method-link:focus-visible { outline: 2px solid var(--anfra-color-accent); outline-offset: 2px; }
.bucket-tabs { align-self: flex-start; margin-top: 12px; }
.tab-body { display: grid; gap: 12px; align-content: start; }
.label-row .mark { flex: none; width: 16px; height: 16px; }
.panel-label { font: var(--anfra-type-mono-label); letter-spacing: 0.025em; text-transform: uppercase; color: var(--anfra-color-muted); margin: 0; }
.list-top { display: grid; gap: 4px; }
.period { display: flex; align-items: center; gap: 4px; margin: 0; color: var(--anfra-color-muted); }
.info { display: inline-flex; padding: 2px; border: 0; background: none; color: var(--anfra-color-muted); border-radius: var(--anfra-radius-md); }
.info:hover { color: var(--anfra-color-fg); }
/* The title, the list's focal point, in the accent darkened toward ink; its measure opens the measure menu on a chart of several. */
.headline { margin: 0; font: var(--anfra-type-title); color: color-mix(in oklab, var(--anfra-color-accent) 70%, var(--anfra-color-fg)); }
.headline .metric { display: inline-flex; align-items: center; gap: 2px; padding: 0; border: 0; background: none; color: inherit; font: inherit; }
button.metric { cursor: pointer; }
button.metric:hover, button.metric[aria-expanded="true"] { color: var(--anfra-color-accent); }
button.metric:focus-visible { outline: 2px solid var(--anfra-color-accent); outline-offset: 1px; border-radius: var(--anfra-radius-md); }
button.metric > svg { transform: rotate(90deg); }
.line { margin: 0; color: var(--anfra-color-muted); }
/* The list's menus: under their button, over the rows. */
.menu-wrap { position: relative; display: inline-flex; }
.list-tools { display: flex; gap: 2px; margin-left: auto; margin-right: -4px; }
.icon-menu { position: relative; color: var(--anfra-color-muted); }
.icon-menu[aria-expanded="true"] { background: var(--anfra-color-hover); color: var(--anfra-color-fg); }
/* A filter is on: a dot at the icon's top right. */
.icon-menu[data-on]::after { content: ''; position: absolute; top: 2px; right: 2px; width: 6px; height: 6px; border-radius: var(--anfra-radius-pill); background: var(--anfra-color-accent); box-shadow: 0 0 0 1.5px var(--anfra-color-bg); }
.menu { position: absolute; top: calc(100% + 2px); z-index: 5; min-width: 180px; padding: 4px; border-radius: var(--anfra-radius-xl); background: var(--anfra-color-bg); box-shadow: var(--anfra-e2); }
.menu.align-start { left: 0; }
.menu.align-end { right: 0; }
.menu button { display: flex; align-items: center; gap: 12px; width: 100%; min-height: 32px; padding: 0 8px; border: 0; border-radius: calc(var(--anfra-radius-xl) - 4px); background: none; color: var(--anfra-color-fg); font: var(--anfra-type-body); white-space: nowrap; text-align: left; cursor: pointer; }
.menu button:hover:not(:disabled) { background: var(--anfra-color-hover); }
.menu button:focus-visible { outline: 2px solid var(--anfra-color-accent); outline-offset: -2px; }
.menu button:disabled { color: var(--anfra-color-muted); cursor: default; }
.menu button[aria-checked="true"] { font-weight: 500; }
.menu .entry { flex: 1; }
.menu .n { font-variant-numeric: tabular-nums; }
.menu .check { display: inline-grid; width: 14px; color: var(--anfra-color-accent); }
.notes { display: grid; gap: 4px; }
.notes p { margin: 0; color: var(--anfra-color-muted); }
.list-head { display: flex; align-items: center; gap: 8px; }
.list-head h3 { margin: 0; font: var(--anfra-type-label); }
/* One line per bucket: its date (and Rebound under it), the gauge, the value. The rows share the
   columns, so every gauge starts and ends where the others do; they reach 8px past the text edge,
   so the text lines up with the heading and the hover fill takes that room. */
.rows { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; margin: 0 -8px; padding: 0; list-style: none; }
.bucket { display: grid; grid-column: 1 / -1; grid-template-columns: subgrid; align-items: center; column-gap: 12px; padding: 8px; border-radius: var(--anfra-radius-lg); }
.bucket .when { display: flex; flex-direction: column; align-items: flex-start; font-weight: 500; white-space: nowrap; }
.bucket .value { text-align: right; font-variant-numeric: tabular-nums; }
.gauge { position: relative; align-self: center; height: 12px; }
.gauge .track { position: absolute; left: 0; right: 0; top: 4px; height: 4px; border-radius: var(--anfra-radius-pill); background: color-mix(in srgb, var(--anfra-color-fg) 12%, transparent); }
/* The expected range in the accent, as the chart's band is. */
.gauge .range { position: absolute; top: 4px; height: 4px; border-radius: var(--anfra-radius-pill); background: color-mix(in srgb, var(--anfra-color-accent) 40%, transparent); }
.gauge .expected { position: absolute; top: 1px; width: 1px; height: 10px; background: var(--anfra-color-fg-weak); }
.gauge .actual { position: absolute; top: 2px; width: 8px; height: 8px; margin-left: -4px; border-radius: var(--anfra-radius-pill); background: var(--anfra-color-danger); }
.bucket { cursor: pointer; }
.bucket:hover { background: var(--anfra-color-hover); }
.bucket:focus-visible { outline: 2px solid var(--anfra-color-accent); outline-offset: -2px; }
.back { display: inline-flex; align-items: center; gap: 4px; padding: 0; border: 0; background: none; color: var(--anfra-color-fg-weak); font-weight: 500; }
.back:hover { color: var(--anfra-color-fg); }
.week-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.week { display: flex; align-items: center; gap: 8px; font-weight: 500; }
.week-block { margin-top: 0; }
.pager { display: inline-flex; align-items: center; gap: 2px; font: var(--anfra-type-caption); color: var(--anfra-color-fg-weak); font-variant-numeric: tabular-nums; }
.pager button { display: inline-grid; place-items: center; width: 24px; height: 24px; padding: 0; border: 0; border-radius: var(--anfra-radius-md); background: none; color: var(--anfra-color-fg-weak); }
.pager button.prev > svg { transform: rotate(180deg); }
.pager button:hover:not(:disabled) { background: var(--anfra-color-hover); color: var(--anfra-color-fg); }
.pager button:disabled { color: var(--anfra-color-muted); opacity: 1; cursor: default; }
.pager .count { padding: 0 2px; border-radius: var(--anfra-radius-md); }
.hero { margin: 0; font: var(--anfra-type-title); font-variant-numeric: tabular-nums; }
.verdict { margin: 2px 0 0; color: var(--anfra-color-fg); font-variant-numeric: tabular-nums; }
.value-gauge { position: relative; height: 48px; margin: 16px 8px 0; }
.value-gauge .track { position: absolute; left: 0; right: 0; top: 21px; height: 6px; border-radius: var(--anfra-radius-pill); background: color-mix(in srgb, var(--anfra-color-fg) 8%, var(--anfra-color-bg)); }
/* The range over the track at its thickness, solid: mixed with the background, so the track doesn't show through. */
.value-gauge .range { position: absolute; top: 21px; height: 6px; border-radius: var(--anfra-radius-pill); background: color-mix(in srgb, var(--anfra-color-accent) 35%, var(--anfra-color-bg)); }
/* The range's ends, where the numbers under them point. */
.value-gauge .end { position: absolute; top: 18px; width: 1px; height: 12px; background: var(--anfra-color-border-strong, var(--anfra-color-border)); }
.value-gauge .tick { position: absolute; top: 16px; width: 1px; height: 16px; background: var(--anfra-color-fg-weak); }
.value-gauge .dot { position: absolute; top: 18px; width: 12px; height: 12px; margin-left: -6px; border-radius: var(--anfra-radius-pill); background: var(--anfra-color-danger); }
.value-gauge .edge { position: absolute; top: 34px; transform: translateX(-50%); font: var(--anfra-type-caption); color: var(--anfra-color-muted); font-variant-numeric: tabular-nums; white-space: nowrap; }
.value-gauge .mid { position: absolute; top: 0; transform: translateX(-50%); font: var(--anfra-type-caption); color: var(--anfra-color-muted); white-space: nowrap; }
.finding-card { display: grid; gap: 0; padding: 16px; border-radius: var(--anfra-radius-xl); background: var(--subtle); }
.rebound-tag { color: var(--anfra-color-muted); font: var(--anfra-type-caption); }
.list-head { margin-top: 4px; }
.pager .tip-wrap { display: inline-flex; }
.behind { display: grid; gap: 16px; }
.bar-tip caption { padding-bottom: 4px; text-align: left; font-weight: 500; }
.bar-tip tr.rule th, .bar-tip tr.rule td { padding-top: 8px; border-top: 1px solid var(--anfra-color-border); }
.bar-tip tr.before-rule th, .bar-tip tr.before-rule td { padding-bottom: 8px; }
.behind .prompt { margin: 0; color: var(--anfra-color-muted); }
.start { display: grid; justify-items: start; gap: 8px; }
.finding { display: grid; gap: 16px; padding: 2px 0 2px 12px; border-left: 2px solid var(--anfra-color-accent); }
.finding p { margin: 0; }
.finding .change { font: var(--anfra-type-label); font-variant-numeric: tabular-nums; }
.finding .sentence { color: var(--anfra-color-muted); }
.finding-head { display: grid; gap: 2px; }
.key-finding { display: grid; gap: 2px; }
.key-finding .main-driver { font: var(--anfra-type-label); }
.key-finding .also { color: var(--anfra-color-muted); }
.fields-head { display: flex; align-items: center; gap: 4px; font: var(--anfra-type-label); }
.fields-link { display: inline-flex; align-items: center; gap: 2px; padding: 0; border: 0; background: none; color: var(--anfra-color-accent); font: inherit; cursor: pointer; }
.fields-link:hover { color: color-mix(in oklab, var(--anfra-color-accent) 70%, var(--anfra-color-fg)); }
.fields-link > svg { transform: rotate(90deg); }
/* A row per field: its name, its top value, that value's share as a bar and a number, and the angle that opens it. */
.field-rows { display: grid; margin: -8px -8px 0; padding: 0; list-style: none; }
.field-cols, .field-head, .field-row.note { display: grid; grid-template-columns: 96px minmax(0, 1fr) 96px 48px 16px; align-items: center; column-gap: 8px; min-height: 32px; padding: 0 8px; }
.field-cols { min-height: 24px; color: var(--anfra-color-muted); font: var(--anfra-type-caption); font-weight: 500; }
.cols-share { grid-column: 3 / 5; }
.field-row { border-top: 1px solid var(--anfra-color-border); }
.field-row.note { grid-template-columns: 96px minmax(0, 1fr); }
.field-head { width: 100%; border: 0; background: none; color: inherit; font: inherit; text-align: left; cursor: pointer; }
.field-head:hover { background: var(--anfra-color-hover); }
.field-head:focus-visible { outline: 2px solid var(--anfra-color-accent); outline-offset: -2px; }
.field-head > svg { color: var(--anfra-color-muted); transition: transform 160ms var(--anfra-ease-out); /* hover's duration, as the class layer writes it */ }
.field-row[data-open] > .field-head > svg { transform: rotate(90deg); }
.field-name, .field-top, .bar-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.field-name { color: var(--anfra-color-fg-weak); }
.field-share { text-align: right; font-variant-numeric: tabular-nums; }
.field-note { color: var(--anfra-color-muted); }
.share-track { display: block; height: 6px; overflow: hidden; border-radius: var(--anfra-radius-pill); background: color-mix(in srgb, var(--anfra-color-fg) 8%, transparent); }
.share-bar { display: block; height: 100%; border-radius: var(--anfra-radius-pill); background: var(--anfra-color-muted); }
.share-bar.off { background: color-mix(in srgb, var(--anfra-color-fg) 20%, transparent); }
/* Open: the field's values under its top value's column, their bars and shares on the row's. */
.field-body { display: grid; gap: 4px; padding: 0 32px 8px 112px; }
.value-changes { display: grid; margin: 0; padding: 0; list-style: none; }
.bar-row { display: grid; grid-template-columns: minmax(0, 1fr) 96px 48px; align-items: center; column-gap: 8px; min-height: 28px; margin: 0 -8px; padding: 0 8px; border-radius: var(--anfra-radius-md); }
.bar-row:hover, .bar-row:focus-visible { background: var(--anfra-color-hover); outline: none; }
.field-notes { display: grid; gap: 4px; margin: 4px 0 0; padding: 0 0 0 8px; border-left: 2px solid var(--anfra-color-border-strong, var(--anfra-color-border)); color: var(--anfra-color-muted); font: var(--anfra-type-caption); list-style: none; text-wrap: pretty; }
.bar-tip { border-collapse: collapse; font-variant-numeric: tabular-nums; }
.bar-tip th, .bar-tip td { max-width: none; border: 0; }
.bar-tip th { padding: 2px 12px 2px 0; text-align: left; font-weight: 400; color: var(--anfra-color-muted); }
.bar-tip td { padding: 2px 0; text-align: right; }
.only-value { margin: 0; color: var(--anfra-color-muted); font: var(--anfra-type-caption); }
.show-all { justify-self: start; padding: 0; border: 0; background: none; color: var(--anfra-color-muted); font: var(--anfra-type-caption); font-weight: 500; cursor: pointer; }
.show-all:hover { color: var(--anfra-color-fg); }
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
function gauge (doc: Document, findings: Findings, bucket: FlaggedBucket, reach: number): HTMLElement {
  const lower = shownLower(bucket.lower, findings.nonNegative);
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
  () => [
    h(doc, 'div', {}, `${bucket.z > 0 ? '↑' : '↓'} ${swingMultiple(bucket.z)}× usual swing`),
    h(doc, 'div', {}, `Expected range ${range}, around ${formatValue(bucket.expected)}`),
  ]);
}

function row (doc: Document, findings: Findings, bucket: FlaggedBucket, reach: number, nav: Pick<ListNav, 'open' | 'point'>): HTMLElement {
  const { open, point } = nav;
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
    onpointerenter: () => point(bucket.at),
    onpointerleave: () => point(null),
    onfocus: () => point(bucket.at),
    onblur: () => point(null),
  },
    h(doc, 'div', { class: 'when' },
      periodLabel(bucket.at, findings.grain),
      bucket.rebound && tip(h(doc, 'span', { class: 'rebound-tag', tabindex: 0 }, 'Rebound'),
        () => [`A swing back after the unusual ${grainWord(findings.grain)} before it. The method measures change, so the return looks like a jump too.`])),
    gauge(doc, findings, bucket, reach),
    h(doc, 'div', { class: 'value' }, formatValue(bucket.actual)));
}

/**
 * The filters the check ran with, from the app as it is now: the chart's controls and cross-filters
 * with a value. A control that transforms the query instead (a date drill to week or month, a
 * period comparison) narrows nothing, so it isn't one. Nor is a control on the series' dates: it
 * sets the chart's window, not the check, whose baseline reaches back to the start of the series.
 */
export function filtersOf (app: InspectedApp | undefined, chart: ChartPlace): string[] {
  if (!app || !Object.hasOwn(app.queries, chart.query)) return [];
  const transforms = (control: string) => app.controls[control]?.appliedCondition?.operator.startsWith('transform_') ?? false;
  return queryInputs(app, chart.query)
    .filter((input) => input.kind !== 'declared' && isActive(input))
    .filter((input) => input.kind !== 'control' || !transforms(input.source))
    .filter((input) => chart.timeField === undefined || input.field !== chart.timeField)
    .map((input) => `${input.source} ${input.value}`);
}

function filtersTip (doc: Document, filters: readonly string[]): Children {
  return h(doc, 'div', { class: 'filters' },
    filters.length
      ? [h(doc, 'span', {}, 'Filters applied'), h(doc, 'ul', {}, filters.map((filter) => h(doc, 'li', {}, filter)))]
      : h(doc, 'span', {}, 'No filters applied'));
}

/** What isn't judged or may mislead, said under the summary: buckets that aren't over, those with no data, and those the chart shows otherwise. */
function notes (doc: Document, findings: Findings): Children {
  const many = grainWord(findings.grain, 2);
  const lines: string[] = [];
  if (findings.inProgress) {
    const { from, count } = findings.inProgress;
    const first = periodLabel(from, findings.grain);
    lines.push(count === 1 ? `${first} isn't over yet, so it's left out` : `${first} and the ${count === 2 ? grainWord(findings.grain) : `${count - 1} ${many}`} after it aren't over yet, so they're left out`);
  }
  if (findings.differs?.length) {
    const count = findings.differs.length;
    const first = periodLabel(findings.differs[0], findings.grain);
    lines.push(`The chart shows other values than the ones checked ${count === 1 ? `for ${first}` : `for ${count} ${many}, the first ${first}`}. The check may not cover the same rows as the chart, so read what it found with care.`);
  }
  if (findings.missing === 1 && findings.firstMissing) {
    lines.push(`${periodLabel(findings.firstMissing, findings.grain)} has no data, so the change across it counts as one step`);
  } else if (findings.missing > 1 && findings.firstMissing) {
    lines.push(`${findings.missing} ${many} have no data, the first in ${periodLabel(findings.firstMissing, findings.grain)}. The change across each gap counts as one step.`);
  }
  return lines.length > 0 && h(doc, 'div', { class: 'notes' }, lines.map((line) => h(doc, 'p', {}, line)));
}

/** Under the title: why nothing was judged, or that nothing was unusual. The counts by kind are the filter menu's. */
function summaryLine (doc: Document, findings: Findings): Children {
  const one = grainWord(findings.grain);
  const many = grainWord(findings.grain, 2);
  if (findings.unjudged === 'history') {
    // The check reads the whole series, so it is the data that is short, unless the chart shows nothing that is over.
    return h(doc, 'p', { class: 'line' }, findings.inProgress?.count === findings.notAssessed
      ? `The chart shows no finished ${one} to check yet`
      : `The first ${LEAD_IN} ${many} of the data aren't checked, because there is too little history before them`);
  }
  if (findings.unjudged === 'flat') {
    const value = findings.flatValue !== undefined ? ` at ${formatValue(findings.flatValue)}` : '';
    return h(doc, 'p', { class: 'line' }, `${findings.measureLabel} stayed${value} every ${one}, so there is no usual swing to compare with`);
  }
  if (findings.unusual.length === 0) return h(doc, 'p', { class: 'line' }, `Every ${one} moved in line with the trend`);
  return undefined;
}

/** Whether the list shows `bucket` under `filter`. A rebound counts only as a rebound. */
export const shows = (bucket: FlaggedBucket, filter: ListFilter): boolean => {
  if (filter === 'all') return true;
  if (filter === 'rebound') return bucket.rebound === true;
  return !bucket.rebound && (filter === 'above' ? bucket.z > 0 : bucket.z < 0);
};

/** The list's filters, each with its count: those with none can't be picked, and rebounds show only when there are some. */
function filterCounts (findings: Findings): [ListFilter, number][] {
  const counts = (['all', 'above', 'below', 'rebound'] as const).map((filter): [ListFilter, number] => [filter, findings.unusual.filter((bucket) => shows(bucket, filter)).length]);
  return counts.filter(([filter, count]) => filter !== 'rebound' || count > 0);
}

/** A filter as the list's heading and the filter menu name it: "Weeks above range". */
function filterName (filter: ListFilter, grain: Grain | undefined): string {
  const many = grainWord(grain, 2);
  const Many = `${many[0]?.toUpperCase() ?? ''}${many.slice(1)}`;
  return {
    all: `All unusual ${many}`, above: `${Many} above range`, below: `${Many} below range`, rebound: `Rebound ${many}`,
  }[filter];
}

/** What the title adds under a filter: "6 unusual weeks of Revenue, above range". */
const FILTER_SUFFIX: Record<Exclude<ListFilter, 'all'>, string> = { above: 'above range', below: 'below range', rebound: 'rebounds' };

/**
 * The unusual buckets in the list's order (by date, or the most unusual first), those its filter
 * shows. The pager walks the same list, or every bucket when the one open isn't in it (opened from
 * a mark on the chart, say).
 */
export function ordered (findings: Findings, sort: Sort, filter: ListFilter = 'all', open?: string): FlaggedBucket[] {
  const sorted = sort === 'size' ? [...findings.unusual].sort((a, b) => Math.abs(b.z) - Math.abs(a.z)) : findings.unusual;
  const shown = sorted.filter((bucket) => shows(bucket, filter));
  return open !== undefined && !shown.some((bucket) => bucket.at === open) ? sorted : shown;
}

/** The dates checked, with the filters applied behind an (i). */
function period (doc: Document, filters: readonly string[], findings: Findings): HTMLElement {
  const range = `${periodLabel(findings.from, findings.grain)}${DATE_RANGE_SEPARATOR}${periodLabel(findings.to, findings.grain)}`;
  return h(doc, 'p', { class: 'period' }, range, filtersButton(doc, filters));
}

/** One of the list's menus: a button, and under it, while open, its entries to pick one of. */
interface ListMenu {
  /** Which menu: one is open at a time. */
  key: 'metric' | 'sort' | 'filter';
  open: boolean;
  toggle: () => void;
  entries: { id: string, label: string, count?: number, checked: boolean, disabled?: boolean }[];
  pick: (id: string) => void;
  /** The menu's edge that lines up with its button's. */
  align: 'start' | 'end';
}

function menuOf (doc: Document, menu: ListMenu): HTMLElement | false {
  return menu.open && h(doc, 'div', { class: `menu align-${menu.align}`, role: 'menu' }, menu.entries.map((entry) => h(doc, 'button', {
    type: 'button',
    role: 'menuitemradio',
    'aria-checked': String(entry.checked),
    'data-key': `${menu.key}:${entry.id}`,
    disabled: entry.disabled,
    onclick: () => menu.pick(entry.id),
  }, h(doc, 'span', { class: 'entry' }, entry.label), entry.count !== undefined && h(doc, 'span', { class: 'n' }, String(entry.count)), h(doc, 'span', { class: 'check' }, entry.checked && icon(doc, 'check', 14)))));
}

/** An icon button that opens one of the list's menus: Sort, or Filter, with a dot while a filter is on. */
function iconMenu (doc: Document, menu: ListMenu, glyph: 'sort' | 'filter', label: string, on = false): HTMLElement {
  return h(doc, 'div', { class: 'menu-wrap' },
    h(doc, 'button', {
      type: 'button',
      class: 'a-button icon-menu',
      'data-variant': 'ghost',
      'data-size': 'icon-sm',
      'data-key': menu.key,
      'aria-haspopup': 'menu',
      'aria-expanded': String(menu.open),
      'aria-label': label,
      ...(menu.open ? {} : { 'data-tip': label }),
      ...(on ? { 'data-on': '' } : {}),
      onclick: menu.toggle,
    }, icon(doc, glyph, 16)),
    menuOf(doc, menu));
}

/**
 * The list's title, the one focal point: how many unusual buckets the list shows, of which measure,
 * and under a filter which ones: "6 unusual weeks of Revenue", "1 unusual week of Revenue, above
 * range". On a chart of several measures the measure opens a menu of them.
 */
function title (doc: Document, findings: Findings, filter: ListFilter, measures: ListMenu | undefined): HTMLElement {
  const metric = measures
    ? h(doc, 'span', { class: 'menu-wrap' },
      h(doc, 'button', {
        type: 'button', class: 'metric', 'data-key': 'metric', 'aria-haspopup': 'menu', 'aria-expanded': String(measures.open), 'aria-label': `${findings.measureLabel}: show another measure`, onclick: measures.toggle,
      }, findings.measureLabel, icon(doc, 'chevron', 16)),
      menuOf(doc, measures))
    : h(doc, 'span', { class: 'metric' }, findings.measureLabel);
  if (findings.unjudged) return h(doc, 'p', { class: 'headline' }, `${statusLabel(0, findings.grain, findings.unjudged)} in `, metric);
  if (findings.unusual.length === 0) return h(doc, 'p', { class: 'headline' }, `No unusual ${grainWord(findings.grain, 2)} of `, metric);
  const count = findings.unusual.filter((bucket) => shows(bucket, filter)).length;
  return h(doc, 'p', { class: 'headline' }, `${count} unusual ${grainWord(findings.grain, count)} of `, metric, filter !== 'all' && `, ${FILTER_SUFFIX[filter]}`);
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

/** What the list draws besides the findings: its order and filter, the measures to switch to, and its menus. */
interface ListNav {
  sort: Sort;
  filter: ListFilter;
  /** The menus: the measure's (on a chart of several), Sort and Filter. */
  measures: ListMenu | undefined;
  sorts: ListMenu;
  filters: ListMenu;
  open: (at: string) => void;
  /** The row under the pointer or focus, or null once it leaves: the chart highlights it, as it does the bucket open. */
  point: (at: string | null) => void;
}

function listView (doc: Document, filters: readonly string[], findings: Findings, nav: ListNav): Children {
  const { unusual } = findings;
  const shown = ordered(findings, nav.sort, nav.filter);
  const reach = gaugeReach(findings);
  const sortName = nav.sort === 'date' ? 'By date' : 'By most unusual';
  return [
    h(doc, 'div', { class: 'list-top' },
      title(doc, findings, nav.filter, nav.measures),
      period(doc, filters, findings)),
    summaryLine(doc, findings),
    notes(doc, findings),
    unusual.length > 0 && h(doc, 'div', { class: 'list-head' },
      h(doc, 'h3', {}, filterName(nav.filter, findings.grain)),
      h(doc, 'div', { class: 'list-tools' },
        shown.length > 1 && iconMenu(doc, nav.sorts, 'sort', `Sort: ${sortName}`),
        iconMenu(doc, nav.filters, 'filter', `Filter: ${filterName(nav.filter, findings.grain)}`, nav.filter !== 'all'))),
    unusual.length > 0 && h(doc, 'ol', { class: 'rows' }, shown.map((bucket) => row(doc, findings, bucket, reach, nav))),
  ];
}

/** Where `value` sits on a gauge from `from` to `to`, as a percentage of its width. */
const along = (value: number, from: number, to: number) => (((value - from) / (to - from || 1)) * 100);

/**
 * A bucket's value against its expected range, in the measure's own values: the range as a band
 * with its edges named, the expected value as a tick, the value as a dot.
 */
function valueGauge (doc: Document, findings: Findings, bucket: FlaggedBucket): HTMLElement {
  const lower = shownLower(bucket.lower, findings.nonNegative);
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
  h(doc, 'span', { class: 'end', style: `left: ${left}%` }),
  h(doc, 'span', { class: 'end', style: `left: ${right}%` }),
  h(doc, 'span', { class: 'tick', style: `left: ${along(bucket.expected, from, to)}%` }),
  h(doc, 'span', { class: 'dot', style: `left: ${along(bucket.actual, from, to)}%` }),
  h(doc, 'span', { class: 'edge', style: `left: ${left}%` }, formatValue(lower)),
  h(doc, 'span', { class: 'edge', style: `left: ${right}%` }, formatValue(bucket.upper)));
}

interface BreakdownNav {
  /** Open the field picker under the button `key` names, or close it from there. */
  pick: (key: string) => void;
  /** The button the field picker is open under, if it is. */
  picking: string | undefined;
  /** Open a field's row, or close it. */
  toggle: (field: string) => void;
  /** List every value of the field, or only the first again. */
  showAll: (field: string, all: boolean) => void;
}

/** The most values a field's breakdown lists before Show all. */
const FIRST_VALUES = 4;

const OVER: Record<Grain, string> = {
  day: 'day over day', week: 'week over week', month: 'month over month', quarter: 'quarter over quarter', year: 'year over year',
};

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

/** A value's share of the net change as a bar out of 100%, its offsets in grey. */
function shareBar (doc: Document, value: ValueChange): HTMLElement {
  return h(doc, 'span', { class: 'share-track' },
    h(doc, 'span', { class: `share-bar${value.impact === 'offset' ? ' off' : ''}`, style: `width: ${Math.max(2, Math.min(100, Math.abs(value.share)))}%` }));
}

/** What a value's row shows on hover or focus: its two buckets' values, the change, and its share of it. */
function valueTip (doc: Document, findings: Findings, value: ValueChange, comparison: { previousAt: string, at: string }, change: string): HTMLElement {
  const cell = (number: number | null) => (number === null ? 'No rows' : formatValue(number));
  return h(doc, 'table', { class: 'bar-tip' }, h(doc, 'caption', {}, valueName(value)), h(doc, 'tbody', {},
    h(doc, 'tr', {}, h(doc, 'th', {}, periodLabel(comparison.previousAt, findings.grain)), h(doc, 'td', {}, cell(value.previous))),
    h(doc, 'tr', { class: 'before-rule' }, h(doc, 'th', {}, periodLabel(comparison.at, findings.grain)), h(doc, 'td', {}, cell(value.current))),
    h(doc, 'tr', { class: 'rule' }, h(doc, 'th', {}, 'Change'), h(doc, 'td', {}, formatChange(value.delta))),
    h(doc, 'tr', {}, h(doc, 'th', {}, `Share of the ${change}`), h(doc, 'td', {}, shareCell(value.share)))));
}

/** The skill's notes on a field, each when it applies: offsets, new or gone values, and a net change smaller than one value's. */
function fieldNotes (doc: Document, findings: Findings, contribution: FieldContribution, comparison: { previousAt: string, at: string }, change: string): HTMLElement | undefined {
  const { values } = contribution;
  // The values that moved the other way, the largest offset first: names() lists three, then how many more.
  const offsets = values.filter((value) => value.impact === 'offset').sort((a, b) => Math.abs(b.share) - Math.abs(a.share));
  const notes: string[] = [];
  if (offsets.length) notes.push(`${names(offsets)} moved the other way, offsetting part of the ${change}`);
  const fresh = values.filter((value) => value.isNew);
  const gone = values.filter((value) => value.gone);
  if (fresh.length) notes.push(`${names(fresh)} ${fresh.length === 1 ? 'has' : 'have'} rows in ${periodLabel(comparison.at, findings.grain)} only, so ${fresh.length === 1 ? "it's" : "they're"} new, not a change in rate`);
  if (gone.length) notes.push(`${names(gone)} ${gone.length === 1 ? 'has' : 'have'} rows in ${periodLabel(comparison.previousAt, findings.grain)} only, so ${gone.length === 1 ? 'it' : 'they'} left the data`);
  const top = contribution.top;
  if (top && offsets.length && 'times' in shareLabel(top.share)) {
    notes.push(`${valueName(top)} moved ${shareWords(top.share, change)}. The net change is small because some values' drops and rises offset each other, not because things were stable`);
  }
  return notes.length > 0 ? h(doc, 'ul', { class: 'field-notes' }, notes.map((note) => h(doc, 'li', {}, note))) : undefined;
}

/** A field's row that has no values to show: why, beside the field's name. */
const noteRow = (doc: Document, label: string, text: string) => h(doc, 'li', { class: 'field-row note' }, h(doc, 'span', { class: 'field-name' }, label), h(doc, 'span', { class: 'field-note' }, text));

/**
 * One field's row: its name, its top value, that value's share of the change as a bar and a
 * number. Open, it lists the field's values ranked as the analyze-contribution skill ranks them,
 * the first few until Show all, and the skill's notes on them.
 */
function fieldRow (doc: Document, findings: Findings, contribution: FieldContribution, comparison: { previousAt: string, at: string }, change: string, open: boolean, all: boolean, nav: BreakdownNav): HTMLElement {
  const { field, label, top } = contribution;
  if (!top) return noteRow(doc, label, `No ${label} moved in the direction of the ${change}`);
  const head = tip(h(doc, 'button', {
    type: 'button', class: 'field-head', 'data-key': `field:${field}`, 'aria-expanded': String(open), onclick: () => nav.toggle(field),
  },
  h(doc, 'span', { class: 'field-name' }, label),
  h(doc, 'span', { class: 'field-top' }, valueName(top)),
  shareBar(doc, top),
  h(doc, 'span', { class: 'field-share' }, shareCell(top.share)),
  icon(doc, 'chevron', 14)), () => valueTip(doc, findings, top, comparison, change));
  const item = h(doc, 'li', { class: 'field-row', ...(open ? { 'data-open': '' } : {}) }, head);
  if (!open) return item;
  // The top value is on the row's head, so the list starts after it.
  const rest = contribution.values.filter((value) => value !== top);
  const values = all ? rest : rest.slice(0, FIRST_VALUES - 1);
  item.append(h(doc, 'div', { class: 'field-body' },
    // A field with one value has it on the head already: say so, rather than open on nothing.
    rest.length === 0 && h(doc, 'p', { class: 'only-value' }, 'This field has no other values'),
    rest.length > 0 && h(doc, 'ol', { class: 'value-changes' }, values.map((value) => tip(h(doc, 'li', { class: 'bar-row', 'data-impact': value.impact, tabindex: 0 },
      h(doc, 'span', { class: 'bar-name' }, valueName(value)),
      shareBar(doc, value),
      h(doc, 'span', { class: 'field-share' }, shareCell(value.share))), () => valueTip(doc, findings, value, comparison, change)))),
    contribution.values.length > FIRST_VALUES && h(doc, 'button', {
      type: 'button', class: 'show-all', 'data-key': `show-all:${field}`, onclick: () => nav.showAll(field, !all),
    }, all ? `Show top ${FIRST_VALUES}` : `Show all ${contribution.values.length}`),
    fieldNotes(doc, findings, contribution, comparison, change)));
  return item;
}

/** The key finding, after a run: the value driving the most of the change, then the other fields' top values. */
function keyView (doc: Document, contributions: readonly FieldContribution[], change: string): HTMLElement | false {
  const key = keyFinding(contributions);
  if (!key?.top) return false;
  const others = contributions
    .filter((contribution) => contribution !== key && contribution.top?.impact === 'driver')
    .map((contribution) => `${contribution.label.toLowerCase()} ${valueName(contribution.top!)} (${shareCell(contribution.top!.share)})`);
  const listed = others.length > 1 ? `${others.slice(0, -1).join(', ')} and ${others.at(-1)}` : others[0];
  return h(doc, 'div', { class: 'key-finding' },
    h(doc, 'p', { class: 'main-driver' }, `${valueName(key.top)} ${'times' in shareLabel(key.top.share) ? 'moved' : 'accounts for'} ${shareWords(key.top.share, change)}`),
    listed && h(doc, 'p', { class: 'also' }, `Also concentrated in ${listed}`));
}

/**
 * The Breakdown tab: the change from the bucket before on a violet line. Before a run, the change
 * in words under it, then Break down and what it does. After, the key finding on the same line in
 * the words' place, "Break down by N fields" (the count opens the picker again), and a row per
 * field picked, in the order they were ticked.
 */
function breakdownView (doc: Document, findings: Findings, bucket: FlaggedBucket, breakdown: Breakdown | undefined, opened: ReadonlySet<string>, expanded: ReadonlySet<string>, nav: BreakdownNav): HTMLElement {
  const one = grainWord(findings.grain);
  const section = h(doc, 'div', { class: 'behind', role: 'tabpanel' });
  if (bucket.previousAt === undefined) {
    section.append(h(doc, 'p', { class: 'prompt' }, `This is the series' first ${one}, so there's no ${one} before it to compare with`));
    return section;
  }
  const net = netChange(bucket.previous, bucket.actual);
  const name = (at: string) => (findings.grain === 'week' ? `the week of ${periodLabel(at, findings.grain)}` : periodLabel(at, findings.grain));
  const before = name(bucket.previousAt);
  const now = name(bucket.at);
  if (net.delta === 0) {
    section.append(h(doc, 'p', { class: 'prompt' }, `${findings.measureLabel} did not change between ${before} and ${now}, so there is nothing to break down`));
    return section;
  }
  const rising = net.delta > 0;
  const change = rising ? 'increase' : 'drop';
  const over = findings.grain ? OVER[findings.grain] : `from the ${one} before`;
  const headline = h(doc, 'p', { class: 'change' }, `${rising ? '↑' : '↓'} ${net.previous === 0 ? formatValue(Math.abs(net.delta)) : `${net.percent.toLocaleString('en-US', { minimumFractionDigits: 1, maximumFractionDigits: 1 })}%`} ${over}`);
  if (!breakdown) {
    // Before a run, the change in words under it; after, the key finding takes its place on the same violet line.
    section.append(h(doc, 'div', { class: 'finding' }, h(doc, 'div', { class: 'finding-head' }, headline,
      h(doc, 'p', { class: 'sentence' }, `${findings.measureLabel} ${rising ? 'increased' : 'dropped'} from ${formatValue(net.previous)} to ${formatValue(net.current)} between ${before} and ${now}`))));
    section.append(h(doc, 'div', { class: 'start' },
      h(doc, 'p', { class: 'prompt' }, `Break down by fields to see what drove the change from the ${one} before`),
      h(doc, 'button', {
        type: 'button', class: 'a-button', 'data-variant': 'outline', 'data-size': 'sm', 'data-key': 'break-down', 'aria-haspopup': 'dialog', 'aria-expanded': String(nav.picking === 'break-down'), onclick: () => nav.pick('break-down'),
      }, 'Break down')));
    return section;
  }
  const contributions = contributionsOf(breakdown, net);
  const approximate = contributions.some((contribution) => !contribution.additive);
  const { fields } = breakdown;
  section.append(
    h(doc, 'div', { class: 'finding' }, headline, keyView(doc, contributions, change) || ''),
    h(doc, 'div', { class: 'fields-head' },
      h(doc, 'span', {}, 'Break down by '),
      h(doc, 'button', {
        type: 'button', class: 'fields-link', 'data-key': 'change-fields', 'aria-haspopup': 'dialog', 'aria-expanded': String(nav.picking === 'change-fields'), 'data-tip': 'Pick other fields to break down by', onclick: () => nav.pick('change-fields'),
      }, `${fields.length} ${fields.length === 1 ? 'field' : 'fields'}`, icon(doc, 'chevron', 14)),
      approximate && tip(h(doc, 'span', { class: 'info', tabindex: 0, 'aria-label': 'Shares are approximate' }, icon(doc, 'info', 14)),
        () => [`${findings.measureLabel} isn't a sum, so its values add up to its total only approximately, and so do their shares`])),
    h(doc, 'ol', { class: 'field-rows' },
      h(doc, 'li', { class: 'field-cols', 'aria-hidden': 'true' }, h(doc, 'span', {}, 'Field'), h(doc, 'span', {}, 'Value'), h(doc, 'span', { class: 'cols-share' }, 'Contribution')),
      fields.map((field) => {
        const result = breakdown.results.get(field);
        const label = result?.status === 'ready' ? result.comparison.label : field.slice(field.indexOf('.') + 1);
        if (!result || result.status === 'loading') return noteRow(doc, label, 'Comparing…');
        if (result.status === 'failed') return noteRow(doc, label, result.message);
        const { comparison } = result;
        if (comparison.fixed) return noteRow(doc, label, `${comparison.fixed}, so there's no split by ${comparison.label}`);
        const contribution = contributionOf(comparison, net);
        if (!contribution || contribution.values.length === 0) return noteRow(doc, label, `No rows for this ${one} or the one before`);
        return fieldRow(doc, findings, contribution, comparison, change, opened.has(field), expanded.has(field), nav);
      })),
  );
  return section;
}

interface BucketNav {
  back: () => void;
  step: (delta: number) => void;
  /** The tab shown under the card, what it shows, and the reader picking another. */
  tab: BucketTab;
  content: () => HTMLElement;
  onTab: (tab: BucketTab) => void;
}

const BUCKET_TABS: [BucketTab, string][] = [['breakdown', 'Breakdown'], ['details', 'Details'], ['query', 'Query & data']];

/**
 * One unusual bucket: its head (back to the list, the bucket and its pager), which stays put, and
 * its body, which scrolls: its value against its range, then Breakdown, Details and Query & data as tabs.
 */
function bucketView (doc: Document, filters: readonly string[], findings: Findings, bucket: FlaggedBucket, list: readonly FlaggedBucket[], nav: BucketNav): { head: HTMLElement, body: Children } {
  const one = grainWord(findings.grain);
  const many = grainWord(findings.grain, 2);
  const position = list.findIndex((b) => b.at === bucket.at);
  const lower = shownLower(bucket.lower, findings.nonNegative);
  const below = bucket.actual < lower;
  const gap = below ? lower - bucket.actual : bucket.actual - bucket.upper;
  // The tooltip sits on a wrapper, so a disabled arrow still shows it.
  const pagerButton = (delta: number, label: string) => h(doc, 'span', { class: 'tip-wrap', 'data-tip': label }, h(doc, 'button', {
    type: 'button',
    'aria-label': label,
    'data-key': `pager:${delta}`,
    disabled: position + delta < 0 || position + delta >= list.length,
    onclick: () => nav.step(delta),
    class: delta < 0 ? 'prev' : 'next',
  }, icon(doc, 'chevron', 16)));
  const head = h(doc, 'div', { class: 'bucket-head' },
    h(doc, 'div', { class: 'back-row' },
      h(doc, 'button', { type: 'button', class: 'back', 'data-key': 'back', onclick: nav.back }, `‹ All unusual ${many}`)),
    h(doc, 'div', { class: 'week-block' },
      h(doc, 'div', { class: 'week-row' },
        h(doc, 'div', { class: 'week' },
          bucketName(bucket.at, findings.grain),
          bucket.rebound && tip(h(doc, 'span', { class: 'a-badge', 'data-variant': 'secondary', tabindex: 0 }, 'Rebound'),
            () => [`${findings.measureLabel} swung back after the unusual ${one} before it. The method measures the change from one ${one} to the next, so the return counts as a jump too.`]),
          filtersButton(doc, filters)),
        h(doc, 'div', { class: 'pager' },
          pagerButton(-1, `Previous unusual ${one}`),
          h(doc, 'span', {
            class: 'count',
            tabindex: 0,
            'aria-label': `${position + 1} of ${list.length}`,
            'data-tip': list.length === 1 ? `No other unusual ${many} in this range` : `${list.length} unusual ${many} in this range`,
          }, `${position + 1}/${list.length}`),
          pagerButton(1, `Next unusual ${one}`)))));
  return { head, body: [
    h(doc, 'div', { class: 'finding-card' },
      h(doc, 'p', { class: 'hero' }, formatValue(bucket.actual)),
      h(doc, 'p', { class: 'verdict' }, `${below ? '↓' : '↑'} ${formatValue(gap)} ${below ? 'below' : 'above'} the expected range`),
      valueGauge(doc, findings, bucket)),
    findings.differs?.includes(bucket.at) && h(doc, 'div', { class: 'notes' },
      h(doc, 'p', {}, `The chart shows another value for this ${one}. The check may not cover the same rows as the chart, so read this with care.`)),
    h(doc, 'div', { class: 'a-tabs bucket-tabs', 'data-size': 'sm', role: 'tablist', 'aria-label': `What to show for this ${one}` },
      BUCKET_TABS.map(([id, label]) => h(doc, 'button', {
        type: 'button', class: 'a-tab', role: 'tab', 'aria-selected': String(id === nav.tab), 'data-key': `tab:${id}`, onclick: () => nav.onTab(id),
      }, label))),
    nav.content(),
  ] };
}

/**
 * Where a chart's findings come from: its query's name, and the date field its series is by
 * (`orders.ordered_at`), whose filters narrow the chart's window, not the check.
 */
export interface ChartPlace {
  query: string;
  timeField: string | undefined;
}

/** What the panel is given: the chart's findings and state, and the frame half's actions on them. */
export interface PanelInput {
  /** The chart's findings now; undefined once its detection stopped. */
  findings: () => Findings | undefined;
  /**
   * Where the chart's check is: `checking` while it runs again (a filter or a refresh changed the
   * chart), `failed` with why, `ready` when the findings are the chart's as it is now.
   */
  status: () => { status: AnomalyStatus, message?: string };
  /** Where the chart is: its query, and the date field its series is by. */
  chart: ChartPlace;
  /** The chart's app as it is now, for the filters it runs with. */
  app: () => InspectedApp | undefined;
  /** What the panel keeps while the chart's detection is on, across the popover closing and opening. */
  state: PanelState;
  /** Hear each new check, and each change to the state from outside (a breakdown's results). */
  subscribe: (listener: () => void) => () => void;
  /** The bucket open now, or null for the list: the app draws it highlighted. */
  highlight: (at: string | null) => void;
  /** How the bucket was flagged, with its own numbers, for Details; undefined when the check has no judgement of it. */
  explanation: (at: string) => Explanation | undefined;
  /** The check's query and rows, for Query & data. */
  queryData: (at: string) => QueryData;
  /** What the field picker offers: the dataset's fields by model, ticked as the reader last picked them. */
  fields: () => FieldChoice;
  /** Break the bucket down by the fields the reader picked, and keep them as the reader's picks; none takes its breakdown off. */
  breakDown: (at: string, fields: string[]) => void;
  /** Break the bucket down again by the same fields, after a new check. */
  breakDownAgain: (at: string, fields: string[]) => void;
  /** The chart's measures checked, with their labels: more than one, and the title offers the others. */
  measures: () => { measure: string, label: string }[];
  /** Show another measure of the chart in the panel. */
  showMeasure: (measure: string) => void;
}

/** Draw the panel into `root`, the popover's; what it returns takes it down. */
export function drawPanel (root: ShadowRoot, input: PanelInput): () => void {
  const doc = root.ownerDocument;
  const { state } = input;
  const container = h(doc, 'div', { class: 'anomalies' });
  root.append(
    h(doc, 'style', {}, SHARED_STYLES),
    h(doc, 'style', {}, withTokenFallbacks(STYLES + METHOD_STYLES + EXPLAIN_STYLES + QUERY_STYLES + FIELD_PICKER_STYLES)),
    container,
  );
  const tooltip = tooltips(root);

  /**
   * The field picker, while it is open: a popover under the button that opened it, outside the
   * part a redraw replaces, so the reader's ticks and search outlast one. It follows its button
   * every frame (the page scrolls, the reader drags the panel), and closes when the button goes.
   */
  let picker: { at: string, key: string, element: HTMLElement, dismiss: () => void, frame: number } | undefined;
  const view = doc.defaultView ?? globalThis;
  const closePicker = ({ refocus = false, draw = true } = {}) => {
    if (!picker) return;
    const { key, element, frame } = picker;
    picker = undefined;
    view.cancelAnimationFrame(frame);
    element.remove();
    if (draw) redraw();
    if (refocus) container.querySelector<HTMLElement>(`[data-key="${key}"]`)?.focus({ preventScroll: true });
  };
  /** Under its button, left edges aligned, or above it when there is more room there; 8px inside the window. */
  const placePicker = () => {
    if (!picker) return;
    const button = container.querySelector<HTMLElement>(`[data-key="${picker.key}"]`);
    if (!button) {
      closePicker();
      return;
    }
    const { element } = picker;
    const at = button.getBoundingClientRect();
    const below = view.innerHeight - at.bottom - 12;
    const above = at.top - 12;
    const up = below < 360 && above > below;
    Object.assign(element.style, {
      maxHeight: `${Math.max(240, Math.min(560, up ? above : below))}px`,
      left: `${Math.max(8, Math.min(at.left, view.innerWidth - element.offsetWidth - 8))}px`,
      top: up ? 'auto' : `${at.bottom + 4}px`,
      bottom: up ? `${view.innerHeight - at.top + 4}px` : 'auto',
    });
    picker.frame = view.requestAnimationFrame(placePicker);
  };
  const pick = (at: string, key: string) => {
    const again = picker?.key === key;
    closePicker();
    if (again) return;
    const { element, dismiss } = fieldPicker(doc, input.fields(), state.breakdown?.at === at, (fields) => {
      closePicker({ refocus: true });
      input.breakDown(at, fields);
    });
    root.append(element);
    picker = { at, key, element, dismiss, frame: 0 };
    redraw();
    placePicker();
    element.querySelector('input')?.focus({ preventScroll: true });
  };

  let current: { findings: Findings, bucket: FlaggedBucket } | undefined;
  /** The popover the panel is in: what takes focus and keys for all of it. */
  const surface = (root.host as HTMLElement).closest<HTMLElement>('.popover') ?? root.host as HTMLElement;
  let redraw = () => {};

  const open = (at: string) => {
    if (state.selected !== at) state.method = undefined;
    state.selected = at;
    redraw();
  };
  const back = () => {
    state.selected = undefined;
    state.tab = 'breakdown';
    state.step = 0;
    redraw();
  };
  const step = (delta: number) => {
    if (!current) return;
    const list = ordered(current.findings, state.sort, state.filter, current.bucket.at);
    const next = list[list.findIndex((b) => b.at === current!.bucket.at) + delta];
    if (next) open(next.at);
  };

  const breakdownOf = (findings: Findings, bucket: FlaggedBucket) => {
    let { breakdown } = state;
    if (breakdown && breakdown.at !== bucket.at) breakdown = undefined;
    // The check ran again (the filters changed) and the bucket is still unusual: break it down afresh.
    if (breakdown && breakdown.findings !== findings) {
      const { fields } = breakdown;
      queueMicrotask(() => input.breakDownAgain(bucket.at, fields));
      breakdown = undefined;
    }
    return breakdownView(doc, findings, bucket, breakdown, state.opened, state.expanded, {
      pick: (key) => pick(bucket.at, key),
      picking: picker?.key,
      toggle: (field) => {
        if (state.opened.has(field)) state.opened.delete(field);
        else state.opened.add(field);
        redraw();
      },
      showAll: (field, all) => {
        if (all) state.expanded.add(field);
        else state.expanded.delete(field);
        redraw();
      },
    });
  };

  /** What the bucket's page shows under its card: the tab open. Details and Query & data keep their own picks in the state. */
  const tabContent = (findings: Findings, bucket: FlaggedBucket): HTMLElement => {
    if (state.tab === 'details') {
      const explanation = input.explanation(bucket.at);
      if (!explanation) return h(doc, 'p', { class: 'line', role: 'tabpanel' }, `The check has no judgement of this ${grainWord(findings.grain)} to explain`);
      return h(doc, 'div', { role: 'tabpanel' }, explainView(doc, explanation, state.step, (at) => { state.step = at; }));
    }
    if (state.tab === 'query') {
      return h(doc, 'div', { role: 'tabpanel' }, queryView(doc, input.queryData(bucket.at), state.code, (code) => { state.code = code; }));
    }
    return breakdownOf(findings, bucket);
  };

  /** The bucket the app was last told to highlight. */
  let highlighted: string | null | undefined;
  const highlight = (at: string | null) => {
    if (at === highlighted) return;
    highlighted = at;
    input.highlight(at);
  };

  const label = () => h(doc, 'div', { class: 'label-row' }, mark(doc), h(doc, 'p', { class: 'panel-label' }, 'Anomaly detection'));

  /** "See method & limitations" at the list's foot, which opens the side panel, and closes it again. */
  const methodLink = () => {
    const shown = state.method !== undefined;
    return h(doc, 'button', {
      type: 'button',
      class: 'method-link',
      'data-key': 'method',
      'aria-expanded': String(shown),
      onclick: () => {
        state.method = shown ? undefined : 'method';
        redraw();
      },
    }, icon(doc, shown ? 'close' : 'book', 14), shown ? 'Close method & limitations' : 'See method & limitations');
  };

  /** The list's menu open now, if any: one at a time, shut by a pick, a click elsewhere, or Escape. */
  let menu: ListMenu['key'] | undefined;
  const toggleMenu = (key: ListMenu['key']) => () => {
    menu = menu === key ? undefined : key;
    redraw();
  };
  const listNav = (findings: Findings): ListNav => {
    // A new check can leave the filter with nothing to show: the list shows every bucket again.
    if (!findings.unusual.some((bucket) => shows(bucket, state.filter))) state.filter = 'all';
    const measures = input.measures();
    return {
      sort: state.sort,
      filter: state.filter,
      open,
      // Leaving a row gives the highlight back to the bucket open, should a row's leave come after its click opened one.
      point: (at) => highlight(at ?? current?.bucket.at ?? null),
      measures: measures.length > 1 ? {
        key: 'metric',
        open: menu === 'metric',
        toggle: toggleMenu('metric'),
        align: 'start',
        entries: measures.map(({ measure, label: name }) => ({ id: measure, label: name, checked: measure === findings.measure })),
        pick: (measure) => {
          menu = undefined;
          if (measure === findings.measure) redraw();
          else input.showMeasure(measure);
        },
      } : undefined,
      sorts: {
        key: 'sort',
        open: menu === 'sort',
        toggle: toggleMenu('sort'),
        align: 'end',
        entries: [{ id: 'date', label: 'By date', checked: state.sort === 'date' }, { id: 'size', label: 'By most unusual', checked: state.sort === 'size' }],
        pick: (sort) => {
          menu = undefined;
          state.sort = sort as Sort;
          redraw();
        },
      },
      filters: {
        key: 'filter',
        open: menu === 'filter',
        toggle: toggleMenu('filter'),
        align: 'end',
        entries: filterCounts(findings).map(([filter, count]) => ({
          id: filter, label: filterName(filter, findings.grain), count, checked: filter === state.filter, disabled: count === 0,
        })),
        pick: (filter) => {
          menu = undefined;
          state.filter = filter as ListFilter;
          redraw();
        },
      },
    };
  };

  /** A part's scrolling body, inside its fixed padding; `key` keeps its place across redraws while it is the same part. */
  const scroll = (key: 'list' | 'bucket' | 'side', children: Children) => h(doc, 'div', { class: 'part-body', 'data-scroll': key }, children);

  const draw = (): Children => {
    const findings = input.findings();
    // While the chart is checked, or when that check failed, the last check's findings (if any) no
    // longer match the chart, so the panel says so instead of showing them. The open bucket stays
    // chosen, and shows again if the new check still flags it.
    const { status, message } = input.status();
    if (status === 'checking' || status === 'failed') {
      current = undefined;
      queueMicrotask(() => highlight(null));
      return h(doc, 'div', { class: 'page' }, scroll('list', [
        label(),
        status === 'checking'
          ? h(doc, 'p', { class: 'line', role: 'status' }, findings ? 'Detecting… The chart changed, so it is being checked again' : 'Detecting…')
          : h(doc, 'p', { class: 'line', role: 'alert' }, `Couldn't detect anomalies. ${message ?? 'The check failed.'}`),
      ]));
    }
    if (!findings) {
      state.selected = undefined;
      current = undefined;
      queueMicrotask(() => highlight(null));
      return h(doc, 'div', { class: 'page' }, scroll('list', [label(), h(doc, 'p', { class: 'line' }, 'Detection is off for this chart')]));
    }
    // A bucket no longer unusual (a filter changed the check) goes back to the list.
    const bucket = findings.unusual.find((b) => b.at === state.selected);
    if (!bucket) state.selected = undefined;
    current = bucket ? { findings, bucket } : undefined;
    queueMicrotask(() => highlight(current ? current.bucket.at : null));
    const filters = filtersOf(input.app(), input.chart);
    if (bucket) {
      const { head, body } = bucketView(doc, filters, findings, bucket, ordered(findings, state.sort, state.filter, bucket.at), {
        back,
        step,
        tab: state.tab,
        content: () => tabContent(findings, bucket),
        onTab: (tab) => {
          state.tab = tab;
          redraw();
        },
      });
      return h(doc, 'div', { class: 'page bucket-page' }, head, scroll('bucket', body));
    }
    return [
      state.method && h(doc, 'aside', { class: 'side', 'aria-label': 'Method & limitations' },
        scroll('side', methodView(doc, findings, state.method, (tab) => {
          state.method = tab;
          redraw();
        }))),
      h(doc, 'div', { class: 'page' }, scroll('list', [
        label(),
        listView(doc, filters, findings, listNav(findings)),
        methodLink(),
      ])),
    ];
  };

  redraw = () => {
    const hadFocus = root.activeElement !== null;
    // The picker belongs to its bucket's Breakdown: another bucket or tab closes it.
    if (picker && (picker.at !== state.selected || state.tab !== 'breakdown' || input.status().status !== 'ready')) closePicker({ draw: false });
    // Each scrolling part keeps its place, as long as it is the same part: the list, the side panel, or a bucket's page.
    const scrolled = new Map([...container.querySelectorAll<HTMLElement>('[data-scroll]')].map((part) => [part.dataset.scroll, part.scrollTop]));
    const focused = (root.activeElement as HTMLElement | null)?.closest?.<HTMLElement>('[data-key]')?.dataset.key;
    replace(doc, container, draw());
    for (const part of container.querySelectorAll<HTMLElement>('[data-scroll]')) part.scrollTop = scrolled.get(part.dataset.scroll) ?? 0;
    tooltip.redrawn();
    if (focused !== undefined) [...container.querySelectorAll<HTMLElement>('[data-key]')].find((element) => element.dataset.key === focused)?.focus({ preventScroll: true });
    // What had focus is gone, or is now disabled: the popover takes it, so ← and → still reach the panel.
    if (hadFocus && !root.activeElement) surface.focus({ preventScroll: true });
  };
  redraw();
  const stop = input.subscribe(redraw);

  // Escape inside the popover shuts the side panel first; the kernel closes the popover on the next.
  const onEscape = (event: Event) => {
    if ((event as KeyboardEvent).key !== 'Escape') return;
    if (picker) {
      event.preventDefault();
      closePicker({ refocus: true });
      return;
    }
    if (menu !== undefined) {
      event.preventDefault();
      const key = menu;
      menu = undefined;
      redraw();
      container.querySelector<HTMLElement>(`[data-key="${key}"]`)?.focus({ preventScroll: true });
      return;
    }
    if (state.method === undefined || current) return;
    event.preventDefault();
    state.method = undefined;
    redraw();
    container.querySelector<HTMLElement>('[data-key="method"]')?.focus({ preventScroll: true });
  };
  root.addEventListener('keydown', onEscape);
  // A press outside the open menu shuts it, on the page as in the panel.
  const onPress = (event: Event) => {
    // A press outside the picker shuts it too; one on its own button toggles it there.
    if (picker) {
      const path = event.composedPath();
      const button = container.querySelector(`[data-key="${picker.key}"]`);
      if (!path.includes(picker.element) && !(button && path.includes(button))) {
        const { dismiss } = picker;
        closePicker();
        dismiss();
      }
    }
    if (menu === undefined || event.composedPath().some((target) => (target as Element).classList?.contains('menu-wrap'))) return;
    menu = undefined;
    redraw();
  };
  doc.addEventListener('pointerdown', onPress, true);

  // ← and → step through the buckets while one is shown and focus is in the popover, unless a field has the keys.
  const onKey = (event: KeyboardEvent) => {
    if (!current || event.altKey || event.ctrlKey || event.metaKey || (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight')) return;
    const path = event.composedPath();
    if (!path.includes(surface)) return;
    if ((path[0] as Element | undefined)?.closest?.('input, textarea, select, [contenteditable], [role="tab"]')) return;
    if (picker && path.includes(picker.element)) return;
    event.preventDefault();
    step(event.key === 'ArrowLeft' ? -1 : 1);
  };
  doc.addEventListener('keydown', onKey);
  return () => {
    stop();
    closePicker({ draw: false });
    root.removeEventListener('keydown', onEscape);
    doc.removeEventListener('pointerdown', onPress, true);
    doc.removeEventListener('keydown', onKey);
    tooltip.dispose();
  };
}
