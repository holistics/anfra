/**
 * How the reader's changes reach a query: today, by rewriting its AQL's `dimensions { }` and handing
 * the result to `query.update`. This is the only place that knows it. The decided target is a Query
 * Input entry, `input.dimensions`, which leaves the AQL as written (docs/designs/breakdown.md); then
 * only this file changes. It must then clear the query's selection itself, which `update` does now.
 */
import type { Query } from '../../app/query';
import type { SlotDeclaration } from '../../common/types';
import { appliedAql, exploreAliases, namedByField, type History } from './model';

/**
 * Give the query the history's changes, without running it. `slots` are its chart's; `note` says what they come to, for a
 * person; undefined when they come to nothing. Answers whether that changed anything.
 */
export function applyChanges (query: Query, history: History, slots: readonly SlotDeclaration[] | undefined, note: string | undefined): boolean {
  const measures = (query.result?.columns ?? []).filter((column) => column.isMeasure).map((column) => column.name);
  const { aql, renamed } = namedByField(history, slots, measures);
  if (aql === query.declaration.aql) return false;
  // The reader's sort goes by the names the columns had until now. One on a breakdown that is gone
  // names a column the result no longer has.
  const before = new Map(Object.entries(query.readerChange?.renamed ?? {}).map(([name, current]) => [current, name]));
  const kept = exploreAliases(appliedAql(history));
  const breakdowns = exploreAliases(query.declaration.aql);
  const sort = query.sort
    .map((each) => ({ ...each, was: each.field, field: before.get(each.field) ?? each.field }))
    .filter((each) => !breakdowns.has(each.was) || kept.has(each.field))
    .map(({ was: _was, ...each }) => each);
  query.update({ aql, sort, ...(note === undefined ? {} : { readerChange: { aql: history.original, note, renamed } }) });
  return true;
}
