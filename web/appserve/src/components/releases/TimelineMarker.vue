<script setup lang="ts">
// Each segment stops 3px short of the dot, so the line never runs under it.
import { computed } from 'vue';

const props = withDefaults(defineProps<{
  /** The row's height in px: even, so the dot sits on whole pixels. */
  height: number;
  above?: boolean;
  below?: boolean;
  /** The dot's classes: a skeleton's while loading. */
  dot?: string;
}>(), { above: true, below: true, dot: 'bg-(--anfra-color-icon-weak)' });

const DOT = 6;
const reach = computed(() => `${props.height / 2 - DOT / 2 - 3}px`);
</script>

<template>
  <span class="relative grid w-4 shrink-0 place-items-center" :style="{ height: `${height}px` }" aria-hidden="true">
    <span v-if="above" class="absolute top-0 left-[7px] w-0.5 bg-border" :style="{ height: reach }" />
    <span class="size-1.5 rounded-pill" :class="dot" />
    <span v-if="below" class="absolute bottom-0 left-[7px] w-0.5 bg-border" :style="{ height: reach }" />
  </span>
</template>
