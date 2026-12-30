<script setup lang="ts">
// A link in Markdown. A web one opens in the browser, but one to a Data App of the project opens it here.
// So does one to a project's file when it is a Data App, and else it shows in its folder. Any other link only
// shows where it leads.
import { computed, inject } from 'vue';
import { PROJECT_DIR, projectFile } from './projectFile';

const props = defineProps<{ href?: string }>();
const { request } = window.anfraDesktop;

const dir = inject(PROJECT_DIR, '');
const isWeb = computed(() => /^https?:\/\//i.test(props.href ?? ''));
const file = computed(() => projectFile(props.href ?? '', dir));
const place = computed(() => {
  const href = (props.href ?? '').replace(/^(file:\/\/|mailto:)/i, '');
  try { return decodeURI(href); } catch { return href; }
});
const look = 'text-link-default underline underline-offset-2 hover:text-link-hover';
</script>

<template>
  <a v-if="isWeb" :href="href" target="_blank" rel="noreferrer" :class="look"><slot /></a>
  <!-- Not a button: one can't break over two lines. -->
  <a v-else-if="file" href="#" :title="file" :class="look" @click.prevent="request('file.show', { path: file })"><slot /></a>
  <span v-else :title="place" class="underline decoration-dotted underline-offset-2"><slot /></span>
</template>
