// Reads the commands that a Data App's page offers. That page runs what a Data App sends, so its answer
// could be anything: only what the command palette draws is taken from it, and only as text.
import type { DataAppCommand } from '@/lib/dataAppCommands';

const MOST_COMMANDS = 100;
const LONGEST_TEXT = 200;

export function readDataAppCommands (answer: unknown): DataAppCommand[] {
  if (!Array.isArray(answer)) return [];
  return answer.slice(0, MOST_COMMANDS).flatMap((offered: unknown) => {
    if (typeof offered !== 'object' || offered === null) return [];
    const command = offered as Record<string, unknown>;
    const id = text(command.id);
    const title = text(command.title);
    if (!id || !title) return [];
    return [{
      id, title, icon: text(command.icon), shortcut: text(command.shortcut), disabled: text(command.disabled), pressed: command.pressed === true,
    }];
  });
}

const text = (value: unknown): string | undefined => (typeof value === 'string' && value.length <= LONGEST_TEXT ? value : undefined);
