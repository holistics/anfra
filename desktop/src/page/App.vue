<script setup lang="ts">
import { watch } from 'vue';
import Logo from '@/components/Logo.vue';
import { useTheme } from '@/lib/theme';
import WindowPanel from './WindowPanel.vue';

// This page keeps the choice, and the main process gives it to the rest of the app.
const { choice } = useTheme();
watch(choice, (next) => { void window.anfraDesktop.request('theme.set', { choice: next }); }, { immediate: true });
</script>

<template>
  <WindowPanel>
    <div class="m-auto flex flex-col items-center gap-4 p-6">
      <Logo class="size-12 fill-(--anfra-color-icon-logo)" />
      <h1 class="text-title">Build Data Apps with your own coding agent</h1>
    </div>
  </WindowPanel>
</template>
