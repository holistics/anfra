<script setup lang="ts">
import { LoaderCircle, Monitor, Moon, Sun } from '@lucide/vue';
import { onMounted, ref } from 'vue';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { useTheme, type ThemeChoice } from '@/lib/theme';
import type { AppVersions } from '../../bridge';
import { Tabs, TabsList, TabsTrigger } from '../components/ui/tabs';
import { useAgentInstall } from '../useAgentInstall';
import SettingsCard from './SettingsCard.vue';
import SettingsRow from './SettingsRow.vue';

const { request } = window.anfraDesktop;
const install = useAgentInstall();
const { choice, setTheme } = useTheme();
const THEMES: { value: ThemeChoice, label: string, icon: typeof Sun }[] = [
  { value: 'system', label: 'System', icon: Monitor },
  { value: 'light', label: 'Light', icon: Sun },
  { value: 'dark', label: 'Dark', icon: Moon },
];

const versions = ref<AppVersions>();
const versionsProblem = ref<string>();
onMounted(async () => {
  try {
    versions.value = await request('app.versions');
  } catch (err) {
    versionsProblem.value = (err as Error).message;
  }
});
</script>

<template>
  <SettingsCard title="Agent">
    <SettingsRow>
      <p class="text-label">Claude Code</p>
      <p class="text-caption text-weak">Uses the sign-in, settings and skills you already have in Claude Code</p>
      <p v-if="install?.state === 'failed'" class="text-danger-default" role="alert">{{ install.problem }}</p>
      <template v-if="install" #control>
        <Badge v-if="install.state === 'installed'" variant="success">Installed</Badge>
        <Badge v-else-if="install.state === 'downloading' || install.state === 'unpacking'" variant="secondary"><LoaderCircle class="animate-spin" />Installing</Badge>
        <Button v-else variant="outline" @click="request('agent.install')">{{ install.state === 'failed' ? 'Try again' : 'Download' }}</Button>
      </template>
    </SettingsRow>
  </SettingsCard>

  <SettingsCard title="Appearance">
    <SettingsRow>
      <p class="text-label">Theme</p>
      <template #control>
        <Tabs :model-value="choice" @update:model-value="setTheme($event as ThemeChoice)">
          <TabsList aria-label="Theme">
            <TabsTrigger v-for="theme in THEMES" :key="theme.value" :value="theme.value"><component :is="theme.icon" />{{ theme.label }}</TabsTrigger>
          </TabsList>
        </Tabs>
      </template>
    </SettingsRow>
  </SettingsCard>

  <SettingsCard title="Versions">
    <SettingsRow v-if="versionsProblem"><p class="text-danger-default" role="alert">{{ versionsProblem }}</p></SettingsRow>
    <SettingsRow v-for="[name, version] in [['anfra Desktop', versions?.desktop], ['anfra', versions?.anfra], ['Claude Code adapter', versions?.claudeCode]]" :key="name">
      <p class="text-label">{{ name }}</p>
      <template #control><span class="text-weak tabular-nums">{{ version ?? '…' }}</span></template>
    </SettingsRow>
  </SettingsCard>
</template>
