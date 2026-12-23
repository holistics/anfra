<script setup lang="ts">
import {
  onBeforeUnmount, onMounted, ref, watch,
} from 'vue';
import { useTheme } from '@/lib/theme';
import type { WindowState } from '../bridge';
import ProjectView from './ProjectView.vue';
import ServerFailed from './ServerFailed.vue';
import StartScreen from './StartScreen.vue';
import TrustScreen from './TrustScreen.vue';
import WindowPanel from './WindowPanel.vue';

// What the window shows is the main process's to say: it holds the project and its server.
const state = ref<WindowState>();
const stop = window.anfraDesktop.on('window.state', (next) => { state.value = next; });
onMounted(async () => {
  const now = await window.anfraDesktop.request('window.state');
  state.value ??= now;
});
onBeforeUnmount(stop);

// This page keeps the choice. The main process gives it to the Data Apps' pages, which follow the device.
const { choice } = useTheme();
watch(choice, (next) => { void window.anfraDesktop.request('theme.set', { choice: next }); }, { immediate: true });
</script>

<template>
  <ProjectView v-if="state?.view === 'project'" :project="state.project" :data-apps="state.dataApps" :unclaimed="state.unclaimed" :tabs="state.tabs" :active-tab="state.activeTab" />
  <WindowPanel v-else>
    <StartScreen v-if="state?.view === 'start'" :recent="state.recent" :problem="state.problem" />
    <TrustScreen v-else-if="state?.view === 'trust'" :project="state.project" />
    <p v-else-if="state?.view === 'starting'" class="m-auto text-weak" role="status">Opening {{ state.project.name }}…</p>
    <ServerFailed v-else-if="state?.view === 'failed'" :title="state.title" :problem="state.problem" :log="state.log" />
  </WindowPanel>
</template>
