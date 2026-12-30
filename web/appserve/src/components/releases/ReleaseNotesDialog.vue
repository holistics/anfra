<script setup lang="ts">
import {
  computed, nextTick, ref, watch, type ComponentPublicInstance,
} from 'vue';
import { ArrowUpRightIcon, WifiOffIcon, XIcon } from '@lucide/vue';
import { motion, MotionConfig, type Transition } from 'motion-v';
import { Button } from '@/components/ui/button';
import {
  Dialog, DialogClose, DialogContent, DialogDescription, DialogTitle,
} from '@/components/ui/dialog';
import { Skeleton } from '@/components/ui/skeleton';
import { Toaster } from '@/components/ui/sonner';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { formatDate, timeline, versionLabel } from '@/lib/releaseNotes';
import type { Release } from '@/lib/server';
import { NOTES_TOASTER } from '@/lib/update';
import type { NotesScope, NotesStatus } from '@/lib/whatsNew';
import ReleaseView from './ReleaseView.vue';
import TimelineMarker from './TimelineMarker.vue';
import { sidebarMenuSubButton } from '@/components/shell/sidebar-menu';
import { cn } from '@/lib/utils';

const props = withDefaults(defineProps<{
  /** Newest first: the rail and the arrow keys follow this order. */
  releases: Release[];
  scope: NotesScope;
  status: NotesStatus;
  isUnread?: (version: string) => boolean;
  /** The releases' page, the header's Changelog link: none until the server says. */
  changelogUrl?: string;
  /** The theme in effect, which its toasts follow. */
  theme?: 'light' | 'dark';
}>(), { isUnread: () => false, changelogUrl: undefined, theme: 'light' });

const open = defineModel<boolean>('open', { default: false });
const selected = defineModel<string>('selected', { default: '' });
const emit = defineEmits<{
  retry: [];
  showAll: [];
  /** Closed with whatever opened it gone, so the page places the focus. */
  focusLost: [];
}>();

const ready = computed(() => props.status === 'ready');
const loading = computed(() => props.status === 'idle' || props.status === 'loading');
// An update rarely brings more than one release: that one alone, without the rail.
const single = computed(() => props.scope === 'new' && ready.value && props.releases.length === 1);
const index = computed(() => props.releases.findIndex((r) => r.version === selected.value));
const release = computed(() => props.releases[index.value] ?? props.releases[0]);

// Paged so a long history stays short, but always reaching the open release's day.
const RAIL_PAGE = 4;
const pages = ref(1);
const days = computed(() => timeline(props.releases));
const shownDays = computed(() => {
  const at = days.value.findIndex((d) => d.releases.some((r) => r.version === release.value?.version));
  return days.value.slice(0, Math.max(pages.value * RAIL_PAGE, at + 1));
});
const more = computed(() => shownDays.value.length < days.value.length);
// Past what was opened, Show older reaches back into the whole history.
const older = computed(() => more.value || props.scope === 'new');
function showOlder (): void {
  if (more.value) pages.value += 1;
  else emit('showAll');
}

// A held key would chain fades, so a stepped release swaps in at once.
const stepped = ref(false);
const contentRef = ref<ComponentPublicInstance>();
const content = (): HTMLElement | undefined => contentRef.value?.$el as HTMLElement | undefined;
const box = (): HTMLElement | null | undefined => content()?.parentElement;
const pane = ref<HTMLElement>();
const closeButton = ref<InstanceType<typeof Button>>();
let opener: HTMLElement | undefined;
watch(open, (isOpen) => {
  if (!isOpen) return;
  opener = document.activeElement instanceof HTMLElement ? document.activeElement : undefined;
  pages.value = 1;
  stepped.value = false;
}, { flush: 'sync' });

const rowFor = (version: string): HTMLElement | null | undefined =>
  content()?.querySelector<HTMLElement>(`[data-release-row="${version}"]`);

// The arrow keys work at once from the open release's row; with no row to start on, from Close.
function focusStart (): void {
  void nextTick(() => {
    const row = !single.value && ready.value && release.value ? rowFor(release.value.version) : undefined;
    (row ?? (closeButton.value?.$el as HTMLElement | undefined))?.focus();
  });
}
// A browser that doesn't focus a clicked button leaves the body as the opener: that is none.
function returnFocus (event: Event): void {
  event.preventDefault();
  if (opener && opener !== document.body && opener.isConnected && !opener.closest('[inert]')) opener.focus();
  else emit('focusLost');
  opener = undefined;
}
// All release notes goes with the press: the focus moves to the rail it opens.
function showAll (): void {
  emit('showAll');
  focusStart();
}

// Only a press that starts and ends on the backdrop closes the notes: dragging a selection out of
// them, or into them, doesn't.
function onPressOutside (event: Event): void {
  event.preventDefault();
  const close = (up: PointerEvent): void => {
    if (!box()?.contains(up.target as Node)) open.value = false;
  };
  document.addEventListener('pointerup', close, { once: true });
}

