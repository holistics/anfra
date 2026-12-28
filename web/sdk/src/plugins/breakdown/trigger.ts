/**
 * The "Break down" button on the chart under the pointer, so a reader finds it without the menu. It
 * straddles the element's top right edge, so it covers little of what the definition drew there, and
 * leaves room for the annotations badge. In the plugin layer, so a picture of the app leaves it out.
 */
import { COMPONENT_STYLES } from '../inspect/components';
import { h, icon } from '../inspect/view';
import { follow } from './follow';

export interface Trigger {
  /** The element the chart is drawn in. */
  element: Element;
  /** Its breakdown popover is open. */
  open: boolean;
  /** The annotations badge may be in the element's corner. */
  badge: boolean;
  /** The button was pressed; `at` is its box in the window. */
  onPress: (at: DOMRect) => void;
}

const STYLES = `
:host { all: initial; }
.trigger { position: fixed; z-index: 1; box-shadow: var(--anfra-e1, 0 1px 2px oklch(0 0 0 / 0.06)); }
/* It lies over the app, so its states, which are translucent tints, go over a ground of their own. */
.a-button.trigger[data-variant]:is(*, :hover, :active, [aria-expanded]) { background-color: var(--anfra-color-background-default, var(--anfra-color-bg)); }
@media (hover: hover) { .trigger:hover { background-image: linear-gradient(var(--tint), var(--tint)); --tint: var(--anfra-color-background-hover, var(--anfra-color-hover)); } }
.trigger:is(:active, [aria-expanded="true"]) { background-image: linear-gradient(var(--tint), var(--tint)); --tint: var(--anfra-color-background-active, var(--anfra-color-active)); }
.trigger[hidden] { display: none; }
.trigger svg { transform: rotate(180deg); }
`;

/** How far the button sits in from the element's right edge, and from the badge's place beside it. */
const INSET = 12;
const BADGE = 44;

/** The least room between the button and the window's top edge. */
const MARGIN = 8;

/** An xs button's height. */
const HEIGHT = 24;

const drawn = new WeakMap<ShadowRoot, () => void>();

/** Draw the button in `root`, in place of the one drawn before; none takes it away. */
export function trigger (root: ShadowRoot, input: Trigger | undefined): void {
  drawn.get(root)?.();
  drawn.delete(root);
  if (!input) return;
  const doc = root.ownerDocument;
  const { element } = input;
  const style = h(doc, 'style');
  style.textContent = `${COMPONENT_STYLES}\n${STYLES}`;
  const button = h(doc, 'button', {
    type: 'button',
    class: 'a-button trigger',
    'data-variant': 'outline',
    'data-size': 'xs',
    'aria-haspopup': 'dialog',
    'aria-expanded': String(input.open),
    'data-testid': 'breakdown-trigger',
    onclick: () => input.onPress(button.getBoundingClientRect()),
  }, icon(doc, 'breakdown', 12), 'Break down');
  root.append(style, button);
  const stop = follow(doc.defaultView as Window & typeof globalThis, [element], () => {
    const rect = element.isConnected ? element.getBoundingClientRect() : undefined;
    // Gone with its element, or once the element has scrolled out above.
    button.hidden = !rect || rect.width === 0 || rect.bottom < MARGIN + HEIGHT;
    if (!rect || button.hidden) return;
    button.style.left = `${rect.right - button.getBoundingClientRect().width - (input.badge ? BADGE : INSET)}px`;
    button.style.top = `${Math.max(MARGIN, rect.top - HEIGHT / 2)}px`;
  });
  drawn.set(root, () => {
    stop();
    style.remove();
    button.remove();
  });
}
