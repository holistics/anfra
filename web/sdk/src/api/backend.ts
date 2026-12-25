import { DataAppError, connectionFailed, invalidRequest } from '../common/errors';
import type {
  Backend, BackendExportRequest, BackendLineageRequest, BackendQueryRequest, BackendQueryResult, ColumnMeta, ConditionValue,
  DatasetDescriptor, ExportResult, FieldSuggestionsRequest, LineageResult, QueryCacheResult, QueryStamp,
} from '../common/types';
import { coreClient, type CoreClient } from './client';
import type { components } from './schema';
import { toSdkError, type ApiErrorBody } from './errors';
import { readEvents } from './stream';

type QueryRequestParams = components['schemas']['QueryRequestParams'];
type QueryResultColumn = components['schemas']['QueryResultColumn'];
type QueryExportRequestParams = components['schemas']['QueryExportRequestParams'];
type CallOrigin = components['schemas']['CallOrigin'];
type DataAppCall = components['schemas']['DataAppCall'];
type QueryResult = components['schemas']['QueryResult'];
type CacheOptions = components['schemas']['CacheOptions'];
type CacheResult = components['schemas']['CacheResult'];
type QueryEvent = components['schemas']['QueryCompiled'] | components['schemas']['QueryWarehouse'] | components['schemas']['QueryHeader']
  | components['schemas']['QueryRecords'] | components['schemas']['QuerySummary']
  | components['schemas']['StreamStart'] | components['schemas']['StreamStatus'];

/** Names joined by dots, such as a model's fqn: what may be spliced into AQL unquoted. */
const IDENTIFIERS = /^[A-Za-z_]\w*(\.[A-Za-z_]\w*)*$/;

/** How many values a filter control is offered at most. */
export const SUGGESTION_LIMIT = 100;

export interface CoreApiBackendOptions {
  /**
   * The datasets the frame was provisioned with. Field suggestions splice a field into AQL, so they
   * only run for a field one of these defines, or a plain name in one the reader can't see.
   */
  datasets?: Record<string, DatasetDescriptor>;
  /**
   * The Data App whose page the backend serves: its id, its path in the repo such as
   * `apps/sales.html`. Its calls then say where they started (`call_origin.data_app`): the app,
   * which the server holds to the datasets its definition lists, and the query or filter control
   * each is for, as the frame stamps it. The second is only for showing and logging the call, since
   * the frame may say anything.
   */
  dataApp?: { id: string };
}

/**
 * Where a call started: none without a Data App. The Data App is named whatever the frame says the
 * call is for, since the host holds the call to the datasets that Data App lists: app code could
 * otherwise leave the rest out to escape them.
 */
function callOrigin (dataApp: { id: string } | undefined, part: Omit<DataAppCall, 'id'> = {}): CallOrigin | undefined {
  return dataApp ? { data_app: { id: dataApp.id, ...part } } : undefined;
}

/** The app in the Data App that a call is for, by its name: left out for the app without one. */
const fromApp = (app: string): Pick<DataAppCall, 'app'> => (app ? { app } : {});

/** A query's or an export's, with the query the frame stamped it with, if any. */
function queryOrigin (dataApp: { id: string } | undefined, stamp: QueryStamp | undefined): CallOrigin | undefined {
  return callOrigin(dataApp, stamp && { ...fromApp(stamp.app), query: stamp.query });
}

function isAbort (err: unknown): boolean {
  return err instanceof Error && err.name === 'AbortError';
}

/**
 * The core.query request params a Backend request is: the AQL, its dataset and its input; and how
 * it uses the query cache, when it asks for something other than the default.
 */
export function toQueryRequestParams (request: BackendQueryRequest, origin?: CallOrigin): QueryRequestParams {
  const cache = toCacheOptions(request);
  return {
    query: request.aql,
    dataset: request.dataset,
    input: request.input,
    ...(cache ? { cache } : {}),
    ...(origin ? { call_origin: origin } : {}),
  };
}

/** The cache options a request asks for, or none for the default: the repo's cache duration. */
function toCacheOptions ({ cacheDuration, bustCache, minCachedAt }: { cacheDuration?: string, bustCache?: boolean, minCachedAt?: string }): CacheOptions | undefined {
  if (!cacheDuration && !bustCache && !minCachedAt) return undefined;
  return {
    ...(cacheDuration ? { duration: cacheDuration } : {}),
    ...(bustCache ? { refresh: true } : {}),
    ...(minCachedAt ? { min_cached_at: minCachedAt } : {}),
  };
}

