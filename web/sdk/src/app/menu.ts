/**
 * Content UI, the kernel's side: the menu on a marked block (a right-click) or on a chart's point
 * (`query.menu`), filled with plugins' frame items and the host's own; and the modal and popover a
 * plugin's frame half opens. What draws them is the kernel's UI body, sent on first use, so a frame
 * carries only the listener and the item list until someone opens one. One is open at a time.
 */
import type { MenuEntry, MenuTarget, MenuTargetKind, NodeTarget, RowsTarget } from '../common/menu';
import type { StructureNode } from '../common/types';
import type { FrameKernel } from './kernel';
import { layerRoot } from './layer';
import { reportError } from './reporting';
import { ATTR } from './structure';
import type {
  AnnotationNote, DropPlace, PopoverSide, Rect, UiBody,
} from './ui/body';
import type { Annotation } from '../common/types';

/** One entry a frame item shows for a target: what it runs, or why it can't. */
export interface FrameMenuEntry {
  label: string;
  /** Why it can't run: shown, and the entry can't be picked. An entry with neither this nor `run` is left out. */
  disabled?: string;
  run?: () => unknown;
}

interface FrameMenuItemBase {
  /** Under the plugin's name once added (`open` is `view-underlying-data.open`). */
  id: string;
  target: MenuTargetKind;
  /**
   * Whether it applies to this target; it shows when this is left out. Presentation only: frame code
   * shares a realm with the definition and can enforce nothing, so a rule that must hold belongs on
   * the host, in the calls the item makes.
   */
  when?: (target: MenuTarget) => boolean;
}

/**
 * An entry a plugin's frame half adds to the menu, for one kind of target: one `label` that runs
 * `run`, or the `entries` it shows for each target, decided as the menu opens (one per measure of a
 * point, say, or one that can't run and says why; none leaves the item out).
 */
export type FrameMenuItem = FrameMenuItemBase & (
  | { label: string, run: (target: MenuTarget) => unknown, entries?: never }
  | { entries: (target: MenuTarget) => readonly FrameMenuEntry[], label?: never, run?: never }
);

/** The query a modal or popover is about: it closes when the query is removed. */
export interface QueryAbout {
  app: number;
  query: string;
}

export interface ModalInput {
  title: string;
  /** The query it shows something of, if any: removing the query closes it. */
  about?: QueryAbout;
  size?: 'sm' | 'md' | 'lg' | 'full';
  /** Draw the content into its own shadow root, on the host's `--anfra-*` tokens; what it returns runs on close. */
  mount: (root: ShadowRoot) => void | (() => void);
  onClose?: () => void;
}

export interface PopoverInput {
  /** The query it shows something of, if any: removing the query closes it. */
  about?: QueryAbout;
  /** A node (a target's, kept in view as the page scrolls), or a point in the viewport. */
  anchor: NodeTarget | { x: number, y: number };
  /** The side of the anchor it opens on: `right` unless given; another when that one has no room. */
  side?: PopoverSide;
  mount: (root: ShadowRoot) => void | (() => void);
  /** `outside`: a click anywhere else closes it. Unless asked, only Escape and its close button do. */
  dismiss?: 'outside';
  /** false: no close button, for content that draws its own (and calls `close`). */
  closeButton?: boolean;
  /**
   * true: a bar along its top with a grip and the close button, that the reader drags it by. Once
   * dropped, it stays there rather than following its anchor. It keeps its right edge as its
   * content changes width, so a wider view opens to the left.
   */
  grip?: boolean;
  /** With a grip: where the reader dropped it when it was last open, so it opens there again. */
  dropped?: DropPlace;
  /** With a grip: the reader dropped it here. */
  onDrop?: (place: DropPlace) => void;
  onClose?: () => void;
}

/** An open modal or popover. */
export interface Opened {
  close: () => void;
}

export interface ContentUi {
  addItem: (plugin: string, item: FrameMenuItem) => void;
  modal: (input: ModalInput) => Promise<Opened>;
  popover: (input: PopoverInput) => Promise<Opened>;
  /** The kernel's own: a popover beside a box that may move (the annotations badge). */
  popoverAt: (anchor: () => Rect | undefined, input: Omit<PopoverInput, 'anchor'>) => Promise<Opened>;
  /** The kernel's own: one plugin's rows entries for a target, what its items show in the menu. */
  rowsEntries: (plugin: string, target: RowsTarget) => FrameMenuEntry[];
}

