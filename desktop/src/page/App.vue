<script setup lang="ts">
import {
  onBeforeUnmount, onMounted, ref, watch,
} from 'vue';
import { useTheme } from '@/lib/theme';
import type { WindowState } from '../bridge';
import ServerFailed from './ServerFailed.vue';
import StartScreen from './StartScreen.vue';
import WindowPanel from './WindowPanel.vue';

// What the window shows is the main process's to say: it holds the project and its server.
const state = ref<WindowState>();
const stop = window.anfraDesktop.on('window.state', (next) => { state.value = next; });
onMounted(async () => {
  const now = await window.anfraDesktop.request('window.state');
  state.value ??= now;
});
onBeforeUnmount(stop);

// This page keeps the choice, and the main process gives it to the rest of the app.
const { choice } = useTheme();
watch(choice, (next) => { void window.anfraDesktop.request('theme.set', { choice: next }); }, { immediate: true });
</script>

<template>
  <StartScreen v-if="state?.view === 'start'" :recent="state.recent" :downloading-sample="state.downloadingSample" :problem="state.problem" />
  <WindowPanel v-else>
    <p v-if="state?.view === 'starting'" class="m-auto text-weak" role="status">Opening {{ state.project.name }}…</p>
    <ServerFailed v-else-if="state?.view === 'failed'" :title="state.title" :problem="state.problem" :log="state.log" />
    <p v-else-if="state?.view === 'project'" class="m-auto text-weak">{{ state.project.name }} is open</p>
  </WindowPanel>
</template>
