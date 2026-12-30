import { describe, expect, it, vi } from 'vitest';
import { DataAppError } from '../common/errors';
import type { BackendQueryRequest, DatasetDescriptor, SemanticType } from '../common/types';
import { coreApiBackend, SUGGESTION_LIMIT } from './backend';
import { coreClient } from './client';
import type { components } from './schema';

type Answer = { status: number, body: unknown } | { events: string } | Error;

/** A core API answering each call with the next answer, recording what it was sent. */
function api (...answers: Answer[]) {
  const sent: { url: string, body: unknown, accept?: string }[] = [];
  const fetchImpl = vi.fn(async (input: Request) => {
    sent.push({ url: input.url, body: await input.clone().json(), accept: input.headers.get('Accept') ?? undefined });
    const answer = answers.shift();
    if (answer instanceof Error) throw answer;
    if (answer && 'events' in answer) {
      return new Response(answer.events, { status: 200, headers: { 'Content-Type': 'application/x-ndjson' } });
    }
    return new Response(JSON.stringify(answer?.body), { status: answer?.status ?? 500, headers: { 'Content-Type': 'application/json' } });
  });
  return { client: coreClient('http://host/api', fetchImpl as unknown as typeof fetch), sent };
}

const ok = (body: unknown): Answer => ({ status: 200, body });
/** A streamed answer: each event a line, as the server writes them. */
const streamed = (...events: unknown[]): Answer => ({ events: events.map((e) => JSON.stringify(e) + '\n').join('') });

/** A query's page, streamed as the server streams it: its SQL, its header, its rows, its summary. */
function asStream (page: { sql: string, aql?: string, input?: unknown, cache?: unknown, columns: unknown[], result: { fields: string[], records: unknown[][] } }, hasMore = false): Answer {
  return streamed(
    { type: 'start' },
    { type: 'compiled', sql: page.sql, ...(page.aql ? { aql: page.aql } : {}), ...(page.input ? { input: page.input } : {}) },
    { type: 'header', columns: page.columns, fields: page.result.fields },
    ...(page.result.records.length ? [{ type: 'rows', records: page.result.records }] : []),
    { type: 'summary', row_count: page.result.records.length, has_more: hasMore, timings: { steps: [{ step: 'compiling_query', start_ms: 0 }, { step: 'executing_query', start_ms: 40 }], end_ms: 95 }, ...(page.cache ? { cache: page.cache } : {}) },
    { type: 'end', status: 'succeeded' },
  );
}
const fail = (status: number, error: Record<string, unknown>): Answer => ({ status, body: { error } });

const request: BackendQueryRequest = {
  dataset: 'sales',
  aql: 'explore { dimensions { status: orders.status } }',
  input: {
    filters: [{ field: 'orders.status', operator: 'is', values: ['paid'] }],
    conditions: [],
    sorts: [],
    dateDrills: [{ field: 'orders.created_at', grain: 'month' }],
    pagination: { page: 2, pageSize: 10 },
    timezone: 'Asia/Ho_Chi_Minh',
  },
};
const signal = new AbortController().signal;

const answered = {
  sql: 'select 1',
  aql: 'explore { … }',
  columns: [{
    name: 'status', fieldName: 'status', modelId: 'orders', label: 'Status', adhoc: false, isMeasure: false,
    semantic_type: 'text', arrow_type: { type: 'utf8', label: 'utf8' }, db_type: 'text',
  }],
  result: { fields: ['status'], records: [['paid'], ['open']] },
};

/** True when A and B are the same set of types; false when either has one the other lacks. */
type Exactly<A, B> = [A] extends [B] ? ([B] extends [A] ? true : false) : false;

// Compiles only while the SDK's semantic types are exactly the ones the API answers: one the API
// adds, or one it no longer answers, fails the typecheck here.
const semanticTypesAreTheApis: Exactly<SemanticType, NonNullable<components['schemas']['QueryResultColumn']['semantic_type']>> = true;

it("names exactly the semantic types the API answers", () => {
  expect(semanticTypesAreTheApis).toBe(true);
});

