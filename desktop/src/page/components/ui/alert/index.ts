import type { VariantProps } from 'class-variance-authority';
import { cva } from 'class-variance-authority';

export { default as Alert } from './Alert.vue';
export { default as AlertAction } from './AlertAction.vue';
export { default as AlertDescription } from './AlertDescription.vue';
export { default as AlertTitle } from './AlertTitle.vue';

export const alertVariants = cva(
  'group/alert relative grid w-full gap-0.5 rounded-xl border px-2.5 py-2 text-left text-body has-data-[slot=alert-action]:relative has-data-[slot=alert-action]:pr-18 has-[>svg]:grid-cols-[auto_1fr] has-[>svg]:gap-x-2 *:[svg]:row-span-2 *:[svg]:translate-y-0.5 *:[svg:not([class*=size-])]:size-4',
  {
    variants: {
      variant: {
        default: 'border-default bg-info-secondary-default text-default *:[svg]:icon-info-default',
        destructive:
          'border-danger-default bg-danger-secondary-default text-default *:[svg]:icon-danger-default',
        warning:
          'border-warning-default bg-warning-secondary-default text-default *:[svg]:icon-warning-default',
        success:
          'border-success-default bg-success-secondary-default text-default *:[svg]:icon-success-default',
      },
    },
    defaultVariants: {
      variant: 'default',
    },
  },
);

export type AlertVariants = VariantProps<typeof alertVariants>;
