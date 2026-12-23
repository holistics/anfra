<script setup lang="ts">
import { TriangleAlert } from '@lucide/vue';
import InlineCode from '@/components/shell/InlineCode.vue';
import type { ListProblem } from '@/lib/datasetList';

// Over the open Data App: what's wrong with the datasets it lists, so its failing queries don't
// come as a surprise.
defineProps<{ problem: ListProblem }>();
</script>

<template>
  <div
    class="m-2 mb-0 flex gap-2 rounded-lg border border-danger-default bg-danger-secondary-default px-3.5 py-2.5 text-body text-default [&_svg]:mt-0.5 [&_svg]:size-4 [&_svg]:shrink-0"
    role="alert"
    data-testid="dataset-list-banner"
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
      <p v-if="problem.agentHint" class="text-weak" data-testid="dataset-list-agent-hint">{{ problem.agentHint }}</p>
    </div>
  </div>
</template>