describe('coreApiBackend', () => {
  it('runs a query as core.query, streamed, the Query Input passed through, and answers it the way the SDK takes it', async () => {
    const { client, sent } = api(asStream(answered, true));
    const result = await coreApiBackend(client, { dataApp: null }).submitQuery(request, signal);
    expect(sent).toEqual([{
      url: 'http://host/api/core.query',
      body: {
        query: request.aql,
        dataset: 'sales',
        input: request.input,
      },
      accept: 'application/x-ndjson',
    }]);
    expect(result).toMatchObject({
      columns: answered.columns,
      values: [['paid'], ['open']],
      meta: { page: 2, pageSize: 10, numRows: 2, hasMore: true },
      debug: {
        executedAql: 'explore { … }', executedSql: 'select 1', fromCache: false,
        timings: { steps: [{ step: 'compiling_query', startMs: 0 }, { step: 'executing_query', startMs: 40 }], endMs: 95 },
      },
    });
  });

  // The input it ran with is the one sent, with the seeds the server generated: for the query's
  // next page and its export.
  it('answers the input the query ran with: the one sent, with the seeds the server generated', async () => {
    const seeds = { referenceTime: '2026-11-12T09:41:27.123Z' };
    const { client } = api(asStream({ ...answered, input: { ...request.input, timezone: 'Asia/Ho_Chi_Minh', seeds } }));
    const result = await coreApiBackend(client, { dataApp: null }).submitQuery(request, signal);
    expect(result.input).toEqual({ ...request.input, seeds });
  });

  // refresh() is the cache's refresh, and a later page's bound its min_cached_at; a request asking
  // neither sends no cache, so the repo's default applies.
  it('sends the duration, refresh and a later page\'s bound as the cache\'s options', async () => {
    const { client, sent } = api(asStream(answered), asStream(answered), asStream(answered), asStream(answered));
    await coreApiBackend(client, { dataApp: null }).submitQuery({ ...request, bustCache: true }, signal);
    await coreApiBackend(client, { dataApp: null }).submitQuery({ ...request, minCachedAt: '2026-11-16T09:30:00.123Z' }, signal);
    await coreApiBackend(client, { dataApp: null }).submitQuery({ ...request, cacheDuration: '5m', minCachedAt: '2026-11-16T09:30:00.123Z' }, signal);
    await coreApiBackend(client, { dataApp: null }).submitQuery(request, signal);
    expect(sent.map(({ body }) => (body as { cache?: unknown }).cache)).toEqual([
      { refresh: true },
      { min_cached_at: '2026-11-16T09:30:00.123Z' },
      { duration: '5m', min_cached_at: '2026-11-16T09:30:00.123Z' },
      undefined,
    ]);
  });

  // A hit's rows were read when they were cached: that's when the result ran, as far as the reader
  // is concerned.
  it('answers what the cache did: a hit, read when it was cached', async () => {
    const cache = { key: 'k1:abc', hit: true, cached_at: '2026-11-16T09:30:00.123+07:00', expires_at: '2026-11-16T10:30:00.123+07:00' };
    const { client } = api(asStream({ ...answered, cache }));
    const result = await coreApiBackend(client, { dataApp: null }).submitQuery(request, signal);
    expect(result.debug).toMatchObject({
      fromCache: true,
      executedAt: new Date('2026-11-16T02:30:00.123Z'),
      cache: { key: 'k1:abc', hit: true, cachedAt: new Date('2026-11-16T02:30:00.123Z'), expiresAt: new Date('2026-11-16T03:30:00.123Z') },
    });
  });

  it('answers what the cache did: a query that ran without it, and why', async () => {
    const warning = { code: 'cache_unavailable', message: "The query ran without the cache, because the cache isn't working." };
    const { client } = api(asStream({ ...answered, cache: { key: 'k1:abc', hit: false, warning } }));
    const result = await coreApiBackend(client, { dataApp: null }).submitQuery(request, signal);
    expect(result.debug?.fromCache).toBe(false);
    expect(result.debug?.cache).toEqual({ key: 'k1:abc', hit: false, warning });
  });

  it("answers a pivot's page with how big its grid is", async () => {
    const { client } = api(streamed(
      { type: 'start' },
      { type: 'compiled', sql: 'select 1' },
      { type: 'header', columns: answered.columns, fields: answered.result.fields },
      { type: 'summary', row_count: 0, has_more: true, pivot: { rows: 120, columns: 14 }, timings: { steps: [], end_ms: 1 } },
      { type: 'end', status: 'succeeded' },
    ));
    const result = await coreApiBackend(client, { dataApp: null }).submitQuery(request, signal);
    expect(result.meta).toMatchObject({ hasMore: true, pivot: { rows: 120, columns: 14 } });
  });

  it("fails a query whose columns come without their types, which a Data App decides by", async () => {
    const { semantic_type: _, ...untyped } = answered.columns[0];
    const { client } = api(asStream({ ...answered, columns: [untyped] }));
    await expect(coreApiBackend(client, { dataApp: null }).submitQuery(request, signal)).rejects.toMatchObject({
      code: 'internal_server_error',
      scope: 'server',
      message: "The server answered column 'status' without its types (semantic_type, arrow_type, db_type), "
        + 'which a Data App decides by: the server is older than this SDK.',
    });
  });

  describe('an unpaged query', () => {
    const { pagination: _, ...unpagedInput } = request.input;
    const unpaged = { ...request, input: unpagedInput };
    const events = [
      { type: 'start' },
      { type: 'status', phase: 'compiling' },
      { type: 'compiled', sql: answered.sql, aql: answered.aql },
      { type: 'status', phase: 'executing' },
      { type: 'header', columns: answered.columns, fields: ['status'] },
      { type: 'ping' },
      { type: 'rows', records: [['paid']] },
      { type: 'rows', records: [['open']] },
      { type: 'summary', row_count: 2, has_more: false, timings: { steps: [{ step: 'compiling_query', start_ms: 0 }], end_ms: 12 } },
    ];

    it('is sent unpaged, and gathered into every row', async () => {
      const { client, sent } = api(streamed(...events, { type: 'end', status: 'succeeded' }));
      const result = await coreApiBackend(client, { dataApp: null }).submitQuery(unpaged, signal);
      expect((sent[0].body as { input: object }).input).not.toHaveProperty('pagination');
      expect(sent[0].accept).toBe('application/x-ndjson');
      expect(result).toMatchObject({
        columns: answered.columns,
        values: [['paid'], ['open']],
        meta: { numRows: 2 },
        debug: { executedAql: 'explore { … }', executedSql: 'select 1' },
      });
    });

    it('fails as its end says, as an error response would', async () => {
      const failed = { type: 'end', status: 'failed', error: { code: 'result_too_large', scope: 'user', status: 422, message: 'Too many rows.', request_id: 'req_1' } };
      const { client } = api(streamed(...events.slice(0, 7), failed));
      const err = await coreApiBackend(client, { dataApp: null }).submitQuery(unpaged, signal).catch((e) => e);
      expect(err).toBeInstanceOf(DataAppError);
      expect(err).toMatchObject({
        code: 'result_too_large', scope: 'user', status: 422, message: 'Too many rows.', requestId: 'req_1',
      });
    });

    it('fails with a transport error on a line that is not an event', async () => {
      const { client } = api({ events: `${JSON.stringify(events[0])}\n<html>Bad gateway</html>\n` });
      const err = await coreApiBackend(client, { dataApp: null }).submitQuery(unpaged, signal).catch((e) => e);
      expect(err).toMatchObject({ code: 'connection_failed', scope: 'server' });
      expect(err.message).toMatch(/not one of its events/);
    });

    it('fails when the stream is cut before its end', async () => {
      const { client } = api(streamed(...events.slice(0, 7)));
      const err = await coreApiBackend(client, { dataApp: null }).submitQuery(unpaged, signal).catch((e) => e);
      expect(err).toMatchObject({ code: 'connection_failed', scope: 'server' });
    });

    it('fails as an error response when refused before it starts', async () => {
      const { client } = api(fail(422, { code: 'validation_failed', scope: 'user', message: 'Invalid.', details: { violations: [{ field: 'dataset', message: 'Unknown dataset.' }] } }));
      const err = await coreApiBackend(client, { dataApp: null }).submitQuery(unpaged, signal).catch((e) => e);
      expect(err).toMatchObject({ code: 'validation_failed', scope: 'user', message: 'dataset: Unknown dataset.' });
      expect(err.details).toEqual({ violations: [{ field: 'dataset', message: 'Unknown dataset.' }] });
    });
  });

  it.each([
    ['an invalid query, as its diagnostics', fail(422, { code: 'query_invalid', scope: 'user', message: 'The query is invalid.', details: { valid: false, diagnostics: [{ message: 'No field x.', line: 1, column: 9 }] } }), 'query_invalid', 'user', 'line 1:9: No field x.'],
    ['an input entry refused, as its violation', fail(422, { code: 'validation_failed', scope: 'user', message: 'Some of the input is not valid.', details: { violations: [{ field: 'input.filters[0].field', message: 'Unknown field.' }] } }), 'validation_failed', 'user', 'input.filters[0].field: Unknown field.'],
    ['a data source failing', fail(422, { code: 'query_failed', scope: 'user', message: 'connection refused' }), 'query_failed', 'user', 'connection refused'],
    ['a caller who may not see it', fail(403, { code: 'forbidden', scope: 'user', message: 'Not yours.' }), 'forbidden', 'user', 'Not yours.'],
    ['a sidecar down', fail(503, { code: 'sidecar_unavailable', scope: 'server', message: 'anfra-node is not responding.' }), 'sidecar_unavailable', 'server', 'anfra-node is not responding.'],
    ['a code this SDK does not know, as it came', fail(409, { code: 'something_new', scope: 'user', message: 'Taken.' }), 'something_new', 'user', 'Taken.'],
    ['a scope this SDK does not know, as the server\'s', fail(500, { code: 'broke', scope: 'Server', message: 'Broke.' }), 'broke', 'server', 'Broke.'],
    ['a 401 without a body, as its status', { status: 401, body: {} }, 'unauthenticated', 'user', 'The server answered 401.'],
    ['a server that cannot be reached', new TypeError('fetch failed'), 'connection_failed', 'server', 'The server could not be reached: fetch failed'],
  ])('fails %s', async (_name, answer, code, scope, message) => {
    const { client } = api(answer as Answer);
    const err = await coreApiBackend(client, { dataApp: null }).submitQuery(request, signal).catch((e) => e);
    expect(err).toBeInstanceOf(DataAppError);
    expect(err).toMatchObject({ code, scope, message });
  });

  it('answers no executed SQL when the server leaves it out for the reader', async () => {
    const { client } = api(asStream({ ...answered, sql: '' }));
    const result = await coreApiBackend(client, { dataApp: null }).submitQuery(request, signal);
    expect(result.debug).not.toHaveProperty('executedSql');
  });

  it("carries the request's id, for the server's log", async () => {
    const { client } = api(fail(500, { code: 'internal_server_error', scope: 'server', message: 'Broke.', request_id: 'req_9' }));
    const err = await coreApiBackend(client, { dataApp: null }).submitQuery(request, signal).catch((e) => e);
    expect(err).toMatchObject({ code: 'internal_server_error', requestId: 'req_9' });
  });

  it('lets an abort through as it is', async () => {
    const { client } = api(Object.assign(new Error('aborted'), { name: 'AbortError' }));
    await expect(coreApiBackend(client, { dataApp: null }).submitQuery(request, signal)).rejects.toMatchObject({ name: 'AbortError' });
  });

  describe('lineage', () => {
    const traced = {
      results: [{
        target: { parent: 'orders', child: 'amount' },
        query: 'needed_by:(fqn:orders.amount)',
        diagram: {
          version: 1, query: 'needed_by:(fqn:orders.amount)', total: 0, matched: [], schema: { edges: {}, types: {} }, layers: [], cards: [],
        },
      }],
    };

    it('traces as core.lineage, sending the request and answering the answer as they are', async () => {
      const { client, sent } = api(ok(traced));
      const request = { targets: [{ parent: 'orders', child: 'amount' }], limit: 5, offset: 10 };
      await expect(coreApiBackend(client, { dataApp: null }).lineage!(request, signal)).resolves.toEqual(traced);
      expect(sent).toEqual([{ url: 'http://host/api/core.lineage', body: request }]);
    });

    it("maps the API's error to the SDK's", async () => {
      const { client } = api(fail(503, { code: 'anfra.sidecar_unavailable', scope: 'Server', message: 'this command requires the anfra-node sidecar' }));
      await expect(coreApiBackend(client, { dataApp: null }).lineage!({ targets: [{ parent: 'orders', child: 'amount' }] }, signal)).rejects.toMatchObject({ code: 'anfra.sidecar_unavailable', scope: 'server' });
    });
  });

  describe('field suggestions', () => {
    const datasets: Record<string, DatasetDescriptor> = {
      sales: {
        id: 'sales',
        name: 'sales',
        data_models: [{
          id: 'orders',
          name: 'orders',
          fields: [
            { name: 'status', type: 'text', is_custom_measure: false },
            { name: 'amount', type: 'number', is_custom_measure: false },
          ],
        }],
        metrics: [],
      },
    };

    it("are one distinct-values query, narrowed for a text field by what the reader typed", async () => {
      const { client, sent } = api(asStream({ ...answered, result: { fields: ['value'], records: [['paid'], [null], [{ x: 1 }], [3], [true]] } }));
      const values = await coreApiBackend(client, { datasets, dataApp: null }).fieldSuggestions({ dataset: 'sales', model: 'orders', field: 'status', q: ' pa ' }, signal);
      expect(sent[0].body).toEqual({
        query: 'explore { dimensions { value: orders.status } }',
        dataset: 'sales',
        input: {
          filters: [{ field: 'orders.status', operator: 'contains', values: ['pa'] }],
          sorts: [{ field: 'value', direction: 'asc' }],
          pagination: { page: 1, pageSize: SUGGESTION_LIMIT },
        },
      });
      expect(values).toEqual(['paid', 3, true]);
    });

    it('do not narrow a field that is not text', async () => {
      const { client, sent } = api(asStream({ ...answered, result: { fields: ['value'], records: [] } }));
      await coreApiBackend(client, { datasets, dataApp: null }).fieldSuggestions({ dataset: 'sales', model: 'orders', field: 'amount', q: '12' }, signal);
      expect((sent[0].body as { input: { filters: unknown[] } }).input.filters).toEqual([]);
    });

    it('run only for a field the dataset defines, since it is spliced into AQL', async () => {
      const { client, sent } = api();
      await expect(coreApiBackend(client, { datasets, dataApp: null }).fieldSuggestions({ dataset: 'sales', model: 'orders', field: 'x } } drop', q: '' }, signal))
        .rejects.toMatchObject({ code: 'invalid_request', scope: 'client' });
      expect(sent).toEqual([]);
    });

    it("run for a plain name in a dataset the reader can't see, and for nothing else in it", async () => {
      const { client, sent } = api(asStream({ ...answered, result: { fields: ['value'], records: [] } }));
      const backend = coreApiBackend(client, { datasets: { hr: { id: 'hr', name: 'hr', data_models: [], metrics: [], permissions: { read: 'none' } } }, dataApp: null });
      await backend.fieldSuggestions({ dataset: 'hr', model: 'shop.staff', field: 'team', q: '' }, signal);
      expect((sent[0].body as { query: string }).query).toBe('explore { dimensions { value: shop.staff.team } }');
      await expect(backend.fieldSuggestions({ dataset: 'hr', model: 'staff', field: 'x } } drop', q: '' }, signal)).rejects.toMatchObject({ code: 'invalid_request' });
      expect(sent).toHaveLength(1);
    });
  });

  describe('call_origin', () => {
    const datasets: Record<string, DatasetDescriptor> = {
      sales: { id: 'sales', name: 'sales', data_models: [{ id: 'orders', name: 'orders', fields: [{ name: 'status', type: 'text', is_custom_measure: false }] }], metrics: [] },
    };
    const exportRequest = { dataset: 'sales', aql: request.aql, input: request.input };
    const link = ok({ url: 'http://host/x.csv', filename: 'x.csv', format: 'csv', row_count: 1, expires_at: '2026-11-12T10:00:00Z' });

    it("says which Data App a stamped query, export or filter's suggestions come from", async () => {
      const { client, sent } = api(asStream(answered), link, asStream({ ...answered, result: { fields: ['value'], records: [] } }));
      const backend = coreApiBackend(client, { datasets, dataApp: { id: 'apps/sales.html' } });
      await backend.submitQuery(request, signal, { app: 'builder', query: 'byStatus', id: 3, variant: 'underlying' });
      await backend.exportQuery!(exportRequest, signal, { app: '', query: 'byStatus' });
      await backend.fieldSuggestions({ dataset: 'sales', model: 'orders', field: 'status', q: '', filter: { app: '', name: 'status' } }, signal);
      expect(sent.map((s) => (s.body as { call_origin?: unknown }).call_origin)).toEqual([
        { data_app: { id: 'apps/sales.html', app: 'builder', query: 'byStatus' } },
        { data_app: { id: 'apps/sales.html', query: 'byStatus' } },
        { data_app: { id: 'apps/sales.html', filter: 'status' } },
      ]);
    });

    it('says an exploratory query was opened from the Data App, not that it is the app\'s', async () => {
      const { client, sent } = api(asStream(answered), link);
      const backend = coreApiBackend(client, { datasets, dataApp: { id: 'apps/sales.html' } });
      const stamp = { app: '', query: 'byStatus', variant: 'underlying' };
      await backend.submitQuery(request, signal, stamp, true);
      await backend.exportQuery!(exportRequest, signal, stamp, true);
      for (const { body } of sent) {
        expect(body).toMatchObject({ parent_call_origin: { data_app: { id: 'apps/sales.html', query: 'byStatus' } } });
        expect(body).not.toHaveProperty('call_origin');
      }
      expect(sent).toHaveLength(2);
    });

    it('names the Data App even for a call nothing stamps, and is left out only without one', async () => {
      const { client, sent } = api(asStream(answered), asStream(answered), asStream({ ...answered, result: { fields: ['value'], records: [] } }), link, ok({ results: [] }));
      await coreApiBackend(client, { datasets, dataApp: null }).submitQuery(request, signal, { app: '', query: 'byStatus' });
      const backend = coreApiBackend(client, { datasets, dataApp: { id: 'apps/sales.html' } });
      await backend.submitQuery(request, signal);
      await backend.fieldSuggestions({ dataset: 'sales', model: 'orders', field: 'status', q: '' }, signal);
      await backend.exportQuery!(exportRequest, signal);
      await backend.lineage!({ targets: [{ parent: 'sales' }] }, signal);
      const named = { data_app: { id: 'apps/sales.html' } };
      expect(sent.map((s) => (s.body as { call_origin?: unknown }).call_origin)).toEqual([undefined, named, named, named, named]);
    });
  });

  describe('exportQuery', () => {
    const exportRequest = {
      dataset: 'sales',
      aql: request.aql,
      input: { ...request.input, pagination: undefined, seeds: { referenceTime: '2026-11-12T09:41:27.123Z' } },
      format: 'csv',
      formatOptions: { bom: true, header: 'names' as const },
      filename: 'Sales - revenue',
    };

    it('exports as core.query.export, and answers the link the way the SDK takes it', async () => {
      const { client, sent } = api(ok({
        url: 'http://host/exports/download/t0k3n/Sales%20-%20revenue.csv',
        filename: 'Sales - revenue.csv',
        format: 'csv',
        row_count: 2,
        expires_at: '2026-10-13T10:00:00Z',
      }));
      const link = await coreApiBackend(client, { dataApp: null }).exportQuery!(exportRequest, signal);
      expect(sent).toEqual([{
        url: 'http://host/api/core.query.export',
        body: {
          query: request.aql,
          dataset: 'sales',
          input: exportRequest.input,
          format: 'csv',
          format_options: { bom: true, header: 'names' },
          filename: 'Sales - revenue',
        },
      }]);
      expect(link).toEqual({
        url: 'http://host/exports/download/t0k3n/Sales%20-%20revenue.csv',
        filename: 'Sales - revenue.csv',
        format: 'csv',
        rowCount: 2,
        expiresAt: new Date('2026-10-13T10:00:00Z'),
      });
    });

    it('sends a run\'s bound, so the file is no older than the result on screen', async () => {
      const { client, sent } = api(ok({ url: 'u', filename: 'f.csv', format: 'csv', row_count: 2, expires_at: '2026-10-13T10:00:00Z' }));
      await coreApiBackend(client, { dataApp: null }).exportQuery!({ ...exportRequest, minCachedAt: '2026-11-16T09:30:00.123Z' }, signal);
      expect((sent[0].body as { cache?: unknown }).cache).toEqual({ min_cached_at: '2026-11-16T09:30:00.123Z' });
    });

    it('answers what the cache did for the export\'s query', async () => {
      const { client } = api(ok({
        url: 'u', filename: 'f.csv', format: 'csv', row_count: 2, expires_at: '2026-10-13T10:00:00Z',
        cache: { key: 'k1:abc', hit: true, cached_at: '2026-11-16T09:30:00.123Z', expires_at: '2026-11-16T10:30:00.123Z' },
      }));
      const link = await coreApiBackend(client, { dataApp: null }).exportQuery!(exportRequest, signal);
      expect(link.cache).toEqual({ key: 'k1:abc', hit: true, cachedAt: new Date('2026-11-16T09:30:00.123Z'), expiresAt: new Date('2026-11-16T10:30:00.123Z') });
    });

    it('fails as the SDK error the API error is', async () => {
      const { client } = api(
        fail(500, { code: 'exports_unavailable', scope: 'server', message: 'This server cannot make exports.' }),
        fail(422, {
          code: 'validation_failed', scope: 'client', message: 'invalid', details: { violations: [{ field: 'filename', message: 'a file name cannot hold control characters' }] },
        }),
      );
      const backend = coreApiBackend(client, { dataApp: null });
      await expect(backend.exportQuery!(exportRequest, signal)).rejects.toMatchObject({ code: 'exports_unavailable', scope: 'server', status: 500 });
      await expect(backend.exportQuery!(exportRequest, signal)).rejects.toThrow(/filename: a file name cannot hold control characters/);
    });
  });
});
