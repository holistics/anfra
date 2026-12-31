/**
 * Method & limitations, the side panel the list opens on its left: how a bucket is flagged, in
 * the three steps Details works through for one bucket, with a key to the gauges; and what the
 * method doesn't cover, the general limits and those this chart's findings raise. Two tabs.
 */
import { h } from '../inspect/view';
import { LEAD_IN } from './detect';
import {
  grainWord, periodLabel, type Findings,
} from './findings';
import type { MethodTab } from './state';

export const METHOD_STYLES = `
/* Laid out as the list beside it: the label on its 28px row, the title 12px under it, and the
   first line where the list's head is (under the title's 20px dates and the 4px gaps either side). */
.method-head { display: grid; gap: 12px; margin-bottom: 28px; }
.method-title { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.method-title h2 { margin: 0; font: var(--anfra-type-title); }
.method-intro { margin: 0; }
.method-steps { display: grid; gap: 12px; margin: 0; padding: 0; list-style: none; }
.method-step { display: flex; gap: 8px; align-items: flex-start; }
.method-step .num { flex: none; display: inline-grid; place-items: center; width: 20px; height: 20px; border-radius: var(--anfra-radius-pill); background: var(--anfra-color-bg-sunken); color: var(--anfra-color-fg-weak); font: var(--anfra-type-caption); font-weight: 500; }
.method-step-t, .limit-t { display: block; font: var(--anfra-type-label); }
.method-step-d, .limit-d { display: block; color: var(--anfra-color-fg-weak); }
.method-key { padding: 20px 12px 12px; border-radius: var(--anfra-radius-lg); background: var(--anfra-color-bg-sunken); }
.method-key .gauge { margin: 0 12px; }
.method-caps { position: relative; height: 16px; margin: 12px 12px 0; color: var(--anfra-color-muted); font: var(--anfra-type-caption); }
.method-caps span { position: absolute; top: 0; transform: translateX(-50%); white-space: nowrap; }
.limits { display: grid; gap: 16px; margin: 0; padding: 0; list-style: none; }
`;

/** A grain's change, as a word: "the average weekly change". */
const ADVERB: Record<NonNullable<Findings['grain']>, string> = {
  day: 'daily', week: 'weekly', month: 'monthly', quarter: 'quarterly', year: 'yearly',
};

/** Where the key's gauge puts its range, expected value and flagged bucket, along its width. */
const KEY = { from: 25, to: 75, expected: 50, flagged: 88 };

const capitalized = (text: string) => `${text[0]?.toUpperCase() ?? ''}${text.slice(1)}`;

/** The Method tab: a line on the method, its three steps, and a key to the gauges. */
function methodTab (doc: Document, findings: Findings): HTMLElement {
  const one = grainWord(findings.grain);
  const many = grainWord(findings.grain, 2);
  const measure = findings.measureLabel.toLowerCase();
  const adverb = findings.grain ? ADVERB[findings.grain] : `${one}-to-${one}`;
  const steps: [string, string][] = [
    ['Expected value', `The previous ${one}'s ${measure} plus the average ${adverb} change`],
    ['Expected range', `The expected value ± ${findings.k} usual swings. A usual swing (standard deviation) is how far ${many} usually land from the expected value.`],
    ['Flag', `A ${one} more than ${findings.k} usual swings off the expected value is flagged`],
  ];
  return h(doc, 'div', { class: 'tab-body', role: 'tabpanel' },
    h(doc, 'p', { class: 'method-intro' }, `${capitalized(many)} are flagged with the z-score method`),
    h(doc, 'ol', { class: 'method-steps' }, steps.map(([title, text], index) => h(doc, 'li', { class: 'method-step' },
      h(doc, 'span', { class: 'num' }, String(index + 1)),
      h(doc, 'span', {}, h(doc, 'span', { class: 'method-step-t' }, title), h(doc, 'span', { class: 'method-step-d' }, text))))),
    h(doc, 'div', { class: 'method-key', role: 'img', 'aria-label': `Key: the expected range as a band, the expected value as a tick, a flagged ${one} as a dot outside it` },
      h(doc, 'div', { class: 'gauge' },
        h(doc, 'span', { class: 'track' }),
        h(doc, 'span', { class: 'range', style: `left: ${KEY.from}%; right: ${100 - KEY.to}%` }),
        h(doc, 'span', { class: 'expected', style: `left: ${KEY.expected}%` }),
        h(doc, 'span', { class: 'actual', style: `left: ${KEY.flagged}%` })),
      h(doc, 'div', { class: 'method-caps', 'aria-hidden': 'true' },
        h(doc, 'span', { style: `left: ${KEY.expected}%` }, 'Expected range'),
        h(doc, 'span', { style: `left: ${KEY.flagged}%` }, `Flagged ${one}`))));
}

/** The Limitations tab: what the method doesn't cover, each with a short title. */
function limitationsTab (doc: Document, findings: Findings): HTMLElement {
  const one = grainWord(findings.grain);
  const many = grainWord(findings.grain, 2);
  const limits: [string, string][] = [
    ['Early data points', `The first ${LEAD_IN} ${many} of the series aren't checked, because there is too little history before them`],
    ['The whole history', `The expected range draws on every ${one} back to the start of the series. The chart's date range sets only which ${many} are shown.`],
  ];
  if (findings.widenedBy) {
    limits.push(['A widened range', `The flag in ${periodLabel(findings.widenedBy, findings.grain)} widened the expected range for every ${one} after it, so milder changes later may not be flagged`]);
  }
  limits.push(findings.seasonal
    ? ['No seasonality', `Flags fall in ${findings.seasonal} of different years. The method doesn't know about seasons, so this may be a yearly pattern rather than a surprise.`]
    : ['No seasonality', "The method doesn't know about seasons or holidays, so a peak that repeats every year can be flagged"]);
  limits.push(['Not the cause', `It finds which ${many} are unusual, not why. Break a ${one} down by fields to see where it changed.`]);
  return h(doc, 'div', { class: 'tab-body', role: 'tabpanel' },
    h(doc, 'ul', { class: 'limits' }, limits.map(([title, text]) => h(doc, 'li', {},
      h(doc, 'span', { class: 'limit-t' }, title), h(doc, 'span', { class: 'limit-d' }, text)))));
}

const TABS: [MethodTab, string][] = [['method', 'Method'], ['limitations', 'Limitations']];

/** Method & limitations, on `tab`; `onTab` hears the reader pick the other. */
export function methodView (doc: Document, findings: Findings, tab: MethodTab, onTab: (tab: MethodTab) => void): HTMLElement[] {
  const many = grainWord(findings.grain, 2);
  return [
    h(doc, 'div', { class: 'method-head' },
      h(doc, 'div', { class: 'label-row' }, h(doc, 'p', { class: 'panel-label' }, 'Method & limitations')),
      h(doc, 'div', { class: 'method-title' },
        h(doc, 'h2', {}, `How ${many} are flagged`),
        h(doc, 'div', { class: 'a-tabs', 'data-size': 'sm', role: 'tablist', 'aria-label': 'Method & limitations' },
          TABS.map(([id, label]) => h(doc, 'button', {
            type: 'button', class: 'a-tab', role: 'tab', 'aria-selected': String(id === tab), 'data-key': `method:${id}`, onclick: () => onTab(id),
          }, label))))),
    tab === 'method' ? methodTab(doc, findings) : limitationsTab(doc, findings),
  ];
}
