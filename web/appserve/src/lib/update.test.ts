import {
  afterEach, beforeEach, describe, expect, it, vi,
} from 'vitest';
import { effectScope, nextTick, ref } from 'vue';
import type { UpdateEvent } from './server';

const toasts = vi.hoisted(() => {
  let next = 0;
  return { custom: vi.fn(() => `toast-${++next}`), dismiss: vi.fn() };
});
vi.mock('vue-sonner', () => ({ toast: toasts }));

const serverMock = vi.hoisted(() => ({
  events: [] as UpdateEvent[],
  versions: [] as (string | undefined)[],
  hold: undefined as Promise<void> | undefined,
}));
vi.mock('./server', async (importOriginal) => ({
  ...await importOriginal<typeof import('./server')>(),
  runUpdate: async (_version: string, onEvent: (e: UpdateEvent) => void) => {
    serverMock.events.forEach(onEvent);
    await serverMock.hold;
  },
  version: async () => {
    const current = serverMock.versions.length > 1 ? serverMock.versions.shift() : serverMock.versions[0];
    return current ? { current } : undefined;
  },
}));

const { useUpdate } = await import('./update');

function start (notesOpen = ref(false)) {
  const onUpdated = vi.fn();
  const run = effectScope().run(() => useUpdate({ notesOpen, onUpdated }))!;
  return { ...run, onUpdated, notesOpen };
}

type Shown = { componentProps: { type?: string, title: string, description?: string, action?: { label: string } }, duration: number, toasterId?: string };
const shown = (): Shown[] => toasts.custom.mock.calls.map((call) => (call as unknown as [unknown, Shown])[1]);
const lastShown = (): Shown => shown().at(-1)!;

