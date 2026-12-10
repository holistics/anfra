import {
  afterEach, beforeEach, describe, expect, it, vi,
} from 'vitest';
import type { BridgeMessage } from '../common/bridge';
import type { Backend } from '../common/types';
import { salesDataset, testUser } from '../app/testSupport';
import { createHost, type MountedDataApp } from '../host/runtime';
import type { Plugin } from '../host/plugin';
import { corePlugin } from './core';
import { exportPlugin } from './export';
import { lineagePlugin } from './lineage';
import { mailPlugin, mailtoLink } from './mail';
import { pictureFilename, renderPlugin } from './render';

// jsdom's Blob has no arrayBuffer(), which every browser the SDK runs in has.
if (!Blob.prototype.arrayBuffer) {
  Blob.prototype.arrayBuffer = function arrayBuffer (this: Blob) {
    return new Promise<ArrayBuffer>((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(reader.result as ArrayBuffer);
      reader.onerror = () => reject(reader.error);
      reader.readAsArrayBuffer(this);
    });
  };
}

let replies: BridgeMessage[];
let mounted: MountedDataApp | undefined;

beforeEach(() => {
  replies = [];
});

afterEach(() => {
  mounted?.unmount();
  mounted = undefined;
  vi.restoreAllMocks();
});

function backend (overrides: Partial<Backend> = {}): Backend {
  return {
    submitQuery: vi.fn(async () => ({ columns: [], values: [] })),
    fieldSuggestions: vi.fn(async () => []),
    ...overrides,
  };
}

function mount (...plugins: Plugin[]) {
  const host = createHost({ plugins: [corePlugin(backend()), ...plugins], frameScript: 'x' });
  mounted = host.mount({
    container: document.body, definition: '', datasets: { sales: salesDataset }, user: testUser,
  });
  vi.spyOn(mounted.frame.contentWindow!, 'postMessage').mockImplementation((message: unknown) => { replies.push(message as BridgeMessage); });
  return mounted;
}

function fromFrame (message: BridgeMessage) {
  window.dispatchEvent(new MessageEvent('message', { data: message, source: mounted!.frame.contentWindow }));
}

/** Until the frame has had `count` answers: reading a file's bytes takes more than a tick. */
const answered = (count: number) => vi.waitFor(() => { expect(replies.length).toBeGreaterThanOrEqual(count); });

const query = { dataset: 'sales', aql: 'explore {}', input: { filters: [], conditions: [], sorts: [], dateDrills: [] } };

