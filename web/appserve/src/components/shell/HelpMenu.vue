<script setup lang="ts">
import {
  BookOpenIcon, CircleHelpIcon, MapIcon, MessagesSquareIcon, ScrollTextIcon,
} from '@lucide/vue';
import { ref } from 'vue';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';

withDefaults(defineProps<{
  unread?: boolean;
  /** In the sidebar's peek: the menu is drawn inside its panel. */
  inPeek?: boolean;
}>(), { unread: false });
const open = defineModel<boolean>('open', { default: false });
const emit = defineEmits<{ whatsNew: [] }>();

const trigger = ref<InstanceType<typeof Button>>();
defineExpose({ focus: (): void => (trigger.value?.$el as HTMLElement | undefined)?.focus() });

// The notes take the focus as they open: the menu mustn't hand it back to its button first.
let openingNotes = false;
function onWhatsNew (): void {
  openingNotes = true;
  emit('whatsNew');
}
function onCloseAutoFocus (event: Event): void {
  if (openingNotes) event.preventDefault();
  openingNotes = false;
}

const NAME = "Help and what's new";
const LINKS = [
  { label: 'Documentation', href: 'https://anfra.ai/docs', icon: BookOpenIcon },
  { label: 'Roadmap', href: 'https://anfra.ai/roadmap/', icon: MapIcon },
  { label: 'Community forum', href: 'https://forum.anfra.ai/', icon: MessagesSquareIcon },
];
</script>

<template>
  <Tooltip ignore-non-keyboard-focus>
    <DropdownMenu v-model:open="open" :modal="!inPeek">
      <DropdownMenuTrigger as-child>
        <TooltipTrigger as-child>
          <Button ref="trigger" variant="ghost" size="icon" :aria-label="NAME" data-help-menu data-testid="help-menu">
            <CircleHelpIcon />
          </Button>
        </TooltipTrigger>
      </DropdownMenuTrigger>
      <!-- Aligned to the button's start, so the menu reaches over the page rather than back over the sidebar. -->
      <DropdownMenuContent
        side="top"
        align="start"
        :side-offset="6"
        :portal="!inPeek"
        class="w-64 origin-(--reka-dropdown-menu-content-transform-origin) ease-anfra-out data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-97 data-[state=open]:duration-160 motion-reduce:data-[state=open]:zoom-in-100"
        data-testid="help-options"
        @close-auto-focus="onCloseAutoFocus"
      >
        <DropdownMenuItem v-for="link in LINKS" :key="link.label" as-child>
          <a :href="link.href" target="_blank" rel="noreferrer">
            <component :is="link.icon" class="icon-weak" />
            <span class="min-w-0 flex-1 truncate">{{ link.label }}</span>
          </a>
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem data-testid="whats-new" @select="onWhatsNew">
          <ScrollTextIcon class="icon-weak" />
          <span class="min-w-0 flex-1 truncate">What's new</span>
          <template v-if="unread">
            <span class="size-1.5 shrink-0 rounded-pill bg-(--anfra-color-icon-highlight-default)" aria-hidden="true" data-testid="unread-dot" />
            <span class="sr-only">, unread</span>
          </template>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
    <TooltipContent side="top">{{ NAME }}</TooltipContent>
  </Tooltip>
</template>
