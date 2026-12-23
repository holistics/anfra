<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { Moon, Sun } from '@lucide/vue';
import Logo from '@/components/Logo.vue';
import { Button } from '@/components/ui/button';
import { useTheme } from '@/lib/theme';
import type { Versions } from '../bridge';

const versions = ref<Versions>();
onMounted(async () => { versions.value = await window.anfraDesktop.request('app.versions', undefined); });

const { theme, setTheme } = useTheme();
const toggleTheme = () => setTheme(theme.value === 'dark' ? 'light' : 'dark');
</script>

<template>
  <div class="flex h-screen flex-col bg-sidebar text-body text-default">
    <main class="m-2 flex min-h-0 flex-1 flex-col items-center justify-center gap-4 rounded-xl border border-default bg-background">
      <Logo class="size-10 fill-(--anfra-color-icon-logo)" />
      <h1 class="text-title">Build Data Apps with your own coding agent</h1>
      <p v-if="versions" class="text-caption text-weak" data-testid="versions">Version {{ versions.app }}, Electron {{ versions.electron }}</p>
      <Button variant="ghost" size="icon" :aria-label="theme === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'" @click="toggleTheme">
        <Sun v-if="theme === 'dark'" />
        <Moon v-else />
      </Button>
    </main>
  </div>
</template>
