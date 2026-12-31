/**
 * The breakdown runner: breaks an unusual bucket of a measure down by the fields the reader picked,
 * one query each, comparing the bucket with the one before it (./breakdown.ts), into the panel's
 * state. Also the reader's last picks, by dataset, until the page reloads.
 */
import type { FrameKernel } from '../../app/kernel';
import type { BackendQueryResult } from '../../common/types';
import { bucketEnd, periodTime } from './detect';
import { comparisonRequest } from './request';
import {
  comparisonOf, fieldCatalog, findField, isMeasureField, type Comparison,
} from './breakdown';
import { VARIANT } from './detection';
import type {
  ChartMeasure, MeasureCheck, QueryRecords,
} from './records';
import type { Breakdown } from './state';

/** What the runner needs from the panel controller. */
export interface BreakdownHooks {
  /** The last check of the measure; refused when it has none. */
  checkOf: (target: ChartMeasure) => MeasureCheck;
  /** Draw the query's panel again: a field's comparison came back. */
  redraw: (target: ChartMeasure) => void;
}

export type Breakdowns = ReturnType<typeof createBreakdowns>;

export function createBreakdowns (kernel: FrameKernel, records: QueryRecords, hooks: BreakdownHooks) {
  const { invalidRequest } = kernel.errors;
  /** The fields the reader last picked for each dataset, so the picker opens on them for its other charts and buckets. */
  const picks = new Map<string, string[]>();

  /** The fields the measure's chart can be broken down by. */
  const catalogOf = (check: MeasureCheck) => fieldCatalog(kernel.sdk.datasets[check.plan.scope.dataset], { time: check.plan.time, input: check.plan.scope.input });

  /** The bucket before `at` in the check's series, as the chart names it; refused when `at` is its first. */
  function previousOf (target: ChartMeasure, check: MeasureCheck, at: string): string {
    const index = check.rows.findIndex((row) => row.bucket === at);
    const previous = index > 0 ? check.rows[index - 1] : undefined;
    if (!previous) throw invalidRequest(`The check of query '${target.query.name}' has no ${check.plan.grain} before ${at} to compare it with.`, target.query.name);
    return previous.bucket;
  }

  /** One field of a breakdown: the measure in the bucket and the one before, by the field's values. */
  async function compare (target: ChartMeasure, at: string, field: string, signal: AbortSignal): Promise<Comparison> {
    const check = hooks.checkOf(target);
    const { query } = target;
    const { grain, time, scope } = check.plan;
    const found = findField(catalogOf(check), field);
    if (!found) throw invalidRequest(`Query '${query.name}' can't be broken down by ${JSON.stringify(field)}. Name one of its dataset's text fields, as model.field.`, query.name);
    const previousAt = previousOf(target, check, at);
    // A field the chart holds to one value (its filters changed since it was picked) has nothing to split.
    if (found.fixed) {
      return {
        field: found.id, label: found.label, previousAt, at, segments: [], fixed: found.fixed,
      };
    }
    const from = periodTime(previousAt);
    const start = periodTime(at);
    if (from === undefined || start === undefined) throw invalidRequest(`The check of query '${query.name}' names its ${grain}s in a way the breakdown can't read: ${at}.`, query.name);
    const answer = await kernel.call<BackendQueryResult>('anomalies.runQuery', comparisonRequest(scope, {
      time, grain, field: found.id, from, to: bucketEnd(start, grain), isMeasure: (id) => isMeasureField(kernel.sdk.datasets[scope.dataset], id),
    }), signal, { app: target.app.name, query: query.name, variant: VARIANT });
    return comparisonOf(answer, {
      field: found.id, label: found.label, previousAt, at,
    });
  }

  /** Break the measure's bucket down by each field, one query each, into the panel's state. */
  function run (target: ChartMeasure, at: string, fields: string[]): void {
    const findings = records.watchOf(target.query)?.checks.get(target.measure)?.findings;
    if (!findings) return;
    const state = records.panelStateOf(target.query, target.measure);
    state.breakdown?.controller.abort();
    const controller = new AbortController();
    const breakdown: Breakdown = {
      findings, at, fields, results: new Map(fields.map((field) => [field, { status: 'loading' }])), controller,
    };
    state.breakdown = breakdown;
    state.expanded.clear();
    hooks.redraw(target);
    for (const field of fields) {
      compare(target, at, field, controller.signal).then(
        (comparison) => { breakdown.results.set(field, { status: 'ready', comparison }); },
        (err: unknown) => {
          const message = err instanceof Error && err.message ? err.message : 'The comparison failed.';
          breakdown.results.set(field, { status: 'failed', message: `Couldn't compare by this field. ${message}` });
        },
      ).finally(() => {
        if (!controller.signal.aborted) hooks.redraw(target);
      });
    }
  }

  /** Take the bucket's breakdown off the panel, which offers Break down again. */
  function clear (target: ChartMeasure, at: string): void {
    const state = records.panelStateOf(target.query, target.measure);
    if (state.breakdown?.at !== at) return;
    state.breakdown.controller.abort();
    state.breakdown = undefined;
    state.opened.clear();
    state.expanded.clear();
    hooks.redraw(target);
  }

  /** The reader's last picks for the dataset; none before the first. */
  const picksOf = (dataset: string): readonly string[] => picks.get(dataset) ?? [];

  /** Keep the fields as the reader's last picks for the dataset. */
  const keepPicks = (dataset: string, fields: readonly string[]): void => { picks.set(dataset, [...fields]); };

  return { run, clear, picksOf, keepPicks, catalogOf };
}