/** What the query cache did, as a Data App reads it. */
function toCacheResult (cache: CacheResult): QueryCacheResult {
  return {
    hit: cache.hit,
    ...(cache.cached_at ? { cachedAt: new Date(cache.cached_at) } : {}),
    ...(cache.expires_at ? { expiresAt: new Date(cache.expires_at) } : {}),
    ...(cache.key ? { key: cache.key } : {}),
    ...(cache.warning ? { warning: { code: cache.warning.code, message: cache.warning.message } } : {}),
  };
}

/** The core.query.export request params an export request is: the query as a run sends it, every row, and the file. */
export function toExportRequestParams (request: BackendExportRequest, origin?: CallOrigin): QueryExportRequestParams {
  const cache = toCacheOptions(request);
  return {
    query: request.aql,
    dataset: request.dataset,
    input: request.input,
    ...(cache ? { cache } : {}),
    ...(origin ? { call_origin: origin } : {}),
    // The server names its formats; one it does not know it refuses, with a message the author sees.
    ...(request.format ? { format: request.format as QueryExportRequestParams['format'] } : {}),
    ...(request.formatOptions ? { format_options: request.formatOptions } : {}),
    ...(request.filename ? { filename: request.filename } : {}),
  };
}

/**
 * The API's columns as a Data App takes them, their types required. The API's column leaves them
 * out where nothing can say them (a SQL query, a query not yet run), but a Data App's query is an
 * explore that ran, whose every column has them: one without is a server older than this SDK, and
 * a Data App deciding by `typeof` instead would be wrong in silence.
 */
function toColumns (columns: QueryResultColumn[]): ColumnMeta[] {
  return columns.map((column) => {
    const { semantic_type: semanticType, arrow_type: arrowType, db_type: dbType } = column;
    if (semanticType === undefined || arrowType === undefined || dbType === undefined) {
      throw new DataAppError({
        code: 'internal_server_error',
        scope: 'server',
        message: `The server answered column '${column.name}' without its types (semantic_type, arrow_type, db_type), `
          + 'which a Data App decides by: the server is older than this SDK.',
      });
    }
    return { ...column, semantic_type: semanticType, arrow_type: arrowType, db_type: dbType };
  });
}

/** A call's answer, or the SDK error its failure is. */
async function callCoreAPI<T> (call: () => Promise<{ data?: T, error?: unknown, response: Response }>): Promise<T> {
  let result;
  try {
    result = await call();
  } catch (err) {
    if (isAbort(err)) throw err;
    throw connectionFailed(`The server could not be reached: ${(err as Error).message}`);
  }
  const { data, error, response } = result;
  if (!data) throw toSdkError(response.status, (error as { error?: ApiErrorBody } | undefined)?.error);
  return data;
}

/**
 * A query, streamed (`Accept: application/x-ndjson`), gathered as it arrives into the page's
 * shape: the page with `input.pagination`, and every row without — which one JSON answer, a page, cannot
 * carry. Every query goes this way, so there is one path; the server holds one batch at a time.
 */
async function runQuery (client: CoreClient, body: QueryRequestParams, signal: AbortSignal): Promise<QueryResult> {
  const stream = await callCoreAPI(() => client.POST('/core.query', {
    body, signal, parseAs: 'stream', headers: { Accept: 'application/x-ndjson' },
  }));
  if (!stream) throw connectionFailed('The server answered the query with no body.');
  const result: QueryResult = { sql: '', columns: [], result: { fields: [], records: [] }, has_more: false, timings: { steps: [], end_ms: 0 } };
  try {
    await readEvents<QueryEvent>(stream, (event) => {
      switch (event.type) {
        case 'compiled':
          result.sql = event.sql;
          if (event.aql) result.aql = event.aql;
          if (event.input) result.input = event.input;
          break;
        case 'header':
          result.columns = event.columns;
          result.result.fields = event.fields;
          break;
        case 'rows':
          for (const row of event.records) result.result.records.push(row);
          break;
        case 'summary':
          result.has_more = event.has_more;
          if (event.pivot) result.pivot = event.pivot;
          result.timings = event.timings;
          if (event.cache) result.cache = event.cache;
          break;
      }
    });
  } catch (err) {
    if (isAbort(err) || !(err instanceof Error) || err.name !== 'TypeError') throw err;
    throw connectionFailed(`The connection to the server failed: ${err.message}`);
  }
  return result;
}

/**
 * A Backend over the core API: a Data App's queries as `core.query`, its field suggestions as one
 * `core.query` too, its exports as `core.query.export`, and its lineage as `core.lineage`. The same on
 * every host: `/api` on `anfra serve`, `/api/o/{org}` on anfra-cloud. A host's page uses it; a Data App's frame never does.
 */
