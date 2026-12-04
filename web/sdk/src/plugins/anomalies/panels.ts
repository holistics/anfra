/**
 * The panel controller: opens the Anomalies panel, a popover beside the chart in the frame's plugin
 * layer that the reader drags by its grip, drawn by the frame body (./panel.ts), on one measure of
 * a chart. It hands the panel what Details and Query & data show. Break down's field picker opens
 * as a modal in its place, since one popover or modal shows at a time, and the panel opens again as
 * it was, where the reader dropped it, when the modal closes.
 */
import type { FrameKernel } from '../../app/kernel';
import type { PopoverInput } from '../../app/menu';
import type { DropPlace } from '../../app/ui/body';
import type { App } from '../../app/app';
import type { Query } from '../../app/query';
import type { BackendQueryResult, StructureNode } from '../../common/types';
import { periodLabel } from './findings';
import { explain, type Explanation } from './explain';
import { findField } from './breakdown';
import type bodyExports from './body';
import type { PanelInput } from './panel';
import type { QueryData } from './queryView';
import { createBreakdowns } from './breakdowns';
import type { Detections } from './detection';
import type {
  ChartMeasure, MeasureCheck, QueryRecords, Watch,
} from './records';

/** What the frame body draws: the panel, and the modals it opens. */
type Body = typeof bodyExports;

/**
 * When a check ran, its rows and how long it took, as Query & data says it: "Ran at 4:48
 * PM · 104 rows · 0.1 s"; and for a check of several measures, that one query checked them all,
 * so its SQL is theirs too.
 */
function ranLine (answer: BackendQueryResult, rows: number, measures = 1): string {
  const { debug } = answer;
  const parts = [];
  if (debug?.executedAt) parts.push(`Ran at ${new Date(debug.executedAt).toLocaleTimeString('en-US', { hour: 'numeric', minute: '2-digit' })}`);
  parts.push(`${rows} ${rows === 1 ? 'row' : 'rows'}`);
  if (debug?.timings) parts.push(`${(debug.timings.endMs / 1000).toFixed(1)} s`);
  if (debug?.fromCache) parts.push('from cache');
  if (measures > 1) parts.push(`checked with ${measures - 1} other ${measures === 2 ? 'measure' : 'measures'} in one query`);
  return parts.join(' · ');
}

/** The panel on screen: what it shows, and how to close it. `replacing`: the field picker, or the panel of another measure, is opening in its place. */
interface ShownPanel {
  target: ChartMeasure;
  close: () => void;
  replacing: boolean;
}

/** Where the reader dropped a query's panel by its grip: it opens there again until the reader closes it. */
interface Dropped {
  query: Query;
  place: DropPlace;
}

export type Panels = ReturnType<typeof createPanels>;

