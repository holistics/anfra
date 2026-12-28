<script setup lang="ts">
// The control for one of the project's settings, by its type. It emits a change once the user is done with it.
import { Trash2 } from '@lucide/vue';
import { computed, ref } from 'vue';
import { Button } from '@/components/ui/button';
import type { RepoSetting, SettingValue } from '../../bridge';
import { Checkbox } from '../components/ui/checkbox';
import { Input } from '../components/ui/input';
import {
  Select, SelectContent, SelectItem, SelectTrigger, SelectValue,
} from '../components/ui/select';
import { Switch } from '../components/ui/switch';
import TimeZonePicker from './TimeZonePicker.vue';

const props = defineProps<{ id: string, setting: RepoSetting, disabled: boolean }>();
/** Without a value, the setting goes back to its default. */
const emit = defineEmits<{ change: [value?: SettingValue] }>();

const text = computed(() => (props.setting.value === undefined ? '' : String(props.setting.value)));
const items = computed(() => (Array.isArray(props.setting.value) ? props.setting.value : []));
const added = ref('');

function commitText (event: Event) {
  const typed = (event.target as HTMLInputElement).value.trim();
  if (typed !== text.value) emit('change', typed || undefined);
}
function toggle (option: string, on: boolean) {
  emit('change', props.setting.options!.filter((each) => (each === option ? on : items.value.includes(each))));
}
function add () {
  const item = added.value.trim();
  if (item && !items.value.includes(item)) emit('change', [...items.value, item]);
  added.value = '';
}
</script>

<template>
  <Switch v-if="setting.type === 'boolean'" :id="id" :model-value="setting.value === true" :disabled="disabled" @update:model-value="emit('change', $event)" />
  <TimeZonePicker v-else-if="setting.type === 'timezone'" :id="id" :value="text" :disabled="disabled" @change="emit('change', $event)" />
  <div v-else-if="setting.type === 'list' && setting.options" class="flex flex-col gap-2 py-1.5">
    <label v-for="option in setting.options" :key="option" class="flex items-center gap-2">
      <Checkbox :model-value="items.includes(option)" :disabled="disabled" @update:model-value="toggle(option, $event === true)" />
      <code class="font-mono">{{ option }}</code>
    </label>
  </div>
  <div v-else-if="setting.type === 'list'" class="flex flex-col gap-2">
    <ul v-if="items.length" class="flex flex-col gap-1">
      <li v-for="item in items" :key="item" class="flex items-center gap-2">
        <code class="min-w-0 flex-1 font-mono break-all">{{ item }}</code>
        <Button variant="ghost" size="icon" :aria-label="`Remove ${item}`" :disabled="disabled" @click="emit('change', items.filter((each) => each !== item))"><Trash2 /></Button>
      </li>
    </ul>
    <form class="flex gap-2" @submit.prevent="add">
      <Input :id="id" v-model="added" :disabled="disabled" placeholder="https://cdn.example.com" autocomplete="off" spellcheck="false" />
      <Button type="submit" variant="outline" :disabled="disabled || !added.trim()">Add</Button>
    </form>
  </div>
  <Select v-else-if="setting.options" :model-value="text" :disabled="disabled" @update:model-value="emit('change', String($event))">
    <SelectTrigger :id="id" class="w-full"><SelectValue /></SelectTrigger>
    <SelectContent><SelectItem v-for="option in setting.options" :key="option" :value="option">{{ option }}</SelectItem></SelectContent>
  </Select>
  <Input v-else :id="id" :model-value="text" :disabled="disabled" placeholder="Not set" autocomplete="off" spellcheck="false" @change="commitText" />
</template>
