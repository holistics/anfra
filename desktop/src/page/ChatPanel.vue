<script setup lang="ts">
// A tab's chat with the agent. The main process keeps what happened in it, and tells what happens next.
import { ArrowUp, LoaderCircle, Square } from '@lucide/vue';
import {
  computed, onBeforeUnmount, onMounted, reactive, ref, useTemplateRef,
} from 'vue';
import { Button } from '@/components/ui/button';
import type { ChatEvent, Tab, UnclaimedDataApp } from '../bridge';
import {
  MessageScroller, MessageScrollerButton, MessageScrollerContent, MessageScrollerItem, MessageScrollerProvider, MessageScrollerViewport,
} from './components/ui/message-scroller';
import MarkdownText from './MarkdownText.vue';
import PlanProgress from './PlanProgress.vue';
import QuestionCard from './QuestionCard.vue';
import ThinkingRow from './ThinkingRow.vue';
import ToolCallRow from './ToolCallRow.vue';
import { addEvent, asksPermission, emptyTranscript } from './transcript';

const props = defineProps<{ tab: Tab, unclaimed?: UnclaimedDataApp }>();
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
const stopFollowing = on('chat.event', ({ tab, at, event }) => { if (tab === props.tab.id) receive(at, event); });
onMounted(async () => {
  for (const [at, event] of (await request('chat.events', { tab: props.tab.id })).entries()) receive(at, event);
});
onBeforeUnmount(stopFollowing);

/** Whether the agent waits for the user, who then has something to answer in the chat. */
const asking = computed(() => transcript.entries.some((entry) => (entry.kind === 'questions' ? entry.open : entry.kind === 'tool' && asksPermission(entry))));

const input = useTemplateRef('input');
onMounted(() => { if (!props.tab.path) input.value?.focus(); }); // all there is to do in a new tab

const draft = ref('');
function send () {
  const text = draft.value.trim();
  if (!text || transcript.working) return;
  draft.value = '';
  void request('chat.send', { tab: props.tab.id, text });
}
function onEnter (event: KeyboardEvent) {
  if (event.shiftKey || event.isComposing) return;
  event.preventDefault();
  send();
}
const answerUnclaimed = (path: string, made: boolean) => request('chat.answerUnclaimed', { tab: props.tab.id, path, made });
const answerPermission = (id: string, optionId: string) => request('chat.answerPermission', { tab: props.tab.id, id, optionId });
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col">
    <p v-if="!transcript.entries.length" class="m-auto max-w-64 p-4 text-center text-placeholder">{{ tab.path ? `Ask Claude Code to change ${tab.label}, or ask about its data` : 'Describe the Data App you want. It opens here once Claude Code creates it.' }}</p>
    <MessageScrollerProvider v-else auto-scroll>
      <MessageScroller class="flex-1">
        <MessageScrollerViewport>
          <MessageScrollerContent class="mx-auto w-full max-w-3xl gap-3 p-4">
            <MessageScrollerItem v-for="(entry, at) in transcript.entries" :key="`${at} ${entry.kind}`" :message-id="String(at)" :scroll-anchor="entry.kind === 'user'">
              <p v-if="entry.kind === 'user'" class="ml-auto w-fit max-w-[85%] rounded-lg bg-secondary-default px-3 py-2 break-words whitespace-pre-wrap">{{ entry.text }}</p>
              <MarkdownText v-else-if="entry.kind === 'agent'" :text="entry.text" :streaming="transcript.working && at === transcript.entries.length - 1" />
              <ThinkingRow v-else-if="entry.kind === 'thinking'" :text="entry.text" :ongoing="transcript.working && at === transcript.entries.length - 1" />
              <ToolCallRow v-else-if="entry.kind === 'tool'" :call="entry" @answer="answerPermission" />
              <QuestionCard v-else-if="entry.kind === 'questions'" :asked="entry" @answer="request('chat.answerQuestions', { tab: tab.id, id: entry.id, answers: $event })" />
              <p v-else-if="entry.kind === 'note'" class="text-caption text-weak">{{ entry.text }}</p>
              <div v-else class="flex flex-col gap-2" role="alert">
                <p class="break-words text-danger-default">{{ entry.text }}</p>
                <pre v-if="entry.log" tabindex="0" class="max-h-40 overflow-y-auto rounded-lg bg-secondary-default p-3 font-mono text-caption break-all whitespace-pre-wrap" aria-label="The end of the agent's log">{{ entry.log.trim() }}</pre>
              </div>
            </MessageScrollerItem>
            <p v-if="transcript.working" class="flex items-center gap-2 text-caption text-weak" role="status">
              <template v-if="asking">Waiting for your answer</template>
              <template v-else><LoaderCircle class="size-4 animate-spin" aria-hidden="true" />Working…</template>
            </p>
          </MessageScrollerContent>
        </MessageScrollerViewport>
        <MessageScrollerButton />
      </MessageScroller>
    </MessageScrollerProvider>
    <PlanProgress v-if="transcript.plan.length" :plan="transcript.plan" class="shrink-0 border-t border-default px-4 py-2" />
    <div class="mx-auto w-full max-w-3xl p-3 pt-0">
      <div v-if="unclaimed" class="mb-3 flex flex-col gap-3 rounded-lg border border-strong p-3" role="group" aria-label="New Data App">
        <p class="break-words">Did this chat create <span class="font-medium" :title="unclaimed.path">{{ unclaimed.label }}</span>? It appeared while several chats were working.</p>
        <div class="flex gap-2">
          <Button @click="answerUnclaimed(unclaimed.path, true)">Yes, show it here</Button>
          <Button variant="outline" @click="answerUnclaimed(unclaimed.path, false)">No</Button>
        </div>
      </div>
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
        <div class="flex justify-end p-2">
          <Button v-if="transcript.working" variant="outline" size="icon" aria-label="Stop" title="Stop" @click="request('chat.stop', { tab: tab.id })"><Square /></Button>
          <Button v-else size="icon" aria-label="Send" title="Send" :disabled="!draft.trim()" @click="send"><ArrowUp /></Button>
        </div>
      </div>
    </div>
  </div>
</template>
