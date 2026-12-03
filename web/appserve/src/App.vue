<script setup lang="ts">
import {
  computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch,
} from 'vue';
import {
  Moon, PanelLeft, Sun,
} from '@lucide/vue';
import { useStorage } from '@vueuse/core';
import CommandPalette, { type PaletteEntry } from '@/components/apps/CommandPalette.vue';
import DataAppFrame from '@/components/apps/DataAppFrame.vue';
import PluginPanel from '@/components/apps/PluginPanel.vue';
import ReleaseNotesDialog from '@/components/releases/ReleaseNotesDialog.vue';
import {
  AppHeader, AppSidebar, EmptyState, InlineCode, Scrim, SidebarPanel, SidebarPeek, SidebarResizer,
} from '@/components/shell';
import { Toaster } from '@/components/ui/sonner';
import { TooltipProvider } from '@/components/ui/tooltip';
import type {
  DatasetDescriptor, Rendering, ThemeInput, User,
} from '@holistics/anfra-sdk/common';
import { designTheme } from '@holistics/anfra-sdk/common';
import type { Command, Host, MountedDataApp } from '@holistics/anfra-sdk/host';
import { AppIcon } from '@/lib/appIcon';
import {
  allApps, findApp, folderPaths, pathFromLocation, urlFor, type CatalogEntry,
} from '@/lib/catalog';
import { layerOpen } from '@/lib/layers';
import { commandIcon, overflowMenus } from '@/lib/pluginUI';
import * as server from '@/lib/server';
import { startEdgeDrag } from '@/lib/edgeDrag';
import { useFolders } from '@/lib/folders';
import {
  isSidebarKey, keptOpen, keptWidth, SIDEBAR_SHORTCUT,
} from '@/lib/sidebar';
import { useTheme } from '@/lib/theme';
import { useUpdate, type UpdateCopy } from '@/lib/update';
import { useWhatsNew } from '@/lib/whatsNew';

const entries = ref<CatalogEntry[]>([]);
const loaded = ref(false);
const loadError = ref<string>();
const selectedPath = ref(pathFromLocation(window.location.pathname));
// Bumped to reload the running Data App: its file changed, or the Datasets it was provisioned with.
const revision = ref(0);

// The server's health (core.status), polled; and the repo's AML problems (core.validate).
const health = ref<server.Health | 'unknown'>('unknown');
const amlProblems = ref<server.AmlProblem[]>([]);
const datasetProblems = ref<server.AmlProblem[]>([]);
const contextProblems = ref<server.AmlProblem[]>([]);
const problems = computed(() => [...contextProblems.value, ...amlProblems.value, ...datasetProblems.value]);
const repoName = ref<string>();
const reader = ref<User>();
const watching = ref(false);
const allowOrigins = ref<string[]>([]);
const plugins = ref<string[]>([]);
const appLogs = ref(true);
// What each Data App is provisioned with; reloaded when the AML changes.
const datasets = ref<Record<string, DatasetDescriptor>>();
const frameError = ref<string>();
// The anfra serving, and a newer release when the server knows of one.
const version = ref<server.Version>();
const whatsNew = useWhatsNew(version);
const canUpdate = ref(false);
// The card waits for the context, which says whether it offers the update: otherwise the button
// could fold into a card already shown.
const contextLoaded = ref(false);
const updating = useUpdate({
  notesOpen: whatsNew.open,
  // Set at once, so the card closes up from "Updated" in the same render; the check then fills in
  // the rest.
  onUpdated: (from, to) => {
    version.value = { current: to };
    whatsNew.updated(from, to);
    void loadVersion();
  },
});
const runnable = computed(() => (canUpdate.value && version.value?.latest ? version.value.latest : undefined));
function startUpdate (): void {
  if (version.value && runnable.value) void updating.start(version.value.current, runnable.value);
}
function copyUpdate (what: UpdateCopy): void {
  if (runnable.value) void updating.copy(what, runnable.value);
}
// Closed with its opener gone: the notes are always under the help menu, in the sidebar that shows,
// and with the sidebar collapsed, behind its toggle.
function focusHelpMenu (): void {
  const buttons = document.querySelectorAll<HTMLElement>('[data-help-menu], [data-testid="sidebar-toggle"]');
  [...buttons].find((b) => !b.closest('[inert]'))?.focus();
}