function onRailKey (event: KeyboardEvent): void {
  if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
  event.preventDefault();
  const next = props.releases[index.value + (event.key === 'ArrowDown' ? 1 : -1)];
  if (!next) return;
  stepped.value = true;
  selected.value = next.version;
  void nextTick(() => rowFor(next.version)?.focus());
}
function pick (version: string): void {
  stepped.value = false;
  selected.value = version;
}
watch(selected, () => { void nextTick(() => pane.value?.scrollTo({ top: 0 })); });

// motion-v plays the box's resize from script, so it reads the panels' tokens rather than copying
// them. The radius is set by style so the animation corrects it, and its content, for the scale.
const token = (name: string): string => getComputedStyle(document.documentElement).getPropertyValue(name).trim();
function panelTransition (): Transition {
  const ms = Number.parseFloat(token('--anfra-t-ui'));
  const [x1, y1, x2, y2] = token('--anfra-ease-out').match(/-?\d*\.?\d+/g)?.map(Number) ?? [];
  return { duration: Number.isFinite(ms) ? ms / 1000 : 0, ease: y2 === undefined ? 'easeOut' : [x1, y1, x2, y2] };
}
const RESIZE = panelTransition();
const RADIUS = token('--radius-xl');

// The sidebar's row, without its nudge onto the tree's line: the rail draws its own.
const ROW = cn(sidebarMenuSubButton, 'translate-x-0 text-left');
// x = 15px centres the 2px line on the marker's dot: the rail's 8px, then 7px into the marker.
const RUN = 'absolute left-[15px] w-0.5 bg-border';
const LOADING_RAIL = [['w-1/2', 'w-2/3'], ['w-3/4']];
</script>