describe('core', () => {
  /** The frame's `core.execute` calls, as the host made them. */
  const executes = () => replies.filter((message) => message.type === 'anfra:call' && message.name === 'core.execute') as { id: number, request: unknown }[];
  const answer = (id: number, result: unknown) => fromFrame({ type: 'anfra:result', id, ok: true, result });

  it('refreshes the frame through its core.execute, answering its summary', async () => {
    const app = mount();
    const refresh = app.call('core.refresh');
    await answered(1);
    expect(executes()[0].request).toBeNull();
    answer(executes()[0].id, { succeeded: ['revenue'], failed: ['orders'] });
    await expect(refresh).resolves.toEqual({ succeeded: ['revenue'], failed: ['orders'] });
  });

  it('runs one refresh at a time, and clears it once one ends however it ends', async () => {
    const app = mount();
    const first = app.call('core.refresh');
    await answered(1);
    await expect(app.call('core.refresh')).rejects.toThrow('A refresh is running already.');
    fromFrame({ type: 'anfra:result', id: executes()[0].id, ok: false, error: { name: 'DataAppError', code: 'call_failed', scope: 'server', message: 'gone' } });
    await expect(first).rejects.toThrow('gone');

    const second = app.call('core.refresh');
    await answered(2);
    answer(executes()[1].id, { succeeded: [], failed: [] });
    await second;

    const third = app.call('core.refresh');
    await answered(3);
    app.unmount();
    mounted = undefined;
    await expect(third).rejects.toThrow(/unmounted/);
    expect(app.commandState('core.refresh')).not.toHaveProperty('disabled');
  });

  it('is not the frame\'s to call: neither the refresh nor the frame\'s own execute', async () => {
    mount();
    fromFrame({ type: 'anfra:call', id: 1, name: 'core.refresh', request: null });
    fromFrame({ type: 'anfra:call', id: 2, name: 'core.execute', request: { force: true } });
    await answered(2);
    expect(replies).toEqual([
      { type: 'anfra:result', id: 1, ok: false, error: expect.objectContaining({ code: 'forbidden' }) },
      { type: 'anfra:result', id: 2, ok: false, error: expect.objectContaining({ code: 'invalid_request' }) },
    ]);
  });

  it('offers Refresh, disabled while a refresh runs and not while the frame runs its queries', async () => {
    const host = createHost({ plugins: [corePlugin(backend())], frameScript: 'x' });
    expect(host.commands).toEqual([expect.objectContaining({
      id: 'core.refresh', title: 'Refresh', icon: 'refresh', placement: 'primary', run: { call: 'core.refresh' },
    })]);
    // A button and a palette entry only: a key forwarded from the frame could not run a host-only call.
    expect(host.commands[0]!.shortcut).toBeUndefined();
    const app = mount();
    const states: unknown[] = [];
    app.onCommandsChange(() => states.push(app.commandState('core.refresh')));

    fromFrame({ type: 'anfra:call', id: 1, name: 'core.submitQuery', request: query });
    expect(app.commandState('core.refresh')).toEqual({});

    const run = app.run('core.refresh');
    await vi.waitFor(() => { expect(executes()).toHaveLength(1); });
    expect(app.commandState('core.refresh')).toEqual({ disabled: 'Refreshing…' });
    await expect(app.run('core.refresh')).rejects.toThrow('Refreshing…');
    answer(executes()[0].id, { succeeded: [], failed: [] });
    await run;
    expect(states).toEqual([{ disabled: 'Refreshing…' }, {}]);
  });
});

describe('export', () => {
  const link = {
    url: 'http://host/exports/download/t0k3n/revenue.csv', filename: 'revenue.csv', format: 'csv', rowCount: 3, expiresAt: new Date(0),
  };
  const request = { ...query, format: 'csv', formatOptions: { bom: true }, filename: 'revenue' };

  it('is made by the Backend, saved from the host page, then answered with its link', async () => {
    const clicked: { href: string, download: string, connected: boolean }[] = [];
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      clicked.push({ href: this.href, download: this.download, connected: this.isConnected });
    });
    const exportQuery = vi.fn(async () => link);
    mount(exportPlugin({ exportQuery }));
    fromFrame({ type: 'anfra:call', id: 3, name: 'export.query', request });
    await answered(1);
    expect(exportQuery).toHaveBeenCalledWith(request, expect.any(AbortSignal));
    expect(clicked).toEqual([{ href: link.url, download: 'revenue.csv', connected: true }]);
    expect(document.querySelector('a[download]')).toBeNull();
    expect(replies).toEqual([{ type: 'anfra:result', id: 3, ok: true, result: link }]);
  });

  it('needs a Backend that can export, as lineage needs one that can trace', () => {
    expect(() => exportPlugin({})).toThrow(/no exportQuery/);
    expect(() => lineagePlugin({})).toThrow(/no lineage/);
  });
});

describe('lineage', () => {
  it("is answered by the host's Backend", async () => {
    const traced = { results: [] };
    const lineage = vi.fn(async () => traced);
    mount(lineagePlugin({ lineage }));
    const request = { targets: [{ parent: 'orders', child: 'amount' }], limit: 5 };
    fromFrame({ type: 'anfra:call', id: 1, name: 'lineage.trace', request });
    await answered(1);
    expect(lineage).toHaveBeenCalledWith(request, expect.any(AbortSignal));
    expect(replies).toEqual([{ type: 'anfra:result', id: 1, ok: true, result: traced }]);
  });
});