async function checkHealth (): Promise<void> {
  const was = health.value;
  health.value = await server.health();
  // Back after an outage: catch up on anything missed. A restart may also be onto a new version.
  if (was === 'unreachable' && health.value !== 'unreachable') {
    void refreshAll();
    void loadVersion();
    return;
  }
  // The version, from the server's cached check: a release the hourly check finds shows in an open
  // tab without a reload. An update from another page restarts serve without an outage, its
  // requests waiting rather than failing, so a new version is also how this page hears of it.
  if (health.value === 'unreachable') return;
  const before = version.value?.current;
  await loadVersion();
  if (before && version.value && version.value.current !== before) void refreshAll();
}

async function loadVersion (): Promise<void> {
  version.value = await server.version();
}

async function loadProblems (): Promise<void> {
  try {
    amlProblems.value = await server.problems();
  } catch { /* the status says why */ }
}

async function loadDatasets (): Promise<void> {
  try {
    const loaded = await server.datasets();
    datasets.value = loaded.datasets;
    datasetProblems.value = loaded.problems;
    frameError.value = undefined;
  } catch (err) {
    frameError.value = `Couldn't load the datasets: ${(err as Error).message}`;
  }
}

async function loadContext (): Promise<void> {
  try {
    const ctx = await server.context();
    repoName.value = ctx.repo.name;
    reader.value = ctx.reader;
    watching.value = ctx.watch;
    allowOrigins.value = ctx.allowOrigins;
    plugins.value = ctx.plugins;
    appLogs.value = ctx.appLogs;
    canUpdate.value = ctx.canUpdate;
    contextProblems.value = ctx.problems;
  } catch { /* the status says why */ } finally {
    contextLoaded.value = true;
  }
}

async function refreshAll (): Promise<void> {
  await Promise.all([loadCatalog(), loadProblems(), loadDatasets(), loadContext()]);
  revision.value += 1;
}

// The folders that show collapsed, the reader's choice kept (lib/folders.ts).
const folders = useFolders();

const narrowQuery = window.matchMedia('(max-width: 800px)');
const narrow = ref(narrowQuery.matches);
// Wide, the sidebar is as the reader left it, at the width they dragged it to; narrow, it floats
// over the viewer and starts closed (lib/sidebar.ts).
const sidebarOpen = ref(!narrow.value && keptOpen.value);
function onNarrowChange (): void {
  narrow.value = narrowQuery.matches;
  sidebarOpen.value = !narrow.value && keptOpen.value;
}
function setSidebarOpen (open: boolean): void {
  sidebarOpen.value = open;
  if (!narrow.value) keptOpen.value = open;
}
const toggleSidebar = (): void => setSidebarOpen(!sidebarOpen.value);
// Follows a drag of the edge; kept once the drag ends.
const sidebarWidth = ref(keptWidth.value);
// From the press on the sidebar's edge to the release no frame takes the pointer; through a drag
// the sidebar follows the pointer, without easing.
const sidebarDrag = ref<'pressing' | 'resizing'>();
function releaseSidebarEdge (width?: number): void {
  if (width !== undefined) keptWidth.value = width;
  sidebarDrag.value = undefined;
}
function resizeSidebar (width: number): void {
  sidebarDrag.value = 'resizing';
  sidebarWidth.value = width;
}
// The edge goes when the sidebar closes or the window turns narrow, with its release: a press it
// leaves held would keep the Data App's frame from the pointer.
watch([sidebarOpen, narrow], () => { sidebarDrag.value = undefined; });

// Light, Dark or System, which follows the device (lib/theme.ts).
const { choice: themeChoice, theme, setTheme } = useTheme();
// The plugins' UI follows the shell: its scheme, and anfra-design's tokens as the SDK's.
const pluginTheme = computed<ThemeInput>(() => designTheme(theme.value, getComputedStyle(document.documentElement)));
function toggleTheme (): void {
  setTheme(theme.value === 'dark' ? 'light' : 'dark');
}

