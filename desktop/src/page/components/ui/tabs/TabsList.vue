<script setup lang="ts">
import type { TabsListProps } from 'reka-ui';
import type { HTMLAttributes } from 'vue';
import type { TabsListVariants } from '.';
import { reactiveOmit } from '@vueuse/core';
import { cn } from '@/lib/utils';
import { TabsList } from 'reka-ui';
import { tabsListVariants } from '.';

const props = withDefaults(
  defineProps<
    TabsListProps & {
      class?: HTMLAttributes['class'];
      variant?: TabsListVariants['variant'];
      size?: TabsListVariants['size'];
    }
  >(),
  {
    variant: 'default',
    size: 'default',
  },
);

const delegatedProps = reactiveOmit(props, 'class', 'variant', 'size');
</script>

<template>
  <TabsList
    data-slot="tabs-list"
    :data-variant="variant"
    :data-size="size"
    v-bind="delegatedProps"
    :class="cn(tabsListVariants({ variant, size }), props.class)"
  >
    <slot />
  </TabsList>
</template>
