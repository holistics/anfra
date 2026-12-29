<script setup lang="ts">
// Says that the agent works, and for how long once that is worth knowing.
import { useIntervalFn, useNow } from '@vueuse/core';
import { computed } from 'vue';
import { TraceDescription, TraceLine, TraceTitle } from './components/ui/trace';
import { formatDuration } from './formatDuration';

/** `still` is for when a line above it already moves. */
const props = defineProps<{ since?: number, still: boolean }>();

const CLOCK_AFTER_MS = 30_000;
const now = useNow({ scheduler: (update) => useIntervalFn(update, 1000) });
const worked = computed(() => (props.since ? now.value.getTime() - props.since : 0));
</script>

<template>
  <TraceLine :status="still ? undefined : 'running'">
    <TraceTitle role="status">Working</TraceTitle>
    <TraceDescription v-if="worked >= CLOCK_AFTER_MS">{{ formatDuration(worked) }}</TraceDescription>
  </TraceLine>
</template>
