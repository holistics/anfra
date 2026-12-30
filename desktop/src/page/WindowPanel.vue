<script setup lang="ts">
// The window's ground: a white panel on the paper chrome, with the theme switch under it.
import ThemeSwitch from './ThemeSwitch.vue';
</script>

<template>
  <div class="flex h-screen flex-col bg-sidebar text-body text-default">
    <main class="m-2 mb-0 flex min-h-0 flex-1 flex-col overflow-auto rounded-xl border border-default bg-background">
      <slot />
    </main>
    <footer class="flex justify-end p-1">
      <ThemeSwitch />
    </footer>
  </div>
</template>
