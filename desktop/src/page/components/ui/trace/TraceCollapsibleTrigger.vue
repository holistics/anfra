<script setup lang="ts">
import type { CollapsibleTriggerProps } from 'reka-ui';

import type { HTMLAttributes } from 'vue';
import { ChevronRightIcon } from '@lucide/vue';
import { reactiveOmit } from '@vueuse/core';
import { cn } from '@/lib/utils';
import { CollapsibleTrigger } from '../collapsible';
import TraceIcon from './TraceIcon.vue';

const props = defineProps<CollapsibleTriggerProps & { class?: HTMLAttributes['class'] }>();

const delegatedProps = reactiveOmit(props, 'class');
</script>

<template>
  <CollapsibleTrigger
    data-slot="trace-collapsible-trigger"
    v-bind="delegatedProps"
    :class="cn(
      'gap-1 rounded-md group/trace-collapsible-trigger flex w-fit max-w-full min-w-0 cursor-pointer items-center text-left text-weak transition-colors outline-none hover:text-default has-[[data-status=error]]:text-danger-default',
      props.class,
    )"
  >
    <slot />
    <TraceIcon class="transition-transform group-aria-expanded/trace-collapsible-trigger:rotate-90">
      <ChevronRightIcon />
    </TraceIcon>
  </CollapsibleTrigger>
</template>
