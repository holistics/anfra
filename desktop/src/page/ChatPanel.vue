<script setup lang="ts">
// The chat with the agent. The main process keeps it, and this draws it as plain text for now.
import {
  computed, nextTick, onBeforeUnmount, onMounted, shallowReactive, ref, useTemplateRef, watch,
} from 'vue';
import { Button } from '@/components/ui/button';
import type { ChatEvent, OpenChat } from '../bridge';
import { chatEntries, isWorking } from './chatEntries';

const props = defineProps<{
  chat: OpenChat;
  /** The name of its Data App. */
  label?: string;
}>();
const { request, on } = window.anfraDesktop;

// By their place in the chat: a new one can arrive before the answer with those before it, which may
// have it too.
const received = shallowReactive<ChatEvent[]>([]);
const stop = on('chat.event', ({ chat, at, event }) => { if (chat === props.chat.id) received[at] = event; });
onMounted(async () => {
  for (const [at, event] of (await request('chat.events', { chat: props.chat.id })).entries()) received[at] = event;
});
onBeforeUnmount(stop);

const events = computed(() => received.filter(Boolean));
const entries = computed(() => chatEntries(events.value));
const working = computed(() => isWorking(events.value));

const draft = ref('');
function send () {
  const text = draft.value.trim();
  if (!text || working.value) return;
  draft.value = '';
  void request('chat.send', { chat: props.chat.id, text });
}
function onEnter (event: KeyboardEvent) {
  if (event.shiftKey || event.isComposing) return;
  event.preventDefault();
  send();
}

// Follows the chat's end, unless the user scrolled up to read.
const list = useTemplateRef('list');
watch(entries, async () => {
  const box = list.value;
  if (!box || box.scrollHeight - box.scrollTop - box.clientHeight > 40) return;
  await nextTick();
  box.scrollTop = box.scrollHeight;
});
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col">
    <div ref="list" class="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto p-4 *:shrink-0" role="log" aria-label="Messages">
      <p v-if="!entries.length" class="m-auto max-w-64 text-center text-placeholder">Ask Claude Code to change {{ label ?? 'this Data App' }}, or ask about its data</p>
      <template v-for="(entry, at) in entries" :key="at">
        <p v-if="entry.kind === 'user'" class="ml-8 self-end rounded-lg bg-secondary-default px-3 py-2 break-words whitespace-pre-wrap">{{ entry.text }}</p>
        <p v-else-if="entry.kind === 'agent'" class="break-words whitespace-pre-wrap">{{ entry.text }}</p>
        <p v-else-if="entry.kind === 'tool'" class="truncate font-mono text-caption" :class="entry.failed ? 'text-danger-default' : 'text-weak'" :title="entry.title">{{ entry.title }}{{ entry.failed ? ' (failed)' : '' }}</p>
        <div v-else-if="entry.kind === 'permission'" class="flex flex-col gap-2 rounded-lg border border-default p-3">
          <p class="text-label">Claude Code asks for permission</p>
          <p class="max-h-40 overflow-y-auto font-mono text-caption break-all whitespace-pre-wrap">{{ entry.title }}</p>
          <div v-if="entry.open" class="flex flex-wrap gap-2">
            <Button
              v-for="option in entry.options"
              :key="option.optionId"
              size="sm"
              variant="outline"
              @click="request('chat.answer', { chat: chat.id, id: entry.id, optionId: option.optionId })"
            >
              {{ option.name }}
            </Button>
          </div>
          <p v-else class="text-caption text-weak">{{ entry.answer ?? 'Not answered' }}</p>
        </div>
        <p v-else-if="entry.kind === 'note'" class="text-caption text-weak">{{ entry.text }}</p>
        <div v-else class="flex flex-col gap-2" role="alert">
          <p class="text-danger-default">{{ entry.text }}</p>
          <pre v-if="entry.log" tabindex="0" class="max-h-40 overflow-y-auto rounded-lg bg-secondary-default p-3 font-mono text-caption break-all whitespace-pre-wrap" aria-label="The end of the agent's log">{{ entry.log.trim() }}</pre>
        </div>
      </template>
      <p v-if="working" class="text-caption text-weak" role="status">Working…</p>
    </div>
    <div class="flex flex-col gap-2 border-t border-default p-3">
      <textarea
        v-model="draft"
        rows="3"
        class="resize-none rounded-lg border border-strong bg-background px-2.5 py-1.5 placeholder:text-placeholder"
        placeholder="Message Claude Code"
        aria-label="Message"
        @keydown.enter="onEnter"
      />
      <Button v-if="working" class="self-end" variant="outline" @click="request('chat.stop', { chat: chat.id })">Stop</Button>
      <Button v-else class="self-end" :disabled="!draft.trim()" @click="send">Send</Button>
    </div>
  </div>
</template>
