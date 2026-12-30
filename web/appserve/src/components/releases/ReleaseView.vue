<script setup lang="ts">
import { computed } from 'vue';
import { ArrowUpRightIcon } from '@lucide/vue';
import type { Release } from '@/lib/server';
import { changesByKind, formatDate, versionLabel } from '@/lib/releaseNotes';
import KindBadge from './KindBadge.vue';
import ReleaseText from './ReleaseText.vue';

const props = defineProps<{ release: Release }>();
const groups = computed(() => changesByKind(props.release));
</script>

<template>
  <article class="mx-auto flex w-full max-w-[600px] flex-col gap-6 px-8 pt-6 pb-10" data-testid="release-view" :data-version="release.version">
    <header class="flex flex-col gap-1">
      <h3 class="text-title tabular-nums">{{ versionLabel(release.version) }}</h3>
      <p class="flex flex-wrap items-center gap-x-2 text-caption text-weak">
        <template v-if="release.date">
          <time :datetime="release.date">{{ formatDate(release.date) }}</time>
          <span aria-hidden="true">·</span>
        </template>
        <a :href="release.url" target="_blank" rel="noreferrer" class="inline-flex items-center gap-0.5 text-link-default hover:underline">
          Full release notes <ArrowUpRightIcon class="size-3" aria-hidden="true" />
        </a>
      </p>
    </header>
    <section v-for="group in groups" :key="group.kind" class="flex flex-col gap-3" :data-kind="group.kind">
      <h4 class="flex"><KindBadge :kind="group.kind" /></h4>
      <div class="a-prose">
        <ul>
          <li v-for="(change, i) in group.changes" :key="i">
            <code v-if="change.scope" class="mr-1.5">{{ change.scope }}</code>
            <ReleaseText :text="change.text" />
          </li>
        </ul>
      </div>
    </section>
    <p v-if="!groups.length" class="text-body text-weak">This release's notes list no changes</p>
  </article>
</template>
