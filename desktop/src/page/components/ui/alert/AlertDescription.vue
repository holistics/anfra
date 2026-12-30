<script setup lang="ts">
import type { HTMLAttributes } from 'vue';
import { cn } from '@/lib/utils';

const props = defineProps<{
  class?: HTMLAttributes['class'];
}>();
</script>

<template>
  <div
    data-slot="alert-description"
    :class="
      cn(
        'text-body text-pretty text-weak [&_a]:text-link-default [&_a]:underline [&_a]:underline-offset-3 [&_a]:hover:text-link-hover [&_p:not(:last-child)]:mb-4',
        props.class,
      )
    "
  >
    <slot />
  </div>
</template>
