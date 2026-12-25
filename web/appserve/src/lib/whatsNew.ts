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

  // Each load is numbered: an answer that arrives after serve moved on is the old history.
  let load = 0;
  async function loadHistory (): Promise<void> {
    if (status.value === 'loading' || status.value === 'ready') return;
    status.value = 'loading';
    const mine = ++load;
    try {
      const releases = await server.releases();
      if (mine !== load) return;
      history.value = releases;
      status.value = 'ready';
    } catch {
      if (mine === load) status.value = 'error';
    }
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
  async function markRead (versions: string[]): Promise<void> {
    reading.value = { ...reading.value, read: [...reading.value.read, ...versions] };
    try {
      const answer = await server.markRead(versions);
      reading.value = { previous: answer.previous, read: [...new Set([...reading.value.read, ...answer.read])] };
    } catch { /* kept for this page: the server says so again on the next load */ }
  }
  // Shown means read, whichever way the notes were opened.
  watch([selected, open], ([v, isOpen]) => {
    if (isOpen && v && isUnread(v)) void markRead([v]);
  });
  // Closing the notes reads the rest of what's new: their rail kept its dots while they were open.
  // Notes that never loaded showed nothing to read.
  watch(open, (isOpen, was) => {
    if (!was || isOpen || status.value !== 'ready' || !range.value) return;
    const unread = versionsIn(range.value, history.value).filter(isUnread);
    if (unread.length) void markRead(unread);
  });

  // The history runs up to the newest release serve knows of: a newer one, whether serve found it
  // or runs it, has another history.
  const newest = computed(() => version.value?.latest ?? running.value);
  watch(newest, (now, before) => {
    if (!before || now === before) return;
    load++;
    history.value = [];
    status.value = 'idle';
    if (range.value || open.value) void loadHistory();
  });
  // A server back on another version has another place in the history.
  watch(running, (now, before) => { if (before && now !== before) void loadReading(); });
  // By its ends: the same range read again, as on each read of the version, loads nothing more.
  watch(() => range.value && `${range.value.after}..${range.value.through}`, (r) => { if (r) void loadHistory(); }, { immediate: true });
  void loadReading();

  function openNew (): void {
    scope.value = 'new';
    selected.value = pick(newReleases.value);
    open.value = true;
    // The card an update from this page shows for notes read before it: they're open again.
    updatedTo.value = undefined;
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
