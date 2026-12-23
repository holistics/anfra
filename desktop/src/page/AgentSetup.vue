<script setup lang="ts">
// In the chat's place until the app has its copy of Claude Code: what it is, and its download.
import { computed } from 'vue';
import { Button } from '@/components/ui/button';
import type { AgentInstallState } from '../bridge';

const props = defineProps<{ install: Exclude<AgentInstallState, { state: 'installed' }> }>();
const { request } = window.anfraDesktop;

const megabytes = (bytes: number) => `${Math.round(bytes / 1_000_000)} MB`;
const percent = computed(() => {
  if (props.install.state === 'unpacking') return 100;
  return props.install.state === 'downloading' ? Math.floor((props.install.received / props.install.bytes) * 100) : 0;
});
</script>

<template>
  <div class="m-auto flex w-full max-w-72 flex-col gap-4 p-4">
    <h2 class="text-heading">Chat with Claude Code</h2>
    <p class="text-weak">Claude Code builds and changes your Data Apps from this chat. It uses the sign-in, settings and skills you already have.</p>
    <template v-if="install.state === 'missing' || install.state === 'failed'">
      <p v-if="install.state === 'failed'" class="text-danger-default" role="alert">{{ install.problem }}</p>
      <Button class="self-start" @click="request('agent.install')">{{ install.state === 'failed' ? 'Try again' : `Download (${megabytes(install.bytes)})` }}</Button>
    </template>
    <div v-else class="flex flex-col gap-2">
      <div class="h-1.5 overflow-hidden rounded-full bg-secondary-default" role="progressbar" aria-label="Download of Claude Code" :aria-valuenow="percent" aria-valuemin="0" aria-valuemax="100">
        <div class="h-full bg-primary" :style="{ width: `${percent}%` }" />
      </div>
      <p class="text-caption text-weak" role="status">
        {{ install.state === 'unpacking' ? 'Unpacking…' : `Downloading, ${megabytes(install.received)} of ${megabytes(install.bytes)}` }}
      </p>
    </div>
  </div>
</template>
