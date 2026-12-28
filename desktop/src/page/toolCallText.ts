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
