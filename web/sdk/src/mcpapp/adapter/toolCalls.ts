import type { ApiErrorBody } from '../../api/errors';
import type { components } from '../../api/schema';
import { abortError } from '../../common/endpoint';

/** What core.query takes: a query as the page sends it. */
export type QueryRequestParams = components['schemas']['QueryRequestParams'];
type QueryResult = components['schemas']['QueryResult'];

/** An MCP tool's result, as far as it's read here. */
export interface ToolResult {
  content?: { type: string, text?: string }[];
  structuredContent?: unknown;
  isError?: boolean;
}

/** Calls one of the server's tools through the chat app. */
export type CallTool = (name: string, args: Record<string, unknown>, signal: AbortSignal) => Promise<ToolResult>;

/** What a tool answered: its value, or the error body it failed with. */
type ToolAnswer = { value: unknown, error?: undefined } | { error: ApiErrorBody };

/** How chat apps and MCP servers say that they don't know a tool. */
const UNKNOWN_TOOL = /unknown tool|no such tool|tool\b.*\bnot found/i;

function textOf (result: ToolResult): string | undefined {
  return result.content?.find((part) => part.type === 'text')?.text;
}

function valueOf (result: ToolResult): unknown {
  if (result.structuredContent !== undefined && result.structuredContent !== null) return result.structuredContent;
  try {
    return JSON.parse(textOf(result) ?? '');
  } catch {
    return undefined;
  }
}

/**
 * Calls a tool and reads its answer. A chat app can fail a call itself, in its own words, so a
 * failure needn't have anfra's error body.
 */
async function answerOf (callTool: CallTool, name: string, args: Record<string, unknown>, signal: AbortSignal): Promise<ToolAnswer> {
  let result: ToolResult;
  try {
    result = await callTool(name, args, signal);
  } catch (err) {
    if (signal.aborted) throw abortError();
    const message = err instanceof Error ? err.message : String(err);
    if (UNKNOWN_TOOL.test(message)) return { error: unknownTool(name) };
    throw err;
  }
  const value = valueOf(result);
  if (result.isError) {
    const { error } = (value ?? {}) as { error?: ApiErrorBody };
    if (error?.code) return { error };
    const message = textOf(result) || `The chat app couldn't call anfra's tool ${name}.`;
    return { error: UNKNOWN_TOOL.test(message) ? unknownTool(name) : { code: 'call_failed', scope: 'server', message } };
  }
  if (value === undefined) {
    return { error: { code: 'call_failed', scope: 'server', message: `The chat app didn't pass on what anfra's tool ${name} returned.` } };
  }
  return { value };
}

/** A chat app keeps the tools it read when it connected, so after an upgrade it may miss one. */
function unknownTool (name: string): ApiErrorBody {
  return {
    code: 'tool_not_found',
    scope: 'client',
    message: `Your chat app can't find anfra's tool ${name}. It may have an old list of anfra's tools. Restart the chat app, then open this again.`,
  };
}

/**
 * The `fetch` of the core API's client, answered by MCP tool calls: POST /core.query calls the tool
 * core.query. A chat app's page can reach no server, and this lets it use the client, the Backend and
 * the dataset loading that every host uses. `ran` hears each query whose result the page gets.
 */
export function toolFetch (callTool: CallTool, ran: (query: QueryRequestParams) => void = () => {}): typeof fetch {
  return async (input, init) => {
    const request = new Request(input, init);
    const name = new URL(request.url).pathname.split('/').pop()!;
    const args = JSON.parse(await request.text() || '{}') as Record<string, unknown>;
    const { signal } = request;
    const answer = await answerOf(callTool, name, args, signal);
    if (name !== 'core.query') return answer.error ? failure(answer.error) : json(answer.value, 200);

    // The server's own message says to stream the result, which a chat can't.
    if (answer.error?.code === 'page_too_large') {
      return failure({
        ...answer.error,
        message: 'This query\'s result is too large to load in a chat. Aggregate the query, select fewer columns, or ask for fewer rows at a time.',
      });
    }
    if (answer.error) return failure(answer.error);
    const query = args as unknown as QueryRequestParams;
    const result = answer.value as QueryResult;
    // A query that asks for no page expects every row, and MCP returns only the first ones. An app
    // that adds them up would show a wrong total.
    if (result.has_more && !query.input?.pagination) {
      const rows = result.result.records.length.toLocaleString('en-US');
      return failure({
        code: 'result_too_large',
        scope: 'client',
        message: `This query has more than ${rows} rows, which is the most a Data App can load at once in a chat. Aggregate the query, limit it, or give it a page size.`,
      });
    }
    ran(query);
    return asEvents(result);
  };
}

function json (body: unknown, status: number): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

function failure (error: ApiErrorBody): Response {
  return json({ error }, error.status ?? 400);
}

/** A query's result as the events the server streams over HTTP, which is how the Backend reads one. */
function asEvents (result: QueryResult): Response {
  const events = [
    { type: 'compiled', sql: result.sql, aql: result.aql, input: result.input },
    { type: 'header', columns: result.columns, fields: result.result.fields },
    { type: 'rows', records: result.result.records },
    {
      type: 'summary',
      row_count: result.result.records.length,
      has_more: result.has_more,
      pivot: result.pivot,
      timings: result.timings,
      cache: result.cache,
    },
    { type: 'end', status: 'succeeded' },
  ];
  return new Response(events.map((event) => `${JSON.stringify(event)}\n`).join(''), { headers: { 'Content-Type': 'application/x-ndjson' } });
}
