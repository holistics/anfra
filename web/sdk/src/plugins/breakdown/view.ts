/**
 * The breakdown popover's content, in two views. The panel lists the query's breakdowns, each a
 * field box that opens the picker to change it, with a remove button when the chart draws without it,
 * an add button for each place the chart has for one more, and Back, Forward and Reset over what the reader changed. The
 * picker lists the dataset's dimensions to pick one: suggested fields first, then every model's,
 * searchable, with those that can't be picked greyed out and saying why. Framework-free DOM in the popover's
 * shadow root, on anfra-design's class layer. It changes nothing itself: the panel's methods are the
 * frame half's.
 */
import { COMPONENT_STYLES } from '../inspect/components';
import {
  h, icon, replace, type IconName,
} from '../inspect/view';
import {
  kindRule, matchesSearch, type Breakdown, type Change, type FieldOption, type Opening, type PickerOptions, type PickerPurpose,
} from './model';

/** What the panel shows of the query now. */
export interface PanelState {
  breakdowns: Breakdown[];
  /** Where the chart takes one more. */
  openings: readonly Opening[];
  applied: readonly Change[];
  undone: readonly Change[];
  /** The query is running with the last change. */
  running: boolean;
  /** Why its last run failed, if it did. */
  error?: string;
}

/** What the view reads and does, over one query. */
export interface BreakdownPanel {
  /** The dataset's label: whose fields the picker lists. */
  dataset: string;
  state: () => PanelState;
  options: (purpose: PickerPurpose) => PickerOptions;
  change: (breakdown: Breakdown, option: FieldOption) => void;
  add: (option: FieldOption, opening: Opening) => void;
  remove: (breakdown: Breakdown) => void;
  back: (steps?: number) => void;
  forward: (steps?: number) => void;
  reset: () => void;
  /** Calls the listener when the query or the history changes; returns what stops it. */
  subscribe: (listener: () => void) => () => void;
}

const BODY = 'var(--anfra-type-body, 400 0.875rem/1.25rem var(--anfra-font, system-ui, sans-serif))';
const LABEL = 'var(--anfra-type-label, 500 0.875rem/1.25rem var(--anfra-font, system-ui, sans-serif))';
const CAPTION = 'var(--anfra-type-caption, 400 0.75rem/1rem var(--anfra-font, system-ui, sans-serif))';
const MUTED = 'var(--anfra-color-text-placeholder, var(--anfra-color-muted))';
const HOVER = 'var(--anfra-color-background-hover, var(--anfra-color-hover))';
const RULE = '1px solid var(--anfra-color-border-default, var(--anfra-color-border))';
const RADIUS = 'var(--anfra-radius-md, 6px)';

/**
 * The picker's list, in px: the least it takes (the suggestions, and a model under them, so a reader
 * sees there is more), the most, and what stays free under it.
 */
const LIST = { least: 232, most: 360 };
const ROOM_BELOW = 24;

