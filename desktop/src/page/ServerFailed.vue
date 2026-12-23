<script setup lang="ts">
import { onMounted, useTemplateRef } from 'vue';
import { Button } from '@/components/ui/button';
import type { Project } from '../bridge';

defineProps<{ project: Project, problem: string, log: string }>();
const { request } = window.anfraDesktop;

// The reason is most often in the last lines.
const logBox = useTemplateRef('logBox');
onMounted(() => { logBox.value?.scrollTo({ top: logBox.value.scrollHeight }); });
</script>

<template>
  <div class="m-auto flex w-full max-w-2xl flex-col gap-4 p-6">
    <h1 class="text-title">Couldn't open {{ project.name }}</h1>
    <p class="text-danger-default" role="alert">{{ problem }}</p>
    <pre v-if="log" ref="logBox" tabindex="0" class="max-h-60 overflow-y-auto rounded-lg bg-secondary-default p-3 font-mono text-caption break-all whitespace-pre-wrap" aria-label="The end of the server's log">{{ log.trim() }}</pre>
    <div class="flex gap-2">
      <Button @click="request('project.retry')">Try again</Button>
      <Button variant="outline" @click="request('project.close')">Close project</Button>
    </div>
  </div>
</template>
