import { describe, expect, it } from 'vitest';
import type { ColumnMeta, DatasetDescriptor } from '../../common/types';
import { columnFormat, measureFormat } from './findings';

const dataset: DatasetDescriptor = {
  id: 'shop.sales',
  name: 'shop.sales',
  data_models: [{
    id: 'shop.orders',
    name: 'shop.orders',
    fields: [
      { name: 'total', type: 'number', is_custom_measure: true, format: '[$€]#,###0.00' },
      { name: 'count', type: 'number', is_custom_measure: true },
    ],
  }],
  metrics: [{ name: 'revenue', type: 'number', format: '[$$]#,###0' }],
};

const column = (overrides: Partial<ColumnMeta>): ColumnMeta => ({
  name: 'value', fieldName: 'value', label: 'Value', adhoc: false, isMeasure: true, ...overrides,
} as ColumnMeta);

describe('columnFormat', () => {
  it('takes a model field\'s format, or a metric\'s', () => {
    expect(columnFormat(dataset, column({ fieldName: 'total', modelId: 'shop.orders', expression: 'shop.orders.total' }))).toBe('[$€]#,###0.00');
    expect(columnFormat(dataset, column({ name: 'sales', fieldName: 'revenue', expression: 'revenue' }))).toBe('[$$]#,###0');
  });

  it('has none for a measure the query writes itself, a field with no format, or a dataset it doesn\'t know', () => {
    expect(columnFormat(dataset, column({ fieldName: 'revenue', adhoc: true }))).toBeUndefined();
    // As the core answers `sum(shop.orders.total)`: not adhoc, and named for the field inside it.
    expect(columnFormat(dataset, column({ fieldName: 'total', modelId: 'shop.orders', expression: 'sum(shop.orders.total)' }))).toBeUndefined();
    expect(columnFormat(dataset, column({ fieldName: 'count', modelId: 'shop.orders' }))).toBeUndefined();
    expect(columnFormat(undefined, column({ fieldName: 'revenue' }))).toBeUndefined();
  });
});

describe('measureFormat', () => {
  it('writes values and signed changes in the format', () => {
    const format = measureFormat('[$$]#,###0');
    expect(format.value(278322.17)).toBe('$278,322');
    expect(format.change(1234)).toBe('+$1,234');
    expect(format.change(-1234)).toBe('−$1,234');
  });

  it('writes plain numbers with no format, or one it can\'t read', () => {
    for (const format of [measureFormat(undefined), measureFormat('[>=1000]#,##0;0')]) {
      expect(format.value(278322.17)).toBe('278,322.17');
      expect(format.change(-56.5)).toBe('−56.5');
    }
  });
});
