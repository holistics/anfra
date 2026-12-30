<script setup lang="ts">
import type { HTMLAttributes } from 'vue';
import { cn } from '@/lib/utils';

const props = defineProps<{
  status?: 'running' | 'error' | 'pending';
  class?: HTMLAttributes['class'];
}>();
</script>

<template>
  <span
    data-slot="trace-line"
    :data-status="status"
    :class="cn(
      'gap-2 text-body flex w-fit max-w-full min-w-0 items-center text-weak transition-colors in-[a,button]:cursor-pointer in-[a:hover,button:hover]:text-default data-[status=error]:text-danger-default data-[status=error]:in-[a:hover,button:hover]:text-danger-default data-[status=pending]:opacity-60 data-[status=running]:*:data-[slot=trace-title]:text-default data-[status=running]:*:data-[slot=trace-title]:shimmer',
      props.class,
    )"
  >
    <slot />
  </span>
</template>
