<script setup lang="ts">
import type { HTMLAttributes } from 'vue';
import { CircleCheckIcon, OctagonXIcon, XIcon } from '@lucide/vue';
import { Button } from '@/components/ui/button';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { cn } from '@/lib/utils';
import type { ToastMessage } from './toast';

const props = defineProps<ToastMessage & { class?: HTMLAttributes['class'] }>();
const emit = defineEmits<{ closeToast: [] }>();
</script>

<template>
  <div
    data-slot="toast"
    :data-type="type"
    :role="type === 'error' ? 'alert' : 'status'"
    :class="cn('flex w-full items-start gap-2.5 rounded-xl bg-popover py-3 pr-2 pl-3 text-popover-foreground shadow-e2', props.class)"
  >
    <!-- mt-0.5 centres the 16px icon on the title's 20px line. -->
    <CircleCheckIcon v-if="type === 'success'" class="mt-0.5 size-4 shrink-0 icon-success-default" aria-hidden="true" />
    <OctagonXIcon v-else-if="type === 'error'" class="mt-0.5 size-4 shrink-0 icon-danger-default" aria-hidden="true" />
    <div class="flex min-w-0 flex-1 flex-col gap-0.5">
      <p data-slot="toast-title" class="text-label text-default">{{ title }}</p>
      <p v-if="description" data-slot="toast-description" class="text-caption text-weak">{{ description }}</p>
      <!-- -ml-2.5 takes back the button's own padding, so its label starts on the text's edge. -->
      <Button
        v-if="action"
        variant="ghost"
        size="sm"
        class="mt-1.5 -ml-2.5 self-start"
        data-slot="toast-action"
        @click="action.onClick"
      >
        {{ action.label }}
      </Button>
    </div>
    <Tooltip ignore-non-keyboard-focus>
      <TooltipTrigger as-child>
        <Button
          variant="ghost"
          size="icon-xs"
          class="-mt-0.5"
          aria-label="Dismiss"
          data-slot="toast-dismiss"
          @click="emit('closeToast')"
        >
          <XIcon />
        </Button>
      </TooltipTrigger>
      <TooltipContent side="top">Dismiss</TooltipContent>
    </Tooltip>
  </div>
</template>
