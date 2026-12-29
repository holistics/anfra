// What a chat shows, built from what happened in it, one event at a time.
import type {
  PermissionOption, PlanEntry, SessionUpdate, StopReason, ToolCallContent, ToolCallStatus, ToolCallUpdate, ToolKind,
} from '@agentclientprotocol/sdk';
import type { ChatEvent, FormAnswers } from '../bridge';
import { cdpCallOf } from './cdpCall';
import { formatDuration } from './formatDuration';
import { questionsOf, type Question } from './questions';

/** The agent's request to use a tool. One that is no longer `open` can't be answered. `answer` is the option the user chose. */
export interface Permission { id: string, options: PermissionOption[], open: boolean, answer?: PermissionOption }

export interface ToolCall {
  kind: 'tool';
  id: string;
  title: string;
  /** What it runs in the Data App, when it does. Empty until the agent says it. */
  code?: string;
  /** The command it runs, when it does, and what that does, in the agent's words. */
  command?: string;
  description?: string;
  /** The files it is about. */
  paths: string[];
  /** What it does, in ACP's words: read, edit, execute. */
  action: ToolKind;
  status: 'running' | 'done' | 'failed' | 'stopped';
  /** What it is about to do, and once it is done, what came out of it. */
  content: ToolCallContent[];
  permission?: Permission;
  /** The calls of the subagent this call started. */
  calls: ToolCall[];
}

export type TranscriptEntry =
  | { kind: 'user', text: string }
  | { kind: 'agent', text: string, messageId?: string }
  | { kind: 'thinking', text: string, messageId?: string }
  | ToolCall
  /** Without `answers`, questions that are no longer `open` were never answered. */
  | { kind: 'questions', id: string, message: string, questions: Question[], open: boolean, answers?: FormAnswers }
  | { kind: 'note', text: string }
  | { kind: 'problem', text: string, log: string };

/** A row of the chat: an entry, or the calls that followed each other. `at` is the place of its first entry. */
export interface TranscriptRow {
  at: number;
  entry: Exclude<TranscriptEntry, ToolCall> | { kind: 'calls', calls: ToolCall[] };
}

export interface Transcript {
  entries: TranscriptEntry[];
  /** The agent's plan for the work it hasn't finished. */
  plan: PlanEntry[];
  /** The model the agent last worked with. */
  model?: string;
  /** Whether the agent is working on the last message. */
  working: boolean;
  /** When it began to, moved on by the time it has waited for the user's answers since. */
  workingSince?: number;
  /** Since when it waits for the user's answer. */
  askingSince?: number;
}

export const emptyTranscript = (): Transcript => ({ entries: [], plan: [], working: false });

// An `end_turn` needs no words but its time: the answer above it says the rest.
const STOP_NOTES: Partial<Record<StopReason, string>> = {
  cancelled: 'Stopped',
  max_tokens: 'Stopped, because the answer reached its length limit',
  max_turn_requests: 'Stopped, because the turn reached its limit of steps',
  refusal: 'The agent declined to go on',
};

const STATUSES: Record<ToolCallStatus, ToolCall['status']> = {
  pending: 'running', in_progress: 'running', completed: 'done', failed: 'failed',
};

export function rowsOf (entries: TranscriptEntry[]): TranscriptRow[] {
  const rows: TranscriptRow[] = [];
  for (const [at, entry] of entries.entries()) {
    const last = rows.at(-1)?.entry;
    if (entry.kind !== 'tool') rows.push({ at, entry });
    else if (last?.kind === 'calls') last.calls.push(entry);
    else rows.push({ at, entry: { kind: 'calls', calls: [entry] } });
  }
  return rows;
}

/** Adds what happened next in the chat. */
export function addEvent (transcript: Transcript, event: ChatEvent): void {
  const { entries } = transcript;
  switch (event.type) {
    case 'message':
      entries.push({ kind: 'user', text: event.text });
      transcript.working = true;
      transcript.workingSince = event.time;
      transcript.askingSince = undefined;
      break;
    case 'sessionLost':
      entries.push({ kind: 'note', text: "Claude Code no longer has the earlier messages, so it doesn't remember them" });
      break;
    case 'modelUsed':
      transcript.model = event.model;
      break;
    case 'update':
      addUpdate(transcript, event.update);
      break;
    case 'permissionAsked':
      changeCall(entries, event.toolCall).permission = { id: event.id, options: event.options, open: true };
      transcript.askingSince ??= event.time;
      break;
    case 'permissionAnswered': {
      const permission = findCall(entries, (call) => call.permission?.id === event.id)?.permission;
      if (!permission) break;
      permission.open = false;
      permission.answer = permission.options.find(({ optionId }) => optionId === event.optionId);
      goOnWorking(transcript, event.time);
      break;
    }
    case 'questionsAsked': {
      // The questions say it all: the call that asks them would only repeat them.
      const asking = entries.findIndex((entry) => entry.kind === 'tool' && entry.id === event.toolCallId);
      if (asking >= 0) entries.splice(asking, 1);
      entries.push({
        kind: 'questions', id: event.id, message: event.message, questions: questionsOf(event.form, event.message), open: true,
      });
      transcript.askingSince ??= event.time;
      break;
    }
    case 'questionsAnswered': {
      const asked = entries.find((entry) => entry.kind === 'questions' && entry.id === event.id);
      if (asked?.kind !== 'questions') break;
      asked.open = false;
      asked.answers = event.answers;
      goOnWorking(transcript, event.time);
      break;
    }
    case 'turnEnded': {
      endTurn(transcript);
      const note = turnNote(event.stopReason, transcript.workingSince && event.time && event.time - transcript.workingSince);
      if (note) entries.push({ kind: 'note', text: note });
      break;
    }
    case 'turnFailed':
      endTurn(transcript);
      entries.push({ kind: 'problem', text: event.problem, log: event.log });
  }
}

