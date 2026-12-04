/**
 * "Choose fields to break down by", the modal Break down opens: the dataset's models as a folded
 * tree with a search and a count of the fields picked in each, then Clear, Cancel and Break down.
 */
import { COMPONENT_STYLES, withTokenFallbacks } from '../inspect/components';
import { h } from '../inspect/view';
import type { FieldGroup } from './breakdown';

const STYLES = `
:host { display: block; color: var(--anfra-color-fg); font: var(--anfra-type-body); }
* { box-sizing: border-box; }
[hidden] { display: none !important; }
button { font: inherit; color: inherit; cursor: pointer; }
.empty { padding: 12px; color: var(--anfra-color-muted); }
.fp { display: flex; flex-direction: column; height: 440px; border-top: 1px solid var(--anfra-color-border); }
.fp-search { margin: 12px 16px 8px; }
.fp-list { flex: 1; min-height: 0; overflow: auto; padding: 0 8px 8px; }
.fp-group summary { display: flex; align-items: center; gap: 6px; padding: 6px 8px; border-radius: var(--anfra-radius-md); font-weight: 500; cursor: pointer; list-style: none; }
.fp-group summary::-webkit-details-marker { display: none; }
.fp-group summary::before { content: '›'; display: inline-block; width: 10px; color: var(--anfra-color-muted); transition: transform 0.1s; }
.fp-group[open] summary::before { transform: rotate(90deg); }
.fp-group summary:hover { background: var(--anfra-color-hover); }
.fp-count { margin-left: auto; color: var(--anfra-color-muted); font: var(--anfra-type-caption); font-variant-numeric: tabular-nums; }
.fp-field { display: flex; align-items: center; gap: 8px; padding: 5px 8px 5px 26px; border-radius: var(--anfra-radius-md); cursor: pointer; }
.fp-field:hover { background: var(--anfra-color-hover); }
.fp-field input { margin: 0; accent-color: var(--anfra-color-accent); }
.fp-field[data-fixed] { cursor: default; color: var(--anfra-color-muted); }
.fp-field .why { margin-left: auto; font: var(--anfra-type-caption); }
.fp-foot { display: flex; align-items: center; gap: 8px; padding: 12px 16px; border-top: 1px solid var(--anfra-color-border); }
.fp-foot .picked { color: var(--anfra-color-muted); }
.fp-none { padding: 12px 8px; color: var(--anfra-color-muted); }
.fp-foot .gap { flex: 1; }
.fp-count:empty { display: none; }
.fp-count { padding: 0 6px; border-radius: var(--anfra-radius-pill); background: var(--anfra-color-bg-sunken); }
.fp-search .a-input { font: var(--anfra-type-body); }
`;

/** anfra-design's class layer (buttons, inputs), then the picker's own styles, each token falling back to the theme's. */
const STYLESHEET = COMPONENT_STYLES + withTokenFallbacks(STYLES);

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
  for (const group of input.catalog) {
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
