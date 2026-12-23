<script setup lang="ts">
// The window's ground: a white panel on the paper chrome, with the theme switch under it.
import { Moon, Sun } from '@lucide/vue';
import { Button } from '@/components/ui/button';
import { useTheme } from '@/lib/theme';

const { theme, setTheme } = useTheme();
const toggleTheme = () => setTheme(theme.value === 'dark' ? 'light' : 'dark');
</script>

<template>
  <div class="flex h-screen flex-col bg-sidebar text-body text-default">
    <main class="m-2 mb-0 flex min-h-0 flex-1 flex-col overflow-auto rounded-xl border border-default bg-background">
      <slot />
    </main>
    <footer class="flex justify-end p-1">
      <Button variant="ghost" size="icon" :aria-label="theme === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'" @click="toggleTheme">
        <Sun v-if="theme === 'dark'" />
        <Moon v-else />
      </Button>
    </footer>
  </div>
</template>
