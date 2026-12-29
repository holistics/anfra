<script setup lang="ts">
// A block of code in Markdown.
import { computed } from 'vue';
import type { Node } from '@comark/vue';
import CodeText from './CodeText.vue';

defineOptions({ inheritAttrs: false });
/** Comark gives a component that asks for it the block's own node. */
const props = defineProps<{ __node: Node, language?: string }>();

const textOf = (node: Node): string => {
  if (typeof node === 'string') return node;
  return node[0] === null ? '' : (node.slice(2) as Node[]).map(textOf).join('');
};
const code = computed(() => textOf(props.__node));
</script>

<template>
  <CodeText :code="code" :language="language" />
</template>
