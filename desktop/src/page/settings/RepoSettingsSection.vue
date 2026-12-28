<script setup lang="ts">
// The project's settings in .anfra/config.yml, in anfra's order and under its headings. A change is saved at once, and
// one at a time, because anfra checks each against the others.
import { CircleAlert } from '@lucide/vue';
import {
  computed, onMounted, reactive, ref,
} from 'vue';
import type { RepoSetting, SettingValue } from '../../bridge';
import { Alert, AlertDescription, AlertTitle } from '../components/ui/alert';
import { Spinner } from '../components/ui/spinner';
import RepoSettingControl from './RepoSettingControl.vue';
import SettingsCard from './SettingsCard.vue';

/** The parts of the file the section shows, by their first name, such as `apps`. */
const props = defineProps<{ parts: string[] }>();
const { request } = window.anfraDesktop;

const settings = ref<RepoSetting[]>([]);
const problem = ref<string>();
async function load () {
  try {
    settings.value = (await request('repoSetting.list')).filter(({ key }) => props.parts.includes(key.split('.')[0]));
    problem.value = undefined;
  } catch (err) {
    problem.value = (err as Error).message;
  }
}
onMounted(load);

const cards = computed(() => {
  const cards = new Map<string, Map<string, RepoSetting[]>>();
  for (const setting of settings.value) {
    const [title, subhead] = setting.headings;
    const card = cards.get(title) ?? cards.set(title, new Map()).get(title)!;
    card.set(subhead, [...card.get(subhead) ?? [], setting]);
  }
  return cards;
});

/** The setting that is being saved. */
const saving = ref<string>();
/** Why the last change of a setting was refused, by key. */
const refused = reactive<Record<string, string>>({});
const serverIsStale = ref(false);
async function change (key: string, value?: SettingValue) {
  saving.value = key;
  delete refused[key];
  try {
    const answer = await request('repoSetting.change', { key, value });
    if (answer.serverIsStale) serverIsStale.value = true;
  } catch (err) {
    refused[key] = (err as Error).message;
  }
  await load();
  saving.value = undefined;
}
</script>

<template>
  <Alert v-if="problem" variant="destructive"><CircleAlert /><AlertDescription class="wrap-anywhere">{{ problem }}</AlertDescription></Alert>
  <Alert v-if="serverIsStale">
    <CircleAlert />
    <AlertTitle>Restart anfra serve to use the change</AlertTitle>
    <AlertDescription>This project's server was started outside anfra Desktop, so the app leaves it running.</AlertDescription>
  </Alert>
  <SettingsCard v-for="[title, groups] in cards" :key="title" :title="title">
    <template v-for="[subhead, group] in groups" :key="subhead">
      <li v-if="groups.size > 1 && subhead !== title" class="px-4 pt-3 pb-2 text-caption font-medium text-weak">{{ subhead }}</li>
      <li v-for="setting in group" :key="setting.key" class="flex flex-wrap items-start gap-x-6 gap-y-2 px-4 py-3">
        <div class="min-w-0 flex-1 basis-64">
          <label :for="`setting-${setting.key}`" class="text-label">{{ setting.label }}</label>
          <p class="text-pretty text-weak">{{ setting.description }}</p>
          <p v-if="setting.setBy === 'computer'" class="mt-1 text-caption text-weak">Set for you alone, in <code class="font-mono">.anfra/config.local.yml</code>. Change it there.</p>
          <p v-else-if="setting.setBy === 'project'" class="mt-1 text-caption text-weak">
            Set in <code class="font-mono">.anfra/config.yml</code>.
            <button type="button" class="underline underline-offset-2 hover:text-default" :disabled="!!saving" @click="change(setting.key)">Use the default</button>
          </p>
          <p v-if="refused[setting.key]" role="alert" class="mt-1 text-caption text-danger-default">{{ refused[setting.key] }}</p>
        </div>
        <div class="flex items-center justify-end gap-2" :class="setting.type === 'boolean' ? '' : 'w-72'">
          <Spinner v-if="saving === setting.key" />
          <div class="min-w-0" :class="setting.type === 'boolean' ? '' : 'flex-1'">
            <RepoSettingControl :id="`setting-${setting.key}`" :key="refused[setting.key]" :setting="setting" :disabled="!!saving || setting.setBy === 'computer'" @change="change(setting.key, $event)" />
          </div>
        </div>
      </li>
    </template>
  </SettingsCard>
  <p v-if="cards.size" class="text-caption text-weak">Everyone who has the project gets these settings, because the file is part of it.</p>
</template>
