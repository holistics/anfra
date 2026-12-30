<script setup lang="ts">
import { Badge, type BadgeVariants } from '@/components/ui/badge';
import type { ChangeKind } from '@/lib/server';
import { KIND_LABEL } from '@/lib/releaseNotes';

defineProps<{ kind: ChangeKind }>();

// Only New is filled violet, and only Breaking amber, so each stands out on its own.
const VARIANT: Record<ChangeKind, BadgeVariants['variant']> = {
  breaking: 'warning',
  new: 'default',
  improved: 'highlight',
  fixed: 'outline',
  security: 'outline',
  other: 'outline',
};
</script>

<template>
  <Badge :variant="VARIANT[kind]" :data-kind="kind">{{ KIND_LABEL[kind] }}</Badge>
</template>
