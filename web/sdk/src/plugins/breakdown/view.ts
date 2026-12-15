/**
 * The breakdown popover's content, in two views. The panel lists the query's breakdowns, each a
 * field box that opens the picker to change it, with a remove button when the chart can draw fewer,
 * an add button when it can draw more, and Back, Forward and Reset over what the reader changed. The
 * picker lists the dataset's dimensions to pick one: suggested fields first, then every model's,
 * searchable, with those the query has already greyed out. Framework-free DOM in the popover's
 * shadow root, on anfra-design's class layer. It changes nothing itself: the panel's methods are the
 * frame half's.
 */
import { COMPONENT_STYLES } from '../inspect/components';
import {
  h, icon, replace, type IconName,
} from '../inspect/view';
import {
  matchesSearch, type Breakdown, type Change, type FieldOption, type PickerOptions, type PickerPurpose,
} from './model';

/** What the panel shows of the query now. */
export interface PanelState {
  breakdowns: Breakdown[];
  canAdd: boolean;
  canRemove: boolean;
  applied: readonly Change[];
  undone: readonly Change[];
  /** The query is running with the last change. */
  running: boolean;
  /** Why its last run failed, if it did. */
  error?: string;
}

/** What the view reads and does, over one query. */
export interface BreakdownPanel {
  title: string;
  state: () => PanelState;
  options: (purpose: PickerPurpose) => PickerOptions;
  change: (breakdown: Breakdown, option: FieldOption) => void;
  add: (option: FieldOption) => void;
  remove: (breakdown: Breakdown) => void;
  back: (steps?: number) => void;
  forward: (steps?: number) => void;
  reset: () => void;
  /** Calls the listener when the query or the history changes; returns what stops it. */
  subscribe: (listener: () => void) => () => void;
}

const STYLES = `
:host { display: block; width: 300px; color: var(--anfra-color-text-default, var(--anfra-color-fg)); font: var(--anfra-type-body, 400 0.875rem/1.25rem var(--anfra-font, system-ui, sans-serif)); }
* { box-sizing: border-box; }
[hidden] { display: none !important; }
.bd { display: flex; flex-direction: column; gap: 8px; padding: 12px; }
.head { display: flex; align-items: center; gap: 4px; min-height: 24px; }
.title { flex: 1; font: var(--anfra-type-label, 500 0.875rem/1.25rem var(--anfra-font, system-ui, sans-serif)); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.caption { font: var(--anfra-type-caption, 400 0.75rem/1rem var(--anfra-font, system-ui, sans-serif)); color: var(--anfra-color-text-weak, var(--anfra-color-fg-weak)); }
.muted { color: var(--anfra-color-text-placeholder, var(--anfra-color-muted)); }
.row { display: flex; align-items: center; gap: 4px; }
.field { flex: 1; min-width: 0; display: flex; align-items: center; gap: 6px; height: 32px; padding: 0 8px; text-align: left; cursor: pointer;
  border: 1px solid var(--anfra-color-border-default, var(--anfra-color-border)); border-radius: var(--anfra-radius-lg, var(--anfra-radius, 8px));
  background: var(--anfra-color-background-default, var(--anfra-color-bg)); color: inherit; font: inherit; }
.field:disabled { cursor: default; color: var(--anfra-color-text-weak, var(--anfra-color-fg-weak)); }
.field:hover:not(:disabled) { background: var(--anfra-color-background-hover, var(--anfra-color-hover)); }
.field .name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.field .model { color: var(--anfra-color-text-placeholder, var(--anfra-color-muted)); margin-right: 4px; }
.status { font: var(--anfra-type-caption, 400 0.75rem/1rem var(--anfra-font, system-ui, sans-serif)); }
.status.error { color: var(--anfra-color-text-danger-default, var(--anfra-color-danger)); }
.history { display: flex; flex-direction: column; gap: 2px; margin: 0; padding: 0; list-style: none; max-height: 140px; overflow: auto; }
.history button { width: 100%; text-align: left; padding: 2px 6px; border: 0; border-radius: var(--anfra-radius-md, 6px); background: transparent; color: inherit; cursor: pointer;
  font: var(--anfra-type-caption, 400 0.75rem/1rem var(--anfra-font, system-ui, sans-serif)); }
.history button:hover { background: var(--anfra-color-background-hover, var(--anfra-color-hover)); }
.history button[aria-current="step"] { background: var(--anfra-color-background-active, var(--anfra-color-active)); font-weight: 500; }
.history .undone { color: var(--anfra-color-text-placeholder, var(--anfra-color-muted)); }
hr { width: 100%; margin: 0; border: 0; border-top: 1px solid var(--anfra-color-border-default, var(--anfra-color-border)); }
.list { display: flex; flex-direction: column; max-height: 320px; overflow: auto; }
.group-label { padding: 6px 6px 2px; font: var(--anfra-type-caption, 400 0.75rem/1rem var(--anfra-font, system-ui, sans-serif)); font-weight: 500; color: var(--anfra-color-text-weak, var(--anfra-color-fg-weak)); }
details > summary { display: flex; align-items: center; gap: 6px; padding: 4px 6px; cursor: pointer; list-style: none; border-radius: var(--anfra-radius-md, 6px); }
details > summary::-webkit-details-marker { display: none; }
details > summary:hover { background: var(--anfra-color-background-hover, var(--anfra-color-hover)); }
details > summary .icon { transition: transform 120ms; transform: rotate(-90deg); }
details[open] > summary .icon { transform: none; }
.option { display: flex; align-items: center; gap: 6px; width: 100%; padding: 4px 6px 4px 22px; border: 0; border-radius: var(--anfra-radius-md, 6px); background: transparent; color: inherit; font: inherit; text-align: left; cursor: pointer; }
.option.flat { padding-left: 6px; }
.option:hover:not(:disabled) { background: var(--anfra-color-background-hover, var(--anfra-color-hover)); }
.option:disabled { cursor: default; color: var(--anfra-color-text-disabled, var(--anfra-color-muted)); }
.option .name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.option .model { color: var(--anfra-color-text-placeholder, var(--anfra-color-muted)); margin-right: 4px; }
.empty { padding: 12px 6px; text-align: center; }
.danger { color: var(--anfra-color-text-danger-default, var(--anfra-color-danger)); }
`;

