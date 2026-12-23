<script setup lang="ts">
import { Button } from '@/components/ui/button';
import { StatusPill } from '@/components/ui/status-pill';
import type { Project, ServerInfo } from '../bridge';

defineProps<{ project: Project, server: ServerInfo }>();
const { request } = window.anfraDesktop;
</script>

<template>
  <div class="m-auto flex w-full max-w-md flex-col items-start gap-4 p-6">
    <h1 class="text-title">{{ project.name }}</h1>
    <StatusPill tone="success">Server running</StatusPill>
    <p class="text-weak">
      <a :href="server.url" target="_blank" class="text-link-default hover:underline">{{ server.url }}</a>,
      {{ server.startedByApp ? 'started by this app, which stops it when you close the project' : 'which was already running, so this app leaves it running' }}
    </p>
    <Button variant="outline" @click="request('project.close')">Close project</Button>
  </div>
</template>