// The host runtime and the open Data App's mount, for the plugins' commands and its panel. The
// panel belongs to one Data App: it closes when another is picked, and survives a live reload.
const runtime = shallowRef<Host>();
const app = shallowRef<MountedDataApp>();
// Bumped on each change to the panel or the commands' state, which live in the SDK.
const panelVersion = ref(0);
let keptPanel: { tab?: string } | undefined;
let stopWatching: (() => void) | undefined;
function onAppMounted (host: Host, mounted: MountedDataApp): void {
  stopWatching?.();
  runtime.value = host;
  app.value = mounted;
  const changed = () => {
    panelVersion.value += 1;
    keptPanel = mounted.panel.open ? { tab: mounted.panel.tab } : undefined;
  };
  const stops = [mounted.panel.subscribe(changed), mounted.onCommandsChange(changed)];
  stopWatching = () => stops.forEach((stop) => stop());
  if (keptPanel) mounted.panel.show(keptPanel.tab);
  panelVersion.value += 1;
}
// The Data App went (a live reload, another one picked): nothing runs on its mount until the next one is.
function onAppUnmounted (mounted: MountedDataApp): void {
  if (app.value !== mounted) return;
  stopWatching?.();
  stopWatching = undefined;
  app.value = undefined;
}
const panelOpen = computed(() => (panelVersion.value, app.value?.panel.open ?? false));
// The commands for the header: a plugin's `primary` ones as buttons, its `overflow` ones in a menu
// per icon, so render's downloads are one Download button; the palette has them all. Not those for
// the menu on the page (`target`), which the frame shows there, nor the panel's, in its strip.
const chromeCommands = computed(() => runtime.value?.commands.filter((command) => !command.target) ?? []);
const toolbarCommands = computed(() => chromeCommands.value.filter((command) => command.placement !== 'overflow' && command.placement !== 'panel'));
const panelCommands = computed(() => chromeCommands.value.filter((command) => command.placement === 'panel'));
const menus = computed(() => overflowMenus(chromeCommands.value));
function commandState (command: Command): { pressed?: boolean, disabled?: string } {
  void panelVersion.value;
  return app.value ? app.value.commandState(command.id) : { disabled: 'No Data App is open' };
}

// A command's failure shows for a few seconds, out of the page's way; so does what a rendering
// left out, so a blank in the saved picture isn't a surprise.
const toast = ref<{ text: string, error: boolean }>();
let toastTimer: ReturnType<typeof setTimeout> | undefined;
function showToast (text: string, error: boolean): void {
  toast.value = { text, error };
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { toast.value = undefined; }, 8000);
}
async function runCommand (command: Command): Promise<void> {
  if (!app.value) return;
  try {
    const result = await app.value.run(command.id);
    if ('call' in command.run && command.run.call === 'render.download') {
      const { omitted } = result as Rendering;
      if (omitted.length) {
        showToast(`Saved, with ${omitted.length === 1 ? 'an image' : `${omitted.length} images`} left blank: `
          + `${omitted.join(', ')} ${omitted.length === 1 ? 'sends' : 'send'} no CORS headers.`, false);
      }
    }
  } catch (err) {
    showToast(`Couldn't run ${command.title}: ${(err as Error).message}`, true);
  }
}

// The panel's width, dragged on its edge as the sidebar's is (lib/edgeDrag.ts), and kept once the
// drag ends.
const MIN_WIDTH = 280;
const keptInspectWidth = useStorage('anfra-appserve:inspect-width', 380, undefined, {
  writeDefaults: false,
  onError: () => {},
  serializer: { read: (value) => (Number(value) >= MIN_WIDTH ? Number(value) : 380), write: String },
});
const inspectWidth = ref(keptInspectWidth.value);
const dragging = ref(false);
const viewerBody = ref<HTMLElement>();

function startResize (event: PointerEvent): void {
  const body = viewerBody.value?.getBoundingClientRect();
  const started = startEdgeDrag(event, {
    move: (_dx, moved) => {
      if (!body) return;
      const max = Math.max(MIN_WIDTH, body.width - 240);
      inspectWidth.value = Math.round(Math.min(max, Math.max(MIN_WIDTH, body.right - moved.clientX)));
    },
    end: (dragged) => {
      dragging.value = false;
      if (dragged) keptInspectWidth.value = inspectWidth.value;
    },
  });
  if (started) dragging.value = true;
}

const loading = ref(false);

const selected = computed(() => (selectedPath.value ? findApp(entries.value, selectedPath.value) : undefined));

