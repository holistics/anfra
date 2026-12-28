<script setup lang="ts">
// An open project: its Data Apps in the sidebar, and the open one beside its chat, which has the whole width
// until it has made its Data App. The main process draws the Data App's web view over the room this page
// leaves for it, so nothing of this page can show on top of it there.
import { PanelLeft, Plus, Sparkles } from '@lucide/vue';
import { useStorage } from '@vueuse/core';
import {
  computed, nextTick, onBeforeUnmount, onMounted, provide, ref, useTemplateRef, watch,
} from 'vue';
import { EmptyState, SidebarFoot } from '@/components/shell';
import AppTree from '@/components/shell/AppTree.vue';
import { sidebarGroupLabel, sidebarMenuButton } from '@/components/shell/sidebar-menu';
import { Button } from '@/components/ui/button';
import { TooltipProvider } from '@/components/ui/tooltip';
import { allApps, folderPaths, type CatalogEntry } from '@/lib/catalog';
import { startEdgeDrag } from '@/lib/edgeDrag';
import { useFolders } from '@/lib/folders';
import { useTheme } from '@/lib/theme';
import type { OpenChat, Project } from '../bridge';
import AgentSetup from './AgentSetup.vue';
import ChatHeader from './ChatHeader.vue';
import ChatPanel from './ChatPanel.vue';
import { PROJECT_DIR } from './projectFile';
import ProjectMenu from './ProjectMenu.vue';
import SettingsNav from './settings/SettingsNav.vue';
import SettingsPage from './settings/SettingsPage.vue';
import { DEFAULT_SECTION } from './settings/settingsSections';
import { useAgentInstall } from './useAgentInstall';

const props = defineProps<{ project: Project, dataApps: CatalogEntry[], chat?: OpenChat }>();
const { request, on } = window.anfraDesktop;
provide(PROJECT_DIR, props.project.dir);

const label = computed(() => allApps(props.dataApps).find(({ path }) => path === props.chat?.path)?.label);
const isNew = computed(() => props.chat !== undefined && !props.chat.path);
const drafts = new Map<string, string>();
const { choice, theme, setTheme } = useTheme();
const { collapsed, toggle, reveal } = useFolders();
watch(() => props.chat?.path, (path) => { if (path) reveal(folderPaths(path)); }, { immediate: true });

const agentInstall = useAgentInstall();

// The settings take the place of the sidebar, the Data App and the chat, which stay as they are behind them. The
// agent works on.
const settingsShow = ref(false);
const settingsSection = ref(DEFAULT_SECTION);
onBeforeUnmount(on('settings.show', (show) => { settingsShow.value = show; }));
/** Whether the agent waits for the user's answer in the chat. */
const agentAsks = ref(false);
watch(() => props.chat?.id, () => { agentAsks.value = false; });
function followAsking (now: boolean) {
  agentAsks.value = now;
  if (now) chatOpen.value = true;
}

// Whether the sidebar and the chat show, kept for the next time. Each window has its own: a new Data App's chat
// must not go because another window hides its chat.
const ownToWindow = { listenToStorageChanges: false };
const sidebarOpen = useStorage('anfra-desktop:sidebar-open', true, undefined, ownToWindow);
onBeforeUnmount(on('sidebar.toggle', () => { if (!settingsShow.value) sidebarOpen.value = !sidebarOpen.value; }));
const chatOpen = useStorage('anfra-desktop:chat-open', true, undefined, ownToWindow);
watch(isNew, (now) => { if (now) chatOpen.value = true; }, { immediate: true }); // there is nothing else to show

const chatPanel = useTemplateRef('chatPanel');
async function newChat () {
  await request('chat.new');
  await nextTick();
  chatPanel.value?.focus();
}

// The chat's width, dragged on its edge or moved with the arrow keys, and kept for the next time.
const MIN_CHAT_WIDTH = 320;
/** The Data App keeps at least this much room. */
const MIN_ROOM_WIDTH = 280;
const chatWidth = useStorage('anfra-desktop:chat-width', 400);
const beside = useTemplateRef('beside');
const fitted = (width: number) => Math.round(Math.max(MIN_CHAT_WIDTH, Math.min(width, beside.value!.clientWidth - MIN_ROOM_WIDTH)));
function resizeChat (event: PointerEvent) {
  const right = beside.value!.getBoundingClientRect().right;
  startEdgeDrag(event, { move: (_dx, moved) => { chatWidth.value = fitted(right - moved.clientX); }, end: () => {} });
}

const room = useTemplateRef('room');
const placed = new ResizeObserver(() => {
  const { x, y, width, height } = room.value!.getBoundingClientRect();
  // Out of sight, the view keeps its size, or the agent couldn't take pictures of it.
  void request('dataApp.place', width ? { area: { x, y, width, height } } : {});
});
onMounted(() => placed.observe(room.value!));
onBeforeUnmount(() => {
  placed.disconnect();
  void request('dataApp.place', {});
});
</script>

