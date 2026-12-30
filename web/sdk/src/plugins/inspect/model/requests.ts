/**
 * The request log: every call the frame makes through the host's plugins (its queries, exports,
 * lineage, renderings), recorded host-side with what the snapshots leave out, how long it took and
 * a few of its rows. `inspect`'s middleware fills one per mount.
 */
import type {
  BackendExportRequest,
  BackendLineageRequest,
  BackendQueryRequest,
  BackendQueryResult,
  ConditionValue,
  ExportFormatOptions,
  ExportResult,
  FieldSuggestionsRequest,
  InspectedApp,
  LineageResult,
  QueryCacheResult,
  QueryInput,
  QueryStamp,
} from '../../../common/types';
import { findApp } from '../../../common/names';
import { copyStamp } from '../../../common/endpoint';
import type { CallContext, Caller } from '../../../host/plugin';

/** The calls the log knows the shape of; any other is logged by its name, with its request as is. */
export type KnownCall = 'core.submitQuery' | 'core.fieldSuggestions' | 'export.query' | 'lineage.trace';

export interface RequestEntry {
  id: number;
  /** The call's full name, `<plugin>.<name>`: `core.submitQuery` for a query. */
  call: KnownCall | (string & {});
  /** The query the frame stamped it with: a query's run, page or export, or a plugin's variant of it. */
  stamp?: QueryStamp;
  /** Who made it: `frame`, or `plugin <name>` for a plugin's call made for the frame. */
  caller: string;
  /** The middleware it passed through before this log, by name, outermost first. */
  trace?: string[];
  /** When it was sent, as an ISO time. */
  at: string;
  /** Absent while pending. */
  durationMs?: number;
  status: 'pending' | 'ok' | 'error' | 'aborted';
  /** The dataset it queried; absent for a call that queries none. */
  dataset?: string;
  /** The query's declared AQL; filters, sorts, drills, its page and timezone are in `input`. */
  aql?: string;
  input?: QueryInput;
  bustCache?: boolean;
  /** For a run's later page or its export: no result cached before this time is used. */
  minCachedAt?: string;
  /** For an export: the file format asked for, its options and the file's name. */
  format?: string;
  formatOptions?: ExportFormatOptions;
  filename?: string;
  /** For a field suggestion: `model.field` and what was typed. */
  field?: string;
  q?: string;
  /** For lineage: the fields traced, as `parent.child`. */
  targets?: string[];
  /** For a call the log doesn't know: its request, as the frame sent it. */
  request?: unknown;
  fromCache?: boolean;
  /** What the cache did for a query or an export, as its answer said. */
  cache?: QueryCacheResult;
  numRows?: number;
  columns?: string[];
  /** The first rows, as the backend returned them, positional by `columns`. */
  preview?: unknown[][];
  error?: string;
}

export interface RequestLog {
  /** Oldest first. The same array until the log changes. */
  entries(): readonly RequestEntry[];
  subscribe (listener: () => void): () => void;
}

export interface RecordOptions {
  /** How many requests to keep; the oldest go first. */
  limit?: number;
  /** How many rows of each result to keep. */
  previewRows?: number;
}

/** A middleware's `handle`: records the call, then passes it on unchanged. */
export type RecordCall = (
  request: unknown,
  context: CallContext,
  next: (request?: unknown) => Promise<unknown>,
) => Promise<unknown>;

/** A log, and what fills it. */
export interface RequestRecorder {
  log: RequestLog;
  /**
   * Records one of the frame's calls, as a middleware's handle. The host page's own calls are
   * passed on unrecorded. The log fills whether or not anyone is inspecting.
   */
  record: RecordCall;
}

/** What the log keeps of a request, by call: what it asked. */
function describe (call: string, request: unknown): Partial<RequestEntry> {
  switch (call) {
    case 'core.submitQuery': {
      const r = request as BackendQueryRequest;
      return {
        dataset: r.dataset,
        aql: r.aql,
        input: r.input,
        bustCache: r.bustCache,
        minCachedAt: r.minCachedAt,
      };
    }
    case 'core.fieldSuggestions': {
      const r = request as FieldSuggestionsRequest;
      return { dataset: r.dataset, field: `${r.model}.${r.field}`, q: r.q };
    }
    case 'export.query': {
      const r = request as BackendExportRequest;
      return {
        dataset: r.dataset,
        aql: r.aql,
        input: r.input,
        minCachedAt: r.minCachedAt,
        format: r.format,
        formatOptions: r.formatOptions,
        filename: r.filename,
      };
    }
    case 'lineage.trace': {
      const r = request as BackendLineageRequest;
      return { targets: r.targets.map((t) => `${t.parent}.${t.child}`) };
    }
    case 'render.save':
      // Not the picture itself: a file the frame made, as big as it is.
      return { filename: (request as { filename?: string } | null)?.filename };
    default:
      return { request };
  }
}

/** What the log keeps of an answer, by call: how many rows, and the first of them. */
function summarize (call: string, result: unknown, previewRows: number): Partial<RequestEntry> {
  switch (call) {
    case 'core.submitQuery': {
      const r = result as BackendQueryResult;
      return {
        fromCache: r.debug?.fromCache,
        cache: r.debug?.cache,
        numRows: r.meta?.numRows ?? r.values.length,
        columns: r.columns.map((column) => column.name),
        preview: r.values.slice(0, previewRows),
      };
    }
    case 'core.fieldSuggestions':
      return { numRows: (result as ConditionValue[]).length };
    case 'export.query': {
      const r = result as ExportResult;
      return { numRows: r.rowCount, cache: r.cache };
    }
    case 'lineage.trace':
      return { numRows: (result as LineageResult).results.length };
    default:
      return {};
  }
}

