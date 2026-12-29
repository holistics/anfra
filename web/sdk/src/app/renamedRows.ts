/**
 * Rows whose columns a reader's change renamed. The definition's code may still read a column by the
 * name it wrote (`row.country` once Country became City), so a row answers to that name too, and the
 * console says once what to read instead. The old name isn't the row's own: `Object.keys(row)`,
 * `{ ...row }` and JSON have the result's columns only.
 */
import type { ColumnMeta, Row } from '../common/types';
import type { Query } from './query';

/** The names each query's code was already told about. */
const told = new WeakMap<Query, Set<string>>();

function tell (query: Query, before: string, after: string): void {
  const names = told.get(query) ?? new Set();
  told.set(query, names);
  if (names.has(before)) return;
  names.add(before);
  // eslint-disable-next-line no-console -- the author needs to see this the first time it happens
  console.warn(
    `[anfra-sdk] A row of '${query.name}' was read by the column '${before}', which a reader's change renamed to '${after}'. `
    + `The row still answers, but read row[query.column('${before}').name], so the chart follows the change.`,
  );
}

/**
 * Makes the empty row to fill for each of a result's rows. They share one prototype that has the old
 * names, so a row costs nothing extra; without renamed columns, a row is a plain object.
 */
export function rowMaker (query: Query, columns: readonly ColumnMeta[]): () => Record<string, unknown> {
  const own = new Set(columns.map((column) => column.name));
  const old = Object.entries(query.readerChange?.renamed ?? {}).filter(([before, after]) => !own.has(before) && own.has(after));
  if (!old.length) return () => ({});
  const shared = Object.defineProperties({}, Object.fromEntries(old.map(([before, after]) => [before, {
    get (this: Row) {
      tell(query, before, after);
      return this[after];
    },
    // Code that writes to the name gets a property of the row's own, as on a plain object.
    set (this: Row, value: unknown) {
      Object.defineProperty(this, before, {
        value, writable: true, enumerable: true, configurable: true,
      });
    },
  }])));
  return () => Object.create(shared) as Record<string, unknown>;
}
