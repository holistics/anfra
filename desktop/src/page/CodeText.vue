<script setup lang="ts">
// Code, in colour where its language is known, with a button to copy it.
import {
  CodeBlock, CodeBlockContent, CodeBlockCopyButton, CodeBlockLine, CodeBlockToken, useHighlightedCode,
} from './components/ui/code-block';

const props = defineProps<{ code: string, language?: string, wrap?: boolean }>();
const lines = useHighlightedCode(() => props.code, () => props.language ?? '');
</script>

<template>
  <CodeBlock size="sm">
    <CodeBlockContent class="max-h-80" :wrap="wrap">
      <CodeBlockLine v-for="(line, at) in lines" :key="at"><CodeBlockToken v-for="(token, place) in line" :key="place" :token="token" /></CodeBlockLine>
    </CodeBlockContent>
    <CodeBlockCopyButton :value="code" class="absolute top-1 right-1 bg-background opacity-0 group-focus-within/code-block:opacity-100 group-hover/code-block:opacity-100" />
  </CodeBlock>
</template>
