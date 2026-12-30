<script setup lang="ts">
// The project's name at the top of the sidebar, and the menu it opens: the user's other projects, each of which
// opens in a window of its own, and the way back to the start window. The Data App's web view covers whatever
// reaches past the sidebar, so the menu is no wider.
import {
  ChevronsUpDown, FolderOpen, Plus, Settings, X,
} from '@lucide/vue';
import { useEventListener } from '@vueuse/core';
import { ref } from 'vue';
import Logo from '@/components/Logo.vue';
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuGroup, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import type { Project } from '../bridge';

defineProps<{ project: Project }>();
const emit = defineEmits<{ settings: [] }>();
const { request } = window.anfraDesktop;

const open = ref(false);
const others = ref<Project[]>([]);
async function setOpen (next: boolean) {
  // Asked each time, because other windows open projects too.
  if (next) others.value = await request('project.others');
  open.value = next;
}
// A click in the Data App only takes the focus: this page never gets the click that would close the menu.
useEventListener(window, 'blur', () => { open.value = false; });
</script>

<template>
  <DropdownMenu :open="open" @update:open="setOpen">
    <h1>
      <DropdownMenuTrigger
        class="flex h-8 w-full items-center gap-2 rounded-md px-1.5 text-left text-label text-default hover:bg-sidebar-accent aria-expanded:bg-active"
        :title="project.dir"
      >
        <Logo class="size-5 shrink-0 fill-(--anfra-color-icon-logo)" />
        <span class="min-w-0 flex-1 truncate">{{ project.name }}</span>
        <ChevronsUpDown class="size-4 shrink-0 icon-weak" />
      </DropdownMenuTrigger>
    </h1>
    <DropdownMenuContent class="w-(--reka-dropdown-menu-trigger-width)" :side-offset="4">
      <template v-if="others.length">
        <DropdownMenuGroup>
          <DropdownMenuLabel>Recent projects</DropdownMenuLabel>
          <DropdownMenuItem
            v-for="other in others"
            :key="other.dir"
            class="flex-col items-stretch gap-0"
            :text-value="other.name"
            :title="other.dir"
            @select="request('project.open', { dir: other.dir })"
          >
            <span class="truncate">{{ other.name }}</span>
            <!-- Cut at its start, because the end of a path tells two projects apart. -->
            <span class="truncate text-left text-caption text-weak [direction:rtl]"><bdi>{{ other.dir }}</bdi></span>
          </DropdownMenuItem>
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
      </template>
      <DropdownMenuItem @select="request('project.new', 'blank')">
        <Plus class="icon-weak" />
        New project…
      </DropdownMenuItem>
      <DropdownMenuItem @select="request('project.choose')">
        <FolderOpen class="icon-weak" />
        Open project…
      </DropdownMenuItem>
      <DropdownMenuSeparator />
      <DropdownMenuItem @select="emit('settings')">
        <Settings class="icon-weak" />
        Settings
      </DropdownMenuItem>
      <DropdownMenuItem @select="request('project.close')">
        <X class="icon-weak" />
        Close project
      </DropdownMenuItem>
    </DropdownMenuContent>
  </DropdownMenu>
</template>
