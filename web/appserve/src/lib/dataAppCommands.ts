// The open Data App's commands, as a command palette lists them: this page's, or the desktop app's. The
// desktop app has its palette in another page, so this one offers them as `window.anfraDataApp`.
import type { PaletteEntry } from '@/components/apps/CommandPalette.vue';
import { commandIcon } from './pluginUI';

export interface DataAppCommand {
  id: string;
  title: string;
  icon?: string;
  shortcut?: string;
  /** Why it can't run now. */
  disabled?: string;
  /** On now, such as an open panel. */
  pressed?: boolean;
}

export interface OfferedCommands {
  commands: () => DataAppCommand[];
  run: (id: string) => void;
}

declare global {
  interface Window { anfraDataApp?: OfferedCommands }
}

const PREFIX = 'command:';

export const commandEntries = (commands: readonly DataAppCommand[]): PaletteEntry[] => commands.map((command) => ({
  ...command, id: `${PREFIX}${command.id}`, group: 'Data App', icon: commandIcon(command),
}));

/** The command that a palette's entry runs, if it runs one. */
export const commandOfEntry = (entryId: string): string | undefined => (entryId.startsWith(PREFIX) ? entryId.slice(PREFIX.length) : undefined);