describe('render', () => {
  const png = () => new Blob([new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0])]);
  const pdf = () => new Blob(['%PDF-1.4\n']);
  let clicked: { href: string, download: string }[];
  let saved: Blob[];

  beforeEach(() => {
    clicked = [];
    saved = [];
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      clicked.push({ href: this.href, download: this.download });
    });
    URL.createObjectURL = vi.fn((blob: Blob) => { saved.push(blob); return `blob:${saved.length}`; });
    URL.revokeObjectURL = vi.fn();
  });

  const save = (id: number, blob: unknown, filename: unknown) => fromFrame({
    type: 'anfra:call', id, name: 'render.save', request: { blob, filename },
  });

  it('offers the page as a PNG and a PDF, each drawn by the frame for the host', async () => {
    const app = mount(renderPlugin({ renderer: 'R' }));
    const host = createHost({ plugins: [corePlugin(backend()), renderPlugin({ renderer: 'R' })], frameScript: 'x' });
    expect(host.commands.map((command) => [command.id, command.title, command.placement])).toEqual([
      ['core.refresh', 'Refresh', 'primary'], ['render.png', 'Download as PNG', 'overflow'], ['render.pdf', 'Download as PDF', 'overflow'],
    ]);
    app.run('render.pdf').catch(() => {}); // the frame never answers: it is unmounted after
    await answered(1);
    expect(replies[0]).toMatchObject({ type: 'anfra:call', name: 'render.draw', request: { format: 'pdf' } });
  });

  it('shows its commands as disabled while the frame draws, and answers what it drew', async () => {
    const app = mount(renderPlugin({ renderer: 'R' }));
    const run = app.run('render.png');
    await answered(1);
    expect(app.commandState('render.pdf')).toEqual({ disabled: 'Drawing a picture…' });
    await expect(app.run('render.pdf')).rejects.toThrow('Drawing a picture…');
    const { id } = replies[0] as { id: number };
    fromFrame({ type: 'anfra:result', id, ok: true, result: { omitted: [] } });
    await expect(run).resolves.toEqual({ omitted: [] });
    expect(app.commandState('render.pdf')).toEqual({});
  });

  it('shows its commands as disabled while a picture saves', async () => {
    const app = mount(renderPlugin({ renderer: 'R' }));
    const states: unknown[] = [];
    app.onCommandsChange(() => states.push(app.commandState('render.png')));
    save(1, png(), 'Sales.png');
    await answered(1);
    expect(states).toEqual([{ disabled: 'Saving a picture…' }, {}]);
  });

  it('serves the renderer as its frame body, and saves the file the frame makes', async () => {
    mount(renderPlugin({ renderer: 'RENDERER' }));
    fromFrame({ type: 'anfra:call', id: 1, name: 'anfra.body', request: { plugin: 'render' } });
    save(2, png(), 'Sales.png');
    await answered(2);
    expect(replies).toEqual([
      { type: 'anfra:result', id: 1, ok: true, result: 'RENDERER' },
      { type: 'anfra:result', id: 2, ok: true, result: null },
    ]);
    expect(clicked).toEqual([{ href: 'blob:1', download: 'Sales.png' }]);
    expect(saved[0].type).toBe('image/png');
  });

  it('saves a file as the picture its bytes are, under a name ending in its extension', async () => {
    mount(renderPlugin({ renderer: 'R' }));
    save(1, pdf(), 'Q3 report.pdf.exe');
    await answered(1);
    expect(replies).toEqual([{ type: 'anfra:result', id: 1, ok: true, result: null }]);
    expect(clicked).toEqual([{ href: 'blob:1', download: 'Q3 report.pdf.exe.pdf' }]);
    expect(saved[0].type).toBe('application/pdf');
  });

  it('saves a Blob or a File made in another realm, as a host that mounts the frame in a document of its own receives it', async () => {
    const other = document.createElement('iframe');
    document.body.append(other);
    const realm = other.contentWindow as unknown as { Blob: typeof Blob, File: typeof File };
    const blob = new realm.Blob([new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0])]);
    const file = new realm.File(['%PDF-1.4\n'], 'drawn.pdf');
    expect(blob instanceof Blob || file instanceof Blob).toBe(false);
    try {
      mount(renderPlugin({ renderer: 'R' }));
      save(1, blob, 'Sales.png');
      await answered(1);
      save(2, file, 'Sales.pdf');
      await answered(2);
      expect(replies).toEqual([
        { type: 'anfra:result', id: 1, ok: true, result: null },
        { type: 'anfra:result', id: 2, ok: true, result: null },
      ]);
      expect(clicked).toEqual([{ href: 'blob:1', download: 'Sales.png' }, { href: 'blob:2', download: 'Sales.pdf' }]);
      expect(saved.every((saving) => saving instanceof Blob)).toBe(true);
      expect(saved.map((saving) => saving.type)).toEqual(['image/png', 'application/pdf']);
    } finally {
      other.remove();
    }
  });

  it('refuses to save what is not a PNG or a PDF, whatever it is called', async () => {
    mount(renderPlugin({ renderer: 'R' }));
    save(1, new Blob(['MZ\x90\x00'], { type: 'image/png' }), 'Sales.png');
    await answered(1);
    save(2, 'not a blob', 'Sales.png');
    await answered(2);
    expect(replies).toEqual([
      { type: 'anfra:result', id: 1, ok: false, error: { name: 'DataAppError', code: 'invalid_request', scope: 'client', message: 'Only a PNG or a PDF rendering can be saved.' } },
      { type: 'anfra:result', id: 2, ok: false, error: { name: 'DataAppError', code: 'invalid_request', scope: 'client', message: 'A rendering must be saved as a file.' } },
    ]);
    expect(clicked).toEqual([]);
  });

  it('saves one file at a time, and a few in a window, per frame', async () => {
    vi.useFakeTimers({ toFake: ['Date'] });
    try {
      mount(renderPlugin({ renderer: 'R' }));
      save(1, png(), 'a');
      save(2, png(), 'b');
      await answered(2);
      for (let id = 3; id <= 7; id++) {
        save(id, png(), String(id));
        await answered(id);
      }
      vi.setSystemTime(Date.now() + 10_000);
      save(8, png(), 'later');
      await answered(8);
      const busy = { name: 'DataAppError', code: 'invalid_request', scope: 'client', message: 'Too many files saved at once: try again in a few seconds.' };
      expect(replies.map((r) => (r.type === 'anfra:result' && !r.ok ? [r.id, r.error] : r.type === 'anfra:result' && r.id))).toEqual([
        [2, busy], 1, 3, 4, 5, 6, [7, busy], 8,
      ]);
      expect(clicked.map((c) => c.download)).toEqual(['a.png', '3.png', '4.png', '5.png', '6.png', 'later.png']);
    } finally {
      vi.useRealTimers();
    }
  });

  it('is off where it is not installed: nothing saves a file', async () => {
    mount();
    save(1, png(), 'x.png');
    await answered(1);
    expect(replies).toEqual([{ type: 'anfra:result', id: 1, ok: false, error: { name: 'DataAppError', code: 'invalid_request', scope: 'client', message: "Nothing on this host answers 'render.save'." } }]);
  });

  it('keeps the words of a name, drops what a file system or a reader would misread, and ends in the extension', () => {
    expect(pictureFilename('Sales - Revenue.png', 'png')).toBe('Sales - Revenue.png');
    expect(pictureFilename('Sales - Revenue.PNG', 'png')).toBe('Sales - Revenue.PNG');
    expect(pictureFilename('Sales 2026.10', 'pdf')).toBe('Sales 2026.10.pdf');
    expect(pictureFilename('../../etc/passwd', 'png')).toBe('-..-etc-passwd.png');
    expect(pictureFilename('invoice‮gnp.exe', 'png')).toBe('invoicegnp.exe.png');
    expect(pictureFilename('a\nb\u0000c', 'png')).toBe('abc.png');
    expect(pictureFilename('   ...  ', 'png')).toBe('Rendering.png');
    expect(pictureFilename(42, 'pdf')).toBe('Rendering.pdf');
    expect(pictureFilename('x'.repeat(300), 'png')).toHaveLength(204);
  });
});

