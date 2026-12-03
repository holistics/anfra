import {
  computed, ref, watch, type Ref,
} from 'vue';
import { useStorage } from '@vueuse/core';
import * as server from './server';
import { cardKey, cardOf, type Card } from './releaseNotes';

export type NotesStatus = 'idle' | 'loading' | 'ready' | 'error';
/** What the notes list: what the last update brought (else the release running), or the whole history. */
export type NotesScope = 'new' | 'all';

export function useWhatsNew (version: Ref<server.Version | undefined>) {
  const releaseStatus = ref<server.ReleaseStatus>();
  const history = ref<server.Release[]>([]);
  const status = ref<NotesStatus>('idle');
  // Per tab session: × hides the card without reading the notes.
  const dismissed = useStorage('anfra.whats-new.dismissed', '', sessionStorage);
  const open = ref(false);
  const scope = ref<NotesScope>('new');
  const selected = ref('');

  // Each answer is numbered: one that arrives after a later ask, or after serve moved on, is stale.
  let statusAsk = 0;
  async function loadStatus (): Promise<void> {
    const mine = ++statusAsk;
    try {
      const answer = await server.releaseStatus();
      if (mine === statusAsk) releaseStatus.value = answer;
    } catch { /* no card and no dots, until the version changes */ }
  }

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

  const updated = computed(() => releaseStatus.value?.updated);
  const brought = computed(() => history.value.filter((r) => r.new));
  // The update's releases keep their dots through the visit: reading one doesn't read the rest.
  const isUnread = (v: string): boolean => !!updated.value && brought.value.some((r) => r.version === v);
  const hasUnread = computed(() => !!updated.value);

  const card = computed<Card | undefined>(() => {
    const shown = releaseStatus.value && cardOf(releaseStatus.value);
    return shown && cardKey(shown) !== dismissed.value ? shown : undefined;
  });

  const newReleases = computed(() => {
    const listed = updated.value ? brought.value : [];
    return listed.length ? listed : history.value.filter((r) => r.running);
  });
  const list = computed(() => (scope.value === 'all' ? history.value : newReleases.value));
  watch(list, (releases) => {
    if (!releases.some((r) => r.version === selected.value)) selected.value = releases[0]?.version ?? '';
  });

  async function markRead (through: string): Promise<void> {
    const mine = ++statusAsk;
    if (releaseStatus.value) releaseStatus.value = { ...releaseStatus.value, updated: undefined };
    try {
      const answer = await server.markRead(through);
      if (mine === statusAsk) releaseStatus.value = answer;
    } catch { /* read for this page: the server says otherwise on its next status */ }
  }
  // Notes that never loaded showed nothing to read.
  watch(open, (isOpen, was) => {
    if (isOpen) void loadHistory();
    else if (was && status.value === 'ready' && updated.value) void markRead(updated.value.to);
  });

  // The history runs up to the release running: serve back on another version has another.
  watch(() => releaseStatus.value?.running, (now, before) => {
    if (!before || now === before) return;
    load++;
    history.value = [];
    status.value = 'idle';
    if (open.value) void loadHistory();
  });
  // Read on each health check, so compared by value: a restart onto another version, or a newer
  // release the check found, changes the status.
  watch(
    () => (version.value ? `${version.value.current} ${version.value.latest ?? ''}` : undefined),
    (key) => { if (key) void loadStatus(); },
    { immediate: true },
  );

  function openNew (): void {
    scope.value = 'new';
    selected.value = newReleases.value[0]?.version ?? '';
    open.value = true;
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
    changelogUrl: computed(() => releaseStatus.value?.changelogUrl),
    openNew,
    showAll: (): void => { scope.value = 'all'; },
    retry: (): void => { void loadHistory(); },
    dismissCard: (): void => { if (card.value) dismissed.value = cardKey(card.value); },
    /**
     * An update from this page replaced from with to: the card closes up into what it brought at
     * once, as the restarted server, which recorded it, says on its next status.
     */
    updated: (from: string, to: string): void => {
      if (releaseStatus.value) releaseStatus.value = { running: to, changelogUrl: releaseStatus.value.changelogUrl, updated: { from, to } };
    },
  };
}

export type WhatsNew = ReturnType<typeof useWhatsNew>;
