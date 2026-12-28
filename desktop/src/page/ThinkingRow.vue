<script setup lang="ts">
// What the agent thought before it went on: open while it thinks, then closed until the user wants to read it.
import { Brain } from '@lucide/vue';
import { ref } from 'vue';
import { TraceCollapsible, TraceCollapsibleContent, TraceCollapsibleTrigger, TraceIcon, TraceLine, TraceTitle } from './components/ui/trace';
import MarkdownText from './MarkdownText.vue';

defineProps<{ text: string, ongoing: boolean }>();
const chosen = ref<boolean>();
</script>

<template>
  <TraceCollapsible :open="chosen ?? ongoing" @update:open="chosen = $event">
    <TraceCollapsibleTrigger>
      <TraceLine :status="ongoing ? 'running' : undefined">
        <TraceIcon><Brain /></TraceIcon>
        <TraceTitle>{{ ongoing ? 'Thinking' : 'Thought' }}</TraceTitle>
      </TraceLine>
    </TraceCollapsibleTrigger>
    <TraceCollapsibleContent>
      <!-- A few lines, kept at the newest, so that the chat doesn't jump as the thought grows. -->
      <div :class="ongoing && 'flex max-h-40 flex-col-reverse overflow-y-auto'">
        <MarkdownText :text="text" :streaming="ongoing" />
      </div>
    </TraceCollapsibleContent>
  </TraceCollapsible>
</template>
