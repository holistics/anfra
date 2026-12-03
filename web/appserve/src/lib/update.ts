import { ref, watch, type Ref } from 'vue';
import { dismissToast, showToast, type ToastMessage } from '@/components/ui/sonner';
import * as server from './server';

export type UpdatePhase = 'idle' | 'starting' | 'downloading' | 'checking' | 'restarting' | 'done' | 'failed';
/** `progress` is the download's share, 0 to 1; none while a download of unknown size runs. */
export interface UpdateState { phase: UpdatePhase, progress?: number }
/** The ways to update without the app: a prompt for the reader's agent, or the command for a terminal. */
export type UpdateCopy = 'prompt' | 'command';

export const NOTES_TOASTER = 'release-notes';

export const isBusy = (phase: UpdatePhase): boolean => phase !== 'idle' && phase !== 'failed';

const IDLE: UpdateState = { phase: 'idle', progress: 0 };
// Long enough to read "Updated" before the card turns into the just-updated one.
const DONE_MS = 1000;
// How long serve may take to start again on the new anfra: its sidecars start too.
const RESTART_MS = 60_000;
const POLL_MS = 500;
// A poll waits in the handed-over socket's queue until the new serve takes it: one that never
// does mustn't hold the wait past its deadline.
const POLL_TIMEOUT_MS = 2000;
// A confirmation has said all it has to once read; a failure waits for the reader.
const CONFIRM_MS = 4000;

const COPIES: Record<UpdateCopy, { text: (version: string) => string, title: string, body: string, failed: string }> = {
  prompt: {
    text: (version) => `Update anfra to v${version}: run \`anfra update\`, then restart \`anfra serve\`.`,
    title: 'Prompt copied',
    body: 'Paste it into your agent to update anfra',
    failed: "Couldn't copy the prompt",
  },
  command: {
    text: () => 'anfra update',
    title: 'Command copied',
    body: 'Run it in a terminal, then restart anfra serve',
    failed: "Couldn't copy the command",
  },
};

const sleep = (ms: number): Promise<void> => new Promise((resolve) => { setTimeout(resolve, ms); });

/**
 * The version serve answers again on, once it's another than the one before; none by the deadline.
 * The server checked that the new binary is the release asked for or newer before it restarted.
 */
async function cameBackOn (before: string): Promise<string | undefined> {
  const deadline = Date.now() + RESTART_MS;
  while (Date.now() < deadline) {
    await sleep(POLL_MS);
    const answer = await Promise.race([server.version(), sleep(POLL_TIMEOUT_MS).then(() => undefined)]);
    if (answer && answer.current !== before) return answer.current;
  }
  return undefined;
}

/**
 * Once serve answers on the new version, `onUpdated` gets the one it replaced and the one it runs:
 * a binary already newer on disk is what serve restarts on.
 */
export function useUpdate ({ notesOpen, onUpdated }: { notesOpen: Ref<boolean>, onUpdated: (from: string, to: string) => void }) {
  const state = ref<UpdateState>({ ...IDLE });
  let failure: { id: string | number, version: string, inNotes: boolean } | undefined;

  // Where the reader can reach it when it's raised: the notes are modal, so while they're open the
  // page's toasts are behind them.
  function raise (message: ToastMessage, duration: number, onDismiss?: (id: string | number) => void): string | number {
    return showToast(message, { duration, toasterId: notesOpen.value ? NOTES_TOASTER : undefined, onDismiss });
  }

  async function copy (what: UpdateCopy, version: string): Promise<void> {
    const { text, title, body, failed } = COPIES[what];
    try {
      await navigator.clipboard.writeText(text(version));
      raise({ type: 'success', title, description: body }, CONFIRM_MS);
    } catch {
      raise({ type: 'error', title: failed, description: `Select it here instead: ${text(version)}` }, Infinity);
    }
  }

  function raiseFailure (version: string): void {
    const id = raise({
      type: 'error',
      title: `Couldn't update to v${version}`,
      description: 'Try again, or have your agent run the update',
      action: { label: 'Copy prompt', onClick: () => { void copy('prompt', version); } },
    }, Infinity, (dismissed) => { if (failure?.id === dismissed) failure = undefined; });
    failure = { id, version, inNotes: notesOpen.value };
  }
  // A failure stays until it's dismissed: one in the notes would go with them, so it moves to the page.
  watch(notesOpen, (open) => {
    if (open || !failure?.inNotes || state.value.phase !== 'failed') return;
    const { id, version } = failure;
    failure = undefined;
    dismissToast(id);
    raiseFailure(version);
  });

  async function start (from: string, version: string): Promise<void> {
    if (isBusy(state.value.phase)) return;
    if (failure) {
      dismissToast(failure.id);
      failure = undefined;
    }
    state.value = { phase: 'starting', progress: 0 };
    let restarting = false;
    try {
      await server.runUpdate(version, (event) => {
        if (event.phase === 'downloading') state.value = { phase: 'downloading', progress: event.progress };
        // Downloaded, the new binary is run once to see that it starts, which can take seconds.
        if (event.phase === 'checking') state.value = { phase: 'checking', progress: 1 };
        if (event.phase === 'restarting') {
          restarting = true;
          state.value = { phase: 'restarting', progress: 1 };
        }
      });
    } catch { /* the stream was cut: a failure, unless it said it was restarting */ }
    const running = restarting ? await cameBackOn(from) : undefined;
    if (!running) {
      state.value = { phase: 'failed', progress: 0 };
      raiseFailure(version);
      return;
    }
    state.value = { phase: 'done', progress: 1 };
    await sleep(DONE_MS);
    // The version first: the card closes up from "Updated", never from the idle button again.
    onUpdated(from, running);
    state.value = { ...IDLE };
  }

  return { state, start, copy };
}
