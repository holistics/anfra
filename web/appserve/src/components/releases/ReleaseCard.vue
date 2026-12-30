<script setup lang="ts">
import { computed, ref } from 'vue';
import { ArrowUpRightIcon, XIcon } from '@lucide/vue';
import { Button } from '@/components/ui/button';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { versionLabel, type Card } from '@/lib/releaseNotes';
import { isBusy, type UpdateCopy, type UpdateState } from '@/lib/update';
import UpdateButton from './UpdateButton.vue';

const props = defineProps<{
  card: Card;
  /** The update's run, when this page can run it: the card then offers it. */
  update?: UpdateState;
  /** In the sidebar's peek: menus are drawn inside its panel. */
  inPeek?: boolean;
}>();
const emit = defineEmits<{ open: [], dismiss: [], update: [], copy: [what: UpdateCopy] }>();

const root = ref<HTMLElement>();
defineExpose({ contains: (el: Element | null): boolean => !!el && !!root.value?.contains(el) });

const title = computed(() => (props.card.kind === 'update' ? 'Update available' : `Updated to ${versionLabel(props.card.version)}`));
const busy = computed(() => !!props.update && isBusy(props.update.phase));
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
      <p class="grid grid-cols-[minmax(0,1fr)]">
        <Transition name="swap">
          <span :key="title" class="truncate text-heading text-default [grid-area:1/1]">{{ title }}</span>
        </Transition>
      </p>
      <Transition name="fold">
        <div v-if="card.kind === 'update'" class="fold">
          <div class="fold-body">
            <p class="truncate pt-0.5 font-mono text-caption text-weak" data-testid="release-card-versions">
              {{ versionLabel(card.from) }} → {{ versionLabel(card.to) }}
            </p>
          </div>
        </div>
      </Transition>
    </div>
    <!-- A tooltip renders no element of its own, so the × transitions in one. -->
    <Transition name="pop">
      <div v-if="!busy" class="absolute top-2.5 right-2 flex">
        <Tooltip ignore-non-keyboard-focus>
          <TooltipTrigger as-child>
            <!-- top-2.5 centres it on the title's line; the inset brings its hit area to 40px. -->
            <Button
              variant="ghost"
              size="icon-xs"
              class="relative before:absolute before:-inset-2"
              aria-label="Dismiss"
              data-testid="release-card-dismiss"
              @click="emit('dismiss')"
            >
              <XIcon />
            </Button>
          </TooltipTrigger>
          <TooltipContent side="top">Dismiss</TooltipContent>
        </Tooltip>
      </div>
    </Transition>
    <!-- The 8px under Update folds with it, so the 12px above the buttons holds whichever is first. -->
    <div class="mt-3 flex flex-col">
      <Transition name="fold">
        <div v-if="card.kind === 'update' && update" class="fold">
          <div class="fold-body">
            <div class="flex pb-2">
              <UpdateButton
                class="w-full"
                :state="update"
                :version="card.to"
                :in-peek="inPeek"
                @update="emit('update')"
                @copy="emit('copy', $event)"
              />
            </div>
          </div>
        </div>
      </Transition>
      <!-- An update's notes show once it's installed: until then, the changelog has them. -->
      <div class="grid grid-cols-[minmax(0,1fr)]">
        <Transition name="swap">
          <Button
            v-if="card.kind === 'update'"
            variant="secondary"
            as="a"
            :href="card.changelogUrl"
            target="_blank"
            rel="noreferrer"
            class="w-full [grid-area:1/1]"
            data-testid="release-card-changelog"
          >
            Changelog <ArrowUpRightIcon aria-hidden="true" />
          </Button>
          <Button v-else variant="secondary" class="w-full [grid-area:1/1]" data-testid="release-card-open" @click="emit('open')">
            See what's new
          </Button>
        </Transition>
      </div>
    </div>
  </section>
</template>

<style scoped>
/* A grid row going to 0fr takes what it holds to no height, so the card closes up rather than
   jumping. Clipped only while it moves, so a focus ring shows at rest; the body takes no padding,
   which would be a floor the row couldn't fold under. */
.fold {
  display: grid;
  grid-template-rows: 1fr;
  min-width: 0;
}
.fold-body {
  min-height: 0;
}
.fold-enter-active > .fold-body,
.fold-leave-active > .fold-body {
  overflow: hidden;
}
.fold-enter-active {
  transition: grid-template-rows 320ms var(--anfra-ease-out);
}
/* The height waits for what leaves to fade, so the card closes over space already empty. */
.fold-leave-active {
  transition: grid-template-rows 320ms var(--anfra-ease-out) 60ms;
}
.fold-enter-from,
.fold-leave-to {
  grid-template-rows: 0fr;
}
.fold-leave-active > .fold-body {
  transition: opacity 120ms var(--anfra-ease-out), filter 120ms var(--anfra-ease-out);
}
.fold-enter-active > .fold-body {
  transition: opacity 200ms var(--anfra-ease-out) 120ms, filter 200ms var(--anfra-ease-out) 120ms;
}
.fold-enter-from > .fold-body,
.fold-leave-to > .fold-body {
  opacity: 0;
  filter: blur(4px);
}

/* Downward, with the card: when its top edge drops as it closes up, the title drops with it. */
.swap-enter-active {
  transition: opacity 260ms var(--anfra-ease-out), translate 260ms var(--anfra-ease-out), filter 260ms var(--anfra-ease-out);
}
.swap-leave-active {
  transition: opacity var(--anfra-t-hover) var(--anfra-ease-out), translate var(--anfra-t-hover) var(--anfra-ease-out), filter var(--anfra-t-hover) var(--anfra-ease-out);
}
.swap-enter-from { opacity: 0; translate: 0 -6px; filter: blur(4px); }
.swap-leave-to { opacity: 0; translate: 0 6px; filter: blur(4px); }

/* The × is an icon coming and going, so it scales rather than moving like a line of text. */
.pop-enter-active {
  transition: opacity 200ms var(--anfra-ease-out), scale 200ms var(--anfra-ease-out);
}
.pop-leave-active {
  transition: opacity 120ms var(--anfra-ease-out), scale 120ms var(--anfra-ease-out);
}
.pop-enter-from,
.pop-leave-to { opacity: 0; scale: 0.8; }

</style>
