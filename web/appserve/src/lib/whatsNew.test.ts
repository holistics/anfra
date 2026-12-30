import {
  afterEach, beforeEach, describe, expect, it, vi,
} from 'vitest';
import { effectScope, nextTick, ref } from 'vue';
import type { Release, ReleaseStatus, Version } from './server';
import { useWhatsNew } from './whatsNew';

const CHANGELOG = 'https://github.com/holistics/anfra/releases';

// The history as the server answers it, up to the release running: those the last update brought
// are new.
function historyOf (running: string, brought: string[] = []): Release[] {
  const all = [['0.24.0', '2026-12-02'], ['0.23.1', '2026-11-28'], ['0.21.0', '2026-11-04']];
  return all.slice(all.findIndex(([v]) => v === running)).map(([version, date]) => ({
    version, date, url: `https://example.com/v${version}`, changes: [], new: brought.includes(version), running: version === running,
  }));
}

let status: ReleaseStatus;
let served: Release[];
let releasesFail = false;
// History answers to hold back, to settle in the order a test picks.
let held: ((answer: Release[]) => void)[] | undefined;
const marked: string[] = [];

beforeEach(() => {
  status = { running: '0.23.1', changelogUrl: CHANGELOG };
  served = historyOf('0.23.1');
  releasesFail = false;
  held = undefined;
  marked.length = 0;
  sessionStorage.clear();
  vi.stubGlobal('fetch', vi.fn(async (path: string, init?: RequestInit) => {
    if (path === '/appserve/releases') {
      if (held) {
        const queue = held;
        return new Promise<Response>((resolve) => { queue.push((answer) => resolve(Response.json(answer))); });
      }
      return releasesFail ? new Response('{}', { status: 502 }) : Response.json(served);
    }
    if (path === '/appserve/releases/mark-read' && init?.method === 'POST') {
      const { version } = JSON.parse(init.body as string) as { version: string };
      marked.push(version);
      if (status.updated?.to === version) status = { running: status.running, changelogUrl: status.changelogUrl };
    }
    return Response.json(status);
  }));
});
afterEach(() => vi.unstubAllGlobals());

const settle = async (): Promise<void> => {
  for (let i = 0; i < 5; i++) {
    await new Promise((resolve) => { setTimeout(resolve, 0); });
    await nextTick();
  }
};

const loads = (of: string): number => (fetch as unknown as { mock: { calls: unknown[][] } }).mock.calls.filter(([path]) => path === of).length;

function start (version: Version) {
  const page = ref<Version | undefined>(version);
  const news = effectScope().run(() => useWhatsNew(page))!;
  return { news, page };
}

const versions = (releases: Release[]): string[] => releases.map((r) => r.version);

