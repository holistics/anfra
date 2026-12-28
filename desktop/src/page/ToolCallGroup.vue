<script setup lang="ts">
// Tool calls that followed each other, as one line: the call the agent is at, and then what they all did. It opens on
// the calls. A call alone is its own line.
import { CircleAlert, ListChecks } from '@lucide/vue';
import { computed, ref } from 'vue';
import { Spinner } from './components/ui/spinner';
import {
  Trace, TraceCollapsible, TraceCollapsibleContent, TraceCollapsibleTrigger, TraceIcon, TraceLine, TraceTitle,
} from './components/ui/trace';
import ToolCallRow from './ToolCallRow.vue';
import { callsText, callText, outcomeOf } from './toolCallText';
import { asksPermission, type ToolCall } from './transcript';

/** `ongoing` is whether the agent may still add to them. */
const props = defineProps<{ calls: ToolCall[], ongoing: boolean }>();
const emit = defineEmits<{ answer: [permission: string, optionId: string] }>();

const asking = computed(() => props.calls.some(asksPermission));
const running = computed(() => props.ongoing && !asking.value);
const current = computed(() => props.calls.find(asksPermission) ?? props.calls.findLast(({ status }) => status === 'running') ?? props.calls.at(-1)!);
const failed = computed(() => props.calls.some((call) => outcomeOf(call) === 'Failed'));

const openedByUser = ref(false);
// The user sees what they are asked to allow.
const open = computed({ get: () => openedByUser.value || asking.value, set: (value) => { openedByUser.value = value; } });
</script>

<template>
  <ToolCallRow v-if="calls.length === 1" :call="calls[0]" @answer="(permission, optionId) => emit('answer', permission, optionId)" />
  <TraceCollapsible v-else v-model:open="open">
    <TraceCollapsibleTrigger>
      <TraceLine :status="running ? 'running' : undefined">
        <TraceIcon><Spinner v-if="running" /><CircleAlert v-else-if="failed" /><ListChecks v-else /></TraceIcon>
        <TraceTitle>{{ ongoing ? callText(current) : callsText(calls) }}</TraceTitle>
      </TraceLine>
    </TraceCollapsibleTrigger>
    <TraceCollapsibleContent>
      <Trace>
        <ToolCallRow v-for="call in calls" :key="call.id" :call="call" @answer="(permission, optionId) => emit('answer', permission, optionId)" />
      </Trace>
    </TraceCollapsibleContent>
  </TraceCollapsible>
</template>
