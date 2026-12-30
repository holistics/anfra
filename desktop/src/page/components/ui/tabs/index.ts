import type { VariantProps } from 'class-variance-authority';
import { cva } from 'class-variance-authority';

export { default as Tabs } from './Tabs.vue';
export { default as TabsContent } from './TabsContent.vue';
export { default as TabsList } from './TabsList.vue';
export { default as TabsTrigger } from './TabsTrigger.vue';

export const tabsListVariants = cva(
  'group/tabs-list inline-flex w-fit items-center justify-center rounded-lg p-0.75 text-weak group-data-[orientation=horizontal]/tabs:h-8 group-data-[orientation=vertical]/tabs:h-fit group-data-[orientation=vertical]/tabs:flex-col data-[variant=line]:rounded-none',
  {
    variants: {
      variant: {
        default: 'bg-fill-default',
        line: 'gap-1 bg-transparent',
      },
      // Small: a 24px list for a toggle in a dense row, its track 2px and its corner md (under 32px).
      size: {
        default: '',
        sm: 'rounded-md p-0.5 group-data-[orientation=horizontal]/tabs:h-6',
      },
    },
    defaultVariants: {
      variant: 'default',
      size: 'default',
    },
  },
);

export type TabsListVariants = VariantProps<typeof tabsListVariants>;
