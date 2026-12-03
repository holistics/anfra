import {
  computed, ref, watch, type Ref,
} from 'vue';
import { useStorage } from '@vueuse/core';
import * as server from './server';
import {
  cardFor, cardKey, inRange, newRange, runningRelease, versionsIn, type Card,
} from './releaseNotes';

export type NotesStatus = 'idle' | 'loading' | 'ready' | 'error';
/** What the notes list: the releases new to the reader (else the one they run), or the whole history. */
export type NotesScope = 'new' | 'all';

export function useWhatsNew (version: Ref<server.Version | undefined>) {
  const history = ref<server.Release[]>([]);
  const status = ref<NotesStatus>('idle');
  const reading = ref<server.Reading>({ read: [] });
  // Per tab session: × hides the card without reading the notes.
  const dismissed = useStorage('anfra.whats-new.dismissed', '', sessionStorage);
  const open = ref(false);
  const scope = ref<NotesScope>('new');
  const selected = ref('');
  // The version an update from this page installed: its card says so even when its notes were read
  // while waiting to update.
  const updatedTo = ref<string>();

  const running = computed(() => version.value?.current);
  const range = computed(() => (running.value ? newRange(running.value, version.value?.latest, reading.value.previous) : undefined));

  let request: Promise<void> | undefined;
  function loadHistory (): Promise<void> {
    if (request) return request;
    if (status.value === 'ready') return Promise.resolve();
    status.value = 'loading';
    request = server.releases().then((releases) => {
      history.value = releases;
      status.value = 'ready';
    }, () => {
      status.value = 'error';
    }).finally(() => { request = undefined; });
    return request;
  }

  async function loadReading (): Promise<void> {
    try {
      reading.value = await server.reading();
    } catch { /* nothing read yet, as far as this page knows */ }
  }

  const isUnread = (v: string): boolean => !!range.value && inRange(v, range.value) && !reading.value.read.includes(v);

  const card = computed<Card | undefined>(() => {
    if (!running.value) return undefined;
    const shown = cardFor(running.value, version.value?.latest, reading.value)
      ?? (updatedTo.value === running.value ? { kind: 'updated' as const, version: running.value } : undefined);
    return shown && cardKey(shown) !== dismissed.value ? shown : undefined;
  });
  const hasUnread = computed(() => !!range.value && versionsIn(range.value, history.value).some(isUnread));

  // Nothing new, or nothing listed for it: the release the reader runs, alone.
  const newReleases = computed(() => {
    const listed = range.value ? history.value.filter((r) => inRange(r.version, range.value!)) : [];
    if (listed.length) return listed;
    const own = running.value ? runningRelease(running.value, history.value) : undefined;
    return own ? [own] : history.value.slice(0, 1);
  });
  const list = computed(() => (scope.value === 'all' ? history.value : newReleases.value));

  // The newest unread release is what the reader came for.
  const pick = (releases: server.Release[]): string => (releases.find((r) => isUnread(r.version)) ?? releases[0])?.version ?? '';
  watch(list, (releases) => {
    if (!releases.some((r) => r.version === selected.value)) selected.value = pick(releases);
  });

  // Answers can arrive out of order: each adds to what this page knows, never takes from it.
  async function markRead (v: string): Promise<void> {
    reading.value = { ...reading.value, read: [...reading.value.read, v] };
    try {
      const answer = await server.markRead([v]);
      reading.value = { previous: answer.previous, read: [...new Set([...reading.value.read, ...answer.read])] };
    } catch { /* kept for this page: the server says so again on the next load */ }
  }
  // Shown means read, whichever way the notes were opened.
  watch([selected, open], ([v, isOpen]) => {
    if (isOpen && v && isUnread(v)) void markRead(v);
  });

  watch(range, (r) => { if (r) void loadHistory(); }, { immediate: true });
  // A server back on another version has another history, and another place in it.
  watch(running, (now, before) => {
    if (!before || now === before) return;
    void loadReading();
    // An update from this page went to a release the history already holds: open notes stay as they are.
    if (now === updatedTo.value) return;
    history.value = [];
    status.value = 'idle';
    if (open.value) void loadHistory();
  });
  void loadReading();

  function openNew (): void {
    scope.value = 'new';
    selected.value = pick(newReleases.value);
    open.value = true;
    // Opening the notes reads the news an update brought; an update still to run keeps its card.
    if (card.value?.kind === 'updated') dismissed.value = cardKey(card.value);
    void loadHistory();
  }

  return {
    card,
    hasUnread,
    isUnread,
    open,
    scope,
    selected,
    list,
    status,
    openNew,
    showAll: (): void => { scope.value = 'all'; },
    retry: (): void => { void loadHistory(); },
    dismissCard: (): void => { if (card.value) dismissed.value = cardKey(card.value); },
    /**
     * An update from this page replaced previous with version: the card closes up into what it
     * brought, as the restarted server, which recorded it, will say too.
     */
    updated: (previous: string, to: string): void => {
      reading.value = { ...reading.value, previous };
      updatedTo.value = to;
    },
  };
}

export type WhatsNew = ReturnType<typeof useWhatsNew>;
