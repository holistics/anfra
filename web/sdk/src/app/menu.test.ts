import {
  afterEach, beforeEach, describe, expect, it, vi,
} from 'vitest';
import { flush, testFrame } from './testFrame';
import type { FrameKernel } from './kernel';
import type { PluginSetup } from './bootstrap';
import ui from './ui/body';
import { numberTypes, textTypes } from './testSupport';

// Each test's frame listens on the test's one window: take its listeners away after it, as a
// frame's go with its document.
let added: [string, EventListenerOrEventListenerObject][] = [];
beforeEach(() => {
  const add = window.addEventListener.bind(window);
  vi.spyOn(window, 'addEventListener').mockImplementation((type: string, listener: EventListenerOrEventListenerObject, options?: boolean | AddEventListenerOptions) => {
    added.push([type, listener]);
    add(type, listener, options);
  });
});

afterEach(() => {
  vi.restoreAllMocks();
  added.forEach(([type, listener]) => window.removeEventListener(type, listener));
  added = [];
  document.body.innerHTML = '';
  document.documentElement.style.overflow = '';
});

/** A frame with a block, a plugin whose setup the test gives, and the kernel's UI body. */
function frame (setup?: (kernel: FrameKernel) => void, answers: Record<string, (request: any) => unknown> = {}) { // eslint-disable-line @typescript-eslint/no-explicit-any
  document.body.innerHTML = '<p id="outside">text</p>'
    + '<section data-anfra-block="trend" data-anfra-label="Trend"><span id="inside">chart</span></section>'
    + '<section data-anfra-block="map" data-anfra-menu="off"><span id="opted-out">map</span></section>';
  const setups: PluginSetup[] = setup ? [['notes', setup]] : [];
  return testFrame({ setups, bodies: { anfra: ui }, answers });
}

const rightClick = (id: string, init: MouseEventInit = {}) => {
  const event = new MouseEvent('contextmenu', {
    bubbles: true, cancelable: true, clientX: 20, clientY: 30, ...init,
  });
  document.getElementById(id)!.dispatchEvent(event);
  return event;
};

const menuRoot = () => document.querySelector('[data-anfra-layer] [data-part="anfra-ui"]')?.shadowRoot;
const entries = () => [...(menuRoot()?.querySelectorAll<HTMLButtonElement>('[role="menuitem"]') ?? [])];
const settle = async () => { await flush(); await flush(); };

describe('the menu on a block', () => {
  it('leaves right-click alone while nothing offers a menu', () => {
    frame();
    expect(rightClick('inside').defaultPrevented).toBe(false);
  });

  it('opens on a marked block with the frame\'s items, and runs one with the node', async () => {
    const run = vi.fn();
    frame((kernel) => kernel.menuItem({ id: 'note', label: 'Add a note', target: 'node', run }));
    expect(rightClick('outside').defaultPrevented).toBe(false);
    expect(rightClick('inside').defaultPrevented).toBe(true);
    await settle();
    expect(entries().map((entry) => entry.textContent)).toEqual(['Add a note']);
    entries()[0].click();
    await settle();
    expect(run).toHaveBeenCalledWith(expect.objectContaining({ kind: 'node', node: expect.objectContaining({ kind: 'block', id: 'trend', label: 'Trend' }) }));
    expect(entries()).toEqual([]);
  });

  it('gives the page, Shift and an opted-out block their own right-click', () => {
    frame((kernel) => kernel.menuItem({ id: 'note', label: 'Add a note', target: 'node', run: () => {} }));
    document.getElementById('inside')!.addEventListener('contextmenu', (event) => event.preventDefault(), { once: true });
    rightClick('inside');
    expect(rightClick('inside', { shiftKey: true }).defaultPrevented).toBe(false);
    expect(rightClick('opted-out').defaultPrevented).toBe(false);
  });

  it('adds the host\'s items, which run on the host, and shows why one can\'t', async () => {
    const f = frame(undefined, {
      'anfra.menu': () => [{ id: 'ask', label: 'Ask AI' }, { id: 'share', label: 'Share', disabled: 'Disabled by admin' }],
      'anfra.run': () => null,
    });
    f.emit('anfra.menu', { kinds: ['node'] });
    await flush();
    expect(rightClick('inside').defaultPrevented).toBe(true);
    await settle();
    expect(entries().map((entry) => entry.getAttribute('aria-disabled'))).toEqual([null, 'true']);
    entries()[1].click();
    entries()[0].click();
    await settle();
    expect(f.calls.map((call) => call.name)).toEqual(['anfra.body', 'anfra.menu', 'anfra.run']);
    expect(f.calls[2].request).toMatchObject({ id: 'ask', target: { kind: 'node', node: { id: 'trend' } } });
  });

  it('keeps an item away from targets its `when` refuses, and the browser\'s menu when none is left', async () => {
    frame((kernel) => kernel.menuItem({
      id: 'note', label: 'Add a note', target: 'node', when: (target) => target.kind === 'node' && target.node.id === 'other', run: () => {},
    }));
    expect(rightClick('inside').defaultPrevented).toBe(false);
    await settle();
    expect(entries()).toEqual([]);
  });
});

