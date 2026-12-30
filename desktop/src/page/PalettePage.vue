<script setup lang="ts">
// The command palette, alone in a transparent view over the window (src/main/paletteView.ts): the commands of the
// Data App that shows, the project's other Data Apps, and the app's own commands.
import {
  FolderOpen, Moon, PanelLeft, Plus, Sun, X,
} from '@lucide/vue';
import { onMounted, ref, watch } from 'vue';
import CommandPalette, { type PaletteEntry } from '@/components/apps/CommandPalette.vue';
import { AppIcon } from '@/lib/appIcon';
import { allApps } from '@/lib/catalog';
import { commandEntries, commandOfEntry } from '@/lib/dataAppCommands';
import { useTheme } from '@/lib/theme';

const { request } = window.anfraDesktop;
const { theme, setTheme } = useTheme();

/** The app's own commands, which are the same whatever shows. */
const appCommands: (PaletteEntry & { run: () => void })[] = [
  { id: 'sidebar', title: 'Toggle sidebar', group: 'View', icon: PanelLeft, run: () => request('sidebar.toggle') },
  {
    id: 'theme', title: theme.value === 'dark' ? 'Switch to light mode' : 'Switch to dark mode', group: 'View', icon: theme.value === 'dark' ? Sun : Moon, run: () => setTheme(theme.value === 'dark' ? 'light' : 'dark'),
  },
  { id: 'project.new', title: 'New project…', group: 'Project', icon: Plus, run: () => request('project.new', 'blank') },
  { id: 'project.choose', title: 'Open project…', group: 'Project', icon: FolderOpen, run: () => request('project.choose') },
  { id: 'project.close', title: 'Close project', group: 'Project', icon: X, run: () => request('project.close') },
];

const open = ref(false);
const entries = ref<PaletteEntry[]>([]);
onMounted(async () => {
  const [state, commands] = await Promise.all([request('window.state'), request('dataApp.commands')]);
  if (state.view !== 'project') return;
  entries.value = [
    ...commandEntries(commands),
    ...allApps(state.dataApps).map((entry): PaletteEntry => ({
      id: `app:${entry.path}`, title: entry.label, group: 'Open a Data App', icon: AppIcon, disabled: entry.path === state.openDataApp ? 'Already open' : undefined,
    })),
    ...appCommands,
  ];
  open.value = true;
});
// Closing it ends this page, after the entry chosen has been asked for.
watch(open, (now) => { if (!now) void request('palette.close'); });

function run (id: string): void {
  const command = commandOfEntry(id);
  if (command) void request('dataApp.run', { command });
  else if (id.startsWith('app:')) void request('dataApp.open', { path: id.slice('app:'.length) });
  else appCommands.find((entry) => entry.id === id)?.run();
}
</script>

<template>
  <CommandPalette v-model:open="open" :entries="entries" @run="run" />
</template>
