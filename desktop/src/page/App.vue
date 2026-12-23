<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue';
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
</script>

<template>
  <WindowPanel>
    <StartScreen v-if="state?.view === 'start'" :recent="state.recent" :problem="state.problem" />
    <TrustScreen v-else-if="state?.view === 'trust'" :project="state.project" />
    <p v-else-if="state?.view === 'starting'" class="m-auto text-weak" role="status">Opening {{ state.project.name }}…</p>
    <ServerFailed v-else-if="state?.view === 'failed'" :project="state.project" :problem="state.problem" :log="state.log" />
    <ProjectView v-else-if="state?.view === 'project'" :project="state.project" :server="state.server" />
  </WindowPanel>
</template>
