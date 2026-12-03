<script setup lang="ts">
import { computed } from 'vue';
import { spansOf } from '@/lib/releaseNotes';

const props = defineProps<{ text: string }>();
const spans = computed(() => spansOf(props.text));
</script>

<template>
  <template v-for="(span, i) in spans" :key="i">
    <code v-if="span.kind === 'code'">{{ span.text }}</code>
    <a v-else-if="span.kind === 'link'" :href="span.href" target="_blank" rel="noreferrer">{{ span.text }}</a>
    <template v-else>{{ span.text }}</template>
  </template>
</template>
