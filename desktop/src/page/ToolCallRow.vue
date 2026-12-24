<script setup lang="ts">
// One use of a tool: a line that opens on what the call does, the calls of the subagent it started,
// and, until the user answers, its request for permission.
import {
  ArrowRightLeft, Bot, FileText, Globe, LoaderCircle, Pencil, Search, Terminal, Trash2, Wrench,
} from '@lucide/vue';
import { computed, ref } from 'vue';
import { Button } from '@/components/ui/button';
import CodeText from './CodeText.vue';
import { TraceCollapsible, TraceCollapsibleContent, TraceCollapsibleTrigger, TraceIcon, TraceLine, TraceTitle } from './components/ui/trace';
import FileDiff from './FileDiff.vue';
import MarkdownText from './MarkdownText.vue';
import { asksPermission, type ToolCall } from './transcript';

const props = defineProps<{ call: ToolCall }>();
const emit = defineEmits<{ answer: [permission: string, optionId: string] }>();

const ICONS: Partial<Record<ToolCall['action'], typeof Wrench>> = {
  read: FileText, edit: Pencil, delete: Trash2, move: ArrowRightLeft, search: Search, execute: Terminal, think: Bot, fetch: Globe,
};
const isCommand = computed(() => props.call.action === 'execute');
const outcome = computed(() => {
  if (props.call.permission?.answer?.kind.startsWith('reject')) return 'Denied';
  return { running: '', done: '', failed: 'Failed', stopped: 'Stopped' }[props.call.status];
});

const openedByUser = ref(false);
// The user sees what they are asked to allow, here or in a subagent's call.
const open = computed({ get: () => openedByUser.value || asksPermission(props.call), set: (value) => { openedByUser.value = value; } });
</script>

<template>
  <div class="flex min-w-0 flex-col gap-3" :class="call.permission?.open && 'rounded-lg border border-strong p-3'">
    <p v-if="call.permission?.open" class="text-label">Claude Code asks for permission</p>
    <TraceCollapsible v-model:open="open">
      <TraceCollapsibleTrigger>
        <TraceLine :status="call.status === 'failed' ? 'error' : undefined">
          <TraceIcon>
            <LoaderCircle v-if="call.status === 'running' && !call.permission?.open" class="animate-spin" />
            <component :is="ICONS[call.action] ?? Wrench" v-else />
          </TraceIcon>
          <TraceTitle :class="isCommand && 'font-mono text-caption'">{{ call.title }}</TraceTitle>
          <span v-if="outcome" class="shrink-0 text-caption">{{ outcome }}</span>
        </TraceLine>
      </TraceCollapsibleTrigger>
      <TraceCollapsibleContent class="flex flex-col gap-2">
        <!-- All of it in sight, since the user may have to allow it. -->
        <CodeText v-if="isCommand" :code="call.title" language="bash" wrap />
        <CodeText v-if="call.code" :code="call.code" language="javascript" wrap />
        <template v-for="(part, at) in call.content" :key="at">
          <FileDiff v-if="part.type === 'diff'" :diff="part" />
          <MarkdownText v-else-if="part.type === 'content' && part.content.type === 'text'" :text="part.content.text" />
        </template>
        <ToolCallRow v-for="inner in call.calls" :key="inner.id" :call="inner" @answer="(permission, optionId) => emit('answer', permission, optionId)" />
        <p v-if="!isCommand && !call.code && !call.content.length && !call.calls.length" class="text-caption">Nothing more to show</p>
      </TraceCollapsibleContent>
    </TraceCollapsible>
    <div v-if="call.permission?.open" class="flex flex-wrap gap-2">
      <Button v-for="option in call.permission.options" :key="option.optionId" variant="outline" @click="emit('answer', call.permission.id, option.optionId)">
        {{ option.name }}
      </Button>
    </div>
  </div>
</template>
