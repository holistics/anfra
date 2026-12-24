<script setup lang="ts">
// What a tool call changes in a file.
import { computed } from 'vue';
import type { Diff } from '@agentclientprotocol/sdk';
import { CodeBlock, CodeBlockContent, CodeBlockLine } from './components/ui/code-block';
import { fileDiff } from './fileDiff';

const props = defineProps<{ diff: Diff }>();
const parts = computed(() => fileDiff(props.diff.oldText ?? '', props.diff.newText));
const VARIANTS = { added: 'added', removed: 'removed', same: 'default' } as const;
const SPOKEN = { added: 'Added: ', removed: 'Removed: ', same: '' };
</script>

<template>
  <p v-if="!parts" class="text-weak">This change is too big to show</p>
  <p v-else-if="!parts.length" class="text-weak">Nothing changes</p>
  <CodeBlock v-else size="sm" :title="diff.path">
    <CodeBlockContent class="max-h-80">
      <template v-for="(lines, part) in parts" :key="part">
        <span v-if="part" class="-mx-2.5 my-1 block border-t border-default" />
        <CodeBlockLine v-for="(line, at) in lines" :key="at" :variant="VARIANTS[line.change]" class="group-data-[size=sm]/code-block:pl-5"><span class="sr-only">{{ SPOKEN[line.change] }}</span>{{ line.text }}</CodeBlockLine>
      </template>
    </CodeBlockContent>
  </CodeBlock>
</template>