<template>
  <TooltipProvider :delay-duration="0">
    <div class="flex h-screen flex-col bg-sidebar text-body text-default">
      <!-- The toggles have a row of their own, because the Data App's view would cover them anywhere over it. -->
      <header class="flex h-12 shrink-0 items-center justify-between px-2">
        <Button v-if="!settingsShow" variant="ghost" size="icon" :aria-label="sidebarOpen ? 'Hide sidebar' : 'Show sidebar'" :title="sidebarOpen ? 'Hide sidebar' : 'Show sidebar'" @click="sidebarOpen = !sidebarOpen"><PanelLeft /></Button>
        <Button
          v-if="!settingsShow && chat?.path && agentInstall"
          variant="ghost"
          size="icon"
          :aria-label="chatOpen ? 'Hide chat' : 'Show chat'"
          :title="chatOpen ? 'Hide chat' : 'Show chat'"
          :aria-pressed="chatOpen"
          @click="chatOpen = !chatOpen"
        ><Sparkles /></Button>
      </header>
      <div class="flex min-h-0 flex-1">
        <SettingsNav v-if="settingsShow" v-model:section="settingsSection" :agent-asks="agentAsks" @back="settingsShow = false" />
        <nav v-show="sidebarOpen && !settingsShow" class="flex w-64 shrink-0 flex-col px-2 pb-2 text-sidebar-foreground" aria-label="Data Apps">
          <div class="shrink-0 px-2 pb-2">
            <ProjectMenu :project="project" @settings="settingsShow = true" />
          </div>
          <div class="shrink-0 px-2 pt-2">
            <button type="button" :class="sidebarMenuButton" :data-active="isNew || undefined" :aria-current="isNew ? 'page' : undefined" @click="request('dataApp.new')">
              <Plus /><span>New Data App</span>
            </button>
          </div>
          <div class="min-h-0 flex-1 overflow-y-auto p-2">
            <div :class="sidebarGroupLabel">Data Apps</div>
            <AppTree
              v-if="dataApps.length"
              :entries="dataApps"
              :selected="chat?.path"
              :collapsed="collapsed"
              @select="request('dataApp.open', { path: $event })"
              @toggle="toggle"
            />
            <p v-else class="mx-2 text-caption text-placeholder">No Data Apps yet</p>
          </div>
          <!-- The window shows a project only while its server answers. -->
          <SidebarFoot health="up" :theme-choice="choice" :theme="theme" @set-theme="setTheme" />
        </nav>

        <div class="flex min-w-0 flex-1 pr-2 pb-2" :class="!sidebarOpen && !settingsShow && 'pl-2'">
          <SettingsPage v-if="settingsShow" :section="settingsSection" />
          <div v-show="!settingsShow" ref="beside" class="flex min-w-0 flex-1">
            <main v-show="!isNew" ref="room" class="flex min-w-0 flex-1" :class="!chat && 'rounded-xl border border-default bg-background'">
              <EmptyState v-if="!chat">
                <span class="flex flex-col items-center gap-3">
                  {{ dataApps.length ? 'Pick a Data App on the left, or start a new one' : 'This project has no Data Apps yet' }}
                  <Button variant="outline" @click="request('dataApp.new')"><Plus />New Data App</Button>
                </span>
              </EmptyState>
            </main>
            <!-- The gap between the two, as wide as the page's others. The Data App's view would cover anything wider. -->
            <div
              v-if="chat?.path && agentInstall && chatOpen"
              role="separator"
              aria-orientation="vertical"
              aria-label="Width of the chat"
              :aria-valuenow="chatWidth"
              :aria-valuemin="MIN_CHAT_WIDTH"
              tabindex="0"
              class="relative w-2 shrink-0 cursor-col-resize touch-none after:absolute after:inset-y-0 after:start-1/2 after:w-0.5 after:-translate-x-1/2 after:bg-linear-to-b after:from-transparent after:via-primary after:to-transparent after:opacity-0 after:transition-opacity after:duration-160 after:ease-anfra-out hover:after:opacity-100 active:after:opacity-100"
              @pointerdown="resizeChat"
              @keydown.left.prevent="chatWidth = fitted(chatWidth + 16)"
              @keydown.right.prevent="chatWidth = fitted(chatWidth - 16)"
            />
            <aside
              v-if="chat && agentInstall"
              v-show="chatOpen"
              class="flex flex-col overflow-hidden rounded-xl border border-default bg-background"
              :class="chat.path ? 'shrink-0' : 'min-w-0 flex-1'"
              :style="chat.path && { width: `min(${chatWidth}px, 100% - ${MIN_ROOM_WIDTH}px)` }"
              aria-label="Chat"
            >
              <AgentSetup v-if="agentInstall.state !== 'installed'" :install="agentInstall" />
              <template v-else>
                <ChatHeader :chat="chat" @new="newChat" />
                <!-- Hidden, the chat goes on. It comes back when the agent can't go on without the user. -->
                <ChatPanel ref="chatPanel" :key="chat.id" :chat="chat" :label="label" :drafts="drafts" @asking="followAsking" />
              </template>
            </aside>
          </div>
        </div>
      </div>
    </div>
  </TooltipProvider>
</template>
