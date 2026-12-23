<script setup lang="ts">
import { Folder } from '@lucide/vue';
import Logo from '@/components/Logo.vue';
import { Button } from '@/components/ui/button';
import type { Project } from '../bridge';

defineProps<{ recent: Project[], problem?: string }>();
const { request } = window.anfraDesktop;
</script>

<template>
  <div class="m-auto flex w-full max-w-md flex-col gap-6 p-6">
    <div class="flex flex-col items-start gap-4">
      <Logo class="size-10 fill-(--anfra-color-icon-logo)" />
      <h1 class="text-title">Open a project</h1>
      <p class="text-weak">Choose the folder of an anfra project to build Data Apps in it with your own coding agent.</p>
      <Button @click="request('project.choose')">Choose folder</Button>
      <p v-if="problem" class="text-danger-default" role="alert">{{ problem }}</p>
    </div>
    <section v-if="recent.length" class="flex flex-col gap-1">
      <h2 class="text-heading">Recent projects</h2>
      <ul class="-mx-2 flex flex-col">
        <li v-for="project in recent" :key="project.dir">
          <button
            class="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left hover:bg-hover"
            @click="request('project.open', { dir: project.dir })"
          >
            <Folder class="size-4 shrink-0 icon-weak" />
            <span class="text-label">{{ project.name }}</span>
            <span class="min-w-0 flex-1 truncate text-right text-caption text-weak" :title="project.dir">{{ project.dir }}</span>
          </button>
        </li>
      </ul>
    </section>
  </div>
</template>
