<script setup lang="ts">
// An open project: its Data Apps in the sidebar, and the open one beside it. The main process draws the Data
// App's web view over the room this page leaves for it, so nothing of this page can show on top of it there.
import { PanelLeft } from '@lucide/vue';
import { useStorage } from '@vueuse/core';
import {
  onBeforeUnmount, onMounted, useTemplateRef, watch,
} from 'vue';
import Logo from '@/components/Logo.vue';
import { EmptyState, SidebarFoot } from '@/components/shell';
import AppTree from '@/components/shell/AppTree.vue';
import { sidebarGroupLabel } from '@/components/shell/sidebar-menu';
import { Button } from '@/components/ui/button';
import { TooltipProvider } from '@/components/ui/tooltip';
import { folderPaths, type CatalogEntry } from '@/lib/catalog';
import { useFolders } from '@/lib/folders';
import { useTheme } from '@/lib/theme';
import type { Project } from '../bridge';

const props = defineProps<{ project: Project, dataApps: CatalogEntry[], openDataApp?: string }>();
const { request } = window.anfraDesktop;

const { choice, theme, setTheme } = useTheme();
const { collapsed, toggle, reveal } = useFolders();
watch(() => props.openDataApp, (path) => { if (path) reveal(folderPaths(path)); }, { immediate: true });

// Whether the sidebar shows, kept for the next time. Each window has its own.
const sidebarOpen = useStorage('anfra-desktop:sidebar-open', true, undefined, { listenToStorageChanges: false });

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
    <div class="flex h-screen flex-col bg-sidebar text-body text-default">
      <!-- The toggle has a row of its own, because the Data App's view would cover it anywhere over it. -->
      <header class="flex h-12 shrink-0 items-center justify-between px-2">
        <Button variant="ghost" size="icon" :aria-label="sidebarOpen ? 'Hide sidebar' : 'Show sidebar'" :title="sidebarOpen ? 'Hide sidebar' : 'Show sidebar'" @click="sidebarOpen = !sidebarOpen"><PanelLeft /></Button>
      </header>
      <div class="flex min-h-0 flex-1">
        <nav v-show="sidebarOpen" class="flex w-64 shrink-0 flex-col px-2 pb-2 text-sidebar-foreground" aria-label="Data Apps">
          <div class="flex h-8 shrink-0 items-center gap-2 px-3.5">
            <Logo class="size-5 shrink-0 fill-(--anfra-color-icon-logo)" />
            <h1 class="min-w-0 flex-1 truncate text-label text-default" :title="project.dir">{{ project.name }}</h1>
          </div>
          <div class="min-h-0 flex-1 overflow-y-auto p-2">
            <div :class="sidebarGroupLabel">Data Apps</div>
            <AppTree
              v-if="dataApps.length"
              :entries="dataApps"
              :selected="openDataApp"
              :collapsed="collapsed"
              @select="request('dataApp.open', { path: $event })"
              @toggle="toggle"
            />
            <p v-else class="mx-2 text-caption text-placeholder">No Data Apps yet</p>
          </div>
          <!-- The window shows a project only while its server answers. -->
          <SidebarFoot health="up" :theme-choice="choice" :theme="theme" @set-theme="setTheme" />
        </nav>

        <div class="flex min-w-0 flex-1 pr-2 pb-2" :class="!sidebarOpen && 'pl-2'">
          <main ref="room" class="flex min-w-0 flex-1" :class="!openDataApp && 'rounded-xl border border-default bg-background'">
            <EmptyState v-if="!openDataApp">{{ dataApps.length ? 'Pick a Data App on the left' : 'This project has no Data Apps yet' }}</EmptyState>
          </main>
        </div>
      </div>
    </div>
  </TooltipProvider>
</template>