function addUpdate (transcript: Transcript, update: SessionUpdate): void {
  const { entries } = transcript;
  switch (update.sessionUpdate) {
    case 'agent_message_chunk':
    case 'agent_thought_chunk':
      if (update.content.type === 'text') {
        addText(entries, update.sessionUpdate === 'agent_message_chunk' ? 'agent' : 'thinking', update.content.text, update.messageId ?? undefined);
      }
      break;
    case 'tool_call':
      changeCall(entries, update);
      break;
    case 'tool_call_update': {
      const call = findCall(entries, ({ id }) => id === update.toolCallId);
      if (call) change(call, update);
      break;
    }
    case 'plan':
      transcript.plan = update.entries.some(({ status }) => status !== 'completed') ? update.entries : [];
  }
}

function addText (entries: TranscriptEntry[], kind: 'agent' | 'thinking', text: string, messageId?: string): void {
  if (!text) return;
  const last = entries.at(-1);
  if (last?.kind === kind && last.messageId === messageId) last.text += text;
  else entries.push({ kind, text, messageId });
}

/** Changes the call the update is about, which it begins if there is none yet. */
function changeCall (entries: TranscriptEntry[], update: ToolCallUpdate): ToolCall {
  const isIt = ({ id }: ToolCall) => id === update.toolCallId;
  const known = findCall(entries, isIt);
  if (known) {
    change(known, update);
    return known;
  }
  const call: ToolCall = {
    kind: 'tool', id: update.toolCallId, title: 'Use a tool', action: 'other', status: 'running', paths: [], content: [], calls: [],
  };
  change(call, update);
  const parent = findCall(entries, ({ id }) => id === parentOf(update));
  (parent?.calls ?? entries).push(call);
  return findCall(entries, isIt)!; // as the list has it, so that Vue sees what changes in it
}

function change (call: ToolCall, update: ToolCallUpdate): void {
  const { kind, status, content, locations } = update;
  const { command, description } = (update.rawInput ?? {}) as Record<string, unknown>;
  const { title = update.title, code } = cdpCallOf(update) ?? {};
  if (title) call.title = title;
  if (code !== undefined) call.code = code || (call.code ?? '');
  if (kind) call.action = kind;
  if (status) call.status = STATUSES[status] ?? call.status;
  if (content) call.content = content;
  if (typeof command === 'string') call.command = command;
  if (typeof description === 'string') call.description = description;
  if (locations?.length) call.paths = [...new Set(locations.map(({ path }) => path))];
}

/** The call whose subagent made this one, which only Claude Code's agent tells. */
function parentOf ({ _meta }: ToolCallUpdate): string | undefined {
  return (_meta?.claudeCode as { parentToolUseId?: string } | undefined)?.parentToolUseId;
}

/** The last call that matches. */
function findCall (entries: TranscriptEntry[], matches: (call: ToolCall) => boolean): ToolCall | undefined {
  for (let at = entries.length - 1; at >= 0; at -= 1) {
    const entry = entries[at];
    if (entry.kind !== 'tool') continue;
    const found = matches(entry) ? entry : findCall(entry.calls, matches);
    if (found) return found;
  }
  return undefined;
}

/** Whether the call, or one its subagent made, waits for the user's permission. */
export function asksPermission (call: ToolCall): boolean {
  return Boolean(call.permission?.open) || call.calls.some(asksPermission);
}

/** Whether the agent waits for the user, who then has something to answer in the chat. */
export function asksUser ({ entries }: Transcript): boolean {
  return entries.some((entry) => (entry.kind === 'questions' ? entry.open : entry.kind === 'tool' && asksPermission(entry)));
}

/** Leaves the wait for the user's answers out of the agent's time, once it has them all. */
function goOnWorking (transcript: Transcript, time?: number): void {
  if (asksUser(transcript)) return;
  const { workingSince, askingSince } = transcript;
  if (time && workingSince && askingSince) transcript.workingSince = workingSince + time - askingSince;
  transcript.askingSince = undefined;
}

function turnNote (reason: StopReason, ms?: number): string | undefined {
  if (ms === undefined) return STOP_NOTES[reason];
  if (reason === 'end_turn') return `Worked for ${formatDuration(ms)}`;
  return reason === 'cancelled' ? `Stopped after ${formatDuration(ms)}` : STOP_NOTES[reason];
}

function endTurn (transcript: Transcript): void {
  transcript.working = false;
  const stopCalls = (entries: TranscriptEntry[]): void => {
    for (const entry of entries) {
      if (entry.kind !== 'tool') continue;
      if (entry.status === 'running') entry.status = 'stopped';
      stopCalls(entry.calls);
    }
  };
  stopCalls(transcript.entries);
}