export function createPanels (kernel: FrameKernel, records: QueryRecords, detections: Detections) {
  const realm = (kernel.window.document.defaultView ?? kernel.window) as Window & typeof globalThis;
  const { invalidRequest } = kernel.errors;
  const warn = (what: string, err: unknown) => realm.console?.warn(`anfra: anomalies: ${what}:`, err);

  let shown: ShownPanel | undefined;
  let dropped: Dropped | undefined;
  /** Counts what the plugin opens, so a modal closing reopens the panel only when nothing of the plugin's opened since. */
  let opens = 0;

  /** Draw the query's panel again, when one is drawn. */
  function redraw (query: Query): void {
    records.of(query).panelListeners.forEach((listener) => {
      try { listener(); } catch (err) { warn('the panel failed to draw', err); }
    });
  }

  /** The last check of the measure, for the panel's modals; refused when it has none. */
  function checkOf ({ query, measure }: ChartMeasure): MeasureCheck {
    const check = records.watchOf(query)?.checks.get(measure);
    if (!check) throw invalidRequest(`Query '${query.name}' has no anomaly check of '${measure}' to show.`, query.name);
    return check;
  }

  const breakdowns = createBreakdowns(kernel, records, { checkOf, redraw: ({ query }) => redraw(query) });

  /**
   * Where the panel opens, as Ask AI's card does (anfra-host-example): beside the chart's block, or
   * the chart itself when it is in none, following it as the page scrolls. The frame's top right
   * corner when the page doesn't mark the query.
   */
  function anchorOf (app: App, query: Query): PopoverInput['anchor'] {
    const structure = kernel.structure();
    const find = (nodes: readonly StructureNode[], ancestors: StructureNode[]): { node: StructureNode, ancestors: StructureNode[] } | undefined => {
      for (const node of nodes) {
        if (node.kind === 'query' && node.app === app.index && node.name === query.name && node.problems.length === 0) return { node, ancestors };
        const found = find(node.children, [...ancestors, node]);
        if (found) return found;
      }
      return undefined;
    };
    const found = find(structure.nodes, []);
    if (!found) return { x: realm.innerWidth - 8, y: 8 };
    const blockAt = found.ancestors.map((node) => node.kind).lastIndexOf('block');
    const node = blockAt >= 0 ? found.ancestors[blockAt] : found.node;
    const ancestors = blockAt >= 0 ? found.ancestors.slice(0, blockAt) : found.ancestors;
    const { x, y, width, height } = structure.elements.get(node.key)!.getBoundingClientRect();
    return {
      kind: 'node', node: { ...node, children: [] }, ancestors: ancestors.map((ancestor) => ({ ...ancestor, children: [] })), rect: { x, y, width, height },
    };
  }

  /**
   * Open the panel on the query's shown measure: at `at`, an unusual bucket's period; at its list for
   * null; as it was for `keep`. Already open on the measure, it shows the bucket asked for; open on
   * another measure of the query, it opens again on this one. Whether it opened.
   */
  async function open (app: App, query: Query, at: string | null | 'keep'): Promise<boolean> {
    const watch = records.watchOf(query);
    if (!watch?.checks.size) return false;
    const target: ChartMeasure = { app, query, measure: detections.shownMeasureOf(watch) };
    const state = records.panelStateOf(query, target.measure);
    if (at !== 'keep') state.selected = at ?? undefined;
    if (shown?.target.query === query && shown.target.measure === target.measure) {
      redraw(query);
      return true;
    }
    if (shown?.target.query === query) {
      shown.replacing = true;
      shown.close();
    }
    const body = await kernel.body<Body>();
    if (!records.watchOf(query)?.checks.has(target.measure)) return false;
    opens += 1;
    const entry: ShownPanel = { target, close: () => {}, replacing: false };
    shown = entry;
    const opened = await kernel.popover({
      about: { app: app.index, query: query.name },
      anchor: anchorOf(app, query),
      grip: true,
      ...(dropped?.query === query ? { dropped: dropped.place } : {}),
      onDrop: (place) => { dropped = { query, place }; },
      mount: (root) => body.panel(root, inputOf(target)),
      onClose: () => {
        if (shown === entry) shown = undefined;
        // The reader closed it, not the field picker: the chart has no bucket open, and the panel
        // opens beside the chart again next time.
        if (!entry.replacing) {
          detections.highlight(query, null);
          if (dropped?.query === query) dropped = undefined;
        }
      },
    });
    entry.close = opened.close;
    if (shown !== entry) opened.close();
    return true;
  }

  /** Open a modal in the panel's place, and the panel again, as it was, once the modal closes. */
  async function overPanel ({ app, query }: ChartMeasure, openModal: (reopen: () => void) => Promise<unknown>): Promise<void> {
    if (shown?.target.query === query) shown.replacing = true;
    opens += 1;
    const mine = opens;
    await openModal(() => {
      if (opens === mine && records.watchOf(query)) open(app, query, 'keep').catch((err: unknown) => warn('the panel did not open again', err));
    });
  }

  /** Details: how the bucket was flagged, with its own numbers; undefined when the check has no judgement of it. */
  function explanationOf (target: ChartMeasure, at: string): Explanation | undefined {
    const check = checkOf(target);
    return explain(check.rows, at, {
      grain: check.plan.grain, measureLabel: check.findings.measureLabel, k: check.detection.k, nonNegative: check.detection.nonNegative,
    });
  }

  /** Query & data: the check's rows, its AQL and its SQL. */
  function queryDataOf (target: ChartMeasure, at: string): QueryData {
    const check = checkOf(target);
    const { measureLabel } = check.findings;
    const { grain, request } = check.plan;
    const grainName = `${grain[0].toUpperCase()}${grain.slice(1)}`;
    return {
      measureLabel,
      at,
      columns: [
        { name: 'bucket', label: grainName }, { name: 'actual', label: measureLabel }, { name: 'expected', label: 'Expected' },
        { name: 'lower_bound', label: 'Lower bound' }, { name: 'upper_bound', label: 'Upper bound' }, { name: 'z_score', label: 'Usual swings off' },
        { name: 'verdict', label: 'Verdict' },
      ],
      rows: check.rows.map((row) => [row.bucket, row.actual, row.expected, row.lower, row.upper, row.z, row.verdict]),
      // The measure's own query: with others, its part of the one that ran, which the SQL is of.
      aql: check.checkedTogether > 1 ? request.aql : check.answer.debug?.executedAql ?? request.aql,
      ...(check.answer.debug?.executedSql ? { sql: check.answer.debug.executedSql } : {}),
      label: (bucket) => periodLabel(bucket, grain),
      ran: ranLine(check.answer, check.rows.length, check.checkedTogether),
    };
  }

  /** "Break down": pick the fields in a modal, ticked as last time, then break the bucket down by them. */
  async function breakDown (target: ChartMeasure, at: string): Promise<void> {
    const check = checkOf(target);
    const { dataset } = check.plan.scope;
    const catalog = breakdowns.catalogOf(check);
    const [body, picked] = await Promise.all([kernel.body<Body>(), breakdowns.picksOf(dataset)]);
    let modal: { close: () => void } | undefined;
    let answered = false;
    const done = (fields: string[] | null) => {
      if (answered) return;
      answered = true;
      if (fields && fields.length > 0) {
        breakdowns.picksOf(dataset, fields).catch(() => {});
        breakdowns.run(target, at, fields);
      }
      modal?.close();
    };
    await overPanel(target, async (reopen) => {
      modal = await kernel.modal({
        title: 'Choose fields to break down by',
        size: 'md',
        about: { app: target.app.index, query: target.query.name },
        mount: (root) => body.fieldPicker(root, {
          catalog,
          picked: picked.filter((id) => !!findField(catalog, id) && !findField(catalog, id)!.fixed),
          done,
        }),
        onClose: () => {
          done(null);
          reopen();
        },
      });
      if (answered) modal.close();
    });
  }

  /** What the panel is given for one measure of a chart: its findings and state, and these actions on them. */
  function inputOf (target: ChartMeasure): PanelInput {
    const { app, query, measure } = target;
    const failed = (what: string) => (err: unknown) => warn(`${what} failed`, err);
    const record = records.of(query);
    return {
      findings: () => records.watchOf(query)?.checks.get(measure)?.findings,
      chart: { query: query.name, timeField: records.watchOf(query)?.checks.get(measure)?.plan.time },
      app: () => {
        try { return app.toInspectJSON(); } catch { return undefined; }
      },
      state: records.panelStateOf(query, measure),
      subscribe: (listener) => {
        record.panelListeners.add(listener);
        return () => { record.panelListeners.delete(listener); };
      },
      highlight: (at) => detections.highlight(query, at === null ? null : { measure, at }),
      explanation: (at) => explanationOf(target, at),
      queryData: (at) => queryDataOf(target, at),
      breakDown: (at) => { breakDown(target, at).catch(failed('Break down')); },
      run: (at, fields) => breakdowns.run(target, at, fields),
      measures: () => {
        const watch = records.watchOf(query);
        if (!watch) return [];
        return watch.measures.flatMap((name) => {
          const check = watch.checks.get(name);
          return check ? [{ measure: name, label: check.findings.measureLabel }] : [];
        });
      },
      showMeasure: (name) => {
        const watch = records.watchOf(query);
        if (!watch?.checks.has(name)) return;
        detections.showMeasure(query, watch, name);
        open(app, query, null).catch(failed('Showing another measure'));
      },
    };
  }

  /** A check of the query finished: a panel on a measure no longer checked closes, and one still checked draws again. */
  function checked (query: Query, watch: Watch): void {
    if (shown?.target.query === query && !watch.checks.has(shown.target.measure)) shown.close();
    redraw(query);
  }

  /** Detection on the query went off: its panel closes. */
  function stopped (query: Query): void {
    if (shown?.target.query === query) shown.close();
  }

  return { open, checked, stopped };
}
