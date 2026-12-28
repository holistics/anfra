<script setup lang="ts">
// A database's logo on a white tile, in either theme: the logos are drawn for a white ground.
import { Database } from '@lucide/vue';
import { computed } from 'vue';

const props = defineProps<{ type: string }>();
const logos = import.meta.glob<string>('../assets/datasources/*.svg', { eager: true, query: '?url', import: 'default' });
const logo = computed(() => logos[`../assets/datasources/${props.type}.svg`]);
</script>

<template>
  <span aria-hidden="true" class="inline-flex size-8 shrink-0 items-center justify-center rounded-md border border-default bg-(--anfra-ink-0)">
    <img v-if="logo" :src="logo" alt="" class="size-4.5">
    <Database v-else class="size-4 text-(--anfra-ink-700)" />
  </span>
</template>
