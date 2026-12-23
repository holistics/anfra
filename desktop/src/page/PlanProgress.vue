<script setup lang="ts">
// The agent's plan: how far it is and the step it is at, which open on all the steps.
import { Circle, CircleCheck, CircleDot } from '@lucide/vue';
import { computed } from 'vue';
import type { PlanEntry } from '@agentclientprotocol/sdk';
import { TraceCollapsible, TraceCollapsibleContent, TraceCollapsibleTrigger, TraceIcon, TraceLine, TraceTitle } from './components/ui/trace';

const props = defineProps<{ plan: PlanEntry[] }>();

const done = computed(() => props.plan.filter(({ status }) => status === 'completed').length);
const current = computed(() => props.plan.find(({ status }) => status === 'in_progress') ?? props.plan.find(({ status }) => status === 'pending'));
const STEPS: Record<string, { icon: typeof Circle, words: string }> = {
  completed: { icon: CircleCheck, words: 'Done' },
  in_progress: { icon: CircleDot, words: 'In progress' },
  pending: { icon: Circle, words: 'To do' },
};
const lookOf = (step: PlanEntry) => STEPS[step.status] ?? STEPS.pending;
</script>

<template>
  <TraceCollapsible>
    <TraceCollapsibleTrigger>
      <TraceLine>
        <span class="shrink-0 text-caption tabular-nums">{{ done }} of {{ plan.length }} done</span>
        <TraceTitle>{{ current?.content }}</TraceTitle>
      </TraceLine>
    </TraceCollapsibleTrigger>
    <TraceCollapsibleContent class="max-h-48 overflow-y-auto pb-0.5">
      <ol class="flex flex-col gap-1" aria-label="Plan">
        <li v-for="(step, at) in plan" :key="at" class="flex gap-2" :class="step.status === 'in_progress' && 'text-default'">
          <TraceIcon class="mt-0.5"><component :is="lookOf(step).icon" /></TraceIcon>
          <span class="min-w-0"><span class="sr-only">{{ lookOf(step).words }}: </span>{{ step.content }}</span>
        </li>
      </ol>
    </TraceCollapsibleContent>
  </TraceCollapsible>
</template>
