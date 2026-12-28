<script setup lang="ts">
import {
  CircleAlert, CircleCheck, Ellipsis, Pencil, Plug, Plus, Trash2,
} from '@lucide/vue';
import { onMounted, reactive, ref } from 'vue';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import type { DataSource } from '../../bridge';
import { dataSourceType } from '../../dataSourceTypes';
import { Alert, AlertDescription } from '../components/ui/alert';
import {
  Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle,
} from '../components/ui/sheet';
import { Spinner } from '../components/ui/spinner';
import DataSourceForm from './DataSourceForm.vue';
import DataSourceLogo from './DataSourceLogo.vue';
import SettingsCard from './SettingsCard.vue';

const { request } = window.anfraDesktop;

const sources = ref<DataSource[]>();
const problem = ref<string>();
async function load () {
  try {
    sources.value = await request('dataSource.list');
    problem.value = undefined;
  } catch (err) {
    problem.value = (err as Error).message;
  }
}
onMounted(load);

/** The last test of each data source, by name. Without a result, it goes on. */
const tests = reactive<Record<string, { result?: { problem?: string } }>>({});
async function test (name: string) {
  const running: { result?: { problem?: string } } = reactive({});
  tests[name] = running;
  try {
    running.result = await request('dataSource.test', { name });
  } catch (err) {
    running.result = { problem: (err as Error).message };
  }
  return running.result;
}

const formOpen = ref(false);
/** The data source the form changes. Without one, it adds one. */
const editing = ref<DataSource>();
function openForm (source?: DataSource) {
  editing.value = source;
  formOpen.value = true;
}

async function remove (name: string) {
  try {
    await request('dataSource.delete', { name });
  } catch (err) {
    problem.value = (err as Error).message;
    return;
  }
  delete tests[name];
  await load();
}

/** What tells one database from another at a glance. */
function where ({ type, connection }: DataSource): string {
  const place = connection.path ?? connection.host ?? connection.project_id ?? connection.region;
  return [dataSourceType(type)?.label ?? type, place].filter(Boolean).join(' · ');
}
</script>

<template>
  <Alert v-if="problem" variant="destructive"><CircleAlert /><AlertDescription class="wrap-anywhere">{{ problem }}</AlertDescription></Alert>
  <SettingsCard v-if="sources">
    <li v-if="!sources.length" class="px-4 py-3 text-weak">No data sources yet. Add the database your models query.</li>
    <li v-for="source in sources" :key="source.name" class="flex flex-col gap-2 px-4 py-3">
      <div class="flex items-center gap-3">
        <DataSourceLogo :type="source.type" />
        <div class="min-w-0 flex-1">
          <p class="truncate font-mono text-label">{{ source.name }}</p>
          <p class="truncate text-caption text-weak">{{ where(source) }}</p>
        </div>
        <span v-if="tests[source.name]" role="status" class="flex items-center gap-1.5 text-caption">
          <template v-if="!tests[source.name].result"><Spinner class="size-3.5" />Testing</template>
          <span v-else-if="tests[source.name].result!.problem" class="flex items-center gap-1.5 text-danger-default"><CircleAlert class="size-3.5" />Couldn't connect</span>
          <span v-else class="flex items-center gap-1.5 text-success-default"><CircleCheck class="size-3.5" />Connected</span>
        </span>
        <DropdownMenu>
          <DropdownMenuTrigger as-child>
            <Button variant="ghost" size="icon" :aria-label="`Actions for ${source.name}`"><Ellipsis /></Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" class="min-w-44">
            <DropdownMenuItem :disabled="tests[source.name] && !tests[source.name].result" @select="test(source.name)"><Plug class="icon-weak" />Test connection</DropdownMenuItem>
            <DropdownMenuItem :disabled="!!source.readOnly" @select="openForm(source)"><Pencil class="icon-weak" />Edit</DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem variant="destructive" @select="remove(source.name)"><Trash2 />Delete</DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      <p v-if="source.readOnly" class="pl-11 text-caption text-weak">{{ source.readOnly }}</p>
      <p v-if="tests[source.name]?.result?.problem" class="pl-11 text-caption wrap-anywhere whitespace-pre-line text-danger-default">{{ tests[source.name].result!.problem }}</p>
    </li>
    <template #footer><Button variant="outline" @click="openForm()"><Plus />Add data source</Button></template>
  </SettingsCard>

  <Sheet v-model:open="formOpen">
    <SheetContent class="w-full gap-0 overflow-hidden data-[side=right]:sm:max-w-lg">
      <SheetHeader>
        <SheetTitle>{{ editing ? 'Edit data source' : 'Add data source' }}</SheetTitle>
        <SheetDescription>Kept in this project's <code class="font-mono">.anfra/data_sources.yml</code>, which Git ignores unless you changed that</SheetDescription>
      </SheetHeader>
      <DataSourceForm :existing="editing" :test="test" @saved="load" @close="formOpen = false" />
    </SheetContent>
  </Sheet>
</template>
