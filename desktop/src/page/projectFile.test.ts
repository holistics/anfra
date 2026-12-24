import { expect, it } from 'vitest';
import { projectFile } from './projectFile';

it.each([
  ['file:///work/sales/apps/a%20b.html', 'apps/a b.html'],
  ['file:///work/sales/datasets/shop.dataset.aml#L7-L13', 'datasets/shop.dataset.aml'],
  ['/work/sales/wiki/metrics.md:12:3', 'wiki/metrics.md'],
  ['./apps/a.html', 'apps/a.html'],
  ['file:///work/sales-2/a.html', undefined],
  ['file:///work/sales/../secret', undefined],
  ['../secret', undefined],
  ['file://server/share/a.html', undefined],
  ['mailto:a@b.c', undefined],
  ['', undefined],
])('reads %s as %s', (href, file) => {
  expect(projectFile(href, '/work/sales')).toBe(file);
});