async function loadCatalog (): Promise<void> {
  try {
    entries.value = await server.catalog();
    loadError.value = undefined;
  } catch (err) {
    loadError.value = `Couldn't load the Data Apps: ${(err as Error).message}`;
  } finally {
    loaded.value = true;
  }
}

// Try again after a failed read: the sidebar loads afresh, its skeleton in place of the error.
function retryCatalog (): void {
  loadError.value = undefined;
  loaded.value = false;
  void loadCatalog();
}

function select (path: string): void {
  window.history.pushState(null, '', urlFor(path));
  selectedPath.value = pathFromLocation(window.location.pathname);
  if (narrow.value) sidebarOpen.value = false;
}

// Breadcrumb folders: open the sidebar, show the folder open and bring it into view. Shown, as
// the open Data App's folders are, not kept: the reader's own toggle is what sticks.
async function revealFolder (path: string): Promise<void> {
  setSidebarOpen(true);
  folders.reveal([path]);
  await nextTick();
  document.querySelector(`[data-folder="${CSS.escape(path)}"]`)?.scrollIntoView({ block: 'nearest' });
}

const crumbs = computed(() => {
  const path = selected.value?.path ?? selectedPath.value;
  return path ? folderPaths(path).map((p) => ({ path: p, name: p.split('/').pop() as string })) : [];
});
const title = computed(() => selected.value?.label ?? selectedPath.value?.split('/').pop() ?? 'Data Apps');

watch(() => (selected.value ? `${selected.value.path}#${revision.value}` : ''), (key) => {
  loading.value = key !== '';
}, { immediate: true });
// The tree opens down to the open Data App, however it was opened: the tree, the palette, a link.
watch(() => selected.value?.path, (path) => {
  if (path) folders.reveal(folderPaths(path));
}, { immediate: true });
watch(selectedPath, () => {
  keptPanel = undefined;
  app.value?.panel.hide();
  frameError.value = undefined;
});

// The command palette: the shell's own commands, the plugins', and every Data App to open.
const paletteOpen = ref(false);
const paletteEntries = computed<PaletteEntry[]>(() => {
  const noApp = selected.value ? undefined : 'Open a Data App first';
  const plugins = chromeCommands.value.map((command): PaletteEntry => {
    const state = commandState(command);
    return {
      id: `command:${command.id}`, title: command.title, group: 'Data App', icon: commandIcon(command), shortcut: command.shortcut, disabled: noApp ?? state.disabled, pressed: state.pressed,
    };
  });
  return [
    ...plugins,
    {
      id: 'sidebar', title: sidebarOpen.value ? 'Hide sidebar' : 'Show sidebar', group: 'View', icon: PanelLeft, shortcut: SIDEBAR_SHORTCUT,
    },
    { id: 'theme', title: theme.value === 'dark' ? 'Switch to light mode' : 'Switch to dark mode', group: 'View', icon: theme.value === 'dark' ? Sun : Moon },
    ...allApps(entries.value).map((entry): PaletteEntry => ({
      id: `app:${entry.path}`, title: entry.label, group: 'Open a Data App', icon: AppIcon, disabled: entry.path === selected.value?.path ? 'Already open' : undefined,
    })),
  ];
});
function runPaletteEntry (id: string): void {
  if (id.startsWith('command:')) {
    const command = runtime.value?.commands.find((candidate) => `command:${candidate.id}` === id);
    if (command) void runCommand(command);
  } else if (id.startsWith('app:')) {
    select(id.slice('app:'.length));
  } else if (id === 'sidebar') {
    toggleSidebar();
  } else if (id === 'theme') {
    toggleTheme();
  }
}

function onKeydown (event: KeyboardEvent): void {
  // The notes are modal: the shell's shortcuts wait until they close.
  if (whatsNew.open.value) return;
  if ((event.metaKey || event.ctrlKey) && !event.altKey && !event.shiftKey && event.key.toLowerCase() === 'k') {
    event.preventDefault();
    paletteOpen.value = !paletteOpen.value;
    return;
  }
  if (paletteOpen.value) return;
  if (isSidebarKey(event)) {
    event.preventDefault();
    toggleSidebar();
    return;
  }
  // The plugins' shortcuts first (Alt+Shift+I for Inspect); the frame forwards its own.
  if (app.value?.handleKeydown(event)) return;
  const target = event.target as HTMLElement | null;
  const typing = target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable);
  if (event.key === '/' && !typing && !event.metaKey && !event.ctrlKey) {
    event.preventDefault();
    paletteOpen.value = true;
  }
  if (event.key === 'Escape' && !layerOpen()) {
    // Picking, Escape only ends the pick, as it does with focus in the frame; again, it closes the panel.
    if (app.value?.panel.picking) app.value.panel.pick(false);
    else app.value?.panel.hide();
  }
}