/** 320px wide, as ./frame.ts places it. */
const STYLES = `
:host { display: block; width: 320px; max-width: 100%; color: var(--anfra-color-text-default, var(--anfra-color-fg)); font: ${BODY}; }
* { box-sizing: border-box; }
[hidden] { display: none !important; }
.bd { display: flex; flex-direction: column; gap: 8px; padding: 12px; }
.head { display: flex; align-items: center; gap: 8px; min-height: 24px; padding: 0 4px; }
.title { flex: 1 0 auto; max-width: 100%; font: ${LABEL}; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.dataset { flex: 0 1 auto; min-width: 0; display: inline-flex; align-items: center; gap: 4px; color: ${MUTED}; }
.dataset span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.caption { font: ${CAPTION}; padding: 0 4px; }
.muted, .model { color: ${MUTED}; }
.icon { flex: none; }
.field .icon, .option .icon, .dataset .icon, .search .icon, summary .icon { color: ${MUTED}; }
.row { display: flex; align-items: center; gap: 4px; }
.field { flex: 1; min-width: 0; display: flex; align-items: center; gap: 8px; height: 32px; padding: 0 10px; text-align: left; cursor: pointer;
  border: 1px solid var(--anfra-color-border-strong); border-radius: var(--anfra-radius-lg, var(--anfra-radius, 10px));
  background: var(--anfra-color-background-default, var(--anfra-color-bg)); color: inherit; font: inherit; }
.field:disabled { cursor: default; color: ${MUTED}; }
.field:hover:not(:disabled) { background: ${HOVER}; }
.name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.model { margin-right: 4px; }
.add { align-self: flex-start; }
.status.error { color: var(--anfra-color-text-danger-default, var(--anfra-color-danger)); }
.history { display: flex; flex-direction: column; gap: 2px; margin: 0; padding: 0; list-style: none; max-height: 140px; overflow: auto; }
.history button { width: 100%; text-align: left; padding: 4px 8px; border: 0; border-radius: ${RADIUS}; background: transparent; color: inherit; cursor: pointer; font: ${CAPTION}; }
.history button:hover { background: ${HOVER}; }
.history button[aria-current="step"] { background: var(--anfra-color-background-active, var(--anfra-color-active)); font-weight: 500; }
.history .undone { color: ${MUTED}; }
hr { width: 100%; margin: 0; border: 0; border-top: ${RULE}; }
.search { display: flex; align-items: center; gap: 8px; }
.search input { flex: 1; min-width: 0; padding: 0; border: 0; outline: none; background: transparent; color: inherit; font: inherit; }
.search input::placeholder { color: ${MUTED}; }
.list { display: flex; flex-direction: column; max-height: 360px; overflow: auto; }
.list hr { flex: none; margin: 8px 0; }
.group-label { padding: 4px 4px 4px; font: ${LABEL}; }
summary { display: flex; align-items: center; gap: 8px; height: 32px; padding: 0 8px; cursor: pointer; list-style: none; border-radius: ${RADIUS}; font: ${LABEL}; }
summary::-webkit-details-marker { display: none; }
summary:hover { background: ${HOVER}; }
summary .chevron { display: inline-flex; transition: transform 160ms; }
details[open] > summary .chevron { transform: rotate(90deg); }
@media (prefers-reduced-motion: reduce) { summary .chevron { transition: none; } }
summary:focus-visible, .option:focus-visible, .history button:focus-visible { outline: 2px solid var(--anfra-color-focus-ring-default, var(--anfra-color-accent)); outline-offset: -2px; }
.option { display: flex; align-items: center; gap: 8px; width: 100%; min-height: 32px; padding: 0 8px 0 32px; border: 0; border-radius: ${RADIUS}; background: transparent; color: inherit; font: inherit; text-align: left; cursor: pointer; }
.option.flat { padding-left: 8px; }
.option:hover:not(:disabled) { background: ${HOVER}; }
.option:disabled { cursor: default; color: var(--anfra-color-text-disabled, var(--anfra-color-muted)); }
.empty { padding: 12px 8px; text-align: center; }
.danger { color: var(--anfra-color-text-danger-default, var(--anfra-color-danger)); }
`;

const TYPE_ICONS: Record<string, IconName> = {
  text: 'type-text', string: 'type-text', number: 'type-number', date: 'type-date', datetime: 'type-datetime', timestamp: 'type-datetime', truefalse: 'type-truefalse', boolean: 'type-truefalse',
};
const typeIcon = (doc: Document, type: string) => icon(doc, TYPE_ICONS[type] ?? 'dimension', 16);

const button = (variant: string, size: string, attributes: Record<string, string | boolean | ((event: Event) => void) | undefined> = {}) => ({
  type: 'button', class: 'a-button', 'data-variant': variant, 'data-size': size, ...attributes,
});

/** What adding a breakdown there does to the chart. */
const addLabel = (opening: Opening) => (opening.slot === 'series' ? 'Split by' : 'Add breakdown');

