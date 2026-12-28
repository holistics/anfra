<script setup lang="ts">
import type { HTMLAttributes } from 'vue';
import { cn } from '@/lib/utils';

const props = defineProps<{
  class?: HTMLAttributes['class'];
}>();
</script>

<template>
  <div
    data-slot="alert-title"
    :class="
      cn(
        'cn-font-heading text-label group-has-[>svg]/alert:col-start-2 [&_a]:text-link-default [&_a]:underline [&_a]:underline-offset-3 [&_a]:hover:text-link-hover',
        props.class,
      )
    "
  >
    <slot />
  </div>
</template>
