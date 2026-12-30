<script setup lang="ts">
import type { HTMLAttributes } from 'vue';
import { useVModel } from '@vueuse/core';
import { cn } from '@/lib/utils';

const props = defineProps<{
  defaultValue?: string;
  modelValue?: string;
  class?: HTMLAttributes['class'];
}>();

const emits = defineEmits<{
  (e: 'update:modelValue', payload: string): void;
}>();

const modelValue = useVModel(props, 'modelValue', emits, {
  passive: true,
  defaultValue: props.defaultValue,
});
</script>

<template>
  <textarea
    v-model="modelValue"
    data-slot="textarea"
    :class="
      cn(
        'min-h-20 w-full min-w-0 rounded-lg border border-strong bg-transparent px-2.5 py-1.5 text-body transition-colors outline-none placeholder:text-placeholder hover:border-hover disabled:pointer-events-none disabled:cursor-not-allowed disabled:border-disabled disabled:bg-disabled disabled:text-disabled in-data-invalid:border-danger-strong in-data-invalid:hover:border-danger-strong aria-invalid:border-danger-strong aria-invalid:hover:border-danger-strong',
        props.class,
      )
    "
  />
</template>