export function coreApiBackend (base: string | CoreClient, options: CoreApiBackendOptions = {}): Backend {
  const client = typeof base === 'string' ? coreClient(base) : base;

  return {
    async submitQuery (request: BackendQueryRequest, signal: AbortSignal, stamp?: QueryStamp): Promise<BackendQueryResult> {
      const data = await runQuery(client, toQueryRequestParams(request, queryOrigin(options.dataApp, stamp)), signal);
      const values = data.result.records;
      const { pagination } = request.input;
      const cache = data.cache ? toCacheResult(data.cache) : undefined;
      return {
        columns: toColumns(data.columns),
        values,
        meta: {
          ...(pagination ? { page: pagination.page, pageSize: pagination.pageSize, hasMore: data.has_more } : {}),
          ...(data.pivot ? { pivot: { rows: data.pivot.rows, columns: data.pivot.columns } } : {}),
          numRows: values.length,
        },
        debug: {
          ...(data.aql ? { executedAql: data.aql } : {}),
          // Absent when the server leaves it out for this reader.
          ...(data.sql ? { executedSql: data.sql } : {}),
          fromCache: cache?.hit ?? false,
          timings: {
            steps: data.timings.steps.map((s) => ({ step: s.step, startMs: s.start_ms })),
            endMs: data.timings.end_ms,
          },
          // A hit's rows were read when they were cached, not now.
          executedAt: cache?.hit && cache.cachedAt ? cache.cachedAt : new Date(),
          ...(cache ? { cache } : {}),
        },
        // The input as it ran: the one sent, with the seeds the server generated for it. The rest
        // the server answers with is what was sent, or its defaults, which a replay needn't send.
        ...(data.input?.seeds ? { input: { ...request.input, seeds: data.input.seeds } } : {}),
      };
    },

    /**
     * A field-backed filter's values: one distinct-values explore, sorted, capped, narrowed for a
     * text field by what the reader typed (as a Query Input value, never spliced). Only strings,
     * numbers and booleans come back.
     */
    async fieldSuggestions (request: FieldSuggestionsRequest, signal: AbortSignal): Promise<ConditionValue[]> {
      const dataset = options.datasets?.[request.dataset];
      const model = dataset?.data_models.find((m) => m.name === request.model);
      // A dataset the reader can't see has no fields to check against. The name is spliced into the
      // query, so it must still be a name.
      const unseen = dataset?.permissions?.read === 'none' && IDENTIFIERS.test(request.model) && IDENTIFIERS.test(request.field);
      const field = model?.fields.find((f) => f.name === request.field) ?? (unseen ? { type: 'text' } : undefined);
      if (!field) {
        throw invalidRequest(`Unknown field ${request.model}.${request.field} in dataset ${request.dataset}.`);
      }
      const ref = `${request.model}.${request.field}`;
      const q = request.q.trim();
      const origin = callOrigin(options.dataApp, request.filter && { ...fromApp(request.filter.app), filter: request.filter.name });
      const data = await runQuery(client, {
        query: `explore { dimensions { value: ${ref} } }`,
        dataset: request.dataset,
        input: {
          filters: q && field.type === 'text' ? [{ field: ref, operator: 'contains', values: [q] }] : [],
          sorts: [{ field: 'value', direction: 'asc' }],
          pagination: { page: 1, pageSize: SUGGESTION_LIMIT },
        },
        ...(origin ? { call_origin: origin } : {}),
      }, signal);
      return data.result.records
        .map((row) => row[0])
        .filter((v): v is ConditionValue => typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean');
    },

    /** An export as `core.query.export`: the server runs the query to completion, then answers its link. */
    async exportQuery (request: BackendExportRequest, signal: AbortSignal, stamp?: QueryStamp): Promise<ExportResult> {
      const link = await callCoreAPI(() => client.POST('/core.query.export', { body: toExportRequestParams(request, queryOrigin(options.dataApp, stamp)), signal }));
      return {
        url: link.url,
        filename: link.filename,
        format: link.format,
        rowCount: link.row_count,
        expiresAt: new Date(link.expires_at),
        ...(link.cache ? { cache: toCacheResult(link.cache) } : {}),
      };
    },

    /** Lineage as `core.lineage`, whose answer is the SDK's as it is. */
    lineage (request: BackendLineageRequest, signal: AbortSignal): Promise<LineageResult> {
      const origin = callOrigin(options.dataApp);
      return callCoreAPI(() => client.POST('/core.lineage', { body: { ...request, ...(origin ? { call_origin: origin } : {}) }, signal }));
    },
  };
}
