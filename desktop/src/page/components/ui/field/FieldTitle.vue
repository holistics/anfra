<script setup lang="ts">
import type { HTMLAttributes } from 'vue';
import { cn } from '@/lib/utils';

const props = defineProps<{
  class?: HTMLAttributes['class'];
}>();
</script>

<template>
  <div
    data-slot="field-label"
    :class="
      cn(
        'flex w-fit items-center gap-2 text-label leading-snug group-data-[disabled=true]/field:text-disabled',
        props.class,
      )
    "
  >
    <slot />
  </div>
</template>
