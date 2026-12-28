/**
 * The tag on a chart whose breakdown the reader changed: `By City instead of Country`, and Reset. A
 * title the definition's author typed (`Top countries`) still names the old field, so the tag says
 * what the chart shows now. It sits on the element's bottom edge, clear of the title above and the
 * annotations badge at the top right, in the plugin layer, so a picture of the app leaves it out.
 */
import { COMPONENT_STYLES } from '../inspect/components';
import { h, icon } from '../inspect/view';
import { follow } from './follow';

export interface Tag {
  /** The element the chart is drawn in. */
  element: Element;
  /** What the reader's changes come to. */
  note: string;
  /** Opens the breakdown popover at a point: the tag's bottom left. */
  onOpen: (at: { x: number, y: number }) => void;
  onReset: () => void;
}

const STYLES = `
:host { all: initial; }
.tags { position: fixed; inset: 0; pointer-events: none; }
.tag { position: fixed; display: inline-flex; align-items: center; height: 24px; pointer-events: auto;
  color: var(--anfra-color-text-default, var(--anfra-color-fg)); background: var(--anfra-color-background-default, var(--anfra-color-bg));
  border: 1px solid var(--anfra-color-border-strong); border-radius: var(--anfra-radius-md, 6px); }
.tag[hidden] { display: none; }
.tag .a-button { height: 22px; font: var(--anfra-type-caption, 400 0.75rem/1rem var(--anfra-font, system-ui, sans-serif)); }
.tag .note { flex: 0 1 auto; min-width: 0; display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tag .reset { flex: none; }
`;

/** How far a tag sits in from its element's left and right edges. */
const INSET = 12;

/** The least room between a tag and the window's bottom edge. */
const MARGIN = 8;

/** What stops each root's tags following their elements, so a redraw replaces them. */
const drawn = new WeakMap<ShadowRoot, () => void>();

/** Draw these tags in `root`, in place of those drawn before; none takes them all away. */
export function tags (root: ShadowRoot, list: readonly Tag[]): void {
  drawn.get(root)?.();
  drawn.delete(root);
  if (!list.length) return;
  const doc = root.ownerDocument;
  const win = doc.defaultView as Window & typeof globalThis;
  const style = h(doc, 'style');
  style.textContent = `${COMPONENT_STYLES}\n${STYLES}`;
  const placed = list.map((tag) => {
    const box = h(
      doc,
      'div',
      {
        class: 'tag', role: 'group', 'aria-label': 'Changed breakdown', 'data-testid': 'breakdown-tag',
      },
      h(doc, 'button', {
        type: 'button',
        class: 'a-button note',
        'data-variant': 'ghost',
        'data-size': 'xs',
        title: tag.note,
        'data-testid': 'breakdown-tag-note',
        onclick: () => {
          const { left, bottom } = box.getBoundingClientRect();
          tag.onOpen({ x: left, y: bottom });
        },
      }, tag.note),
      h(doc, 'button', {
        type: 'button', class: 'a-button reset', 'data-variant': 'ghost', 'data-size': 'xs', title: 'Reset breakdown', 'aria-label': 'Reset breakdown', 'data-testid': 'breakdown-tag-reset', onclick: () => tag.onReset(),
      }, icon(doc, 'reload', 12), 'Reset'),
    );
    return { tag, box };
  });
  const container = h(doc, 'div', { class: 'tags' }, placed.map(({ box }) => box));
  root.append(style, container);

  // On each element's bottom edge, following it. Hidden while the element is gone or has no box.
  const stop = follow(win, list.map((tag) => tag.element), () => {
    const on = new Map<Element, number>();
    for (const { tag, box } of placed) {
      const rect = tag.element.isConnected ? tag.element.getBoundingClientRect() : undefined;
      box.hidden = !rect || (rect.width === 0 && rect.height === 0);
      if (!rect || box.hidden) continue;
      box.style.maxWidth = `${Math.max(0, rect.width - 2 * INSET)}px`;
      box.style.left = `${rect.left + INSET}px`;
      // Two queries drawn by one element have a tag each, one above the other.
      const above = on.get(tag.element) ?? 0;
      on.set(tag.element, above + 1);
      const { height } = box.getBoundingClientRect();
      // While the element's bottom edge is below the window, its tag waits at the window's.
      const edge = Math.min(rect.bottom - height / 2, win.innerHeight - height - MARGIN);
      box.style.top = `${Math.max(edge, rect.top) - above * (height + 4)}px`;
    }
  });
  drawn.set(root, () => {
    stop();
    style.remove();
    container.remove();
  });
}