// What the sidebar shows, and what its picks do: the same in the sidebar and in its peek.
const sidebarPanel = computed(() => ({
  repoName: repoName.value,
  entries: entries.value,
  loaded: loaded.value,
  loadError: loadError.value,
  selected: selected.value?.path,
  collapsed: folders.collapsed.value,
  health: health.value,
  version: version.value,
  themeChoice: themeChoice.value,
  theme: theme.value,
  onSelect: select,
  onToggle: folders.toggle,
  onOpenPalette: () => { paletteOpen.value = true; },
  onSetTheme: setTheme,
  onRetry: retryCatalog,
  card: contextLoaded.value ? whatsNew.card.value : undefined,
  unread: whatsNew.hasUnread.value,
  onOpenNotes: whatsNew.openNew,
  onDismissCard: whatsNew.dismissCard,
  update: runnable.value ? updating.state.value : undefined,
  onUpdate: startUpdate,
  onCopy: copyUpdate,
}));

function onPopState (): void {
  selectedPath.value = pathFromLocation(window.location.pathname);
}

// Live reload, when the server has it on: a changed Data App reloads if it is the one open; a
// changed AML re-validates, and reloads the datasets and the open Data App.
let events: EventSource | undefined;

function onServerEvent (event: MessageEvent): void {
  const message = JSON.parse(event.data) as server.RepoEvent;
  if (message.type === 'apps') {
    void loadCatalog();
    if (selected.value && message.paths.includes(selected.value.path)) revision.value += 1;
  }
  if (message.type === 'aml') {
    void loadProblems();
    void loadDatasets().then(() => { revision.value += 1; });
  }
}

let healthTimer: ReturnType<typeof setInterval> | undefined;

onMounted(async () => {
  window.addEventListener('popstate', onPopState);
  window.addEventListener('keydown', onKeydown);
  narrowQuery.addEventListener('change', onNarrowChange);
  void loadCatalog();
  void loadProblems();
  void loadDatasets();
  void checkHealth();
  void loadVersion();
  healthTimer = setInterval(() => { void checkHealth(); }, 10_000);
  await loadContext();
  if (watching.value) {
    events = new EventSource('/appserve/events');
    events.addEventListener('message', onServerEvent);
  }
});
onBeforeUnmount(() => {
  window.removeEventListener('popstate', onPopState);
  window.removeEventListener('keydown', onKeydown);
  narrowQuery.removeEventListener('change', onNarrowChange);
  events?.close();
  clearInterval(healthTimer);
  stopWatching?.();
});
</script>

