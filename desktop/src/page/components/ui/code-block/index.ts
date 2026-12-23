import type { VariantProps } from 'class-variance-authority';
import { cva } from 'class-variance-authority';

export { default as CodeBlock } from './CodeBlock.vue';
export { default as CodeBlockContent } from './CodeBlockContent.vue';
export { default as CodeBlockCopyButton } from './CodeBlockCopyButton.vue';
export { default as CodeBlockLine } from './CodeBlockLine.vue';
export { default as CodeBlockToken } from './CodeBlockToken.vue';
export { highlightCode, loadHighlighter } from './highlighter';
export type { HighlightedToken } from './highlighter';
export { useHighlightedCode } from './useHighlightedCode';

export const codeBlockVariants = cva(
  'rounded-lg text-body data-[size=sm]:text-caption group/code-block relative flex w-full min-w-0 flex-col overflow-hidden',
  {
    variants: {
      variant: {
        default: 'border border-default text-default',
        destructive: 'border border-danger-default text-danger-default',
      },
    },
    defaultVariants: {
      variant: 'default',
    },
  },
);
export type CodeBlockVariants = VariantProps<typeof codeBlockVariants>;

export const codeBlockLineVariants = cva(
  '-mx-3 px-3 in-data-numbered:gap-x-3 before:min-w-6 before:text-end before:text-weak after:start-1 after:text-weak group-data-[size=sm]/code-block:-mx-2.5 group-data-[size=sm]/code-block:px-2.5 relative block min-h-lh after:absolute after:top-0 after:select-none in-data-numbered:col-span-2 in-data-numbered:grid in-data-numbered:grid-cols-subgrid in-data-numbered:[counter-increment:line] in-data-numbered:before:content-[counter(line)] in-data-numbered:before:select-none in-data-numbered:supports-[content:counter(line)_/_\'\']:before:content-[counter(line)_/_\'\']',
  {
    variants: {
      variant: {
        default: '',
        added: "bg-success-secondary-default after:text-success-default after:content-['+']",
        removed: "bg-danger-secondary-default after:text-danger-default after:content-['−']",
        highlighted: 'bg-secondary-default',
      },
    },
    defaultVariants: {
      variant: 'default',
    },
  },
);
export type CodeBlockLineVariants = VariantProps<typeof codeBlockLineVariants>;
