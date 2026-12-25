<script setup lang="ts">
// The chat's title, and the ways to another chat. As high as the header of the Data App beside it.
import { SquarePen } from '@lucide/vue';
import { Button } from '@/components/ui/button';
import type { OpenChat } from '../bridge';
import ChatsMenu from './ChatsMenu.vue';

defineProps<{ chat: OpenChat }>();
const emit = defineEmits<{ new: [] }>();
</script>

<template>
  <header class="flex h-12 shrink-0 items-center gap-2 border-b border-default pr-2 pl-3">
    <h2 class="min-w-0 flex-1 truncate text-label" :title="chat.title">{{ chat.title ?? 'New chat' }}</h2>
    <div class="flex shrink-0 items-center gap-1">
      <ChatsMenu :chat="chat" @new="emit('new')" />
      <Button variant="ghost" size="icon" aria-label="New chat" title="New chat" @click="emit('new')"><SquarePen /></Button>
    </div>
  </header>
</template>