beforeEach(() => {
  vi.useFakeTimers();
  Object.values(toasts).forEach((fn) => fn.mockClear());
  serverMock.hold = undefined;
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('useUpdate', () => {
  it('checks the new binary once downloaded, without hanging on the download\'s 100%', async () => {
    serverMock.events = [{ phase: 'downloading', progress: 1 }, { phase: 'checking' }];
    serverMock.hold = new Promise(() => {});
    const update = start();
    void update.start('0.21.0', '0.24.0');
    await vi.advanceTimersByTimeAsync(0);
    expect(update.state.value).toEqual({ phase: 'checking', progress: 1 });
  });

  it('goes from starting through the download to Updated, once serve answers on the new version', async () => {
    serverMock.events = [{ phase: 'starting' }, { phase: 'downloading', progress: 0.46 }, { phase: 'checking' }, { phase: 'restarting' }];
    // Down while it restarts, then up on the old version a moment, then on the new.
    serverMock.versions = [undefined, '0.21.0', '0.24.0'];
    const update = start();
    const run = update.start('0.21.0', '0.24.0');
    await vi.advanceTimersByTimeAsync(0);
    expect(update.state.value.phase).toBe('restarting');
    await vi.advanceTimersByTimeAsync(1500);
    expect(update.state.value.phase).toBe('done');
    expect(update.onUpdated).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(1000);
    await run;
    expect(update.onUpdated).toHaveBeenCalledWith('0.21.0', '0.24.0');
    expect(update.state.value.phase).toBe('idle');
  });

  it('accepts serve back on a newer version than asked, as when the binary on disk was newer', async () => {
    serverMock.events = [{ phase: 'restarting' }];
    serverMock.versions = ['0.26.0'];
    const update = start();
    const run = update.start('0.21.0', '0.24.0');
    await vi.advanceTimersByTimeAsync(2000);
    await run;
    expect(update.onUpdated).toHaveBeenCalledWith('0.21.0', '0.26.0');
  });

  it('reads "Downloading…" for a download of unknown size', async () => {
    serverMock.events = [{ phase: 'downloading' }];
    serverMock.hold = new Promise(() => {});
    const update = start();
    void update.start('0.21.0', '0.24.0');
    await vi.advanceTimersByTimeAsync(0);
    expect(update.state.value).toEqual({ phase: 'downloading', progress: undefined });
  });

  it('starts once while it runs', async () => {
    serverMock.events = [];
    serverMock.hold = new Promise(() => {});
    const update = start();
    void update.start('0.21.0', '0.24.0');
    await vi.advanceTimersByTimeAsync(0);
    await update.start('0.21.0', '0.24.0');
    expect(update.state.value.phase).toBe('starting');
  });

  it('fails, offering the prompt, where the reader can reach it; trying again closes that toast', async () => {
    serverMock.events = [{ phase: 'starting' }, { phase: 'failed', error: { code: 'unavailable', message: 'GitHub returned 503' } }];
    const update = start();
    await update.start('0.21.0', '0.24.0');
    expect(update.state.value.phase).toBe('failed');
    const failed = lastShown();
    expect(failed.componentProps).toMatchObject({
      type: 'error', title: "Couldn't update to v0.24.0", description: 'Try again, or have your agent run the update', action: { label: 'Copy prompt' },
    });
    expect(failed.duration).toBe(Infinity);
    expect(failed.toasterId).toBeUndefined();

    await update.start('0.21.0', '0.24.0');
    expect(toasts.dismiss).toHaveBeenCalledWith('toast-1');
  });

  it('shows a failure in the notes while they are open, and moves it to the page when they close', async () => {
    serverMock.events = [{ phase: 'failed' }];
    const update = start(ref(true));
    await update.start('0.21.0', '0.24.0');
    expect(lastShown().toasterId).toBe('release-notes');
    const inNotes = toasts.custom.mock.results.at(-1)!.value as string;

    update.notesOpen.value = false;
    await nextTick();
    expect(toasts.dismiss).toHaveBeenCalledWith(inNotes);
    expect(lastShown().componentProps.title).toBe("Couldn't update to v0.24.0");
    expect(lastShown().toasterId).toBeUndefined();
  });

  it('fails when serve does not come back on the new version in time', async () => {
    serverMock.events = [{ phase: 'restarting' }];
    serverMock.versions = ['0.21.0'];
    const update = start();
    const run = update.start('0.21.0', '0.24.0');
    await vi.advanceTimersByTimeAsync(61_000);
    await run;
    expect(update.state.value.phase).toBe('failed');
    expect(update.onUpdated).not.toHaveBeenCalled();
  });

  it('copies the prompt or the command, and says where to paste it', async () => {
    const writeText = vi.fn(async () => {});
    vi.stubGlobal('navigator', { clipboard: { writeText } });
    const update = start();
    await update.copy('prompt', '0.24.0');
    expect(writeText).toHaveBeenCalledWith('Update anfra to v0.24.0: run `anfra update`, then restart `anfra serve`.');
    expect(lastShown().componentProps).toEqual({ type: 'success', title: 'Prompt copied', description: 'Paste it into your agent to update anfra' });
    expect(lastShown().duration).toBe(4000);
    await update.copy('command', '0.24.0');
    expect(writeText).toHaveBeenLastCalledWith('anfra update');
    expect(lastShown().componentProps).toEqual({ type: 'success', title: 'Command copied', description: 'Run it in a terminal, then restart anfra serve' });
  });

  it('shows what it couldn\'t copy, to select instead', async () => {
    vi.stubGlobal('navigator', { clipboard: { writeText: vi.fn(async () => { throw new Error('denied'); }) } });
    const update = start();
    await update.copy('command', '0.24.0');
    expect(lastShown().componentProps.title).toBe("Couldn't copy the command");
    expect(lastShown().componentProps.description).toContain('anfra update');
  });
});

describe('runUpdate', () => {
  it('reads each event of the stream, however its chunks are cut', async () => {
    vi.useRealTimers();
    const chunks = ['data: {"phase":"star', 'ting"}\n\ndata: {"phase":"downloading","progress":0.5}\n', '\ndata: {"phase":"restarting"}\n\n'];
    vi.stubGlobal('fetch', vi.fn(async () => new Response(new ReadableStream({
      start (controller) {
        for (const c of chunks) controller.enqueue(new TextEncoder().encode(c));
        controller.close();
      },
    }), { headers: { 'Content-Type': 'text/event-stream' } })));
    const { runUpdate } = await vi.importActual<typeof import('./server')>('./server');
    const seen: UpdateEvent[] = [];
    await runUpdate('0.24.0', (e) => seen.push(e));
    expect(seen).toEqual([{ phase: 'starting' }, { phase: 'downloading', progress: 0.5 }, { phase: 'restarting' }]);
  });

  it('is a failure, with the server\'s reason, when the update is refused', async () => {
    vi.useRealTimers();
    vi.stubGlobal('fetch', vi.fn(async () => Response.json({ error: { code: 'precondition_failed', message: 'anfra is already updating, from another page.' } }, { status: 409 })));
    const { runUpdate } = await vi.importActual<typeof import('./server')>('./server');
    const seen: UpdateEvent[] = [];
    await runUpdate('0.24.0', (e) => seen.push(e));
    expect(seen).toEqual([{ phase: 'failed', error: { code: 'precondition_failed', message: 'anfra is already updating, from another page.' } }]);
  });
});
