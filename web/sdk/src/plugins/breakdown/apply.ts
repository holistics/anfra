/**
 * How the reader's changes reach a query: today, by rewriting its AQL's `dimensions { }` and handing
 * the result to `query.update`. This is the only place that knows it. The decided target is a Query
 * Input entry, `input.dimensions`, which leaves the AQL as written (docs/designs/breakdown.md); then
 * only this file changes. It must then clear the query's selection itself, which `update` does now.
 */
import type { Query } from '../../app/query';
import { appliedAql, exploreAliases, type History } from './model';

/** Give the query the history's changes, without running it. Answers whether that changed anything. */
export function applyChanges (query: Query, history: History): boolean {
  const before = query.declaration.aql;
  const aql = appliedAql(history);
  if (aql === before) return false;
  // A sort on a breakdown that is gone names a column the result no longer has.
  const kept = exploreAliases(aql);
  const gone = new Set([...exploreAliases(before)].filter((name) => !kept.has(name)));
  query.update({ aql, sort: query.sort.filter((sort) => !gone.has(sort.field)) });
  return true;
}
