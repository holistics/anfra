<script setup lang="ts">
// One section of the settings, in the white panel.
import { computed } from 'vue';
import { sectionWith } from './settingsSections';

const props = defineProps<{ section: string }>();
const shown = computed(() => sectionWith(props.section));
</script>

<template>
  <main class="min-w-0 flex-1 overflow-y-auto rounded-xl border border-default bg-background p-6 [scrollbar-gutter:stable]">
    <div :key="shown.id" class="mx-auto flex w-full max-w-3xl flex-col gap-6">
      <header class="flex flex-col gap-1">
        <h1 class="text-title">{{ shown.label }}</h1>
        <p class="text-pretty text-weak">{{ shown.summary }}</p>
      </header>
      <component :is="shown.component" v-bind="shown.props" />
    </div>
  </main>
</template>