<template>
  <!-- The sidebar beside the viewer, at the width the reader dragged it to; closed, it slides to
       nothing. Narrow, the sidebar and the panel float over the viewer instead, over a scrim. -->
  <TooltipProvider :delay-duration="0">
    <div
      class="grid h-screen transition-[grid-template-columns] duration-180 ease-[ease] data-resizing:transition-none"
      :style="{
        '--sidebar-width': `${sidebarWidth}px`,
        gridTemplateColumns: narrow ? 'minmax(0, 1fr)' : `${sidebarOpen ? sidebarWidth : 0}px minmax(0, 1fr)`,
      }"
      :data-pressing="sidebarDrag ? '' : undefined"
      :data-resizing="sidebarDrag === 'resizing' ? '' : undefined"
    >
      <Scrim v-if="narrow && sidebarOpen" @click="setSidebarOpen(false)" />
      <AppSidebar :open="sidebarOpen" :narrow="narrow">
        <SidebarPanel v-bind="sidebarPanel" :shown="sidebarOpen" />
      </AppSidebar>
      <SidebarResizer
        v-if="!narrow && sidebarOpen"
        :width="sidebarWidth"
        @press="sidebarDrag = 'pressing'"
        @resize="resizeSidebar"
        @release="releaseSidebarEdge"
        @collapse="setSidebarOpen(false)"
      />

      <main
        class="relative my-2 mr-2 flex min-h-0 min-w-0 flex-col overflow-hidden rounded-xl border border-default bg-background"
        :class="narrow || !sidebarOpen ? 'ml-2' : 'ml-0'"
        data-testid="viewer"
      >
        <AppHeader
          :has-app="!!selected"
          :title="title"
          :crumbs="crumbs"
          :problems="problems"
          :loading="loading"
          :commands="toolbarCommands"
          :menus="menus"
          :command-state="commandState"
          @reveal-folder="revealFolder"
          @run="runCommand"
        >
          <template #toggle>
            <SidebarPeek :open="sidebarOpen" :narrow="narrow" :width="sidebarWidth" @toggle-sidebar="toggleSidebar">
              <SidebarPanel v-bind="sidebarPanel" in-peek />
            </SidebarPeek>
          </template>
        </AppHeader>
        <div
          ref="viewerBody"
          class="relative flex min-h-0 flex-1"
          :class="dragging && 'cursor-col-resize select-none'"
          :data-pressing="dragging || undefined"
        >
          <p
            v-if="toast"
            class="fixed right-4 bottom-4 z-20 max-w-[min(480px,90vw)] rounded-[8px] border px-3.5 py-2.5 shadow-e2"
            :class="toast.error ? 'border-transparent bg-danger-secondary-default text-danger-default' : 'border-default bg-background'"
            :role="toast.error ? 'alert' : 'status'"
            data-testid="render-toast"
          >
            {{ toast.text }}
          </p>
          <p v-if="selected && frameError" class="m-2 text-danger-default" role="alert" data-testid="frame-error">{{ frameError }}</p>
          <DataAppFrame
            v-else-if="selected && datasets && reader"
            :key="`${selected.path}#${revision}`"
            :path="selected.path"
            :datasets="datasets"
            :reader="reader"
            :allow-origins="allowOrigins"
            :plugins="plugins"
            :app-logs="appLogs"
            :theme="pluginTheme"
            @load="loading = false"
            @mounted="onAppMounted"
            @unmounted="onAppUnmounted"
            @error="frameError = $event"
          />
          <EmptyState v-else-if="selectedPath && loaded" data-testid="not-found">
            No Data App at <InlineCode>{{ selectedPath }}</InlineCode>.
          </EmptyState>
          <EmptyState v-else>Pick a Data App on the left.</EmptyState>
          <template v-if="panelOpen && selected && app && runtime">
            <Scrim v-if="narrow" @click="app.panel.hide()" />
            <div
              class="flex shrink-0 border-l border-default bg-background"
              :class="narrow ? 'fixed inset-y-0 right-0 z-20 w-[min(380px,100vw)] shadow-e2' : 'relative'"
              :style="narrow ? undefined : { width: `${inspectWidth}px` }"
            >
              <div
                v-if="!narrow"
                class="absolute inset-y-0 -left-[3px] z-2 w-1.5 cursor-col-resize touch-none hover:bg-interactive-highlight-default"
                role="separator"
                aria-orientation="vertical"
                @pointerdown.prevent="startResize"
              />
              <PluginPanel
                :panel="app.panel"
                :tabs="runtime.tabs"
                :commands="panelCommands"
                :command-state="commandState"
                :version="panelVersion"
                @run="runCommand"
              />
            </div>
          </template>
        </div>
      </main>
      <CommandPalette v-model:open="paletteOpen" :entries="paletteEntries" @run="runPaletteEntry" />
      <ReleaseNotesDialog
        v-model:open="whatsNew.open.value"
        v-model:selected="whatsNew.selected.value"
        :releases="whatsNew.list.value"
        :scope="whatsNew.scope.value"
        :status="whatsNew.status.value"
        :is-unread="whatsNew.isUnread"
        :update="runnable ? { state: updating.state.value, version: runnable } : undefined"
        :theme="theme"
        @update="startUpdate"
        @copy="copyUpdate"
        @retry="whatsNew.retry"
        @show-all="whatsNew.showAll"
        @focus-lost="focusHelpMenu"
      />
    </div>
    <!-- Outside the grid: the toaster's own element would be a row of it, and take half the height. -->
    <Toaster position="bottom-right" :theme="theme" />
  </TooltipProvider>
</template>
