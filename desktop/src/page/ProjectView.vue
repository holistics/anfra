<script setup lang="ts">
// An open project: its Data Apps in the sidebar, the tabs, and the active tab's Data App beside its
// chat, which has the whole width until it has made its Data App. The main process draws the Data App's web view over the room this page leaves for it, so
// nothing of this page can show on top of it there.
import { Plus, X } from '@lucide/vue';
import { useStorage } from '@vueuse/core';
import {
  computed, onBeforeUnmount, onMounted, provide, ref, useTemplateRef, watch,
} from 'vue';
import Logo from '@/components/Logo.vue';
import { EmptyState, SidebarFoot } from '@/components/shell';
import AppTree from '@/components/shell/AppTree.vue';
import { sidebarGroupLabel } from '@/components/shell/sidebar-menu';
import { Button } from '@/components/ui/button';
import { TooltipProvider } from '@/components/ui/tooltip';
import { folderPaths, type CatalogEntry } from '@/lib/catalog';
import { startEdgeDrag } from '@/lib/edgeDrag';
import { useFolders } from '@/lib/folders';
import { useTheme } from '@/lib/theme';
import type { AgentInstallState, OpenTabs, Project, UnclaimedDataApp } from '../bridge';
import AgentSetup from './AgentSetup.vue';
import ChatPanel from './ChatPanel.vue';
import { PROJECT_DIR } from './projectFile';
import TabBar from './TabBar.vue';

const props = defineProps<{ project: Project, dataApps: CatalogEntry[], unclaimed: UnclaimedDataApp[] } & OpenTabs>();
const { request, on } = window.anfraDesktop;
provide(PROJECT_DIR, props.project.dir);

const active = computed(() => props.tabs.find((tab) => tab.id === props.activeTab));
const { choice, theme, setTheme } = useTheme();
const { collapsed, toggle, reveal } = useFolders();
watch(() => active.value?.path, (path) => { if (path) reveal(folderPaths(path)); }, { immediate: true });

const agentInstall = ref<AgentInstallState>();
const stopFollowing = on('agent.state', (next) => { agentInstall.value = next; });
onMounted(async () => {
  const now = await request('agent.state');
  agentInstall.value ??= now;
});
onBeforeUnmount(stopFollowing);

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
  void request('dataApp.place', { area: { x, y, width, height } });
});
onMounted(() => placed.observe(room.value!));
onBeforeUnmount(() => {
  placed.disconnect();
  void request('dataApp.place', {});
});
</script>

<template>
  <TooltipProvider :delay-duration="0">
    <div class="grid h-screen grid-cols-[256px_minmax(0,1fr)] bg-sidebar text-body text-default">
      <nav class="flex min-h-0 min-w-0 flex-col p-2 text-sidebar-foreground" aria-label="Data Apps">
        <div class="flex shrink-0 items-center gap-1 p-2">
          <Logo class="mx-1.5 size-5 shrink-0 fill-(--anfra-color-icon-logo)" />
          <h1 class="min-w-0 flex-1 truncate px-1 text-label text-default" :title="project.dir">{{ project.name }}</h1>
          <Button variant="ghost" size="icon-sm" aria-label="Close project" title="Close project" @click="request('project.close')">
            <X />
          </Button>
        </div>
        <div class="min-h-0 flex-1 overflow-y-auto p-2">
          <div :class="sidebarGroupLabel">Data Apps</div>
          <AppTree
            v-if="dataApps.length"
            :entries="dataApps"
            :selected="active?.path"
            :collapsed="collapsed"
            @select="request('dataApp.open', { path: $event })"
            @toggle="toggle"
          />
          <p v-else class="mx-2 text-caption text-placeholder">No Data Apps yet</p>
        </div>
        <!-- The window shows a project only while its server answers. -->
        <SidebarFoot health="up" :theme-choice="choice" :theme="theme" @set-theme="setTheme" />
      </nav>

      <div class="flex min-h-0 min-w-0 flex-col pr-2 pb-2">
        <TabBar
          :tabs="tabs"
          :active-tab="activeTab"
          @show="request('tab.show', { id: $event })"
          @close="request('tab.close', { id: $event })"
          @new="request('tab.new')"
        />
        <div ref="beside" class="flex min-h-0 flex-1">
          <main v-show="!active || active.path" ref="room" class="flex min-w-0 flex-1" :class="!active && 'rounded-xl border border-default bg-background'">
            <EmptyState v-if="!active">
              <span class="flex flex-col items-center gap-3">
                {{ dataApps.length ? 'Pick a Data App on the left, or start a new one' : 'This project has no Data Apps yet' }}
                <Button variant="outline" @click="request('tab.new')"><Plus />New Data App</Button>
              </span>
            </EmptyState>
          </main>
          <!-- The gap between the two, as wide as the page's others. The Data App's view would cover anything wider. -->
          <div
            v-if="active?.path && agentInstall"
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
            v-if="active && agentInstall"
            class="flex flex-col overflow-hidden rounded-xl border border-default bg-background"
            :class="active.path ? 'shrink-0' : 'min-w-0 flex-1'"
            :style="active.path && { width: `min(${chatWidth}px, 100% - ${MIN_ROOM_WIDTH}px)` }"
            aria-label="Chat"
          >
            <AgentSetup v-if="agentInstall.state !== 'installed'" :install="agentInstall" />
            <!-- One for each tab, kept while the tab is open: a hidden one keeps its draft. -->
            <template v-else>
              <ChatPanel v-for="tab in tabs" v-show="tab.id === activeTab" :key="tab.id" :tab="tab" :unclaimed="unclaimed.find(({ tabs: asked }) => asked.includes(tab.id))" />
            </template>
          </aside>
        </div>
      </div>
    </div>
  </TooltipProvider>
</template>
