/**
 * How the reader's changes reach a query: today, by rewriting its AQL's `dimensions { }` and handing
 * the result to `query.update`. This is the only place that knows it. If the change
 * ever moves to the Query Input (`input.dimensions`, docs/designs/breakdown.md), which leaves the AQL
 * as written, only this file changes. It must then clear the query's selection itself, which `update` does now.
 */
import type { Query } from '../../app/query';
import { addedIn, appliedAql, exploreAliases, type History } from './model';

/**
 * Give the query the history's changes, without running it. `note` says what they come to, for a
 * person; undefined when they come to nothing. Answers whether that changed anything.
 */
export function applyChanges (query: Query, history: History, note: string | undefined): boolean {
  const aql = appliedAql(history);
  if (aql === query.declaration.aql) return false;
  // The reader's sort stays, but not by a breakdown that is gone, which the result no longer has.
  const before = exploreAliases(query.declaration.aql);
  const after = exploreAliases(aql);
  const sort = query.sort.filter(({ field }) => !before.has(field) || after.has(field));
  query.update({ aql, sort, ...(note === undefined ? {} : { readerChange: { aql: history.original, note, added: addedIn(history) } }) });
  return true;
}
