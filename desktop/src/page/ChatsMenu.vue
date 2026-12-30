<script setup lang="ts">
// The chats of the Data App that shows, to go on with one. The Data App's web view covers whatever reaches past the
// chat, so the menu fits in the narrowest one.
import { History, SquarePen } from '@lucide/vue';
import { useEventListener } from '@vueuse/core';
import { ref } from 'vue';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import type { ListedChat, OpenChat } from '../bridge';
import { formatWhen } from './formatWhen';

defineProps<{ chat: OpenChat }>();
const emit = defineEmits<{ new: [] }>();
const { request } = window.anfraDesktop;

const open = ref(false);
const chats = ref<ListedChat[]>([]);
const now = ref(new Date());
async function setOpen (next: boolean) {
  if (next) {
    chats.value = await request('chat.list');
    now.value = new Date();
  }
  open.value = next;
}
// A click in the Data App only takes the focus: this page never gets the click that would close the menu.
useEventListener(window, 'blur', () => { open.value = false; });
</script>

<template>
  <DropdownMenu :open="open" @update:open="setOpen">
    <DropdownMenuTrigger as-child>
      <Button variant="ghost" size="icon" aria-label="Chats" title="Chats"><History /></Button>
    </DropdownMenuTrigger>
    <!-- Its end lines up with that of the button after this one. -->
    <DropdownMenuContent align="end" :align-offset="-36" :side-offset="4" class="w-72">
      <DropdownMenuItem @select="emit('new')"><SquarePen class="icon-weak" />New chat</DropdownMenuItem>
      <DropdownMenuItem
        v-for="listed in chats"
        :key="listed.id"
        :class="listed.id === chat.id && 'bg-active font-medium'"
        :aria-current="listed.id === chat.id || undefined"
        @select="request('chat.open', { chat: listed.id })"
      >
        <span class="min-w-0 flex-1 truncate">{{ listed.title ?? 'Untitled chat' }}</span>
        <span v-if="listed.at" class="shrink-0 text-caption text-placeholder">{{ formatWhen(new Date(listed.at), now) }}</span>
      </DropdownMenuItem>
    </DropdownMenuContent>
  </DropdownMenu>
</template>
