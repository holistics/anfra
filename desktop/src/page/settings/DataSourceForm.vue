<script setup lang="ts">
// Adds a data source, or changes one: anfra Cloud's form, over data_sources.yml. Saving comes first, then the test,
// because anfra can only connect to a data source that is in the file. A saved secret never comes here: left
// blank, it stays.
import { ChevronRight, CircleAlert } from '@lucide/vue';
import { computed, reactive, ref } from 'vue';
import { Button } from '@/components/ui/button';
import type { DataSource } from '../../bridge';
import {
  DATA_SOURCE_TYPES, dataSourceType, type ConnectionField, type DataSourceSetting,
} from '../../dataSourceTypes';
import { Alert, AlertDescription, AlertTitle } from '../components/ui/alert';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '../components/ui/collapsible';
import {
  Field, FieldContent, FieldDescription, FieldGroup, FieldLabel, FieldLegend, FieldSet, FieldTitle,
} from '../components/ui/field';
import { Input } from '../components/ui/input';
import { Spinner } from '../components/ui/spinner';
import { Switch } from '../components/ui/switch';
import { Textarea } from '../components/ui/textarea';
import DataSourceLogo from './DataSourceLogo.vue';

const props = defineProps<{ existing?: DataSource, test: (name: string) => Promise<{ problem?: string }> }>();
const emit = defineEmits<{ saved: [], close: [] }>();
const { request } = window.anfraDesktop;

/** The data source as it is in the file. A new one is there once it is saved, and the form then changes it. */
const saved = ref(props.existing);
const name = ref(props.existing?.name ?? '');
const typeName = ref(props.existing?.type ?? '');
const type = computed(() => dataSourceType(typeName.value));
const picking = ref(!props.existing);
// What is typed, by key. It stays when the type changes, so a host needn't be typed again.
const connection = reactive<Record<string, string>>({ ...props.existing?.connection });
const settings = reactive<Record<string, string>>({ ...props.existing?.settings });
/** The saved secrets to remove. */
const removed = reactive(new Set<string>());

const isKept = (field: ConnectionField) => !!saved.value?.secrets.includes(field.key) && !removed.has(field.key);
/** Whether everything that has to be on for it is on. */
function applies (item: ConnectionField | DataSourceSetting): boolean {
  if (!item.with) return true;
  const needed = type.value?.settings.find((setting) => setting.key === item.with);
  return !!needed && settings[needed.key] === 'true' && applies(needed);
}

/** The fields in rows: a port goes beside the host before it. */
const rows = computed(() => {
  const rows: ConnectionField[][] = [];
  for (const field of type.value?.fields.filter((each) => !each.with) ?? []) {
    const last = rows.at(-1);
    if (field.kind === 'number' && last?.length === 1) last.push(field);
    else rows.push([field]);
  }
  return rows;
});
const advancedFields = computed(() => type.value?.fields.filter((field) => field.with && applies(field)) ?? []);
const advancedOpen = ref(Object.keys(props.existing?.settings ?? {}).length > 0);

/** What is typed and differs from the file. An empty value removes what is there. */
function changesOf (items: (ConnectionField | DataSourceSetting)[], typed: Record<string, string>, before: Record<string, string> = {}) {
  const changes: Record<string, string> = {};
  for (const item of items) {
    const value = applies(item) ? (typed[item.key] ?? '').trim() : '';
    if ('secret' in item) {
      if (value || removed.has(item.key)) changes[item.key] = value;
    } else if (value !== (before[item.key] ?? '')) changes[item.key] = value;
  }
  return changes;
}

const working = ref<'saving' | 'testing'>();
/** Why it wasn't saved, or, once it was, why it couldn't connect. */
const problem = ref<{ title: string, detail: string }>();
async function save () {
  if (!type.value) return;
  problem.value = undefined;
  working.value = 'saving';
  try {
    await request('dataSource.save', {
      name: name.value.trim(),
      type: type.value.name,
      isNew: !saved.value,
      connection: changesOf(type.value.fields, connection, saved.value?.connection),
      settings: changesOf(type.value.settings, settings, saved.value?.settings),
    });
    saved.value = (await request('dataSource.list')).find((source) => source.name === name.value.trim());
    for (const field of type.value.fields) if (field.secret) delete connection[field.key];
    removed.clear();
    emit('saved');
  } catch (err) {
    problem.value = { title: "Couldn't save", detail: (err as Error).message };
    working.value = undefined;
    return;
  }
  working.value = 'testing';
  const result = await props.test(name.value.trim());
  working.value = undefined;
  if (result.problem) problem.value = { title: "Saved, but couldn't connect", detail: result.problem };
  else emit('close');
}

function pick (picked: string) {
  typeName.value = picked;
  picking.value = false;
}
async function chooseFile (key: string) {
  const file = await request('dataSource.chooseFile');
  if (file) connection[key] = file;
}
</script>

