<script setup lang="ts">
// What the agent thought before it went on, closed until the user wants to read it.
import { Brain } from '@lucide/vue';
import { TraceCollapsible, TraceCollapsibleContent, TraceCollapsibleTrigger, TraceIcon, TraceLine, TraceTitle } from './components/ui/trace';
import MarkdownText from './MarkdownText.vue';

defineProps<{ text: string, ongoing: boolean }>();
</script>

<template>
  <TraceCollapsible>
    <TraceCollapsibleTrigger>
      <TraceLine>
        <TraceIcon><Brain /></TraceIcon>
        <TraceTitle>{{ ongoing ? 'Thinking…' : 'Thought' }}</TraceTitle>
      </TraceLine>
    </TraceCollapsibleTrigger>
    <TraceCollapsibleContent>
      <MarkdownText :text="text" :streaming="ongoing" />
    </TraceCollapsibleContent>
  </TraceCollapsible>
</template>
