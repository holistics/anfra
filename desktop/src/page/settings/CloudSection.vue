<script setup lang="ts">
// The organization the project publishes to, in the project's file, and the user's sign-in to it, on this computer.
import { CircleAlert } from '@lucide/vue';
import {
  computed, onBeforeUnmount, onMounted, ref,
} from 'vue';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import type { CloudOrg, RepoSetting } from '../../bridge';
import { Alert, AlertDescription } from '../components/ui/alert';
import { Input } from '../components/ui/input';
import { Spinner } from '../components/ui/spinner';
import SettingsCard from './SettingsCard.vue';
import SettingsRow from './SettingsRow.vue';

const { request } = window.anfraDesktop;
const ORG_SETTING = 'org.url';

const orgs = ref<CloudOrg[]>();
const orgSetting = ref<RepoSetting>();
const projectOrg = computed(() => orgs.value?.find((org) => org.isProjects));
const problem = ref<string>();
const busy = ref(false);
const waitsForBrowser = ref(false);
const address = ref('');

async function load () {
  const [listed, settings] = await Promise.all([request('cloud.orgs'), request('repoSetting.list')]);
  orgs.value = listed;
  orgSetting.value = settings.find(({ key }) => key === ORG_SETTING);
}

/** Does the work, then shows how things are, whether or not it failed. */
async function run (work?: () => Promise<unknown>) {
  busy.value = true;
  problem.value = undefined;
  for (const step of [work, load]) {
    try {
      await step?.();
    } catch (err) {
      problem.value ??= (err as Error).message;
    }
  }
  busy.value = false;
}
onMounted(() => run());
onBeforeUnmount(() => { if (waitsForBrowser.value) void request('cloud.cancelSignIn'); });

const publishTo = (url?: string) => request('repoSetting.change', { key: ORG_SETTING, value: url });

async function signIn (to: string) {
  waitsForBrowser.value = true;
  try {
    const { url } = await request('cloud.signIn', { address: to });
    if (!url) return;
    address.value = '';
    if (!projectOrg.value) await publishTo(url);
    else if (url !== projectOrg.value.url) throw new Error(`You signed in to ${url}, but this project publishes to ${projectOrg.value.url}. Sign in again and choose that one, or unlink it here first.`);
  } finally {
    waitsForBrowser.value = false;
  }
}
</script>

<template>
  <Alert v-if="problem" variant="destructive"><CircleAlert /><AlertDescription class="wrap-anywhere">{{ problem }}</AlertDescription></Alert>

  <SettingsCard v-if="waitsForBrowser">
    <SettingsRow>
      <p role="status" class="flex items-center gap-2"><Spinner />Approve the sign-in in your browser</p>
      <template #control><Button variant="outline" @click="request('cloud.cancelSignIn')">Cancel</Button></template>
    </SettingsRow>
  </SettingsCard>

  <SettingsCard v-else-if="projectOrg" title="This project publishes to">
    <SettingsRow>
      <p v-if="projectOrg.name" class="truncate text-label">{{ projectOrg.name }}</p>
      <a :href="projectOrg.url" target="_blank" class="wrap-anywhere text-link-default hover:underline">{{ projectOrg.url }}</a>
      <p v-if="orgSetting?.setBy === 'computer'" class="text-caption text-weak">Set for you alone, in <code class="font-mono">.anfra/config.local.yml</code>. Change it there.</p>
      <template #control>
        <Badge v-if="projectOrg.signIn === 'valid'" variant="success">Signed in</Badge>
        <Badge v-else variant="warning">{{ projectOrg.signIn === 'invalid' ? 'Sign-in ended' : 'Not signed in' }}</Badge>
        <Button v-if="projectOrg.signIn !== 'valid'" :disabled="busy" @click="run(() => signIn(projectOrg!.url))">Sign in</Button>
        <Button v-else variant="outline" :disabled="busy" @click="run(() => request('cloud.signOut', { url: projectOrg!.url }))">Sign out</Button>
        <Button v-if="orgSetting?.setBy === 'project'" variant="outline" :disabled="busy" @click="run(() => publishTo())">Unlink</Button>
      </template>
    </SettingsRow>
  </SettingsCard>

  <SettingsCard v-else-if="orgs" title="Choose where this project publishes to">
    <SettingsRow v-for="org in orgs" :key="org.url">
      <p class="truncate text-label">{{ org.name }}</p>
      <p class="wrap-anywhere text-caption text-weak">{{ org.url }}</p>
      <template #control>
        <Button v-if="org.signIn === 'valid'" variant="outline" :disabled="busy" @click="run(() => publishTo(org.url))">Use for this project</Button>
        <Button v-else variant="outline" :disabled="busy" @click="run(() => signIn(org.url))">Sign in again</Button>
      </template>
    </SettingsRow>
    <li class="px-4 py-3">
      <form class="flex flex-col gap-2" @submit.prevent="run(() => signIn(address.trim()))">
        <label for="org-address" class="text-label">{{ orgs.length ? 'Another organization' : 'Your organization' }}</label>
        <div class="flex gap-2">
          <Input id="org-address" v-model="address" placeholder="https://bi.example.com/o/acme" autocomplete="off" spellcheck="false" />
          <Button type="submit" :disabled="busy || !address.trim()">Sign in</Button>
        </div>
        <p class="text-caption text-weak">Paste the address of any page of it. You approve the sign-in in your browser.</p>
      </form>
    </li>
  </SettingsCard>

  <p v-if="orgs" class="text-caption text-pretty text-weak">Everyone who has the project publishes to the same organization, because it is in the project's file. Your sign-in stays on this computer, and every project that uses the organization shares it.</p>
</template>
