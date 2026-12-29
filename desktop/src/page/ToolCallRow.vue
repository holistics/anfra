<script setup lang="ts">
// One use of a tool: a line that opens on what the call does, the calls of the subagent it started,
// and, until the user answers, its request for permission.
import {
  ArrowRightLeft, Bot, FileText, Globe, Pencil, Search, Terminal, Trash2, Wrench,
} from '@lucide/vue';
import { createReusableTemplate } from '@vueuse/core';
import { computed, ref } from 'vue';
import { Button } from '@/components/ui/button';
import CodeText from './CodeText.vue';
import { Spinner } from './components/ui/spinner';
import {
  Trace, TraceCollapsible, TraceCollapsibleContent, TraceCollapsibleTrigger, TraceDescription, TraceIcon, TraceLine, TraceTitle,
} from './components/ui/trace';
import FileDiff from './FileDiff.vue';
import { linesChanged } from './fileDiff';
import MarkdownText from './MarkdownText.vue';
import { callText, countText, outcomeOf } from './toolCallText';
import { asksPermission, type ToolCall } from './transcript';

const props = defineProps<{ call: ToolCall }>();
const emit = defineEmits<{ answer: [permission: string, optionId: string] }>();

const ICONS: Partial<Record<ToolCall['action'], typeof Wrench>> = {
  read: FileText, edit: Pencil, delete: Trash2, move: ArrowRightLeft, search: Search, execute: Terminal, think: Bot, fetch: Globe,
};
/** The command, as the user has to see it before they allow it. */
const command = computed(() => (props.call.action === 'execute' ? props.call.command ?? props.call.title : undefined));
const outcome = computed(() => outcomeOf(props.call));
const running = computed(() => props.call.status === 'running' && !asksPermission(props.call));
const changed = computed(() => {
  const changes = props.call.content.filter((part) => part.type === 'diff');
  return changes.length ? linesChanged(changes) : undefined;
});
const hasMore = computed(() => Boolean(command.value || props.call.code || props.call.content.length || props.call.calls.length));

const chosen = ref<boolean>();
// The user sees what they are asked to allow, here or in a subagent's call, and why a call failed.
const open = computed({
  get: () => asksPermission(props.call) || (chosen.value ?? outcome.value === 'Failed'),
  set: (value) => { chosen.value = value; },
});
const [DefineLine, ReuseLine] = createReusableTemplate();
</script>

<template>
  <DefineLine>
    <TraceLine :status="outcome === 'Failed' ? 'error' : running ? 'running' : undefined">
      <TraceIcon><Spinner v-if="running" /><component :is="ICONS[call.action] ?? Wrench" v-else /></TraceIcon>
      <TraceTitle>{{ callText(call) }}</TraceTitle>
      <TraceDescription v-if="outcome">{{ outcome }}</TraceDescription>
      <TraceDescription v-else-if="changed"><span aria-hidden="true">+{{ changed.added }} −{{ changed.removed }}</span><span class="sr-only">{{ countText(changed.added, 'line') }} added, {{ changed.removed }} removed</span></TraceDescription>
    </TraceLine>
  </DefineLine>
  <div class="flex min-w-0 flex-col gap-3" :class="call.permission?.open && 'rounded-lg border border-strong p-3'">
    <p v-if="call.permission?.open" class="text-label">Claude Code asks for permission</p>
    <ReuseLine v-if="!hasMore" />
    <TraceCollapsible v-else v-model:open="open">
      <TraceCollapsibleTrigger><ReuseLine /></TraceCollapsibleTrigger>
      <TraceCollapsibleContent class="flex flex-col gap-2">
        <!-- All of it in sight, since the user may have to allow it. -->
        <CodeText v-if="command" :code="command" language="bash" wrap />
        <CodeText v-if="call.code" :code="call.code" language="javascript" wrap />
        <template v-for="(part, at) in call.content" :key="at">
          <FileDiff v-if="part.type === 'diff'" :diff="part" />
          <MarkdownText v-else-if="part.type === 'content' && part.content.type === 'text'" :text="part.content.text" />
        </template>
        <Trace v-if="call.calls.length">
          <ToolCallRow v-for="inner in call.calls" :key="inner.id" :call="inner" @answer="(permission, optionId) => emit('answer', permission, optionId)" />
        </Trace>
      </TraceCollapsibleContent>
    </TraceCollapsible>
    <div v-if="call.permission?.open" class="flex flex-wrap gap-2">
      <Button v-for="option in call.permission.options" :key="option.optionId" variant="outline" @click="emit('answer', call.permission.id, option.optionId)">
        {{ option.name }}
      </Button>
    </div>
  </div>
</template>
