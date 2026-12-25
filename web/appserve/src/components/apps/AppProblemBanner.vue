<script setup lang="ts">
import { TriangleAlert } from '@lucide/vue';
import InlineCode from '@/components/shell/InlineCode.vue';
import type { AppProblem } from '@/lib/appProblem';

// Over the open Data App: what its author has to fix for it to work, such as the datasets it lists or
// an app's name.
defineProps<{ problem: AppProblem }>();
</script>

<template>
  <div
    class="m-2 mb-0 flex gap-2 rounded-lg border border-danger-default bg-danger-secondary-default px-3.5 py-2.5 text-body text-default [&_svg]:mt-0.5 [&_svg]:size-4 [&_svg]:shrink-0"
    role="alert"
    data-testid="app-problem-banner"
  >
    <TriangleAlert class="icon-danger-default" />
    <div>
      <p>
        <template v-for="(segment, i) in problem.cause" :key="i">
          <InlineCode v-if="typeof segment !== 'string'">{{ segment.code }}</InlineCode><template v-else>{{ segment }}</template>
        </template>
      </p>
      <p class="text-weak">
        <template v-for="(segment, i) in problem.fix" :key="i">
          <InlineCode v-if="typeof segment !== 'string'">{{ segment.code }}</InlineCode><template v-else>{{ segment }}</template>
        </template>
      </p>
      <p v-if="problem.agentHint" class="text-weak" data-testid="app-problem-agent-hint">{{ problem.agentHint }}</p>
    </div>
  </div>
</template>