/** Draw the popover's content into `root`; what it returns stops listening. */
export function view (root: ShadowRoot, panel: BreakdownPanel): () => void {
  const doc = root.ownerDocument;
  const style = h(doc, 'style');
  style.textContent = `${COMPONENT_STYLES}\n${STYLES}`;
  const shell = h(doc, 'div', { class: 'bd', 'data-testid': 'breakdown' });
  root.append(style, shell);

  /** The picker open, or none: the panel shows. */
  let picking: PickerPurpose | undefined;
  let search = '';

  function drawPanel (): void {
    const state = panel.state();
    const { applied, undone } = state;
    const head = h(
      doc,
      'div',
      { class: 'head' },
      h(doc, 'span', { class: 'title' }, 'Current breakdown'),
    );
    const adds = state.openings.map((opening) => h(doc, 'button', button('ghost', 'sm', {
      class: 'a-button add', 'data-testid': 'breakdown-add', onclick: () => { picking = { kind: 'add', opening }; search = ''; draw(); },
    }), icon(doc, 'plus', 12), addLabel(opening)));
    const rows = state.breakdowns.length
      ? state.breakdowns.map((breakdown) => [breakdown.slot?.name === 'series' && h(doc, 'div', { class: 'caption muted' }, 'Split by'), h(
        doc,
        'div',
        { class: 'row' },
        h(
          doc,
          'button',
          {
            type: 'button',
            class: 'field',
            title: breakdown.locked ?? `Change ${breakdown.label}`,
            disabled: Boolean(breakdown.locked),
            'data-testid': 'breakdown-field',
            onclick: () => { picking = { kind: 'change', breakdown }; search = ''; draw(); },
          },
          icon(doc, 'dimension', 16),
          h(doc, 'span', { class: 'name' }, breakdown.modelLabel && h(doc, 'span', { class: 'model' }, breakdown.modelLabel), breakdown.label),
          !breakdown.locked && icon(doc, 'chevron', 12),
        ),
        breakdown.removable && h(doc, 'button', button('ghost', 'icon-xs', {
          title: 'Remove breakdown', 'aria-label': `Remove ${breakdown.label}`, 'data-testid': 'breakdown-remove', onclick: () => panel.remove(breakdown),
        }), icon(doc, 'minus', 12)),
      ), breakdown.locked && h(doc, 'div', { class: 'caption muted', 'data-testid': 'breakdown-locked' }, breakdown.locked)])
      : [h(doc, 'div', { class: 'caption muted' }, 'This query has no breakdown.')];

    const status = (state.running && h(doc, 'div', { class: 'status muted', 'data-testid': 'breakdown-status' }, 'Updating the chart…'))
      || (state.error && h(doc, 'div', { class: 'status error', 'data-testid': 'breakdown-status' }, `The query failed with this breakdown: ${state.error} Go back to try another.`));

    const changed = applied.length + undone.length > 0;
    const controls = changed && h(
      doc,
      'div',
      { class: 'row' },
      h(doc, 'button', button('outline', 'xs', { disabled: !applied.length, 'data-testid': 'breakdown-back', onclick: () => panel.back() }), 'Back'),
      h(doc, 'button', button('outline', 'xs', { disabled: !undone.length, 'data-testid': 'breakdown-forward', onclick: () => panel.forward() }), 'Forward'),
      h(doc, 'span', { style: 'flex: 1' }),
      h(doc, 'button', button('ghost', 'xs', { disabled: !applied.length, 'data-testid': 'breakdown-reset', onclick: () => panel.reset() }), icon(doc, 'reload', 12), 'Reset breakdown'),
    );
    // Newest first: what can be redone on top, then the current step, then older ones, then the
    // query as written. A click goes to that step.
    const steps = changed && h(
      doc,
      'ol',
      { class: 'history', 'aria-label': 'Breakdown history', 'data-testid': 'breakdown-history' },
      [...undone].reverse().map((change, i) => h(doc, 'li', {}, h(doc, 'button', {
        type: 'button', class: 'undone', title: change.description, onclick: () => panel.forward(undone.length - i),
      }, change.label))),
      [...applied].reverse().map((change, i) => h(doc, 'li', {}, h(doc, 'button', {
        type: 'button', title: change.description, 'aria-current': i === 0 ? 'step' : undefined, onclick: () => panel.back(i),
      }, change.label))),
      h(doc, 'li', {}, h(doc, 'button', {
        type: 'button', 'aria-current': applied.length === 0 ? 'step' : undefined, onclick: () => panel.back(applied.length),
      }, 'As the app shows it')),
    );
    replace(doc, shell, head, rows, adds, status, changed && h(doc, 'hr'), controls, steps);
  }

  function optionButton (option: FieldOption, flat: boolean): HTMLElement {
    const purpose = picking!;
    return h(
      doc,
      'button',
      {
        type: 'button',
        class: flat ? 'option flat' : 'option',
        disabled: Boolean(option.excluded),
        title: option.excluded ?? `${option.modelLabel} ${option.label}`,
        'data-testid': 'breakdown-option',
        onclick: () => {
          picking = undefined;
          if (purpose.kind === 'change') panel.change(purpose.breakdown, option);
          else panel.add(option, purpose.opening);
          draw();
        },
      },
      typeIcon(doc, option.type),
      h(doc, 'span', { class: 'name' }, flat && h(doc, 'span', { class: 'model' }, option.modelLabel), option.label),
      option.used && icon(doc, 'check', 16),
    );
  }

  function drawPicker (purpose: PickerPurpose): void {
    const options = panel.options(purpose);
    // With several breakdowns, the title says which one the reader is changing.
    const several = panel.state().breakdowns.length > 1;
    const changing = purpose.kind === 'change' && several ? `Change ${purpose.breakdown.label} to` : 'Break down by';
    const title = purpose.kind === 'change' ? changing : addLabel(purpose.opening);
    const head = h(
      doc,
      'div',
      { class: 'head' },
      h(doc, 'button', button('ghost', 'icon-xs', {
        title: 'Back to the breakdowns', 'aria-label': 'Back to the breakdowns', 'data-testid': 'breakdown-picker-close', onclick: () => { picking = undefined; draw(); },
      }), h(doc, 'span', { style: 'display: inline-flex; transform: rotate(180deg)' }, icon(doc, 'chevron', 12))),
      h(doc, 'span', { class: 'title' }, title),
      h(doc, 'span', { class: 'dataset', title: panel.dataset, 'data-testid': 'breakdown-dataset' }, icon(doc, 'dataset', 16), h(doc, 'span', {}, panel.dataset)),
    );
    const input = h(doc, 'input', {
      type: 'search', placeholder: 'Search fields', 'aria-label': 'Search fields', 'data-testid': 'breakdown-search', value: search,
    }) as HTMLInputElement;
    // Why some fields are greyed out, for a reader who can't hover one to read it.
    const limited = options.groups.some((group) => group.fields.some((option) => option.excluded && !option.used));
    const rule = limited && h(doc, 'div', { class: 'caption muted', 'data-testid': 'breakdown-rule' }, kindRule(purpose));
    const list = h(doc, 'div', { class: 'list', role: 'list' });
    const fill = () => {
      const searching = search.trim() !== '';
      const suggested = searching ? [] : options.suggested;
      const groups = options.groups
        .map((group) => ({ ...group, fields: group.fields.filter((option) => matchesSearch(option, search)) }))
        .filter((group) => group.fields.length);
      const first = Math.max(0, groups.findIndex((group) => group.fields.some((option) => !option.excluded)));
      replace(
        doc,
        list,
        suggested.length > 0 && [h(doc, 'div', { class: 'group-label' }, 'Suggested fields'), suggested.map((option) => optionButton(option, true)), h(doc, 'hr')],
        groups.length
          ? groups.map((group, i) => h(
              doc,
              'details',
              // Every group is open while searching, and when nothing is suggested, the first with
              // a field to pick.
              { open: searching || (i === first && !suggested.length) },
              h(doc, 'summary', {}, h(doc, 'span', { class: 'chevron' }, icon(doc, 'chevron', 16)), icon(doc, 'model', 16), h(doc, 'span', { class: 'name' }, group.label)),
              group.fields.map((option) => optionButton(option, false)),
            ))
          : h(doc, 'div', { class: 'empty caption muted' }, searching ? `No field matches "${search.trim()}".` : 'This dataset has no field to break down by.'),
      );
    };
    input.addEventListener('input', () => { search = input.value; fill(); });
    fill();
    const footer = purpose.kind === 'change' && purpose.breakdown.removable && [
      h(doc, 'hr'),
      h(doc, 'button', button('ghost', 'sm', {
        class: 'a-button danger',
        'data-testid': 'breakdown-picker-remove',
        onclick: () => { picking = undefined; panel.remove(purpose.breakdown); draw(); },
      }), icon(doc, 'close', 12), 'Remove breakdown'),
    ];
    replace(doc, shell, head, h(doc, 'label', { class: 'a-input search' }, icon(doc, 'search', 16), input), rule, list, footer);
    // As tall as fits below it, so opening the picker doesn't move the popover; where even the least
    // doesn't fit, the popover moves.
    const room = (doc.defaultView?.innerHeight ?? 0) - list.getBoundingClientRect().top - ROOM_BELOW;
    list.style.maxHeight = `${Math.max(LIST.least, Math.min(LIST.most, room))}px`;
    input.focus();
  }

  function draw (): void {
    if (picking) drawPicker(picking);
    else drawPanel();
  }

  draw();
  // The query's state (running, failed) and the history redraw the panel; the picker stays as it
  // is while the reader searches.
  return panel.subscribe(() => { if (!picking) drawPanel(); });
}