describe('useWhatsNew', () => {
  it('offers the update while behind with the changelog, never the notes of a release not installed', async () => {
    status = {
      running: '0.21.0', latest: { version: '0.24.0', url: 'https://example.com/v0.24.0' }, changelogUrl: CHANGELOG,
    };
    served = historyOf('0.21.0');
    const { news } = start({ current: '0.21.0', latest: '0.24.0' });
    await settle();
    expect(news.card.value).toEqual({
      kind: 'update', from: '0.21.0', to: '0.24.0', changelogUrl: CHANGELOG,
    });
    expect(news.hasUnread.value).toBe(false);
    expect(loads('/appserve/releases')).toBe(0);

    news.openNew();
    await settle();
    expect(versions(news.list.value)).toEqual(['0.21.0']);
  });

  it('says what an update brought, with dots through the visit, and reads it all when the notes close', async () => {
    status = { running: '0.24.0', changelogUrl: CHANGELOG, updated: { from: '0.21.0', to: '0.24.0' } };
    served = historyOf('0.24.0', ['0.24.0', '0.23.1']);
    const { news } = start({ current: '0.24.0' });
    await settle();
    expect(news.card.value).toEqual({ kind: 'updated', version: '0.24.0' });
    expect(news.hasUnread.value).toBe(true);

    news.openNew();
    await settle();
    expect(versions(news.list.value)).toEqual(['0.24.0', '0.23.1']);
    expect(news.selected.value).toBe('0.24.0');
    news.selected.value = '0.23.1';
    await settle();
    expect(news.isUnread('0.24.0')).toBe(true);
    expect(news.isUnread('0.23.1')).toBe(true);
    expect(news.isUnread('0.21.0')).toBe(false);
    expect(marked).toEqual([]);

    news.open.value = false;
    await settle();
    expect(marked).toEqual(['0.24.0']);
    expect(news.card.value).toBeUndefined();
    expect(news.hasUnread.value).toBe(false);
    expect(news.isUnread('0.23.1')).toBe(false);
  });

  it('keeps the update\'s card and reads nothing when the notes open but can\'t load, then retries', async () => {
    releasesFail = true;
    status = { running: '0.24.0', changelogUrl: CHANGELOG, updated: { from: '0.21.0', to: '0.24.0' } };
    const { news } = start({ current: '0.24.0' });
    await settle();
    news.openNew();
    await settle();
    expect(news.status.value).toBe('error');
    news.open.value = false;
    await settle();
    expect(marked).toEqual([]);
    expect(news.card.value).toEqual({ kind: 'updated', version: '0.24.0' });

    releasesFail = false;
    served = historyOf('0.24.0', ['0.24.0', '0.23.1']);
    news.openNew();
    await settle();
    expect(news.status.value).toBe('ready');
    expect(versions(news.list.value)).toEqual(['0.24.0', '0.23.1']);
  });

  it('opens on the release run, alone, when nothing is new, and reads nothing', async () => {
    const { news } = start({ current: '0.23.1' });
    await settle();
    expect(news.card.value).toBeUndefined();
    expect(news.hasUnread.value).toBe(false);
    news.openNew();
    await settle();
    expect(versions(news.list.value)).toEqual(['0.23.1']);
    news.showAll();
    await nextTick();
    expect(versions(news.list.value)).toEqual(['0.23.1', '0.21.0']);
    expect(news.selected.value).toBe('0.23.1');
    news.open.value = false;
    await settle();
    expect(marked).toEqual([]);
  });

  it('loads the history once the notes open, once for the version running', async () => {
    const { news } = start({ current: '0.23.1' });
    await settle();
    expect(loads('/appserve/releases')).toBe(0);
    news.openNew();
    await settle();
    news.open.value = false;
    await settle();
    news.openNew();
    await settle();
    expect(loads('/appserve/releases')).toBe(1);
  });

  it('asks for the status when the page\'s version changes, not on each health check', async () => {
    const { page } = start({ current: '0.23.1' });
    await settle();
    expect(loads('/appserve/releases/status')).toBe(1);
    page.value = { current: '0.23.1' };
    await settle();
    expect(loads('/appserve/releases/status')).toBe(1);

    status = { ...status, latest: { version: '0.24.0', url: 'https://example.com/v0.24.0' } };
    page.value = { current: '0.23.1', latest: '0.24.0' };
    await settle();
    expect(loads('/appserve/releases/status')).toBe(2);
  });

  it('loads the history again for open notes when serve comes back on another version', async () => {
    const { news, page } = start({ current: '0.23.1' });
    await settle();
    news.openNew();
    await settle();
    expect(versions(news.list.value)).toEqual(['0.23.1']);

    status = { running: '0.24.0', changelogUrl: CHANGELOG, updated: { from: '0.23.1', to: '0.24.0' } };
    served = historyOf('0.24.0', ['0.24.0']);
    page.value = { current: '0.24.0' };
    await settle();
    expect(news.status.value).toBe('ready');
    expect(versions(news.list.value)).toEqual(['0.24.0']);
    expect(loads('/appserve/releases')).toBe(2);
  });

  it('keeps the history of the version serve runs now, when it changed while the history loaded', async () => {
    held = [];
    const { news, page } = start({ current: '0.23.1' });
    await settle();
    news.openNew();
    await settle();
    status = { running: '0.24.0', changelogUrl: CHANGELOG };
    page.value = { current: '0.24.0' };
    await settle();
    expect(held).toHaveLength(2);
    held[1](historyOf('0.24.0'));
    held[0](historyOf('0.23.1'));
    await settle();
    expect(news.status.value).toBe('ready');
    expect(versions(news.list.value)).toEqual(['0.24.0']);
  });

  it('hides a dismissed card for the session, leaving the notes unread', async () => {
    status = { running: '0.24.0', changelogUrl: CHANGELOG, updated: { from: '0.21.0', to: '0.24.0' } };
    const { news } = start({ current: '0.24.0' });
    await settle();
    news.dismissCard();
    await nextTick();
    expect(news.card.value).toBeUndefined();
    expect(news.hasUnread.value).toBe(true);
    const again = start({ current: '0.24.0' }).news;
    await settle();
    expect(again.card.value).toBeUndefined();
  });

  it('closes the update card up into what an update from this page brought', async () => {
    status = {
      running: '0.21.0', latest: { version: '0.24.0', url: 'https://example.com/v0.24.0' }, changelogUrl: CHANGELOG,
    };
    served = historyOf('0.21.0');
    const { news, page } = start({ current: '0.21.0', latest: '0.24.0' });
    await settle();
    expect(news.card.value?.kind).toBe('update');
    news.updated('0.21.0', '0.24.0');
    expect(news.card.value).toEqual({ kind: 'updated', version: '0.24.0' });
    expect(news.hasUnread.value).toBe(true);

    // The restarted server recorded the update, and says the same.
    status = { running: '0.24.0', changelogUrl: CHANGELOG, updated: { from: '0.21.0', to: '0.24.0' } };
    served = historyOf('0.24.0', ['0.24.0', '0.23.1']);
    page.value = { current: '0.24.0' };
    await settle();
    expect(news.card.value).toEqual({ kind: 'updated', version: '0.24.0' });
    news.openNew();
    await settle();
    expect(versions(news.list.value)).toEqual(['0.24.0', '0.23.1']);
  });
});
