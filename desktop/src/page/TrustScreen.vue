<script setup lang="ts">
import { Button } from '@/components/ui/button';
import type { Project } from '../bridge';

defineProps<{ project: Project }>();
const { request } = window.anfraDesktop;
</script>

<template>
  <div class="m-auto flex w-full max-w-md flex-col gap-4 p-6">
    <h1 class="text-title">Do you trust this project?</h1>
    <p>
      The files in <span class="font-medium">{{ project.name }}</span> can make your computer run commands, for example through
      Claude Code's hooks. Open it only if you trust the people who wrote it.
    </p>
    <p class="text-caption break-all text-weak">{{ project.dir }}</p>
    <div class="flex gap-2">
      <Button @click="request('project.trust')">Trust and open</Button>
      <Button variant="outline" @click="request('project.close')">Don't open</Button>
    </div>
  </div>
</template>