describe('mail', () => {
  let opened: string[];
  let targets: string[];

  beforeEach(() => {
    opened = [];
    targets = [];
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      opened.push(this.href);
      targets.push(`${this.target} ${this.rel}`);
    });
  });

  const compose = (id: number, draft: unknown) => fromFrame({ type: 'anfra:call', id, name: 'mail.compose', request: draft });
  const refused = (id: number, message: string) => ({
    type: 'anfra:result', id, ok: false, error: { name: 'DataAppError', code: 'invalid_request', scope: 'client', message },
  });

  it('opens the draft the frame wrote as a mailto link, from the host page', async () => {
    mount(mailPlugin());
    compose(1, { to: ['ana@acme.com', 'bo@acme.com'], cc: 'cy@acme.com', subject: 'Revenue: March', body: 'Fell 12%.\nSee the app.' });
    await answered(1);
    expect(replies).toEqual([{ type: 'anfra:result', id: 1, ok: true, result: null }]);
    expect(opened).toEqual(['mailto:ana@acme.com,bo@acme.com?cc=cy@acme.com&subject=Revenue%3A%20March&body=Fell%2012%25.%0D%0ASee%20the%20app.']);
    // A webmail site that takes mailto: links opens in its own tab, and the Data App stays.
    expect(targets).toEqual(['_blank noopener']);
  });

  it('refuses a draft it would have to change, and opens nothing', async () => {
    mount(mailPlugin());
    compose(1, { to: 'ana@acme.com?bcc=eve@evil.com' });
    await answered(1);
    compose(2, { to: 'ana@acme.com', subject: 'Hi\nBcc: eve@evil.com' });
    await answered(2);
    expect(replies).toEqual([
      refused(1, "'ana@acme.com?bcc=eve@evil.com' in the draft's 'to' isn't an email address. Write it as name@domain, without a display name."),
      refused(2, "The draft's 'subject' must be one line, without line breaks or tabs."),
    ]);
    expect(opened).toEqual([]);
  });

  it('opens a few drafts in a window, per frame', async () => {
    vi.useFakeTimers({ toFake: ['Date'] });
    try {
      mount(mailPlugin());
      for (let id = 1; id <= 4; id++) {
        compose(id, { to: 'ana@acme.com' });
        await answered(id);
      }
      vi.setSystemTime(Date.now() + 10_000);
      compose(5, { to: 'ana@acme.com' });
      await answered(5);
      expect(replies.map((r) => (r.type === 'anfra:result' && r.ok ? r.id : r))).toEqual([
        1, 2, 3, refused(4, 'A Data App can open at most 3 drafts in 10 seconds. Try again in a few seconds.'), 5,
      ]);
      expect(opened).toHaveLength(4);
    } finally {
      vi.useRealTimers();
    }
  });

  it("counts each frame's drafts apart: one frame at its limit leaves another free", async () => {
    const host = createHost({ plugins: [corePlugin(backend()), mailPlugin()], frameScript: 'x' });
    const mountOne = () => host.mount({ container: document.body, definition: '', datasets: { sales: salesDataset }, user: testUser });
    const first = mountOne();
    const second = mountOne();
    const answers = new Map<Window, BridgeMessage[]>();
    for (const frame of [first.frame, second.frame]) {
      const win = frame.contentWindow!;
      answers.set(win, []);
      vi.spyOn(win, 'postMessage').mockImplementation((message: unknown) => { answers.get(win)!.push(message as BridgeMessage); });
    }
    const send = (from: MountedDataApp, id: number) => window.dispatchEvent(new MessageEvent('message', {
      data: { type: 'anfra:call', id, name: 'mail.compose', request: { to: 'ana@acme.com' } }, source: from.frame.contentWindow,
    }));
    try {
      for (let id = 1; id <= 4; id++) send(first, id);
      send(second, 1);
      await vi.waitFor(() => {
        expect(answers.get(first.frame.contentWindow!)).toHaveLength(4);
        expect(answers.get(second.frame.contentWindow!)).toHaveLength(1);
      });
      expect(answers.get(first.frame.contentWindow!)![3]).toMatchObject({ ok: false });
      expect(answers.get(second.frame.contentWindow!)).toEqual([{ type: 'anfra:result', id: 1, ok: true, result: null }]);
      expect(opened).toHaveLength(4);
    } finally {
      first.unmount();
      second.unmount();
    }
  });

  it('takes a positive whole number as its longest link, and nothing else', () => {
    for (const bad of [0, -1, 1.5, Number.NaN, Number.POSITIVE_INFINITY]) {
      expect(() => mailPlugin({ maxLinkLength: bad })).toThrow(`mailPlugin's maxLinkLength must be a positive whole number of characters, not ${String(bad)}.`);
    }
    expect(() => mailPlugin({ maxLinkLength: 8000 })).not.toThrow();
  });

  it('is off where it is not installed: nothing opens a draft', async () => {
    mount();
    compose(1, { to: 'ana@acme.com' });
    await answered(1);
    expect(replies).toEqual([refused(1, "Nothing on this host answers 'mail.compose'.")]);
    expect(opened).toEqual([]);
  });
});