const TYPE_ICONS: Record<string, IconName> = {
  text: 'type-text', string: 'type-text', number: 'type-number', date: 'type-date', datetime: 'type-datetime', timestamp: 'type-datetime', truefalse: 'type-truefalse', boolean: 'type-truefalse',
};
const typeIcon = (doc: Document, type: string) => icon(doc, TYPE_ICONS[type] ?? 'dimension', 14);

const button = (variant: string, size: string, attributes: Record<string, string | boolean | ((event: Event) => void) | undefined> = {}) => ({
  type: 'button', class: 'a-button', 'data-variant': variant, 'data-size': size, ...attributes,
});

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
      state.canAdd && h(doc, 'button', button('ghost', 'icon-xs', {
        title: 'Add breakdown', 'aria-label': 'Add breakdown', 'data-testid': 'breakdown-add', onclick: () => { picking = { kind: 'add' }; search = ''; draw(); },
      }), icon(doc, 'plus', 12)),
    );
    const rows = state.breakdowns.length
      ? state.breakdowns.map((breakdown) => [h(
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
          icon(doc, 'dimension', 14),
          h(doc, 'span', { class: 'name' }, breakdown.modelLabel && h(doc, 'span', { class: 'model' }, breakdown.modelLabel), breakdown.label),
          !breakdown.locked && icon(doc, 'chevron', 12),
        ),
        state.canRemove && !breakdown.locked && h(doc, 'button', button('ghost', 'icon-xs', {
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
      h(doc, 'button', button('ghost', 'xs', { disabled: !applied.length, 'data-testid': 'breakdown-reset', onclick: () => panel.reset() }), icon(doc, 'reload', 12), 'Reset'),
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
    replace(doc, shell, head, rows, status, changed && h(doc, 'hr'), controls, steps);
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
          else panel.add(option);
          draw();
        },
      },
      typeIcon(doc, option.type),
      h(doc, 'span', { class: 'name' }, flat && h(doc, 'span', { class: 'model' }, option.modelLabel), option.label),
      option.excluded && icon(doc, 'check', 12),
    );
  }

  function drawPicker (purpose: PickerPurpose): void {
    const options = panel.options(purpose);
    const title = purpose.kind === 'change' ? `Change ${purpose.breakdown.label} to` : 'Add breakdown';
    const head = h(
      doc,
      'div',
      { class: 'head' },
      h(doc, 'button', button('ghost', 'icon-xs', {
        title: 'Back to the breakdowns', 'aria-label': 'Back to the breakdowns', 'data-testid': 'breakdown-picker-close', onclick: () => { picking = undefined; draw(); },
      }), h(doc, 'span', { style: 'display: inline-flex; transform: rotate(180deg)' }, icon(doc, 'chevron', 12))),
      h(doc, 'span', { class: 'title' }, title),
    );
    const input = h(doc, 'input', {
      class: 'a-input', type: 'search', placeholder: 'Search fields', 'aria-label': 'Search fields', 'data-testid': 'breakdown-search', value: search,
    }) as HTMLInputElement;
    const list = h(doc, 'div', { class: 'list', role: 'list' });
    const fill = () => {
      const searching = search.trim() !== '';
      const suggested = searching ? [] : options.suggested;
      const groups = options.groups
        .map((group) => ({ ...group, fields: group.fields.filter((option) => matchesSearch(option, search)) }))
        .filter((group) => group.fields.length);
      replace(
        doc,
        list,
        suggested.length > 0 && [h(doc, 'div', { class: 'group-label' }, 'Suggested fields'), suggested.map((option) => optionButton(option, true)), h(doc, 'hr')],
        groups.length
          ? [
            h(doc, 'div', { class: 'group-label' }, 'All fields'),
            groups.map((group, i) => h(
              doc,
              'details',
              // Every group is open while searching, and the first when nothing is suggested.
              { open: searching || (i === 0 && !suggested.length) },
              h(doc, 'summary', {}, icon(doc, 'chevron', 12), icon(doc, 'model', 14), group.label),
              group.fields.map((option) => optionButton(option, false)),
            )),
          ]
          : h(doc, 'div', { class: 'empty caption muted' }, searching ? `No field matches "${search.trim()}".` : 'This dataset has no field to break down by.'),
      );
    };
    input.addEventListener('input', () => { search = input.value; fill(); });
    fill();
    const footer = purpose.kind === 'change' && panel.state().canRemove && [
      h(doc, 'hr'),
      h(doc, 'button', button('ghost', 'sm', {
        class: 'a-button danger',
        'data-testid': 'breakdown-picker-remove',
        onclick: () => { picking = undefined; panel.remove(purpose.breakdown); draw(); },
      }), icon(doc, 'close', 12), 'Remove breakdown'),
    ];
    replace(doc, shell, head, input, list, footer);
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
