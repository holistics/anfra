<script setup lang="ts">
// Picks a time zone from the ones the browser knows. anfra takes others too, such as Etc/UTC, so what is typed can
// be picked as it is, and anfra checks it.
import { Check, ChevronsUpDown } from '@lucide/vue';
import { computed, ref } from 'vue';
import { PopoverTrigger } from 'reka-ui';
import { Button } from '@/components/ui/button';
import {
  Command, CommandGroup, CommandInput, CommandItem, CommandList,
} from '@/components/ui/command';
import { Popover, PopoverContent } from '@/components/ui/popover';

defineProps<{ id: string, value: string, disabled: boolean }>();
const emit = defineEmits<{ change: [zone: string] }>();

const ZONES = Intl.supportedValuesOf('timeZone');
const open = ref(false);
const typed = ref('');
const unlisted = computed(() => (ZONES.includes(typed.value.trim()) ? '' : typed.value.trim()));

function pick (zone: string) {
  open.value = false;
  typed.value = '';
  emit('change', zone);
}
</script>

<template>
  <Popover v-model:open="open">
    <PopoverTrigger as-child>
      <Button :id="id" variant="outline" class="w-full justify-between font-normal" :disabled="disabled">
        <span class="truncate">{{ value }}</span><ChevronsUpDown class="icon-weak" />
      </Button>
    </PopoverTrigger>
    <PopoverContent align="end" class="w-64 p-0">
      <Command>
        <CommandInput placeholder="Search time zones" @input="typed = ($event.target as HTMLInputElement).value" />
        <CommandList class="max-h-64">
          <CommandGroup>
            <CommandItem v-if="unlisted" :value="`unlisted:${unlisted}`" @select="pick(unlisted)">Use “{{ unlisted }}”</CommandItem>
            <CommandItem v-for="zone in ZONES" :key="zone" :value="zone" @select="pick(zone)">
              <span class="min-w-0 flex-1 truncate">{{ zone }}</span><Check v-if="zone === value" class="icon-weak" />
            </CommandItem>
          </CommandGroup>
        </CommandList>
      </Command>
    </PopoverContent>
  </Popover>
</template>
