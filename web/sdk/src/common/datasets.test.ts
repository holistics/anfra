import { describe, expect, it } from 'vitest';
import { resolveDatasets } from './datasets';
import { salesDataset } from '../app/testSupport';
import type { DatasetDescriptor } from './types';

const permissionsOf = (permissions: unknown) =>
  resolveDatasets({ sales: { ...salesDataset, permissions } as DatasetDescriptor }).sales.permissions;

describe('resolveDatasets', () => {
  it('allows everything a host leaves out', () => {
    expect(permissionsOf(undefined)).toEqual({ read: 'full', can_query: true });
    expect(permissionsOf({})).toEqual({ read: 'full', can_query: true });
  });

  it('keeps what a host sends', () => {
    expect(permissionsOf({ read: 'partial', can_query: false })).toEqual({ read: 'partial', can_query: false });
    expect(permissionsOf({ read: 'none', can_query: false })).toEqual({ read: 'none', can_query: false });
    expect(permissionsOf({ read: 'full', can_query: true })).toEqual({ read: 'full', can_query: true });
  });

  it('takes a read it does not know for partial, so a later value is not taken for full', () => {
    expect(permissionsOf({ read: 'summary' }).read).toBe('partial');
  });

  it('blocks queries only on an explicit false', () => {
    expect(permissionsOf({ can_query: 'no' }).can_query).toBe(true);
  });

  it('leaves the rest of the descriptor as the host sent it', () => {
    const { permissions: _, ...rest } = resolveDatasets({ sales: salesDataset }).sales;
    expect(rest).toEqual(salesDataset);
  });

  it('freezes the permissions and the map', () => {
    const datasets = resolveDatasets({ sales: salesDataset });
    expect(Object.isFrozen(datasets)).toBe(true);
    expect(Object.isFrozen(datasets.sales.permissions)).toBe(true);
  });
});
