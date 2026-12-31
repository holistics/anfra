/**
 * "Break down by", the field picker Break down opens: a popover under the button, not a modal. The
 * dataset's models as a folded tree with a search and a count of the fields picked in each, then
 * the count picked, Clear and Break down. The panel places it and closes it (./panel.ts).
 *
 * Clearing every field is a pick too: with a breakdown on the page, the button reads Remove
 * breakdown and takes it off; and a press outside, which drops other changes to the ticks, keeps
 * this one, as the reader emptied the list to have nothing.
 */
import { h, icon } from '../inspect/view';
import type { FieldGroup } from './breakdown';

/**
 * The picker's styles, in the panel's stylesheet. It is as wide as a menu of fields and as tall as
 * its content, up to the room there is (the panel sets `max-height`); the list scrolls past that.
 */
export const FIELD_PICKER_STYLES = `
/* Outside the panel's .anomalies, so it sets the body role itself rather than inherit the shared stylesheet's 13px base. */
.fp { position: fixed; z-index: 20; display: flex; flex-direction: column; width: 320px; max-width: calc(100vw - 16px); border-radius: var(--anfra-radius-xl); background: var(--anfra-color-bg); box-shadow: var(--anfra-e2); color: var(--anfra-color-fg); font: var(--anfra-type-body); }
.fp-head { flex: none; display: flex; align-items: center; gap: 8px; padding: 12px; }
.fp-head h3 { flex: none; margin: 0; font: var(--anfra-type-label); }
.fp-ds { display: flex; align-items: center; gap: 4px; min-width: 0; margin-left: auto; color: var(--anfra-color-muted); }
.fp-ds > svg { flex: none; }
.fp-ds > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fp-search { flex: none; padding: 0 12px; }
.fp-search .a-input { width: 100%; font: var(--anfra-type-body); }
.fp-list { flex: 1; min-height: 0; overflow: auto; margin-top: 4px; padding: 0 12px 8px; }
.fp-group summary { display: flex; align-items: center; gap: 8px; min-height: 32px; padding: 0 8px; border-radius: var(--anfra-radius-md); font: var(--anfra-type-label); cursor: pointer; list-style: none; }
.fp-group summary::-webkit-details-marker { display: none; }
.fp-group summary > .chev, .fp-group summary > .model { flex: none; display: inline-flex; }
.fp-group summary > .chev { color: var(--anfra-color-muted); transition: transform 160ms var(--anfra-ease-out); /* hover's duration, as the class layer writes it */ }
.fp-group[open] summary > .chev { transform: rotate(90deg); }
.fp-group summary:hover { background: var(--anfra-color-hover); }
.fp-group summary:focus-visible { outline: 2px solid var(--anfra-color-accent); outline-offset: -2px; }
/* A model's count: a plain muted number, shown when a field of it is ticked. */
.fp-count { margin-left: auto; color: var(--anfra-color-muted); font: var(--anfra-type-body); font-variant-numeric: tabular-nums; }
.fp-count:empty { display: none; }
.fp-field { display: flex; align-items: center; gap: 8px; min-height: 32px; padding: 0 8px 0 32px; border-radius: var(--anfra-radius-md); cursor: pointer; }
.fp-field:hover { background: var(--anfra-color-hover); }
.fp-field input { flex: none; width: 16px; height: 16px; margin: 0; accent-color: var(--anfra-color-accent); }
.fp-field[data-fixed] { cursor: default; color: var(--anfra-color-muted); }
.fp-field .why { margin-left: auto; font: var(--anfra-type-caption); }
.fp-empty, .fp-none { margin: 0; padding: 8px; color: var(--anfra-color-muted); }
.fp-foot { flex: none; display: flex; align-items: center; gap: 4px; padding: 8px 12px; border-top: 1px solid var(--anfra-color-border); }
.fp-foot .picked { color: var(--anfra-color-muted); font-variant-numeric: tabular-nums; }
/* Clear: a text button in the link colour, no fill. */
.fp-clear { height: 32px; padding: 0 8px; border: 0; border-radius: var(--anfra-radius-md); background: none; color: var(--anfra-color-accent); font: var(--anfra-type-label); cursor: pointer; }
.fp-clear:hover { color: color-mix(in oklab, var(--anfra-color-accent) 70%, var(--anfra-color-fg)); }
.fp-clear:focus-visible { outline: 2px solid var(--anfra-color-accent); outline-offset: -2px; }
.fp-foot .gap { flex: 1; }
`;