<template>
  <form class="flex min-h-0 flex-1 flex-col" @submit.prevent="save">
    <div class="min-h-0 flex-1 overflow-y-auto px-4 pt-2 pb-6">
      <FieldGroup>
        <Field>
          <FieldLabel for="ds-name">Name</FieldLabel>
          <Input id="ds-name" v-model="name" :readonly="!!saved" class="font-mono" autocomplete="off" spellcheck="false" placeholder="warehouse" required />
          <FieldDescription>{{ saved ? 'The name stays, because models refer to it' : "What a model's data_source_name refers to. It can't be changed later." }}</FieldDescription>
        </Field>

        <FieldSet v-if="picking">
          <FieldLegend variant="label">Type</FieldLegend>
          <div class="grid grid-cols-2 gap-2">
            <button
              v-for="each in DATA_SOURCE_TYPES"
              :key="each.name"
              type="button"
              class="flex h-11 items-center gap-2 rounded-lg border border-strong bg-default pr-3 pl-1.5 text-left hover:border-hover"
              @click="pick(each.name)"
            >
              <DataSourceLogo :type="each.name" /><span class="truncate">{{ each.label }}</span>
            </button>
          </div>
        </FieldSet>
        <Field v-else-if="type">
          <FieldTitle>Type</FieldTitle>
          <div class="flex h-11 items-center gap-2 rounded-lg border border-default bg-secondary-default pr-1.5 pl-1.5">
            <DataSourceLogo :type="type.name" /><span class="flex-1 truncate text-label">{{ type.label }}</span>
            <Button v-if="!saved" type="button" variant="ghost" aria-label="Change type" @click="picking = true">Change</Button>
          </div>
        </Field>

        <template v-if="type && !picking">
          <div v-for="row in rows" :key="`${type.name}.${row[0].key}`" class="grid items-start gap-4" :class="row.length > 1 ? 'grid-cols-[minmax(0,1fr)_6.5rem]' : ''">
            <Field v-for="field in row" :key="field.key">
              <FieldLabel :for="`ds-${field.key}`">{{ field.label }} <span v-if="!field.required" class="font-normal text-placeholder">optional</span></FieldLabel>
              <Textarea
                v-if="field.kind === 'multiline'"
                :id="`ds-${field.key}`"
                v-model="connection[field.key]"
                class="min-h-28 font-mono text-caption"
                :placeholder="isKept(field) ? '••••••••' : field.placeholder"
                :required="field.required && !isKept(field)"
                autocomplete="off"
                spellcheck="false"
              />
              <div v-else class="flex gap-2">
                <Input
                  :id="`ds-${field.key}`"
                  v-model="connection[field.key]"
                  :type="field.secret ? 'password' : 'text'"
                  :placeholder="isKept(field) ? '••••••••' : field.placeholder"
                  :required="field.required && !isKept(field)"
                  :autocomplete="field.secret ? 'new-password' : 'off'"
                  spellcheck="false"
                />
                <Button v-if="field.kind === 'file'" type="button" variant="outline" @click="chooseFile(field.key)">Choose…</Button>
              </div>
              <FieldDescription v-if="isKept(field)">
                Saved. Leave it blank to keep it<template v-if="!field.required">, or <button type="button" class="underline underline-offset-2 hover:text-default" @click="removed.add(field.key)">remove it</button></template>
              </FieldDescription>
              <FieldDescription v-else-if="removed.has(field.key)">
                Removed when you save. <button type="button" class="underline underline-offset-2 hover:text-default" @click="removed.delete(field.key)">Undo</button>
              </FieldDescription>
            </Field>
          </div>

          <Collapsible v-if="type.settings.length" v-model:open="advancedOpen" class="group/advanced flex flex-col gap-4">
            <CollapsibleTrigger class="flex items-center gap-1 self-start text-label text-weak hover:text-default">
              <ChevronRight class="size-4 transition-transform group-data-[state=open]/advanced:rotate-90" />Advanced
            </CollapsibleTrigger>
            <CollapsibleContent>
              <FieldGroup>
                <template v-for="setting in type.settings" :key="setting.key">
                  <Field v-if="applies(setting) && setting.kind === 'boolean'" orientation="horizontal">
                    <Switch :id="`ds-${setting.key}`" :model-value="settings[setting.key] === 'true'" @update:model-value="settings[setting.key] = $event ? 'true' : ''" />
                    <FieldContent>
                      <FieldLabel :for="`ds-${setting.key}`">{{ setting.label }}</FieldLabel>
                      <FieldDescription>{{ setting.summary }}</FieldDescription>
                    </FieldContent>
                  </Field>
                  <Field v-else-if="applies(setting)">
                    <FieldLabel :for="`ds-${setting.key}`">{{ setting.label }}</FieldLabel>
                    <Input :id="`ds-${setting.key}`" v-model="settings[setting.key]" :placeholder="setting.placeholder" autocomplete="off" spellcheck="false" />
                    <FieldDescription>{{ setting.summary }}</FieldDescription>
                  </Field>
                </template>
                <Field v-for="field in advancedFields" :key="field.key">
                  <FieldLabel :for="`ds-${field.key}`">{{ field.label }}</FieldLabel>
                  <Textarea :id="`ds-${field.key}`" v-model="connection[field.key]" class="min-h-28 font-mono text-caption" :placeholder="field.placeholder" autocomplete="off" spellcheck="false" />
                </Field>
              </FieldGroup>
            </CollapsibleContent>
          </Collapsible>
          <p class="text-caption text-weak">A value can refer to a variable, as in <code class="font-mono">${PG_PASSWORD}</code>, which anfra reads from the project's <code class="font-mono">.env</code></p>
        </template>
      </FieldGroup>
    </div>

    <footer class="flex flex-col gap-3 border-t border-default p-4">
      <Alert v-if="problem" variant="destructive">
        <CircleAlert />
        <AlertTitle>{{ problem.title }}</AlertTitle>
        <AlertDescription class="max-h-40 overflow-y-auto wrap-anywhere whitespace-pre-line">{{ problem.detail }}</AlertDescription>
      </Alert>
      <div class="flex justify-end gap-2">
        <Button type="button" variant="ghost" @click="emit('close')">{{ saved ? 'Close' : 'Cancel' }}</Button>
        <Button type="submit" :disabled="!type || picking || !!working"><Spinner v-if="working" />{{ working === 'testing' ? 'Testing…' : 'Save and test' }}</Button>
      </div>
    </footer>
  </form>
</template>
