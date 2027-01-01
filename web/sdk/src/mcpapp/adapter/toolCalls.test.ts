import { describe, expect, it, vi } from 'vitest';
import { coreApiBackend } from '../../api/backend';
import { coreClient } from '../../api/client';
import { loadDatasets } from '../../api/datasets';
import type { BackendQueryRequest } from '../../common/types';
import { toolFetch, type CallTool, type ToolResult } from './toolCalls';

const signal = new AbortController().signal;
const request: BackendQueryRequest = {
  dataset: 'sales',
  aql: 'explore { dimensions { status: orders.status } }',
  input: { filters: [], conditions: [], sorts: [], dateDrills: [] },
};
const page = { page: 1, pageSize: 2 };

function result (hasMore = false) {
  return {
    sql: 'select 1',
    columns: [{ name: 'status', fieldName: 'status', label: 'Status', adhoc: false, isMeasure: false, semantic_type: 'text', arrow_type: 'Utf8', db_type: 'text' }],
    result: { fields: ['status'], records: [['paid'], ['open']] },
    has_more: hasMore,
    timings: { steps: [], end_ms: 5 },
  };
}

/** A chat app that answers every tool call the same way, and a Backend whose calls go through it. */
function chatApp (answer: ToolResult | Error) {
  const callTool = vi.fn<CallTool>(async () => {
    if (answer instanceof Error) throw answer;
    return answer;
  });
  const client = coreClient('https://anfra.invalid', toolFetch(callTool));
  return { callTool, client, backend: coreApiBackend(client, { dataApp: { id: 'apps/sales.html' } }) };
}

describe('toolFetch', () => {
  it('runs a query as a call to the tool core.query, for the Data App', async () => {
    const { callTool, backend } = chatApp({ structuredContent: result() });
    const answer = await backend.submitQuery(request, signal);
    expect(answer.values).toEqual([['paid'], ['open']]);
    expect(answer.columns.map((c) => c.name)).toEqual(['status']);
    expect(answer.debug?.executedSql).toBe('select 1');
    const [name, args] = callTool.mock.calls[0];
    expect(name).toBe('core.query');
    expect(args).toMatchObject({ dataset: 'sales', query: request.aql, call_origin: { data_app: { id: 'apps/sales.html' } } });
  });

  it('reads an answer that a chat app passes on only as text', async () => {
    const { backend } = chatApp({ content: [{ type: 'text', text: JSON.stringify(result()) }] });
    expect((await backend.submitQuery(request, signal)).values).toHaveLength(2);
  });

  it('refuses the first rows of a longer result, unless the query asked for a page', async () => {
    const { backend } = chatApp({ structuredContent: result(true) });
    await expect(backend.submitQuery(request, signal)).rejects.toMatchObject({
      code: 'result_too_large', scope: 'client', message: expect.stringContaining('more than 2 rows'),
    });
    const paged = await backend.submitQuery({ ...request, input: { ...request.input, pagination: page } }, signal);
    expect(paged.meta).toMatchObject({ hasMore: true });
  });

  it('says what to do about a result too large to send, which can\'t be streamed in a chat', async () => {
    const error = { code: 'page_too_large', scope: 'user', message: 'Stream the result.', status: 400 };
    const { backend } = chatApp({ isError: true, structuredContent: { error } });
    await expect(backend.submitQuery(request, signal)).rejects.toMatchObject({
      code: 'page_too_large', message: expect.stringContaining('too large to load in a chat'),
    });
  });

  it('loads the datasets with core.show', async () => {
    const { callTool, client } = chatApp({ structuredContent: { object: { kind: 'repo', datasets: [] }, diagnostics: [] } });
    expect((await loadDatasets(client, undefined, { dataApp: { id: 'apps/sales.html' } })).datasets).toEqual({});
    expect(callTool.mock.calls[0][0]).toBe('core.show');
  });

  it("passes on the server's own error", async () => {
    const error = { code: 'dataset_not_listed_in_app', scope: 'client', message: 'Not listed.', status: 403, request_id: 'req_1' };
    const { backend } = chatApp({ isError: true, structuredContent: { error } });
    await expect(backend.submitQuery(request, signal)).rejects.toMatchObject({
      code: error.code, scope: 'client', message: 'Not listed.', status: 403, requestId: 'req_1',
    });
  });

  it.each([
    ['throws', new Error('Tool not found: core.query')],
    ['throws', new Error('MCP error -32602: unknown tool "core.query"')],
    ['answers', { isError: true, content: [{ type: 'text', text: 'Tool core.query not found' }] }],
  ])('says to restart a chat app that %s that it has no such tool', async (_, answer) => {
    await expect(chatApp(answer).backend.submitQuery(request, signal)).rejects.toMatchObject({
      code: 'tool_not_found', message: expect.stringContaining('Restart the chat app'),
    });
  });

  it("shows a chat app's own refusal, and says so when it passes nothing on", async () => {
    await expect(chatApp({ isError: true, content: [{ type: 'text', text: 'The user declined.' }] }).backend.submitQuery(request, signal))
      .rejects.toMatchObject({ code: 'call_failed', message: 'The user declined.' });
    await expect(chatApp({ content: [] }).backend.submitQuery(request, signal))
      .rejects.toMatchObject({ code: 'call_failed', message: expect.stringContaining('core.query') });
    await expect(chatApp(new Error('Connection closed')).backend.submitQuery(request, signal))
      .rejects.toMatchObject({ code: 'connection_failed' });
  });

  it('cancels a call as a cancelled fetch, whatever the chat app rejects with', async () => {
    const controller = new AbortController();
    const callTool: CallTool = (_name, _args, s) => new Promise((_, reject) => {
      s.addEventListener('abort', () => reject(new Error('MCP error -32001: cancelled')));
    });
    const backend = coreApiBackend(coreClient('https://anfra.invalid', toolFetch(callTool)), { dataApp: null });
    const running = backend.submitQuery(request, controller.signal);
    setTimeout(() => controller.abort());
    await expect(running).rejects.toMatchObject({ name: 'AbortError' });
  });
});
