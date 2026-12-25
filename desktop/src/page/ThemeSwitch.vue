<script setup lang="ts">
import { Moon, Sun } from '@lucide/vue';
import { Button } from '@/components/ui/button';
import { useTheme } from '@/lib/theme';

const { theme, setTheme } = useTheme();
const toggleTheme = () => setTheme(theme.value === 'dark' ? 'light' : 'dark');
</script>

<template>
  <Button variant="ghost" size="icon" :aria-label="theme === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'" @click="toggleTheme">
    <Sun v-if="theme === 'dark'" />
    <Moon v-else />
  </Button>
</template>