<template>
  <MotionConfig reduced-motion="user">
    <Dialog v-model:open="open">
      <DialogContent
        as-child
        :show-close-button="false"
        class="release-notes-box flex max-w-none flex-col gap-0 overflow-hidden p-0 sm:max-w-none"
        :class="single
          ? 'h-auto max-h-[min(640px,calc(100vh-64px))] w-[min(680px,calc(100vw-48px))]'
          : 'h-[min(640px,calc(100vh-64px))] w-[min(880px,calc(100vw-48px))]'"
        data-testid="release-notes"
        :data-single="single ? '' : undefined"
        @open-auto-focus.prevent="focusStart"
        @close-auto-focus="returnFocus"
        @pointer-down-outside="onPressOutside"
      >
        <!-- One release and the rail differ in size: the box plays the change rather than jumping to it. -->
        <motion.div layout :transition="RESIZE" :style="{ borderRadius: RADIUS }">
          <motion.div ref="contentRef" layout="position" class="flex min-h-0 flex-1 flex-col">
            <header class="flex h-12 shrink-0 items-center gap-1 border-b border-default pr-2 pl-4">
              <DialogTitle class="min-w-0 flex-1 truncate text-title">What's new</DialogTitle>
              <DialogDescription class="sr-only">What each release of anfra changed.</DialogDescription>
              <Button v-if="single" variant="ghost" data-testid="all-release-notes" @click="showAll">
                All release notes
              </Button>
              <Button v-else-if="changelogUrl" variant="ghost" as="a" :href="changelogUrl" target="_blank" rel="noreferrer" data-testid="changelog-link">
                Changelog <ArrowUpRightIcon aria-hidden="true" />
              </Button>
              <Tooltip ignore-non-keyboard-focus>
                <TooltipTrigger as-child>
                  <DialogClose as-child>
                    <Button ref="closeButton" variant="ghost" size="icon" aria-label="Close" data-testid="release-notes-close">
                      <XIcon />
                    </Button>
                  </DialogClose>
                </TooltipTrigger>
                <TooltipContent side="bottom">Close</TooltipContent>
              </Tooltip>
            </header>

            <div class="grid min-h-0 flex-1" :class="single ? 'grid-cols-1' : 'grid-cols-[240px_minmax(0,1fr)]'">
              <nav
                v-if="!single"
                class="min-h-0 overflow-y-auto border-r border-default bg-sidebar p-2"
                aria-label="Release history"
                data-testid="release-rail"
                @keydown="onRailKey"
              >
                <div v-if="loading" role="status">
                  <span class="sr-only">Loading the release notes</span>
                  <div v-for="(rows, d) in LOADING_RAIL" :key="d" aria-hidden="true">
                    <div class="relative flex h-8 items-center pr-2 pl-8">
                      <span class="absolute inset-y-0 left-2"><TimelineMarker :height="32" :above="d > 0" dot="bg-skeleton motion-safe:animate-pulse" /></span>
                      <Skeleton class="h-3 w-20 rounded-pill" />
                    </div>
                    <div class="relative flex flex-col gap-1 pb-1">
                      <span :class="[RUN, d < LOADING_RAIL.length - 1 ? 'inset-y-0' : 'top-0 bottom-[18px]']" />
                      <span v-for="w in rows" :key="w" class="flex h-7 items-center pr-2 pl-8">
                        <Skeleton class="h-3 rounded-pill" :class="w" />
                      </span>
                    </div>
                  </div>
                </div>

                <template v-else-if="ready">
                  <ol class="flex flex-col">
                    <li v-for="(day, d) in shownDays" :key="day.date">
                      <h3 class="relative flex h-8 items-center pr-2 pl-8">
                        <span class="absolute inset-y-0 left-2"><TimelineMarker :height="32" :above="d > 0" /></span>
                        <time class="min-w-0 flex-1 truncate text-caption font-medium text-default tabular-nums" :datetime="day.date">{{ formatDate(day.date) }}</time>
                      </h3>
                      <!-- The last day's line stops at its last row's centre: 4px of padding, then half a 28px row. -->
                      <ul class="relative flex flex-col gap-1 pb-1">
                        <span :class="[RUN, d < shownDays.length - 1 || older ? 'inset-y-0' : 'top-0 bottom-[18px]']" aria-hidden="true" />
                        <li v-for="r in day.releases" :key="r.version" class="pl-6">
                          <button
                            type="button"
                            :class="ROW"
                            :data-release-row="r.version"
                            :data-active="r.version === release?.version ? '' : undefined"
                            :aria-current="r.version === release?.version ? 'true' : undefined"
                            @click="pick(r.version)"
                          >
                            <span class="min-w-0 flex-1 truncate tabular-nums">{{ versionLabel(r.version) }}</span>
                            <template v-if="isUnread(r.version)">
                              <span class="size-1.5 shrink-0 rounded-pill bg-(--anfra-color-icon-highlight-default)" aria-hidden="true" data-testid="unread-dot" />
                              <span class="sr-only">, unread</span>
                            </template>
                          </button>
                        </li>
                      </ul>
                    </li>
                  </ol>
                  <div v-if="older" class="relative">
                    <span :class="RUN" class="top-0 h-3.5" aria-hidden="true" />
                    <div class="pl-6">
                      <button type="button" :class="ROW" data-testid="show-older" @click="showOlder">
                        <span>Show older</span>
                      </button>
                    </div>
                  </div>
                </template>
              </nav>

              <div ref="pane" class="relative min-h-0 overflow-y-auto">
                <div v-if="loading" class="mx-auto flex w-full max-w-[600px] flex-col gap-6 px-8 pt-6" aria-hidden="true" data-testid="release-loading">
                  <div class="flex flex-col gap-1">
                    <span class="flex h-7 items-center"><Skeleton class="h-5 w-32 rounded-pill" /></span>
                    <span class="flex h-4 items-center"><Skeleton class="h-3 w-40 rounded-pill" /></span>
                  </div>
                  <div class="flex flex-col gap-3">
                    <Skeleton class="h-5 w-12 rounded-pill" />
                    <span class="flex h-5 items-center"><Skeleton class="h-3 w-full rounded-pill" /></span>
                    <span class="flex h-5 items-center"><Skeleton class="h-3 w-5/6 rounded-pill" /></span>
                    <span class="flex h-5 items-center"><Skeleton class="h-3 w-2/3 rounded-pill" /></span>
                  </div>
                </div>
                <div v-else-if="status === 'error'" role="alert" class="flex h-full flex-col items-center justify-center gap-4 px-8 py-10 text-center" data-testid="release-error">
                  <WifiOffIcon class="size-5 icon-weak" aria-hidden="true" />
                  <div class="flex flex-col gap-1">
                    <p class="text-heading">Couldn't load the release notes</p>
                    <p class="max-w-[320px] text-body text-weak">Check your connection and try again</p>
                  </div>
                  <Button variant="outline" data-testid="release-retry" @click="emit('retry')">Try again</Button>
                </div>
                <Transition v-else name="pane" :css="!stepped">
                  <ReleaseView v-if="release" :key="release.version" :release="release" />
                </Transition>
              </div>
            </div>
          </motion.div>
          <!-- The dialog is modal: a toast of the page's, such as an update's failure, would be out
               of reach behind it. Its transform makes the dialog the toaster's frame, so the toasts
               sit at the notes' corner. -->
          <Toaster :id="NOTES_TOASTER" position="bottom-right" :offset="16" :theme="theme" />
        </motion.div>
      </DialogContent>
    </Dialog>
  </MotionConfig>
</template>

<style scoped>
/* The box opens and closes on its scale, not its transform: the resize writes the transform, which
   an animation of it would override, leaving the content's correction to distort it. */
.release-notes-box[data-state='open'] {
  animation: release-notes-in var(--anfra-t-ui) var(--anfra-ease-out);
}
.release-notes-box[data-state='closed'] {
  animation: release-notes-out 150ms var(--anfra-ease-out);
}
@keyframes release-notes-in {
  from { opacity: 0; scale: 0.97; }
}
@keyframes release-notes-out {
  to { opacity: 0; scale: 0.97; }
}

/* The outgoing release leaves at once, so the two never stack in the pane. */
.pane-enter-active {
  transition: opacity var(--anfra-t-hover) var(--anfra-ease-out), translate var(--anfra-t-hover) var(--anfra-ease-out);
}
.pane-enter-from {
  opacity: 0;
  translate: 0 4px;
}
.pane-leave-active {
  display: none;
}
</style>