const callerOf = (context: CallContext) =>
  context.caller.kind === 'plugin' ? `plugin ${context.caller.plugin}` : context.caller.kind;

/** A log for one mounted frame. Make it before the frame, so its first requests are in it. */
export function createRequestLog ({ limit = 200, previewRows = 20 }: RecordOptions = {}): RequestRecorder {
  let entries: readonly RequestEntry[] = [];
  let nextId = 1;
  const listeners = new Set<() => void>();
  // The entry of each call the frame started, by the origin its chain keeps.
  const started = new WeakMap<Caller, number>();
  // A listener that throws mustn't reach the frame's request.
  const changed = () => {
    for (const listener of listeners) {
      try {
        listener();
      } catch (err) {
        console.error(err);
      }
    }
  };
  const add = (entry: RequestEntry) => {
    entries = [...entries.slice(Math.max(0, entries.length - limit + 1)), entry];
    changed();
  };
  const settle = (id: number, patch: Partial<RequestEntry>) => {
    entries = entries.map((entry) => (entry.id === id ? { ...entry, ...patch } : entry));
    changed();
  };

  return {
    async record (request, context, next) {
      if (context.origin.kind === 'host') return next();
      const id = nextId++;
      const startedAt = performance.now();
      // A plugin's exploratory query says all that the frame's call to the plugin does, and more: the
      // log keeps one entry for the two.
      if (context.exploratory) {
        const outer = started.get(context.origin);
        entries = entries.filter((entry) => entry.id !== outer);
      } else if (context.caller === context.origin) {
        started.set(context.origin, id);
      }
      // The request is the frame's whatever the log makes of it: one it can't read is still sent.
      let details: Partial<RequestEntry> = {};
      try {
        details = describe(context.name, request);
      } catch (err) {
        console.error(err);
      }
      add({
        ...details,
        id,
        call: context.name,
        ...(context.stamp && { stamp: copyStamp(context.stamp) }),
        caller: callerOf(context),
        // A copy: the host keeps adding the middleware after this one.
        ...(context.trace.length > 1 && { trace: context.trace.slice(0, -1) }),
        at: new Date().toISOString(),
        status: 'pending',
      });
      const durationMs = () => Math.round(performance.now() - startedAt);
      let result: unknown;
      try {
        result = await next();
      } catch (err) {
        settle(id, {
          status: context.signal.aborted ? 'aborted' : 'error',
          durationMs: durationMs(),
          error: describeError(err),
        });
        throw err;
      }
      let summary: Partial<RequestEntry> = {};
      try {
        summary = summarize(context.name, result, previewRows);
      } catch (err) {
        console.error(err);
      }
      settle(id, { status: 'ok', durationMs: durationMs(), ...summary });
      return result;
    },
    log: {
      entries: () => entries,
      subscribe (listener) {
        listeners.add(listener);
        return () => listeners.delete(listener);
      },
    },
  };
}

/** A query a request is attributed to. */
export interface QueryRef {
  app: string;
  name: string;
  /** Which query of that name; absent from an older frame's stamp. */
  id?: number;
}

/** The query a request was stamped with, if any. */
export function queryOf (entry: Pick<RequestEntry, 'stamp'>): QueryRef | undefined {
  if (!entry.stamp) return undefined;
  const { app, query, id } = entry.stamp;
  return { app, name: query, ...(id !== undefined && { id }) };
}

/**
 * Whether the query a request was stamped with is still in its app: its name is there, and, when
 * both sides say, with the same id. A query removed and created again by its name is another one.
 */
export function isCurrent (ref: QueryRef, apps: readonly InspectedApp[]): boolean {
  const queries = findApp(apps, ref.app)?.queries ?? {};
  if (!Object.hasOwn(queries, ref.name)) return false;
  const { id } = queries[ref.name]!;
  return ref.id === undefined || id === undefined || ref.id === id;
}

/** A query its app removed, and the requests it made, newest first. */
export interface RemovedQuery {
  app: string;
  name: string;
  requests: { entry: RequestEntry }[];
}

/**
 * Each current query's requests, newest first, keyed `<app>/<name>`; the requests no query claims;
 * and the queries that have requests but are no longer in their app (removed), in the order first
 * seen, each name once. By the query the frame stamped each with, so a query's history survives
 * edits of its AQL, and a query created again by its name starts with none.
 */
export function attributeRequests (entries: readonly RequestEntry[], apps: readonly InspectedApp[]) {
  const byQuery = new Map<string, { entry: RequestEntry }[]>();
  const other: RequestEntry[] = [];
  const removed: RemovedQuery[] = [];
  const removedByKey = new Map<string, RemovedQuery>();
  for (let i = entries.length - 1; i >= 0; i--) {
    const entry = entries[i] as RequestEntry;
    const ref = queryOf(entry);
    if (!ref) {
      other.push(entry);
      continue;
    }
    const key = `${ref.app}/${ref.name}`;
    if (isCurrent(ref, apps)) {
      byQuery.set(key, [...(byQuery.get(key) ?? []), { entry }]);
      continue;
    }
    const gone = removedByKey.get(key);
    if (gone) {
      gone.requests.push({ entry });
      continue;
    }
    const query: RemovedQuery = { app: ref.app, name: ref.name, requests: [{ entry }] };
    removedByKey.set(key, query);
    removed.push(query);
  }
  return { byQuery, other, removed };
}

/** A failed call, as the request log shows it: an SDK error by its code, any other by its name. */
function describeError (err: unknown): string {
  if (!(err instanceof Error)) return String(err);
  const { code } = err as { code?: unknown };
  return `${typeof code === 'string' ? code : err.name}: ${err.message}`;
}
