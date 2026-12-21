/**
 * Query & data, a tab of a bucket's page: the check's query, as AQL or as the SQL that ran, in a
 * code box of fixed height with a copy button; then its rows, this bucket's highlighted and scrolled
 * to, and when it ran.
 */
import { h, highlighted, icon } from '../inspect/view';
import { plainNumber } from './findings';
import type { CodeTab } from './state';

export const QUERY_STYLES = `
.qd { display: grid; gap: 12px; }
.qd-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.qd-code { height: 240px; overflow: auto; border: 1px solid var(--anfra-color-border); border-radius: var(--anfra-radius-lg); background: var(--anfra-color-bg-sunken); }
/* The box is the one scroller: the shared code block's own height and scrolling are off in it. */
.qd-code pre { max-height: none; margin: 0; overflow: visible; padding: 12px; background: none; font: var(--anfra-type-mono-label); line-height: 18px; white-space: pre; }
.qd-code .empty { margin: 0; padding: 12px; color: var(--anfra-color-muted); }
.qd-rows { max-height: 160px; margin-top: 4px; overflow: auto; contain: paint; border: 1px solid var(--anfra-color-border); border-radius: var(--anfra-radius-lg); }
.qd-rows table { width: max-content; min-width: 100%; border-collapse: separate; border-spacing: 0; font-variant-numeric: tabular-nums; }
/* 32px rows: the body role's 20px and 6px either side. */
.qd-rows td { font: var(--anfra-type-body); }
.qd-rows th, .qd-rows td { padding: 6px 12px; text-align: right; white-space: nowrap; border-bottom: 1px solid var(--anfra-color-border); }
.qd-rows th:first-child, .qd-rows td:first-child { text-align: left; }
/* The header stays on top as the rows scroll under it. */
.qd-rows th { position: sticky; top: 0; z-index: 1; background: var(--anfra-color-bg-sunken); color: var(--anfra-color-fg-weak); font: var(--anfra-type-caption); font-weight: 500; }
.qd-rows tr.on td { background: var(--anfra-color-selected); }
.ran { margin: 0; color: var(--anfra-color-muted); font: var(--anfra-type-caption); }
`;

export interface QueryData {
  measureLabel: string;
  /** The bucket the page shows, as the check's rows name it: its row is highlighted. */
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

const CODE: Record<CodeTab, string> = { aql: 'AQL', sql: 'SQL' };

/** Query & data: `code` shown in the box; `onCode` hears the reader switch. */
export function queryView (doc: Document, data: QueryData, code: CodeTab, onCode: (code: CodeTab) => void): HTMLElement {
  const source = (tab: CodeTab) => (tab === 'aql' ? data.aql : data.sql);
  const box = h(doc, 'div', { class: 'qd-code', 'data-key': 'code' });
  const tabs = h(doc, 'div', { class: 'a-tabs', 'data-size': 'sm', role: 'tablist', 'aria-label': 'Query' });
  const copy = h(doc, 'button', { type: 'button', class: 'a-button copy', 'data-variant': 'ghost', 'data-size': 'icon-sm' }) as HTMLButtonElement;
  let shown = code;
  let reset: ReturnType<typeof setTimeout> | undefined;
  const idle = () => {
    const label = `Copy the ${CODE[shown]}`;
    copy.replaceChildren(icon(doc, 'copy'));
    copy.setAttribute('aria-label', label);
    copy.title = label;
  };
  copy.addEventListener('click', () => {
    const text = source(shown);
    if (!text || !copyText(doc, text)) return;
    clearTimeout(reset);
    copy.replaceChildren(icon(doc, 'check'));
    copy.setAttribute('aria-label', 'Copied');
    copy.title = 'Copied';
    reset = setTimeout(idle, 1500);
  });
  const show = (tab: CodeTab) => {
    shown = tab;
    [...tabs.children].forEach((button) => button.setAttribute('aria-selected', String((button as HTMLElement).dataset.code === tab)));
    const text = source(tab);
    copy.hidden = !text;
    clearTimeout(reset);
    idle();
    box.replaceChildren(text ? highlighted(doc, text, tab) : h(doc, 'p', { class: 'empty' }, "The server didn't return the SQL for this check"));
  };
  for (const tab of ['aql', 'sql'] as const) {
    tabs.append(h(doc, 'button', {
      type: 'button',
      class: 'a-tab',
      role: 'tab',
      'data-code': tab,
      'data-key': `code:${tab}`,
      onclick: () => {
        show(tab);
        onCode(tab);
      },
    }, CODE[tab]));
  }
  show(code);

  const head = h(doc, 'tr', {}, ...data.columns.map((column) => h(doc, 'th', {}, column.label)));
  const rows = data.rows.map((row) => {
    const on = String(row[0]) === data.at;
    return h(doc, 'tr', on ? { class: 'on' } : {}, ...row.map((cell, at) => h(doc, 'td', {},
      cell === null || cell === undefined ? ''
        : data.columns[at]?.name === 'verdict' ? h(doc, 'span', { class: 'a-badge verdict', 'data-variant': String(cell) === 'unusual' ? 'destructive' : 'secondary', 'data-verdict': String(cell) }, String(cell))
          : at === 0 ? data.label(String(cell)) : typeof cell === 'number' || /^-?\d+(\.\d+)?(e[-+]?\d+)?$/i.test(String(cell)) ? plainNumber(Number(cell)) : String(cell))));
  });
  const table = h(doc, 'div', { class: 'qd-rows', 'data-key': 'rows' }, h(doc, 'table', {}, h(doc, 'thead', {}, head), h(doc, 'tbody', {}, ...rows)));
  // Once it is in the page: scroll only the rows' own box to the bucket's row, as scrollIntoView would move the page too.
  queueMicrotask(() => {
    const row = table.querySelector<HTMLElement>('tr.on');
    if (row) table.scrollTop = Math.max(0, row.offsetTop - table.clientHeight / 2 + row.offsetHeight / 2);
  });
  return h(doc, 'div', { class: 'qd' },
    h(doc, 'div', { class: 'qd-head' }, tabs, copy),
    box,
    table,
    h(doc, 'p', { class: 'ran' }, data.ran));
}
