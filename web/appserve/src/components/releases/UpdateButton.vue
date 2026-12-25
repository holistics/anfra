<script setup lang="ts">
// The label is drawn twice, on the track and on the fill clipped to the progress, so every letter
// reads wherever the fill has reached; the idle label sizes it, so the width never changes.
import { computed, ref, watch } from 'vue';
import { useIntervalFn, usePreferredReducedMotion } from '@vueuse/core';
import {
  CheckIcon, ChevronDownIcon, CopyIcon, LoaderCircleIcon, RotateCwIcon,
} from '@lucide/vue';
import { Button } from '@/components/ui/button';
import { ButtonGroup, ButtonGroupSeparator } from '@/components/ui/button-group';
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { versionLabel } from '@/lib/releaseNotes';
import { isBusy, type UpdateCopy, type UpdateState } from '@/lib/update';

const props = defineProps<{
  state: UpdateState;
  version: string;
  /** In the sidebar's peek: the menu is drawn inside its panel. */
  inPeek?: boolean;
}>();
const emit = defineEmits<{ update: [], copy: [what: UpdateCopy] }>();

const phase = computed(() => props.state.phase);
const busy = computed(() => isBusy(phase.value));
const fill = computed(() => {
  if (phase.value === 'starting') return 0;
  return phase.value === 'downloading' ? props.state.progress ?? 0 : 1;
});
const spinning = computed(() => phase.value === 'starting' || phase.value === 'restarting');
const icon = computed(() => {
  if (phase.value === 'done') return CheckIcon;
  if (phase.value === 'failed') return RotateCwIcon;
  return spinning.value ? LoaderCircleIcon : undefined;
});

const idleLabel = computed(() => `Update to ${versionLabel(props.version)}`);
const label = computed(() => {
  switch (phase.value) {
    case 'starting': return 'Starting…';
    case 'downloading': return props.state.progress === undefined ? 'Downloading…' : `Downloading ${Math.round(props.state.progress * 100)}%`;
    case 'checking': return 'Checking';
    case 'restarting': return 'Restarting…';
    case 'done': return 'Updated';
    case 'failed': return 'Try again';
    default: return idleLabel.value;
  }
});
// Checking ends in a turning glyph rather than the spinner before it. The glyph keeps one width
// whatever its frame, so the label never shifts as it turns; with reduced motion it holds still.
const GLYPHS = '⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏';
const glyphAt = ref(0);
const motion = usePreferredReducedMotion();
const turning = useIntervalFn(() => { glyphAt.value = (glyphAt.value + 1) % GLYPHS.length; }, 80, { immediate: false });
watch([phase, motion], ([p, m]) => {
  if (p === 'checking' && m !== 'reduce') turning.resume();
  else turning.pause();
}, { immediate: true });
const glyph = computed(() => GLYPHS[glyphAt.value]);

// Phases only, in the live region and in the button's name: a name or a region reading out every
// percent would talk over the reader.
const announce = computed(() => {
  switch (phase.value) {
    case 'starting': return 'Updating anfra';
    case 'downloading': return 'Downloading the update';
    case 'checking': return 'Checking the update';
    case 'restarting': return 'Restarting anfra';
    case 'done': return `Updated to ${versionLabel(props.version)}`;
    case 'failed': return "Couldn't update anfra";
    default: return '';
  }
});

// Beside the chevron, top edges lined up, so it opens into the page rather than over the card;
// with no room on the right, below it, right edges lined up. The room is the menu's longest item
// with its padding, and a margin from the window's edge.
const MENU_ROOM = 232;
const chevron = ref<InstanceType<typeof Button>>();
const menuSide = ref<'right' | 'bottom'>('right');
function placeMenu (open: boolean): void {
  if (!open) return;
  const r = (chevron.value?.$el as HTMLElement | undefined)?.getBoundingClientRect();
  menuSide.value = !r || r.right + 4 + MENU_ROOM <= window.innerWidth - 8 ? 'right' : 'bottom';
}

const press = (): void => { if (!busy.value) emit('update'); };
const FACES = ['track', 'filled'] as const;
</script>

