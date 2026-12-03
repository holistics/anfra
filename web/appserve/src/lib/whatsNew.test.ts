import {
  afterEach, beforeEach, describe, expect, it, vi,
} from 'vitest';
import { effectScope, nextTick, ref } from 'vue';
import type { Reading, Release, Version } from './server';
import { useWhatsNew } from './whatsNew';

const release = (version: string, date: string): Release => ({ version, date, url: `https://example.com/v${version}`, changes: [] });
const HISTORY = [release('0.24.0', '2026-12-02'), release('0.23.1', '2026-11-28'), release('0.21.0', '2026-11-04')];

let reading: Reading;
let releasesFail = false;
const marked: string[][] = [];

beforeEach(() => {
  reading = { read: [] };
  releasesFail = false;
  marked.length = 0;
  sessionStorage.clear();
  vi.stubGlobal('fetch', vi.fn(async (path: string, init?: RequestInit) => {
    if (path === '/appserve/releases') {
      return releasesFail ? new Response('{}', { status: 502 }) : Response.json(HISTORY);
    }
    if (path === '/appserve/releases/reading' && init?.method === 'POST') {
      const { read } = JSON.parse(init.body as string) as { read: string[] };
      marked.push(read);
      reading = { ...reading, read: [...reading.read, ...read] };
    }
    return Response.json(reading);
  }));
});
afterEach(() => vi.unstubAllGlobals());

const settle = async (): Promise<void> => {
  for (let i = 0; i < 5; i++) {
    await new Promise((resolve) => { setTimeout(resolve, 0); });
    await nextTick();
  }
};

function start (version: Version) {
  const scope = effectScope();
  const news = scope.run(() => useWhatsNew(ref(version)))!;
  return news;
}

describe('useWhatsNew', () => {
  it('offers the update while behind, and keeps offering it once its notes are read', async () => {
    const news = start({ current: '0.21.0', latest: '0.24.0' });
    await settle();
    expect(news.card.value).toEqual({ kind: 'update', from: '0.21.0', to: '0.24.0' });
    expect(news.hasUnread.value).toBe(true);

    news.openNew();
    await settle();
    // The update's releases, the newest open, and shown means read.
    expect(news.list.value.map((r) => r.version)).toEqual(['0.24.0', '0.23.1']);
    expect(news.selected.value).toBe('0.24.0');
    expect(marked).toEqual([['0.24.0']]);
    expect(news.isUnread('0.24.0')).toBe(false);
    expect(news.isUnread('0.23.1')).toBe(true);
    expect(news.card.value?.kind).toBe('update');
  });

  it('says what an update brought, and goes once the notes are opened', async () => {
    reading = { previous: '0.21.0', read: [] };
    const news = start({ current: '0.24.0' });
    await settle();
    expect(news.card.value).toEqual({ kind: 'updated', version: '0.24.0' });
    news.openNew();
    await settle();
    expect(news.card.value).toBeUndefined();
    expect(news.list.value.map((r) => r.version)).toEqual(['0.24.0', '0.23.1']);
  });

  it('leaves the card gone in a new tab once the version running is read, older ones unread or not', async () => {
    reading = { previous: '0.21.0', read: ['0.24.0'] };
    const news = start({ current: '0.24.0' });
    await settle();
    expect(news.card.value).toBeUndefined();
    expect(news.isUnread('0.23.1')).toBe(true);
    expect(news.hasUnread.value).toBe(true);
  });

  it('loads the history again for open notes when the server comes back on another version', async () => {
    const version = ref<Version>({ current: '0.23.1' });
    const news = effectScope().run(() => useWhatsNew(version))!;
    await settle();
    news.openNew();
    await settle();
    expect(news.status.value).toBe('ready');
    version.value = { current: '0.24.0' };
    await settle();
    expect(news.status.value).toBe('ready');
    expect(news.list.value.map((r) => r.version)).toEqual(['0.24.0']);
  });

  it('opens on the release run, alone, when nothing is new', async () => {
    const news = start({ current: '0.23.1' });
    await settle();
    expect(news.card.value).toBeUndefined();
    expect(news.hasUnread.value).toBe(false);
    news.openNew();
    await settle();
    expect(news.list.value.map((r) => r.version)).toEqual(['0.23.1']);
    news.showAll();
    await nextTick();
    expect(news.list.value).toHaveLength(3);
    expect(news.selected.value).toBe('0.23.1');
    expect(marked).toEqual([]);
  });

  it('hides a dismissed card for the session, leaving the notes unread', async () => {
    reading = { previous: '0.21.0', read: [] };
    const news = start({ current: '0.24.0' });
    await settle();
    news.dismissCard();
    await nextTick();
    expect(news.card.value).toBeUndefined();
    expect(news.hasUnread.value).toBe(true);
    expect(start({ current: '0.24.0' }).card.value).toBeUndefined();
  });

  it('closes the update card up into what an update from this page installed, read or not', async () => {
    reading = { read: ['0.24.0', '0.23.1'] };
    const version = ref<Version>({ current: '0.21.0', latest: '0.24.0' });
    const news = effectScope().run(() => useWhatsNew(version))!;
    await settle();
    expect(news.card.value?.kind).toBe('update');
    news.updated('0.21.0', '0.24.0');
    version.value = { current: '0.24.0' };
    await settle();
    expect(news.card.value).toEqual({ kind: 'updated', version: '0.24.0' });
    news.openNew();
    await settle();
    expect(news.card.value).toBeUndefined();
  });

  it('keeps open notes as they are when an update from this page lands on a release they hold', async () => {
    const version = ref<Version>({ current: '0.21.0', latest: '0.24.0' });
    const news = effectScope().run(() => useWhatsNew(version))!;
    await settle();
    news.openNew();
    await settle();
    const requests = (fetch as unknown as { mock: { calls: unknown[][] } }).mock.calls.filter(([path]) => path === '/appserve/releases').length;
    news.updated('0.21.0', '0.24.0');
    version.value = { current: '0.24.0' };
    await settle();
    expect(news.status.value).toBe('ready');
    expect((fetch as unknown as { mock: { calls: unknown[][] } }).mock.calls.filter(([path]) => path === '/appserve/releases')).toHaveLength(requests);
  });

  it('still says what an update brought when the history is out of reach, and fails the notes', async () => {
    releasesFail = true;
    reading = { previous: '0.21.0', read: [] };
    const news = start({ current: '0.24.0' });
    await settle();
    expect(news.status.value).toBe('error');
    expect(news.card.value).toEqual({ kind: 'updated', version: '0.24.0' });

    releasesFail = false;
    news.retry();
    await settle();
    expect(news.status.value).toBe('ready');
  });
});
