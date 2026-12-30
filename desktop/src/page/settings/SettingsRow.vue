<!-- A setting: what it is on the left, and its control on the right. -->
<template>
  <li class="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3">
    <div class="min-w-0 flex-1 basis-56"><slot /></div>
    <div v-if="$slots.control" class="ml-auto flex shrink-0 items-center gap-2"><slot name="control" /></div>
  </li>
</template>