<template>
  <ButtonGroup class="h-8 shrink-0" :data-busy="busy || undefined" :data-phase="phase" data-testid="update-button">
    <Button
      class="update-main relative grid min-w-0 flex-1 overflow-hidden bg-highlight-secondary-default p-0 hover:bg-highlight-secondary-default active:bg-highlight-secondary-default"
      :class="busy && 'pointer-events-none rounded-r-lg!'"
      :aria-disabled="busy || undefined"
      :aria-label="busy ? announce : undefined"
      data-testid="update-main"
      @click="press"
    >
      <span class="sizer invisible flex items-center px-2.5 tabular-nums" aria-hidden="true">{{ idleLabel }}</span>
      <span
        v-for="face in FACES"
        :key="face"
        class="face absolute inset-0 grid place-items-center px-2.5"
        :class="face === 'track' ? 'text-highlight-default' : 'filled bg-primary text-primary-foreground group-hover/button:bg-highlight-hover'"
        :aria-hidden="face === 'filled' || busy || undefined"
        :style="face === 'filled' ? { clipPath: `inset(0 ${(1 - fill) * 100}% 0 0)` } : undefined"
      >
        <Transition name="label">
          <span :key="phase" class="label flex min-w-0 max-w-full items-center gap-1.5 [grid-area:1/1]">
            <component :is="icon" v-if="icon" class="phase-icon size-4 shrink-0" :class="spinning && 'spin'" aria-hidden="true" />
            <span class="truncate tabular-nums" :data-testid="face === 'track' ? 'update-label' : undefined">{{ label }}</span>
            <span
              v-if="phase === 'checking'"
              class="-ml-1 inline-block w-4 shrink-0 text-center"
              aria-hidden="true"
              :data-testid="face === 'track' ? 'update-glyph' : undefined"
            >{{ glyph }}</span>
          </span>
        </Transition>
      </span>
    </Button>
    <!-- Clear: the 1px gap shows the ground between the two violet halves. -->
    <ButtonGroupSeparator class="update-fold bg-transparent" />
    <!-- The tooltip around the menu, never inside it: a trigger anchors to the nearest popper, and
         inside, the menu's trigger would anchor to the tooltip's, leaving the menu unplaced. -->
    <Tooltip ignore-non-keyboard-focus>
      <DropdownMenu :modal="!inPeek" @update:open="placeMenu">
        <DropdownMenuTrigger as-child>
          <TooltipTrigger as-child>
            <Button
              ref="chevron"
              class="update-fold update-more"
              size="icon"
              aria-label="More ways to update"
              :inert="busy || undefined"
              data-testid="update-more"
            >
              <ChevronDownIcon />
            </Button>
          </TooltipTrigger>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          :side="menuSide"
          :align="menuSide === 'right' ? 'start' : 'end'"
          :side-offset="4"
          :portal="!inPeek"
          class="w-max min-w-0 origin-(--reka-dropdown-menu-content-transform-origin) ease-anfra-out data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-97 data-[state=open]:duration-160 motion-reduce:data-[state=open]:zoom-in-100"
          data-testid="update-options"
        >
          <DropdownMenuItem data-testid="copy-prompt" @select="emit('copy', 'prompt')">
            <CopyIcon class="icon-weak" />
            Copy update prompt
          </DropdownMenuItem>
          <DropdownMenuItem data-testid="copy-command" @select="emit('copy', 'command')">
            <CopyIcon class="icon-weak" />
            Copy terminal command
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <TooltipContent side="top">More ways to update</TooltipContent>
    </Tooltip>
    <span class="sr-only" role="status">{{ announce }}</span>
  </ButtonGroup>
</template>

<style scoped>
/* While busy, the chevron half folds away and the main half reaches over it: a normal button's
   padding, plus the 1px separator and the 32px chevron. */
.sizer {
  transition: padding-right var(--anfra-t-ui) var(--anfra-ease-out);
}
[data-busy] .sizer {
  padding-right: 43px;
}
.update-fold {
  overflow: hidden;
  transition: width var(--anfra-t-ui) var(--anfra-ease-out), opacity var(--anfra-t-hover) var(--anfra-ease-out);
}
[data-busy] .update-fold {
  width: 0;
  padding: 0;
  border-width: 0;
  opacity: 0;
}
.filled {
  transition: clip-path 240ms var(--anfra-ease-out), background-color var(--anfra-t-hover) var(--anfra-ease-out);
}
/* Each step of the download retargets the fill: linear and about a step long, it moves at a steady
   speed instead of lurching forward and slowing down at every step. */
[data-phase="downloading"] .filled {
  transition: clip-path 120ms linear, background-color var(--anfra-t-hover) var(--anfra-ease-out);
}

@media (prefers-reduced-motion: no-preference) {
  .spin { animation: update-spin 700ms linear infinite; }
}
@keyframes update-spin {
  to { rotate: 360deg; }
}

/* The old label is already old news, so it leaves quicker than the new one arrives. */
.label-enter-active {
  transition: opacity 200ms var(--anfra-ease-out), translate 200ms var(--anfra-ease-out), filter 200ms var(--anfra-ease-out);
}
.label-leave-active {
  transition: opacity 120ms var(--anfra-ease-out), translate 120ms var(--anfra-ease-out), filter 120ms var(--anfra-ease-out);
}
.label-enter-from { opacity: 0; translate: 0 4px; filter: blur(2px); }
.label-leave-to { opacity: 0; translate: 0 -4px; filter: blur(2px); }

</style>
