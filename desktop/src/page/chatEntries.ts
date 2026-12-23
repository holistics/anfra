// What a chat shows, from the list of what happened in it.
import type { PermissionOption, StopReason } from '@agentclientprotocol/sdk';
import type { ChatEvent } from '../bridge';

export type ChatEntry =
  | { kind: 'user', text: string }
  | { kind: 'agent', text: string }
  | { kind: 'tool', id: string, title: string, failed: boolean }
  /** `answer` is the name of the option the user chose. A request that is no longer `open` can't be answered. */
  | { kind: 'permission', id: string, title: string, options: PermissionOption[], open: boolean, answer?: string }
  | { kind: 'note', text: string }
  | { kind: 'problem', text: string, log: string };

// An `end_turn` needs no words: the answer above it says it.
const STOP_NOTES: Partial<Record<StopReason, string>> = {
  cancelled: 'Stopped',
  max_tokens: 'Stopped, because the answer reached its length limit',
  max_turn_requests: 'Stopped, because the turn reached its limit of steps',
  refusal: 'The agent declined to go on',
};

export function chatEntries (events: ChatEvent[]): ChatEntry[] {
  const entries: ChatEntry[] = [];
  for (const event of events) {
    switch (event.type) {
      case 'message':
        entries.push({ kind: 'user', text: event.text });
        break;
      case 'update':
        addUpdate(entries, event.update);
        break;
      case 'permissionAsked':
        entries.push({
          kind: 'permission', id: event.id, title: event.toolCall.title ?? 'Use a tool', options: event.options, open: true,
        });
        break;
      case 'permissionAnswered': {
        const asked = entries.find((entry) => entry.kind === 'permission' && entry.id === event.id);
        if (asked?.kind !== 'permission') break;
        asked.open = false;
        asked.answer = asked.options.find((option) => option.optionId === event.optionId)?.name;
        break;
      }
      case 'turnEnded': {
        const note = STOP_NOTES[event.stopReason];
        if (note) entries.push({ kind: 'note', text: note });
        break;
      }
      case 'turnFailed':
        entries.push({ kind: 'problem', text: event.problem, log: event.log });
    }
  }
  return entries;
}

function addUpdate (entries: ChatEntry[], update: Extract<ChatEvent, { type: 'update' }>['update']): void {
  if (update.sessionUpdate === 'agent_message_chunk' && update.content.type === 'text') {
    const last = entries.at(-1);
    if (last?.kind === 'agent') last.text += update.content.text;
    else entries.push({ kind: 'agent', text: update.content.text });
  } else if (update.sessionUpdate === 'tool_call') {
    entries.push({ kind: 'tool', id: update.toolCallId, title: update.title, failed: update.status === 'failed' });
  } else if (update.sessionUpdate === 'tool_call_update') {
    const call = entries.find((entry) => entry.kind === 'tool' && entry.id === update.toolCallId);
    if (call?.kind !== 'tool') return;
    call.title = update.title ?? call.title;
    call.failed = update.status === 'failed';
  }
}

/** Whether the agent is working on the last message. */
export function isWorking (events: ChatEvent[]): boolean {
  const last = events.findLast(({ type }) => type === 'message' || type === 'turnEnded' || type === 'turnFailed');
  return last?.type === 'message';
}
