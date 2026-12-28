<script setup lang="ts">
import type { HTMLAttributes } from 'vue';
import { cn } from '@/lib/utils';
import { onBeforeUnmount, onMounted, useTemplateRef } from 'vue';
import { useMessageScrollerContext } from './useMessageScroller';

const props = defineProps<{
  class?: HTMLAttributes['class'];
  spacerClass?: HTMLAttributes['class'];
}>();

const {
  handleContentChange,
  handleResize,
  setContentElement,
  setSpacerElement,
} = useMessageScrollerContext();

const contentRef = useTemplateRef<HTMLElement>('content');
const spacerRef = useTemplateRef<HTMLElement>('spacer');

let mutationObserver: MutationObserver | null = null;
let resizeObserver: ResizeObserver | null = null;
let resizeFrame = 0;

onMounted(() => {
  const content = contentRef.value;
  if (!content) return;

  setContentElement(content);
  setSpacerElement(spacerRef.value ?? null);
  handleContentChange();

  if (typeof MutationObserver !== 'undefined') {
    mutationObserver = new MutationObserver((changes) => {
      // A new item is first as tall as its placeholder. While the chat is shorter than the viewport, only the
      // item's own size tells when it has its real one.
      for (const { addedNodes } of changes) {
        for (const node of addedNodes) if (node instanceof HTMLElement) resizeObserver?.observe(node);
      }
      handleContentChange();
    });
    mutationObserver.observe(content, { childList: true });
  }

  if (typeof ResizeObserver !== 'undefined') {
    resizeObserver = new ResizeObserver(() => {
      window.cancelAnimationFrame(resizeFrame);
      resizeFrame = window.requestAnimationFrame(handleResize);
    });
    resizeObserver.observe(content);
  }
});

onBeforeUnmount(() => {
  window.cancelAnimationFrame(resizeFrame);
  mutationObserver?.disconnect();
  resizeObserver?.disconnect();
  mutationObserver = null;
  resizeObserver = null;
  setContentElement(null);
  setSpacerElement(null);
});
</script>

<template>
  <div
    ref="content"
    data-slot="message-scroller-content"
    role="log"
    aria-relevant="additions"
    :class="cn('flex h-max min-h-full flex-col gap-8', props.class)"
  >
    <slot />
    <div
      ref="spacer"
      aria-hidden="true"
      data-message-scroller-spacer=""
      hidden
      :class="props.spacerClass"
    />
  </div>
</template>
