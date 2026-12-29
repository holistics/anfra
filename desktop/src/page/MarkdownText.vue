<script setup lang="ts">
// Markdown the agent or one of its tools wrote, which can hold anything they read. It becomes
// elements, never HTML; it loads no picture; and only a web link can be followed.
import { Markdown, type ComarkPlugin } from '@comark/vue';
import linkify from '@comark/vue/plugins/linkify';
import security from '@comark/vue/plugins/security';
import taskList from '@comark/vue/plugins/task-list';
import MarkdownCode from './MarkdownCode.vue';
import MarkdownLink from './MarkdownLink.vue';

defineProps<{ text: string, streaming?: boolean }>();

// The parser leaves a file: link as its source, `[x](file:///y)`. The agent writes many: MarkdownLink
// shows their text.
const fileLinks: ComarkPlugin = {
  name: 'file-links',
  markdownItPlugins: [(md: { validateLink: (url: string) => boolean }) => {
    const { validateLink } = md;
    md.validateLink = (url) => /^file:/i.test(url) || validateLink(url);
  }],
};

// `comark:` stands for a link still being written.
const options = { registerDefaultPlugins: false };
const plugins = [taskList(), linkify(), fileLinks, security({ allowedProtocols: ['https', 'http', 'mailto', 'file', 'comark'], blockedTags: ['img'] })];
const components = { pre: MarkdownCode, a: MarkdownLink };
</script>

<template>
  <Suspense>
    <Markdown class="markdown-text" :value="text" :options="options" :plugins="plugins" :components="components" :streaming="streaming" />
    <template #fallback>
      <p class="break-words whitespace-pre-wrap">{{ text }}</p>
    </template>
  </Suspense>
</template>
