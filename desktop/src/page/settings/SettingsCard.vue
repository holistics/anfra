<script setup lang="ts">
// A group of settings: its rows (SettingsRow), under a title if it has one.
import { useId } from 'vue';

defineProps<{ title?: string }>();
const titleId = useId();
</script>

<template>
  <section class="overflow-hidden rounded-xl border border-default bg-card" :aria-labelledby="title && titleId">
    <h2 v-if="title" :id="titleId" class="border-b border-default px-4 py-3 text-heading">{{ title }}</h2>
    <ul class="divide-y divide-default"><slot /></ul>
    <footer v-if="$slots.footer" class="flex items-center gap-2 border-t border-default px-4 py-3"><slot name="footer" /></footer>
  </section>
</template>