describe('mailtoLink', () => {
  it('leaves out what the draft leaves out', () => {
    expect(mailtoLink({})).toBe('mailto:');
    expect(mailtoLink({ to: 'ana@acme.com' })).toBe('mailto:ana@acme.com');
    expect(mailtoLink({ subject: 'Hi', bcc: ['bo@acme.com'] })).toBe('mailto:?bcc=bo@acme.com&subject=Hi');
  });

  it('encodes what is not ASCII, and every line break as CRLF', () => {
    expect(mailtoLink({ to: 'an@acmé.vn', subject: 'Doanh thu', body: 'a\r\nb\rc\nd\u0085e\u2028f\u2029g' }))
      .toBe('mailto:an@acm%C3%A9.vn?subject=Doanh%20thu&body=a%0D%0Ab%0D%0Ac%0D%0Ad%0D%0Ae%0D%0Af%0D%0Ag');
  });

  it('refuses what is not a draft, or a field of the wrong kind', () => {
    expect(() => mailtoLink('ana@acme.com')).toThrow('A draft must be an object with any of to, cc, bcc, subject, and body.');
    expect(() => mailtoLink({ cc: [42] })).toThrow("The draft's 'cc' must be an email address, or a list of them.");
    expect(() => mailtoLink({ to: 'Ana <ana@acme.com>' })).toThrow("isn't an email address");
    expect(() => mailtoLink({ to: 'a@b.com,c@d.com' })).toThrow("isn't an email address");
    expect(() => mailtoLink({ body: { html: '<b>x</b>' } })).toThrow("The draft's 'body' must be text.");
    expect(() => mailtoLink({ body: 'bad \ud800' })).toThrow("The draft's 'body' has half of a character, often from cutting text in the middle of an emoji. Cut it between characters, or remove the half.");
  });

  it('refuses an address with a character a reader cannot see, naming it, since the mail app would show another address', () => {
    const invisible = {
      'a\u0000b@acme.com': 'U+0000', 'ana@acme\u202Emoc.com': 'U+202E', 'an\u200Ba@acme.com': 'U+200B', 'ana\u2028@acme.com': 'U+2028',
      'an\u3164a@acme.com': 'U+3164', 'an\u2800a@acme.com': 'U+2800', 'an\u034Fa@acme.com': 'U+034F', 'ana\uFE0F@acme.com': 'U+FE0F',
    };
    for (const [address, codePoint] of Object.entries(invisible)) {
      expect(() => mailtoLink({ to: address })).toThrow(`in the draft's 'to' has a character a reader can't see (${codePoint}). Remove it from the address.`);
    }
  });

  it('takes an address with combining marks, as addresses in many scripts have', () => {
    expect(mailtoLink({ to: 'नमस्ते@उदाहरण.भारत' })).toBe(`mailto:${encodeURIComponent('नमस्ते')}@${encodeURIComponent('उदाहरण.भारत')}`);
  });

  it('refuses a subject over one line, whatever breaks it', () => {
    for (const subject of ['a\nb', 'a\rb', 'a\tb', 'a\u0085b', 'a\u2028Bcc: eve@evil.com', 'a\u2029b']) {
      expect(() => mailtoLink({ subject })).toThrow("The draft's 'subject' must be one line, without line breaks or tabs.");
    }
    expect(() => mailtoLink({ subject: 'مرحبا \u200Fsales' })).not.toThrow();
  });

  it('refuses a draft whose link would be longer than the most a mail app may take', () => {
    expect(mailtoLink({ body: 'x'.repeat(1987) })).toHaveLength(2000);
    expect(() => mailtoLink({ body: 'x'.repeat(1988) })).toThrow(
      'The draft is too long to open in a mail app. Its link is 2,001 characters, and this host opens links of at most 2,000. Shorten the body or the subject, or send it to fewer recipients.',
    );
    expect(mailtoLink({ body: 'x'.repeat(1988) }, 5000)).toHaveLength(2001);
  });
});