/** An annotation as the reader reads it: its label, or what it is when it has none. */
export function annotationNote (annotation: Annotation): AnnotationNote {
  return {
    label: annotation.label || defaultLabel(annotation),
    ...(annotation.detail ? { detail: annotation.detail } : {}),
    ...(annotation.severity ? { severity: annotation.severity } : {}),
    plugin: annotation.plugin,
  };
}

/** What an annotation without a `label` is called in a list. */
function defaultLabel (annotation: Annotation): string {
  switch (annotation.kind) {
    case 'line': return `${annotation.anchor.column} at ${annotation.anchor.value}`;
    case 'band': return `${annotation.anchor.column} from ${annotation.anchor.from} to ${annotation.anchor.to}`;
    case 'series': return `A series of ${annotation.anchor.measure}`;
    case 'focus': return 'In focus';
    case 'mark': return 'Marked';
  }
}

/** A target as the host gets it: without the annotations, which stay in the frame. */
function forHost (target: MenuTarget): MenuTarget {
  if (target.kind !== 'rows' || !target.annotations) return target;
  const { annotations: _, ...rest } = target;
  return rest;
}

let rowsOpener: ((event: Event, target: RowsTarget) => boolean) | undefined;

/** `query.menu`'s way in: open the menu on a query's rows, for the event; whether one opens. */
export function openRowsMenu (event: Event, target: RowsTarget): boolean {
  return rowsOpener ? rowsOpener(event, target) : false;
}

const BLOCK = `[${ATTR.block}]`;
const OPTED_OUT = '[data-anfra-menu="off"]';

const bare = (node: StructureNode): StructureNode => ({ ...node, children: node.children.map((child) => ({ ...child, children: [] })) });

/** The node with this key, and the nodes it sits in, outermost first. */
function pathTo (nodes: StructureNode[], key: string, above: StructureNode[] = []): StructureNode[] | undefined {
  for (const node of nodes) {
    if (node.key === key) return [...above, node];
    const inner = pathTo(node.children, key, [...above, node]);
    if (inner) return inner;
  }
  return undefined;
}

const isElement = (value: unknown): value is Element => typeof (value as Element | null)?.closest === 'function';

