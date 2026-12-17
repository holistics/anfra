import type { DatasetDescriptor, ResolvedDatasetDescriptor } from './types';

/**
 * The descriptors as readers see them, with each one's permissions filled in and frozen: a `read`
 * other than `full` or `none` counts as `partial`, so a value added later is not taken for full, and
 * only `can_query: false` blocks.
 */
export function resolveDatasets (
  datasets: Readonly<Record<string, DatasetDescriptor>>,
): Readonly<Record<string, ResolvedDatasetDescriptor>> {
  return Object.freeze(Object.fromEntries(
    Object.entries(datasets).map(([name, descriptor]) => [name, resolveDataset(descriptor)]),
  ));
}

function resolveDataset (descriptor: DatasetDescriptor): ResolvedDatasetDescriptor {
  const { read, can_query: canQuery } = descriptor.permissions ?? {};
  return {
    ...descriptor,
    permissions: Object.freeze({
      read: read === undefined || read === 'full' ? 'full' : read === 'none' ? 'none' : 'partial',
      can_query: canQuery !== false,
    }),
  };
}
