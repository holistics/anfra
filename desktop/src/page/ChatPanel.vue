<script setup lang="ts">
// The chat with the agent. The main process keeps what happened in it, and tells what happens next.
import { ArrowUp, Square } from '@lucide/vue';
import {
  computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, useTemplateRef, watch,
} from 'vue';
import { Button } from '@/components/ui/button';
import type { ChatEvent, OpenChat } from '../bridge';
import {
  MessageScroller, MessageScrollerButton, MessageScrollerContent, MessageScrollerItem, MessageScrollerProvider, MessageScrollerViewport,
} from './components/ui/message-scroller';
import MarkdownText from './MarkdownText.vue';
import PlanProgress from './PlanProgress.vue';
import QuestionCard from './QuestionCard.vue';
import ThinkingRow from './ThinkingRow.vue';
import ToolCallGroup from './ToolCallGroup.vue';
import { addEvent, asksUser, emptyTranscript, rowsOf } from './transcript';
import WorkingLine from './WorkingLine.vue';

const props = defineProps<{
  chat: OpenChat;
  /** The name of its Data App. */
  label?: string;
  /** The messages not sent yet, by their Data App's path, or their chat's id without one, for when the user comes back. */
  drafts: Map<string, string>;
}>();
/** The agent began to wait for the user. */
const emit = defineEmits<{ asking: [now: boolean] }>();
const { request, on } = window.anfraDesktop;

const transcript = reactive(emptyTranscript());
// Events can arrive before the answer with those that came earlier, so each waits for its turn.
const waiting = new Map<number, ChatEvent>();
let next = 0;
function receive (at: number, event: ChatEvent) {
  if (at < next) return;
  waiting.set(at, event);
  for (let due = waiting.get(next); due; due = waiting.get(next)) {
    waiting.delete(next);
    next += 1;
    addEvent(transcript, due);
  }
}
const stopFollowing = on('chat.event', ({ chat, at, event }) => { if (chat === props.chat.id) receive(at, event); });
onMounted(async () => {
  for (const [at, event] of (await request('chat.events', { chat: props.chat.id })).entries()) receive(at, event);
});
onBeforeUnmount(stopFollowing);

const rows = computed(() => rowsOf(transcript.entries));
/** The row the agent may still add to. */
const ongoing = computed(() => (transcript.working ? rows.value.at(-1) : undefined));
/** Whether that row moves by itself, as the agent writes, thinks or uses a tool. */
const ongoingMoves = computed(() => {
  const entry = ongoing.value?.entry;
  if (entry?.kind === 'calls') return entry.calls.length > 1 || entry.calls[0].status === 'running';
  return entry?.kind === 'agent' || entry?.kind === 'thinking';
});

const asking = computed(() => asksUser(transcript));
watch(asking, (now) => emit('asking', now));

const input = useTemplateRef('input');
const focus = () => input.value?.focus();
defineExpose({ focus });
onMounted(async () => {
  if (props.chat.path) return;
  await nextTick(); // a chat that was hidden shows only now
  focus(); // all there is to do in a new chat
});

const draftKey = () => props.chat.path ?? props.chat.id;
const draft = ref(props.drafts.get(draftKey()) ?? '');
onBeforeUnmount(() => { props.drafts.set(draftKey(), draft.value); });
function send () {
  const text = draft.value.trim();
  if (!text || transcript.working) return;
  draft.value = '';
  void request('chat.send', { chat: props.chat.id, text });
}
function onEnter (event: KeyboardEvent) {
  if (event.shiftKey || event.isComposing) return;
  event.preventDefault();
  send();
}
const answerPermission = (id: string, optionId: string) => request('chat.answerPermission', { chat: props.chat.id, id, optionId });
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col">
    <p v-if="!transcript.entries.length" class="m-auto max-w-64 p-4 text-center text-placeholder">{{ chat.path ? `Ask Claude Code to change ${label ?? 'this Data App'}, or ask about its data` : 'Describe the Data App you want. It opens here once Claude Code creates it.' }}</p>
    <MessageScrollerProvider v-else auto-scroll>
      <MessageScroller class="flex-1">
        <MessageScrollerViewport>
          <MessageScrollerContent class="mx-auto w-full max-w-3xl gap-3 p-4">
            <MessageScrollerItem v-for="{ at, entry } in rows" :key="`${at} ${entry.kind}`" :message-id="String(at)" :scroll-anchor="entry.kind === 'user'">
              <p v-if="entry.kind === 'user'" class="ml-auto w-fit max-w-[85%] rounded-lg bg-secondary-default px-3 py-2 break-words whitespace-pre-wrap">{{ entry.text }}</p>
              <MarkdownText v-else-if="entry.kind === 'agent'" :text="entry.text" :streaming="at === ongoing?.at" />
              <ThinkingRow v-else-if="entry.kind === 'thinking'" :text="entry.text" :ongoing="at === ongoing?.at" />
              <ToolCallGroup v-else-if="entry.kind === 'calls'" :calls="entry.calls" :ongoing="at === ongoing?.at" @answer="answerPermission" />
              <QuestionCard v-else-if="entry.kind === 'questions'" :asked="entry" @answer="request('chat.answerQuestions', { chat: chat.id, id: entry.id, answers: $event })" />
              <p v-else-if="entry.kind === 'note'" class="text-caption text-weak">{{ entry.text }}</p>
              <div v-else class="flex flex-col gap-2" role="alert">
                <p class="break-words text-danger-default">{{ entry.text }}</p>
                <pre v-if="entry.log" tabindex="0" class="max-h-40 overflow-y-auto rounded-lg bg-secondary-default p-3 font-mono text-caption break-all whitespace-pre-wrap" aria-label="The end of the agent's log">{{ entry.log.trim() }}</pre>
              </div>
            </MessageScrollerItem>
            <p v-if="asking" class="text-weak" role="status">Waiting for your answer</p>
            <WorkingLine v-else-if="transcript.working" :since="transcript.workingSince" :still="ongoingMoves" />
          </MessageScrollerContent>
        </MessageScrollerViewport>
        <MessageScrollerButton />
      </MessageScroller>
    </MessageScrollerProvider>
    <PlanProgress v-if="transcript.plan.length" :plan="transcript.plan" class="shrink-0 border-t border-default px-4 py-2" />
    <div class="mx-auto w-full max-w-3xl p-3 pt-0">
      <div class="flex flex-col rounded-lg border border-field bg-background outline-focus has-[textarea:focus-visible]:outline-2 has-[textarea:focus-visible]:-outline-offset-2">
        <textarea
          ref="input"
          v-model="draft"
          rows="2"
          data-slot="chat-input"
          class="field-sizing-content max-h-48 resize-none px-3 pt-2 placeholder:text-placeholder"
          placeholder="Message Claude Code"
          aria-label="Message"
          @keydown.enter="onEnter"
        />
        <div class="flex items-center justify-end gap-2 p-2">
          <span v-if="transcript.model" class="min-w-0 truncate text-caption text-weak" title="The model Claude Code uses"><span class="sr-only">Model: </span>{{ transcript.model }}</span>
          <Button v-if="transcript.working" variant="outline" size="icon" aria-label="Stop" title="Stop" @click="request('chat.stop', { chat: chat.id })"><Square /></Button>
          <Button v-else size="icon" aria-label="Send" title="Send" :disabled="!draft.trim()" @click="send"><ArrowUp /></Button>
        </div>
      </div>
    </div>
  </div>
</template>
