<script setup lang="ts">
// The start window: the ways to a project on the left, and the projects opened before on the right. Without any,
// the ways to a project are all there is, in the middle.
import {
  Folder, FolderOpen, LoaderCircle, PackageOpen, Plus,
} from '@lucide/vue';
import { computed } from 'vue';
import Logo from '@/components/Logo.vue';
import { Button } from '@/components/ui/button';
import type { RecentProject } from '../bridge';
import { formatWhen } from './formatWhen';
import ThemeSwitch from './ThemeSwitch.vue';

const props = defineProps<{ recent: RecentProject[], downloadingSample: boolean, problem?: string }>();
const { request } = window.anfraDesktop;

const projects = computed(() => {
  const now = new Date();
  return props.recent.map((project) => ({ ...project, when: project.openedAt && formatWhen(new Date(project.openedAt), now) }));
});
</script>

<template>
  <div class="flex h-screen bg-sidebar text-body text-default">
    <div class="flex flex-col overflow-y-auto" :class="recent.length ? 'w-80 shrink-0' : 'flex-1'">
      <div class="flex flex-col gap-6 p-6" :class="!recent.length && 'm-auto w-80'">
        <Logo class="size-12 shrink-0 fill-(--anfra-color-icon-logo)" :class="!recent.length && 'self-center'" />
        <div class="flex flex-col gap-2">
          <Button class="justify-start" :disabled="downloadingSample" @click="request('project.new', 'blank')"><Plus />New project…</Button>
          <Button variant="outline" class="justify-start" :disabled="downloadingSample" @click="request('project.new', 'sample')">
            <template v-if="downloadingSample"><LoaderCircle class="animate-spin" />Downloading the sample project…</template>
            <template v-else><PackageOpen />New sample project…</template>
          </Button>
          <Button variant="outline" class="justify-start" :disabled="downloadingSample" @click="request('project.choose')"><FolderOpen />Open project…</Button>
        </div>
        <p v-if="problem" class="wrap-anywhere text-danger-default" role="alert">{{ problem }}</p>
      </div>
      <footer class="p-1" :class="recent.length ? 'mt-auto' : ''"><ThemeSwitch /></footer>
    </div>

    <main v-if="recent.length" class="m-2 ml-0 flex min-w-0 flex-1 flex-col gap-4 overflow-y-auto rounded-xl border border-default bg-background p-8">
      <h1 class="text-title">Recent projects</h1>
      <ul class="-mx-2 flex flex-col">
        <li v-for="project in projects" :key="project.dir">
          <button
            type="button"
            class="flex w-full items-start gap-2 rounded-lg p-2 text-left hover:bg-hover active:bg-active"
            :title="project.dir"
            @click="request('project.open', { dir: project.dir })"
          >
            <Folder class="mt-0.5 size-4 shrink-0 icon-weak" />
            <span class="flex min-w-0 flex-1 flex-col">
              <span class="truncate text-label">{{ project.name }}</span>
              <!-- Cut at its start, because the end of a path tells two projects apart. -->
              <span class="truncate text-left text-caption text-placeholder [direction:rtl]"><bdi>{{ project.dir }}</bdi></span>
            </span>
            <span v-if="project.when" class="shrink-0 text-caption leading-5 text-placeholder tabular-nums">{{ project.when }}</span>
          </button>
        </li>
      </ul>
    </main>
  </div>
</template>