/** Start content UI in a frame; `kernel` is the kernel's own, named `anfra`. */
export function installContentUi (kernel: FrameKernel): ContentUi {
  const win = kernel.window;
  const doc = win.document;
  const items: (FrameMenuItem & { full: string, plugin: string })[] = [];
  let hostKinds = new Set<MenuTargetKind>();
  let listening = false;
  let current: (() => void) | undefined;
  /** The query what is open is about, if any. */
  let currentAbout: QueryAbout | undefined;

  const ui = () => kernel.body<UiBody>();
  const root = () => layerRoot(doc, 'anfra-ui');
  const offered = (kind: MenuTargetKind) => hostKinds.has(kind) || items.some((item) => item.target === kind);
  const closeCurrent = () => {
    const close = current;
    current = undefined;
    currentAbout = undefined;
    close?.();
  };

  /** The marked block an event happened in, unless it or a block around it opted out. */
  function blockOf (target: EventTarget | null): Element | undefined {
    const element = isElement(target) ? target.closest(BLOCK) : null;
    return element && !element.closest(OPTED_OUT) ? element : undefined;
  }

  function nodeTarget (element: Element): NodeTarget | undefined {
    const structure = kernel.structure();
    const key = structure.keysOf.get(element)?.[0];
    const path = key !== undefined ? pathTo(structure.nodes, key) : undefined;
    if (!path) return undefined;
    const { x, y, width, height } = element.getBoundingClientRect();
    return {
      kind: 'node', node: bare(path[path.length - 1]), ancestors: path.slice(0, -1).map((node) => ({ ...node, children: [] })), rect: { x, y, width, height },
    };
  }

  /** A menu's entries for one target, and what each runs. */
  type Entries = { entries: MenuEntry[], run: Map<string, () => unknown> };

  /** The frame's items that apply to one target, decided now, while the event can still be kept. */
  function frameEntries (target: MenuTarget): Entries {
    const run = new Map<string, () => unknown>();
    const entries: MenuEntry[] = [];
    for (const item of items) {
      if (item.target !== target.kind) continue;
      let applies = true;
      try { applies = item.when ? item.when(target) !== false : true; } catch { applies = false; }
      if (!applies) continue;
      const key = `frame:${item.full}:${target.kind}`;
      if (!item.entries) {
        entries.push({ id: key, label: item.label });
        run.set(key, () => item.run(target));
        continue;
      }
      let own: readonly FrameMenuEntry[] = [];
      try { own = item.entries(target) ?? []; } catch { own = []; }
      own.forEach((entry, index) => {
        // An entry runs something or says why it can't; anything else is left out.
        if (typeof entry?.label !== 'string') return;
        const disabled = typeof entry.disabled === 'string' && entry.disabled ? entry.disabled : undefined;
        if (!disabled && typeof entry.run !== 'function') return;
        const entryKey = `${key}:${index}`;
        entries.push({ id: entryKey, label: entry.label, ...(disabled ? { disabled } : {}) });
        if (!disabled) run.set(entryKey, entry.run!);
      });
    }
    return { entries, run };
  }

  /** The entries for one target: the frame's items, then the host's. */
  async function entriesFor (target: MenuTarget, own: Entries): Promise<Entries> {
    const run = new Map(own.run);
    const entries = [...own.entries];
    if (hostKinds.has(target.kind)) {
      try {
        const answered = await kernel.call<MenuEntry[]>('anfra.menu', forHost(target));
        for (const entry of Array.isArray(answered) ? answered : []) {
          if (typeof entry?.id !== 'string' || typeof entry.label !== 'string') continue;
          const key = `host:${entry.id}:${target.kind}`;
          entries.push({ id: key, label: entry.label, ...(typeof entry.disabled === 'string' ? { disabled: entry.disabled } : {}) });
          run.set(key, () => kernel.call('anfra.run', { id: entry.id, target: forHost(target) }));
        }
      } catch { /* the host's entries are left out; the frame's still show */ }
    }
    return { entries, run };
  }

  /** Open the menu on these targets (the rows first, then their node), for the event. */
  function open (event: Event, targets: MenuTarget[], about?: QueryAbout): boolean {
    // The browser's menu is kept unless something may show: a frame item that applies, or the host's
    // commands for the kind (whose own conditions are only known once it answers).
    // The annotations on the rows, listed first, are reason enough for it to open.
    const notes = targets.flatMap((target) => (target.kind === 'rows' ? target.annotations ?? [] : [])).map(annotationNote);
    const relevant = targets.map((target) => ({ target, own: frameEntries(target) }))
      .filter(({ target, own }) => own.entries.length || hostKinds.has(target.kind));
    if (!relevant.length && !notes.length) return false;
    event.preventDefault();
    const point = event as Partial<MouseEvent>;
    const x = typeof point.clientX === 'number' ? point.clientX : 0;
    const y = typeof point.clientY === 'number' ? point.clientY : 0;
    void (async () => {
      const [body, ...found] = await Promise.all([ui(), ...relevant.map(({ target, own }) => entriesFor(target, own))]);
      const groups = found.map((group) => group.entries).filter((group) => group.length);
      if (!groups.length && !notes.length) return;
      closeCurrent();
      const close = body.menu(root(), {
        x,
        y,
        ...(notes.length ? { notes } : {}),
        groups,
        onPick: (key) => {
          const action = found.map((group) => group.run.get(key)).find(Boolean);
          Promise.resolve().then(action).catch((err: unknown) => {
            (win as Window & typeof globalThis).console?.error('anfra: a menu item failed:', err);
            reportError('plugin.uncaught', err);
          });
        },
        onClose: () => { if (current === close) current = undefined; },
      });
      current = close;
      currentAbout = about;
    })().catch((err: unknown) => {
      (win as Window & typeof globalThis).console?.error('anfra: the menu failed to open:', err);
      reportError('plugin.uncaught', err);
    });
    return true;
  }

  // The right-click on a block: only once something offers a menu, and never over the page's own
  // handler (it prevented the default) or Shift, which keeps the browser's menu.
  function listen (): void {
    if (listening || !(offered('node') || offered('rows'))) return;
    listening = true;
    win.addEventListener('contextmenu', (event: Event) => {
      if (event.defaultPrevented || (event as MouseEvent).shiftKey) return;
      const element = blockOf(event.target);
      const target = element && nodeTarget(element);
      if (target) open(event, [target]);
    });
  }

  rowsOpener = (event, target) => {
    if (event.defaultPrevented || (event as MouseEvent).shiftKey) return false;
    const element = blockOf(event.target);
    const node = element ? nodeTarget(element) : undefined;
    const point = event as Partial<MouseEvent>;
    const at = typeof point.clientX === 'number' && typeof point.clientY === 'number' ? { x: point.clientX, y: point.clientY } : undefined;
    const rows: RowsTarget = { ...target, ...(node ? { node } : {}), ...(at ? { at } : {}) };
    return open(event, node ? [rows, node] : [rows], { app: target.app, query: target.query });
  };

  // A menu or a modal about a query the app removed shows what is gone: it closes.
  kernel.onApp((app) => app.onRemoved((entity) => {
    if (entity.kind === 'query' && currentAbout?.app === app.index && currentAbout.query === entity.name) closeCurrent();
  }));

  kernel.on('menu', (payload: unknown) => {
    const kinds = (payload as { kinds?: unknown } | null)?.kinds;
    hostKinds = new Set((Array.isArray(kinds) ? kinds : []).filter((kind): kind is MenuTargetKind => kind === 'node' || kind === 'rows'));
    listen();
  });

  /**
   * A plugin's mount, its failure reported: the body (a script of its own) logs it and draws on,
   * but has no reporter to tell the host.
   */
  const reported = (mount: (root: ShadowRoot) => void | (() => void)) => (root: ShadowRoot) => {
    try {
      return mount(root);
    } catch (err) {
      reportError('plugin.uncaught', err);
      throw err;
    }
  };

  async function show<T extends { onClose?: () => void, about?: QueryAbout }> (input: T, draw: (body: UiBody, onClose: () => void) => () => void): Promise<Opened> {
    const body = await ui();
    closeCurrent();
    let close: () => void = () => {};
    const onClose = () => {
      if (current === close) current = undefined;
      try { input.onClose?.(); } catch { /* the plugin's to see */ }
    };
    close = draw(body, onClose);
    current = close;
    currentAbout = input.about ? { app: input.about.app, query: input.about.query } : undefined;
    return { close };
  }

  return {
    addItem (plugin, item) {
      items.push({ ...item, full: `${plugin}.${item.id}`, plugin });
      listen();
    },
    modal: (input) => show(input, (body, onClose) => body.modal(root(), {
      title: input.title, size: input.size, mount: reported(input.mount), onClose,
    })),
    popoverAt: (anchor, input) => show(input, (body, onClose) => body.popover(root(), {
      anchor, side: input.side, mount: reported(input.mount), dismiss: input.dismiss, closeButton: input.closeButton, grip: input.grip, dropped: input.dropped, onDrop: input.onDrop, onClose,
    })),
    rowsEntries (plugin, target) {
      return items.filter((item) => item.plugin === plugin).flatMap((item): FrameMenuEntry[] => {
        if (item.target !== 'rows') return [];
        try {
          if (item.when && item.when(target) === false) return [];
          if (!item.entries) return [{ label: item.label, run: () => item.run(target) }];
          return (item.entries(target) ?? []).filter((entry) => typeof entry?.label === 'string' && (entry.disabled || typeof entry.run === 'function'));
        } catch {
          return [];
        }
      });
    },
    popover: (input) => show(input, (body, onClose) => {
      const { anchor } = input;
      let rect: () => Rect | undefined;
      if ('kind' in anchor) {
        const element = kernel.structure().elements.get(anchor.node.key);
        rect = () => {
          if (!element?.isConnected) return undefined;
          const { x, y, width, height } = element.getBoundingClientRect();
          return { x, y, width, height };
        };
      } else {
        rect = () => ({ x: anchor.x, y: anchor.y, width: 0, height: 0 });
      }
      return body.popover(root(), {
        anchor: rect, side: input.side, mount: reported(input.mount), dismiss: input.dismiss, closeButton: input.closeButton, grip: input.grip, dropped: input.dropped, onDrop: input.onDrop, onClose,
      });
    }),
  };
}
