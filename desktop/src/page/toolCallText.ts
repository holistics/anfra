// What a tool call did, or is doing, in words.
import type { ToolCall } from './transcript';

/** While it runs, once it is done, and when it didn't get done. */
const VERBS: Partial<Record<ToolCall['action'], { running: string, done: string, undone: string }>> = {
  execute: { running: 'Running', done: 'Ran', undone: 'Run' },
  read: { running: 'Reading', done: 'Read', undone: 'Read' },
  edit: { running: 'Editing', done: 'Edited', undone: 'Edit' },
  delete: { running: 'Deleting', done: 'Deleted', undone: 'Delete' },
};
/** What Claude Code calls a command before it says which. */
const UNNAMED_COMMAND = 'Terminal';

export function callText (call: ToolCall): string {
  if (call.permission?.open) return call.title; // the user has to see exactly what they allow
  if (call.action === 'execute' && call.description) return call.description;
  const verbs = VERBS[call.action];
  const object = call.action === 'execute' ? commandText(call) : filesText(call.paths);
  if (!verbs || !object) return call.title;
  if (call.status === 'running') return `${verbs.running} ${object}`;
  return `${outcomeOf(call) ? verbs.undone : verbs.done} ${object}`;
}

/** How the call ended, unless it did what it was to do. */
export function outcomeOf ({ permission, status }: ToolCall): 'Denied' | 'Failed' | 'Stopped' | undefined {
  if (permission?.answer?.kind.startsWith('reject')) return 'Denied';
  if (status === 'failed') return 'Failed';
  return status === 'stopped' ? 'Stopped' : undefined;
}

const commandText = ({ command, title }: ToolCall) => command ?? (title === UNNAMED_COMMAND ? 'a command' : title);

function filesText (paths: string[]): string | undefined {
  return paths.length > 1 ? `${paths.length} files` : paths[0]?.split(/[\\/]/).at(-1);
}

/** What calls that followed each other did: their changes first, and how many didn't get done. */
export function callsText (calls: ToolCall[]): string {
  const made = calls.filter((call) => outcomeOf(call) !== 'Denied');
  const parts = KINDS.flatMap(([kind, say]) => {
    const alike = made.filter((call) => kindOf(call) === kind);
    return alike.length ? [say(alike)] : [];
  });
  for (const outcome of ['Failed', 'Denied'] as const) {
    const count = calls.filter((call) => outcomeOf(call) === outcome).length;
    if (count) parts.push(`${count} ${outcome.toLowerCase()}`);
  }
  const text = parts.join(' · ');
  return text.charAt(0).toUpperCase() + text.slice(1);
}

type Kind = 'edit' | 'execute' | 'dataApp' | 'read' | 'search' | 'other';

function kindOf ({ action, code }: ToolCall): Kind {
  if (code !== undefined) return 'dataApp';
  if (action === 'delete' || action === 'move') return 'edit';
  return action === 'edit' || action === 'execute' || action === 'read' || action === 'search' ? action : 'other';
}

const KINDS: [Kind, (calls: ToolCall[]) => string][] = [
  ['edit', (calls) => `edited ${countText(filesOf(calls), 'file')}`],
  ['execute', (calls) => `ran ${countText(calls.length, 'command')}`],
  ['dataApp', () => 'checked the Data App'],
  ['read', (calls) => `read ${countText(filesOf(calls), 'file')}`],
  ['search', (calls) => (calls.length === 1 ? 'searched once' : `searched ${calls.length} times`)],
  ['other', (calls) => `used ${countText(calls.length, 'tool')}`],
];
export const countText = (count: number, thing: string) => `${count} ${thing}${count === 1 ? '' : 's'}`;
/** How many files the calls are about. A call that doesn't say is about one of its own. */
const filesOf = (calls: ToolCall[]) => new Set(calls.flatMap(({ id, paths }) => (paths.length ? paths : [id]))).size;
