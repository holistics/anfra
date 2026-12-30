<script setup lang="ts">
import { computed, ref } from 'vue';
import { ArrowUpRightIcon, XIcon } from '@lucide/vue';
import { Button } from '@/components/ui/button';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { versionLabel, type Card } from '@/lib/releaseNotes';

const props = defineProps<{ card: Card }>();
const emit = defineEmits<{ open: [], dismiss: [] }>();

const root = ref<HTMLElement>();
defineExpose({ contains: (el: Element | null): boolean => !!el && !!root.value?.contains(el) });

const title = computed(() => (props.card.kind === 'update' ? 'Update available' : `Updated to ${versionLabel(props.card.version)}`));
</script>

<template>
  <section
    ref="root"
    class="relative flex flex-col rounded-xl bg-card-default p-3 shadow-e1 ring-1 ring-border"
    :aria-label="title"
    data-testid="release-card"
    :data-kind="card.kind"
  >
    <!-- pr-7 keeps the title clear of the ×. -->
    <div class="flex min-w-0 flex-col pr-7">
      <p class="truncate text-heading text-default">{{ title }}</p>
      <p v-if="card.kind === 'update'" class="truncate pt-0.5 font-mono text-caption text-weak" data-testid="release-card-versions">
        {{ versionLabel(card.from) }} → {{ versionLabel(card.to) }}
      </p>
    </div>
    <Tooltip ignore-non-keyboard-focus>
      <TooltipTrigger as-child>
        <!-- top-2.5 centres it on the title's line; the inset brings its hit area to 40px. -->
        <Button
          variant="ghost"
          size="icon-xs"
          class="absolute top-2.5 right-2 before:absolute before:-inset-2"
          aria-label="Dismiss"
          data-testid="release-card-dismiss"
          @click="emit('dismiss')"
        >
          <XIcon />
        </Button>
      </TooltipTrigger>
      <TooltipContent side="top">Dismiss</TooltipContent>
    </Tooltip>
    <!-- An update's notes show once it's installed: until then, the changelog has them. -->
    <Button
      v-if="card.kind === 'update'"
      variant="secondary"
      as="a"
      :href="card.changelogUrl"
      target="_blank"
      rel="noreferrer"
      class="mt-3 w-full"
      data-testid="release-card-changelog"
    >
      Changelog <ArrowUpRightIcon aria-hidden="true" />
    </Button>
    <Button v-else variant="secondary" class="mt-3 w-full" data-testid="release-card-open" @click="emit('open')">
      See what's new
    </Button>
  </section>
</template>