/** What the reader picks fields from: the chart's dataset, its text fields by model, and those picked last time. */
export interface FieldChoice {
  /** The dataset's name, as the reader knows it. */
  dataset: string;
  catalog: FieldGroup[];
  /** The fields picked before, in the order they were ticked. */
  picked: string[];
}

/** The field picker, and what the panel calls when a press outside closes it. */
export interface FieldPicker {
  element: HTMLElement;
  /** Closed by a press outside: hands `done` no fields when the reader cleared them all, and nothing else. */
  dismiss: () => void;
}

/**
 * The picker on `choice`; `done` hears the fields picked, in the order they were ticked, on Break
 * down, or none once the reader cleared them. `shown`: the bucket has a breakdown on the page, which
 * no fields takes off.
 */
export function fieldPicker (doc: Document, choice: FieldChoice, shown: boolean, done: (fields: string[]) => void): FieldPicker {
  const picked = [...choice.picked];
  /** No fields ticked, where there were some or a breakdown shows: done hears none. */
  const cleared = () => picked.length === 0 && (choice.picked.length > 0 || shown);
  const search = h(doc, 'input', { type: 'search', class: 'a-input', placeholder: 'Search fields', 'aria-label': 'Search fields' }) as HTMLInputElement;
  const list = h(doc, 'div', { class: 'fp-list' });
  const count = h(doc, 'span', { class: 'picked' });
  const clear = h(doc, 'button', {
    type: 'button', class: 'fp-clear', 'data-tip': 'Clear all selected fields', 'aria-label': 'Clear all selected fields',
  }, 'Clear') as HTMLButtonElement;
  const run = h(doc, 'button', { type: 'button', class: 'a-button', 'data-variant': 'default' }, 'Break down') as HTMLButtonElement;
  const counts: { group: FieldGroup, element: HTMLElement }[] = [];
  const boxes: HTMLInputElement[] = [];

  const refresh = () => {
    count.textContent = `${picked.length} selected`;
    clear.hidden = picked.length === 0;
    const remove = shown && picked.length === 0;
    run.textContent = remove ? 'Remove breakdown' : 'Break down';
    run.disabled = picked.length === 0 && !remove;
    for (const { group, element } of counts) {
      const n = group.fields.filter((field) => picked.includes(field.id)).length;
      element.textContent = n ? String(n) : '';
    }
    for (const box of boxes) box.checked = picked.includes(box.value);
  };

  if (choice.catalog.length === 0) {
    list.append(h(doc, 'p', { class: 'fp-empty' }, "This chart's dataset has no text fields to break it down by"));
  }
  for (const group of choice.catalog) {
    const countElement = h(doc, 'span', { class: 'fp-count' });
    counts.push({ group, element: countElement });
    const details = h(doc, 'details', { class: 'fp-group', 'data-model': group.model },
      h(doc, 'summary', {}, h(doc, 'span', { class: 'chev' }, icon(doc, 'chevron', 16)), h(doc, 'span', { class: 'model' }, icon(doc, 'model', 16)), group.label, countElement));
    if (choice.catalog.length === 1 || group.fields.some((field) => picked.includes(field.id))) details.setAttribute('open', '');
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
    none.hidden = matches > 0 || choice.catalog.length === 0;
  };
  clear.onclick = () => {
    picked.splice(0);
    refresh();
  };
  run.onclick = () => done([...picked]);

  const picker = h(doc, 'div', { class: 'fp', role: 'dialog', 'aria-label': 'Break down by' },
    h(doc, 'div', { class: 'fp-head' },
      h(doc, 'h3', {}, 'Break down by'),
      h(doc, 'span', { class: 'fp-ds', title: choice.dataset }, icon(doc, 'dataset', 12), h(doc, 'span', {}, choice.dataset))),
    h(doc, 'div', { class: 'fp-search' }, search),
    list,
    h(doc, 'div', { class: 'fp-foot' }, count, clear, h(doc, 'span', { class: 'gap' }), run));
  refresh();
  return {
    element: picker,
    dismiss: () => {
      if (cleared()) done([]);
    },
  };
}
