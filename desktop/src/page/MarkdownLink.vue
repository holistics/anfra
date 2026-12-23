<script setup lang="ts">
// A link in Markdown. Only a web one goes anywhere, to the browser: a file's shows where it is.
import { computed } from 'vue';

const props = defineProps<{ href?: string }>();

const isWeb = computed(() => /^https?:\/\//i.test(props.href ?? ''));
const place = computed(() => {
  const href = (props.href ?? '').replace(/^(file:\/\/|mailto:)/i, '');
  try { return decodeURI(href); } catch { return href; }
});
</script>

<template>
  <a v-if="isWeb" :href="href" target="_blank" rel="noreferrer" class="text-link-default underline underline-offset-2 hover:text-link-hover"><slot /></a>
  <span v-else :title="place" class="underline decoration-dotted underline-offset-2"><slot /></span>
</template>
