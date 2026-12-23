<script setup lang="ts">
// The open Data Apps and chats as tabs. The arrow keys move between them and Delete closes one, as in any tab
// list; the app's menu has the shortcuts that work from inside a Data App too.
import { Plus, X } from '@lucide/vue';
import { nextTick, useTemplateRef, watch } from 'vue';
import { Button } from '@/components/ui/button';
import type { OpenTabs } from '../bridge';

const props = defineProps<OpenTabs>();
const emit = defineEmits<{ show: [id: string], close: [id: string], new: [] }>();

const list = useTemplateRef('list');
const activeElement = () => list.value?.querySelector<HTMLElement>('[aria-selected="true"]');

function onKeydown (event: KeyboardEvent): void {
  const at = props.tabs.findIndex((tab) => tab.id === props.activeTab);
  const last = props.tabs.length - 1;
  const to = {
    ArrowLeft: at ? at - 1 : last, ArrowRight: at < last ? at + 1 : 0, Home: 0, End: last,
  }[event.key];
  if (to !== undefined) emit('show', props.tabs[to].id);
  else if (event.key === 'Delete' && props.activeTab) emit('close', props.activeTab);
  else return;
  event.preventDefault();
}

watch(() => props.activeTab, async () => {
  const hadFocus = list.value?.contains(document.activeElement);
  await nextTick();
  activeElement()?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  if (hadFocus) activeElement()?.focus();
}, { immediate: true });
</script>

<template>
  <div class="flex h-12 shrink-0 items-center gap-1">
    <div v-if="tabs.length" ref="list" class="flex min-w-0 items-center gap-1 overflow-x-auto [scrollbar-width:none]" role="tablist" aria-label="Open Data Apps" @keydown="onKeydown">
      <div
        v-for="tab in tabs"
        :key="tab.id"
        role="presentation"
        class="group relative flex h-8 max-w-52 min-w-28 items-center rounded-md hover:bg-hover"
        :class="tab.id === activeTab && 'bg-active hover:bg-active'"
        @auxclick="$event.button === 1 && emit('close', tab.id)"
      >
        <button
          type="button"
          role="tab"
          :aria-selected="tab.id === activeTab"
          :tabindex="tab.id === activeTab ? 0 : -1"
          :title="tab.path"
          class="h-full min-w-0 flex-1 truncate rounded-md pr-8 pl-3 text-left"
          :class="tab.id === activeTab ? 'font-medium text-default' : 'text-weak'"
          @click="emit('show', tab.id)"
        >
          {{ tab.label }}
        </button>
        <button
          type="button"
          tabindex="-1"
          :aria-label="`Close ${tab.label}`"
          class="absolute right-1.5 grid size-5 place-items-center rounded-sm icon-weak opacity-0 group-hover:opacity-100 hover:bg-hover"
          :class="tab.id === activeTab && 'opacity-100'"
          @click="emit('close', tab.id)"
        >
          <X class="size-3.5" />
        </button>
      </div>
    </div>
    <Button variant="ghost" size="icon-sm" class="shrink-0" aria-label="New Data App" title="New Data App" @click="emit('new')"><Plus /></Button>
  </div>
</template>
