<script setup lang="ts">
// The settings' sections, in the sidebar's place while the settings show.
import { ArrowLeft } from '@lucide/vue';
import { sidebarGroupLabel, sidebarMenu, sidebarMenuButton } from '@/components/shell/sidebar-menu';
import { SETTINGS_GROUPS } from './settingsSections';

defineProps<{ agentAsks: boolean }>();
const emit = defineEmits<{ back: [] }>();
const section = defineModel<string>('section', { required: true });
</script>

<template>
  <nav class="flex w-64 shrink-0 flex-col gap-2 overflow-y-auto px-2 pb-2 text-sidebar-foreground" aria-label="Settings">
    <div class="px-2">
      <button type="button" :class="sidebarMenuButton" @click="emit('back')"><ArrowLeft /><span>Back to project</span></button>
      <p v-if="agentAsks" role="status" class="px-2 pt-1 text-caption text-warning-default">Claude Code waits for your answer in the chat</p>
    </div>
    <div v-for="group in SETTINGS_GROUPS" :key="group.label" class="px-2">
      <h2 :class="sidebarGroupLabel">{{ group.label }}</h2>
      <ul :class="sidebarMenu">
        <li v-for="item in group.sections" :key="item.id">
          <button
            type="button"
            :class="sidebarMenuButton"
            :data-active="item.id === section || undefined"
            :aria-current="item.id === section ? 'page' : undefined"
            @click="section = item.id"
          >
            <component :is="item.icon" /><span>{{ item.label }}</span>
          </button>
        </li>
      </ul>
    </div>
  </nav>
</template>