describe('the menu on a query\'s rows', () => {
  it('opens from query.menu with the rows and the block they are in, rows first', async () => {
    const run = vi.fn();
    const f = frame((kernel) => {
      kernel.menuItem({ id: 'underlying', label: 'View underlying data', target: 'rows', run });
      kernel.menuItem({ id: 'note', label: 'Add a note', target: 'node', run: () => {} });
    });
    const query = f.anfra.createApp().createQuery('revenue', { dataset: 'sales', aql: 'explore {}' });
    const event = new MouseEvent('contextmenu', { bubbles: true, cancelable: true });
    document.getElementById('inside')!.addEventListener('contextmenu', (e) => { expect(query.menu(e, { region: 'APAC' })).toBe(true); }, { once: true });
    document.getElementById('inside')!.dispatchEvent(event);
    expect(event.defaultPrevented).toBe(true);
    await settle();
    expect(entries().map((entry) => entry.textContent)).toEqual(['View underlying data', 'Add a note']);
    entries()[0].click();
    await settle();
    expect(run).toHaveBeenCalledWith(expect.objectContaining({
      kind: 'rows', app: 0, query: 'revenue', rows: [{ region: 'APAC' }], node: expect.objectContaining({ kind: 'node' }),
    }));
  });

  it('says where it opened: the right-click\'s point', async () => {
    const run = vi.fn();
    const f = frame((kernel) => { kernel.menuItem({ id: 'underlying', label: 'View underlying data', target: 'rows', run }); });
    const query = f.anfra.createApp().createQuery('revenue', { dataset: 'sales', aql: 'explore {}' });
    document.getElementById('inside')!.addEventListener('contextmenu', (e) => { query.menu(e, { region: 'APAC' }); }, { once: true });
    rightClick('inside', { clientX: 120, clientY: 75 });
    await settle();
    entries()[0].click();
    await settle();
    expect(run).toHaveBeenCalledWith(expect.objectContaining({ kind: 'rows', at: { x: 120, y: 75 } }));
  });

  it('says nowhere for an event without a point', async () => {
    const run = vi.fn();
    const f = frame((kernel) => { kernel.menuItem({ id: 'underlying', label: 'View underlying data', target: 'rows', run }); });
    const query = f.anfra.createApp().createQuery('revenue', { dataset: 'sales', aql: 'explore {}' });
    expect(query.menu(new Event('contextmenu', { cancelable: true }), { region: 'APAC' })).toBe(true);
    await settle();
    entries()[0].click();
    await settle();
    expect(run.mock.calls[0][0]).not.toHaveProperty('at');
  });

  it('closes the menu on a query\'s rows when the query is removed, and leaves it open for another', async () => {
    const f = frame((kernel) => kernel.menuItem({ id: 'underlying', label: 'View underlying data', target: 'rows', run: () => {} }));
    const app = f.anfra.createApp();
    const query = app.createQuery('revenue', { dataset: 'sales', aql: 'explore {}' });
    const other = app.createQuery('other', { dataset: 'sales', aql: 'explore {}' });
    const open = () => {
      document.getElementById('inside')!.addEventListener('contextmenu', (e) => { query.menu(e, { region: 'APAC' }); }, { once: true });
      rightClick('inside');
    };
    open();
    await settle();
    other.remove();
    expect(entries()).toHaveLength(1);

    query.remove();
    expect(entries()).toEqual([]);
  });

  it('closes a modal about a query when the query is removed', async () => {
    let kernel!: FrameKernel;
    const f = frame((k) => { kernel = k; });
    const app = f.anfra.createApp();
    const query = app.createQuery('revenue', { dataset: 'sales', aql: 'explore {}' });
    const onClose = vi.fn();
    await kernel.modal({
      title: 'Rows', about: { app: app.index, query: 'revenue' }, mount: () => {}, onClose,
    });

    query.remove();

    expect(onClose).toHaveBeenCalled();
    expect(menuRoot()!.querySelector('[role="dialog"]')).toBeNull();
  });

  it('passes the measure the point shows, and refuses one the result has no measure of', async () => {
    const run = vi.fn();
    const f = frame((kernel) => kernel.menuItem({ id: 'underlying', label: 'View underlying data', target: 'rows', run }), {
      'core.submitQuery': () => ({
        columns: [
          { name: 'region', modelId: 'users', fieldName: 'region', label: 'Region', adhoc: false, isMeasure: false, ...textTypes },
          { name: 'total', modelId: 'orders', fieldName: 'amount', label: 'total', adhoc: false, isMeasure: true, aggregation: 'sum', ...numberTypes },
        ],
        values: [['APAC', '10']],
      }),
    });
    const app = f.anfra.createApp();
    const query = app.createQuery('revenue', { dataset: 'sales', aql: 'explore {}' });
    await app.execute();
    const open = (measure: string) => {
      let opened: boolean | undefined;
      document.getElementById('inside')!.addEventListener('contextmenu', (e) => { opened = query.menu(e, { region: 'APAC' }, { measure }); }, { once: true });
      document.getElementById('inside')!.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
      return opened;
    };
    expect(() => query.menu(new MouseEvent('contextmenu'), { region: 'APAC' }, { measure: 'region' })).toThrow(/it is a dimension/);
    expect(() => query.menu(new MouseEvent('contextmenu'), { region: 'APAC' }, { measure: 'totl' })).toThrow(/no measure 'totl'.*Did you mean 'total'/);
    expect(open('total')).toBe(true);
    await settle();
    entries()[0].click();
    await settle();
    expect(run).toHaveBeenCalledWith(expect.objectContaining({
      kind: 'rows', measure: 'total', fields: ['region'], conditions: [{ field: 'users.region', operator: 'is', values: ['APAC'] }],
    }));
  });

  it('shows the entries an item gives for the target: several, one that says why it can\'t run, or none', async () => {
    const picked = vi.fn();
    let given: { label: string, disabled?: string, run?: () => unknown }[] = [];
    const f = frame((kernel) => kernel.menuItem({ id: 'underlying', target: 'rows', entries: () => given }));
    const query = f.anfra.createApp().createQuery('revenue', { dataset: 'sales', aql: 'explore {}' });
    const open = () => {
      const event = new MouseEvent('contextmenu', { bubbles: true, cancelable: true });
      document.getElementById('inside')!.addEventListener('contextmenu', (e) => { query.menu(e, []); }, { once: true });
      document.getElementById('inside')!.dispatchEvent(event);
      return event;
    };

    given = [
      { label: 'Revenue', run: () => picked('revenue') },
      { label: 'Orders', disabled: 'No data is available for this point' },
      { label: 'Ignored' },
    ];
    expect(open().defaultPrevented).toBe(true);
    await settle();
    expect(entries().map((entry) => [entry.firstChild?.textContent, entry.getAttribute('aria-disabled')])).toEqual([['Revenue', null], ['Orders', 'true']]);
    entries()[1].click();
    entries()[0].click();
    await settle();
    expect(picked.mock.calls).toEqual([['revenue']]);

    given = [];
    expect(open().defaultPrevented).toBe(false);
  });

  it('carries the annotations on its rows, lists them before its items, and keeps them from the host', async () => {
    const run = vi.fn();
    let kernel!: FrameKernel;
    const f = frame((k) => {
      kernel = k;
      k.menuItem({ id: 'explain', label: 'Explain', target: 'rows', run });
    }, {
      'core.submitQuery': () => ({
        columns: [
          { name: 'region', modelId: 'users', fieldName: 'region', label: 'Region', adhoc: false, isMeasure: false, ...textTypes },
          { name: 'total', modelId: 'orders', fieldName: 'amount', label: 'total', adhoc: false, isMeasure: true, aggregation: 'sum', ...numberTypes },
        ],
        values: [['APAC', '10'], ['EMEA', '30']],
      }),
      'anfra.menu': () => [],
    });
    f.emit('anfra.menu', { kinds: ['rows'] });
    const app = f.anfra.createApp();
    const query = app.createQuery('revenue', { dataset: 'sales', aql: 'explore {}' });
    await app.execute();
    kernel.annotate(query, [
      { kind: 'mark', anchor: { rows: [{ region: 'EMEA' }] }, label: 'Spike', detail: 'Three times the usual', severity: 'warning' },
      { kind: 'mark', anchor: { rows: [{ region: 'APAC' }] }, label: 'Dip' },
      { kind: 'line', anchor: { column: 'total', value: '20' }, label: 'Mean' },
    ], { result: query.result! });
    const open = (row: Record<string, string>) => {
      document.getElementById('inside')!.addEventListener('contextmenu', (e) => { query.menu(e, row); }, { once: true });
      rightClick('inside');
    };

    open({ region: 'EMEA', total: '30' });
    await settle();
    const notes = [...menuRoot()!.querySelectorAll('.notes li')];
    expect(notes.map((note) => [note.querySelector('.label')?.textContent, note.querySelector('.detail')?.textContent, note.getAttribute('data-severity')]))
      .toEqual([['Spike', 'Three times the usual', 'warning']]);
    expect(notes[0].compareDocumentPosition(entries()[0]) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(f.calls.find((call) => call.name === 'anfra.menu')!.request).not.toHaveProperty('annotations');
    entries()[0].click();
    await settle();
    expect(run).toHaveBeenCalledWith(expect.objectContaining({ annotations: [expect.objectContaining({ label: 'Spike', plugin: 'notes' })] }));
  });

  it('opens on annotated rows with no item for them, to show the annotations', async () => {
    let kernel!: FrameKernel;
    const f = frame((k) => { kernel = k; }, {
      'core.submitQuery': () => ({
        columns: [{ name: 'region', modelId: 'users', fieldName: 'region', label: 'Region', adhoc: false, isMeasure: false, ...textTypes }],
        values: [['APAC']],
      }),
    });
    const app = f.anfra.createApp();
    const query = app.createQuery('revenue', { dataset: 'sales', aql: 'explore {}' });
    await app.execute();
    expect(query.menu(new MouseEvent('contextmenu', { cancelable: true }), { region: 'APAC' })).toBe(false);
    kernel.annotate(query, [{ kind: 'focus', anchor: { rows: [{ region: 'APAC' }] } }], { result: query.result! });
    expect(query.menu(new MouseEvent('contextmenu', { cancelable: true }), { region: 'APAC' })).toBe(true);
    await settle();
    expect([...menuRoot()!.querySelectorAll('.notes li .label')].map((label) => label.textContent)).toEqual(['In focus']);
  });

  it('opens nothing when no item is for rows', () => {
    const f = frame();
    const query = f.anfra.createApp().createQuery('revenue', { dataset: 'sales', aql: 'explore {}' });
    expect(query.menu(new MouseEvent('contextmenu', { cancelable: true }), [])).toBe(false);
  });
});

describe('the modal and the popover', () => {
  it('draws a modal over an inert page, closed by Escape', async () => {
    let kernel!: FrameKernel;
    frame((k) => { kernel = k; });
    const onClose = vi.fn();
    await kernel.modal({ title: 'Rows', mount: (root) => { root.innerHTML = '<table></table>'; }, onClose });
    const dialog = menuRoot()!.querySelector('[role="dialog"]')!;
    expect(dialog.querySelector('h2')?.textContent).toBe('Rows');
    expect(dialog.querySelector<HTMLElement>('.content')!.shadowRoot!.innerHTML).toBe('<table></table>');
    expect(document.getElementById('outside')!.hasAttribute('inert')).toBe(true);
    expect(document.documentElement.style.overflow).toBe('hidden');
    // The scrollbar's room stays, so the page doesn't shift.
    expect(document.documentElement.style.getPropertyValue('scrollbar-gutter')).toBe('stable');
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    expect(document.documentElement.style.getPropertyValue('scrollbar-gutter')).toBe('');
    expect(onClose).toHaveBeenCalled();
    expect(menuRoot()!.querySelector('[role="dialog"]')).toBeNull();
    expect(document.getElementById('outside')!.hasAttribute('inert')).toBe(false);
  });

  it('keeps what the page adds under an open modal inert too, until it closes', async () => {
    let kernel!: FrameKernel;
    frame((k) => { kernel = k; });
    const close = await kernel.modal({ title: 'Rows', mount: () => {}, onClose: () => {} });
    const toast = document.createElement('div');
    document.body.append(toast);
    await flush();
    expect(toast.hasAttribute('inert')).toBe(true);
    close.close();
    expect(toast.hasAttribute('inert')).toBe(false);
  });

  it('puts what it draws in the top layer where the browser has popovers', async () => {
    const shown = vi.fn();
    (HTMLElement.prototype as { showPopover?: () => void }).showPopover = shown;
    try {
      let kernel!: FrameKernel;
      frame((k) => { kernel = k; });
      await kernel.modal({ title: 'Rows', mount: () => {}, onClose: () => {} });
      const part = menuRoot()!.querySelector('[role="dialog"]')!.parentElement!;
      expect(part.getAttribute('popover')).toBe('manual');
      expect(shown).toHaveBeenCalledOnce();
    } finally {
      delete (HTMLElement.prototype as { showPopover?: () => void }).showPopover;
    }
  });

  it('keeps one open at a time: a modal closes a popover', async () => {
    let kernel!: FrameKernel;
    frame((k) => { kernel = k; });
    const closed = vi.fn();
    await kernel.popover({ anchor: { x: 10, y: 10 }, mount: (root) => { root.textContent = 'card'; }, onClose: closed });
    expect(menuRoot()!.querySelector('.popover')).not.toBeNull();
    await kernel.modal({ title: 'Rows', mount: () => {} });
    expect(closed).toHaveBeenCalled();
    expect(menuRoot()!.querySelector('.popover')).toBeNull();
  });

  it('closes a popover on an outside press only when asked', async () => {
    let kernel!: FrameKernel;
    frame((k) => { kernel = k; });
    const kept = await kernel.popover({ anchor: { x: 0, y: 0 }, mount: () => {} });
    document.getElementById('outside')!.dispatchEvent(new Event('pointerdown', { bubbles: true, composed: true }));
    expect(menuRoot()!.querySelector('.popover')).not.toBeNull();
    kept.close();
    await kernel.popover({ anchor: { x: 0, y: 0 }, mount: () => {}, dismiss: 'outside' });
    document.getElementById('outside')!.dispatchEvent(new Event('pointerdown', { bubbles: true, composed: true }));
    expect(menuRoot()!.querySelector('.popover')).toBeNull();
  });

  it('opens a popover on its anchor\'s right, else on the side that has room', async () => {
    let kernel!: FrameKernel;
    frame((k) => { kernel = k; });
    const box = () => menuRoot()!.querySelector<HTMLElement>('.popover')!.style;
    // A point anchor: right of it by default, on the left when asked.
    await kernel.popover({ anchor: { x: 100, y: 100 }, mount: () => {} });
    expect([box().left, box().top]).toEqual(['106px', '100px']);
    await kernel.popover({ anchor: { x: 100, y: 100 }, side: 'left', mount: () => {} });
    expect(box().left).toBe('94px');
    // No room on the right of the viewport's edge: the left instead.
    await kernel.popover({ anchor: { x: window.innerWidth - 4, y: 100 }, mount: () => {} });
    expect(box().left).toBe(`${window.innerWidth - 4 - 6}px`);
  });

  it('closes a popover from its close button, which content with its own can leave out', async () => {
    let kernel!: FrameKernel;
    frame((k) => { kernel = k; });
    const onClose = vi.fn();
    await kernel.popover({ anchor: { x: 0, y: 0 }, mount: () => {}, onClose });
    const box = menuRoot()!.querySelector<HTMLElement>('.popover')!;
    expect(menuRoot()!.activeElement).toBe(box);
    box.querySelector<HTMLButtonElement>('.close')!.click();
    expect(onClose).toHaveBeenCalled();
    await kernel.popover({ anchor: { x: 0, y: 0 }, mount: () => {}, closeButton: false });
    expect(menuRoot()!.querySelector('.popover .close')).toBeNull();
  });

  it('draws a grip bar with its close button, and moves to where the reader drops it by the bar', async () => {
    let kernel!: FrameKernel;
    frame((k) => { kernel = k; });
    const onDrop = vi.fn();
    const onClose = vi.fn();
    await kernel.popover({ anchor: { x: 100, y: 100 }, grip: true, mount: () => {}, onDrop, onClose });
    const box = menuRoot()!.querySelector<HTMLElement>('.popover')!;
    const grip = box.querySelector<HTMLElement>('.grip')!;
    expect(box.classList.contains('gripped')).toBe(true);
    expect(grip.querySelector('svg')).not.toBeNull();
    // Placed as any popover is, at first: beside its anchor.
    expect([box.style.left, box.style.top]).toEqual(['106px', '100px']);
    const frameDone = () => new Promise((resolve) => { requestAnimationFrame(resolve); });
    // jsdom lays nothing out, so the box measures 0 by 0 at the viewport's corner: a press at (10, 10) holds it 10px in.
    grip.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, button: 0, clientX: 10, clientY: 10 }));
    grip.dispatchEvent(new MouseEvent('pointermove', { bubbles: true, clientX: 60, clientY: 40 }));
    await frameDone();
    expect([box.style.left, box.style.top]).toEqual(['50px', '30px']);
    grip.dispatchEvent(new MouseEvent('pointerup', { bubbles: true }));
    expect(onDrop).toHaveBeenCalledWith({ right: 50, top: 30 });
    // Dropped, it no longer moves with what it was anchored to, nor with a press that isn't the bar's.
    grip.dispatchEvent(new MouseEvent('pointermove', { bubbles: true, clientX: 200, clientY: 200 }));
    await frameDone();
    expect([box.style.left, box.style.top]).toEqual(['50px', '30px']);
    grip.querySelector<HTMLButtonElement>('.close')!.click();
    expect(onClose).toHaveBeenCalled();

    // Opened again where it was dropped.
    const opened = await kernel.popover({ anchor: { x: 100, y: 100 }, grip: true, dropped: { right: 50, top: 30 }, mount: () => {} });
    const again = menuRoot()!.querySelector<HTMLElement>('.popover')!;
    expect([again.style.left, again.style.top]).toEqual(['50px', '30px']);
    opened.close();
  });

  it('lets a popover\'s content keep an Escape pressed inside it, to close something of its own', async () => {
    // Earlier tests' kernels leave popovers open on this document, and each would take the key first.
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    let kernel!: FrameKernel;
    frame((k) => { kernel = k; });
    const onClose = vi.fn();
    await kernel.popover({
      anchor: { x: 0, y: 0 },
      mount: (root) => {
        root.innerHTML = '<button>Side panel</button>';
        root.addEventListener('keydown', (event) => { if ((event as KeyboardEvent).key === 'Escape') event.preventDefault(); }, { once: true });
      },
      onClose,
    });
    const inside = menuRoot()!.querySelector<HTMLElement>('.popover .content')!.shadowRoot!.querySelector('button')!;
    const escape = () => new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, composed: true, cancelable: true });
    inside.dispatchEvent(escape());
    expect(onClose).not.toHaveBeenCalled();
    inside.dispatchEvent(escape());
    expect(onClose).toHaveBeenCalledOnce();
  });

  it('highlights nothing on open, then what the pointer or the arrows reach, skipping a disabled entry', async () => {
    const f = frame((kernel) => {
      kernel.menuItem({ id: 'a', label: 'A', target: 'node', run: () => {} });
      kernel.menuItem({ id: 'b', label: 'B', target: 'node', run: () => {} });
    }, { 'anfra.menu': () => [{ id: 'c', label: 'C', disabled: 'No' }] });
    f.emit('anfra.menu', { kinds: ['node'] });
    await flush();
    rightClick('inside');
    await settle();
    const focused = () => (menuRoot()!.activeElement as HTMLElement | null)?.dataset.item?.split(':')[1] ?? null;
    expect(focused()).toBeNull();
    entries()[1].dispatchEvent(new Event('pointermove', { bubbles: true, composed: true }));
    expect(focused()).toBe('notes.b');
    const arrow = (key: string) => document.dispatchEvent(new KeyboardEvent('keydown', { key }));
    arrow('ArrowDown');
    expect(focused()).toBe('notes.a');
    arrow('ArrowUp');
    expect(focused()).toBe('notes.b');
    entries()[2].dispatchEvent(new Event('pointermove', { bubbles: true, composed: true }));
    expect(focused()).toBeNull();
  });
});
