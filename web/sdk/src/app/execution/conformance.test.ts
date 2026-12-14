import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import { coreApiBackend } from '../../api/backend';
import { coreClient } from '../../api/client';
import { createSdk } from '../sdk';
import { numberTypes, salesDataset, stubBackend, testUser, textTypes } from '../testSupport';
import type { BackendQueryResult, DatasetDescriptor, FieldSuggestionsRequest } from '../../common/types';

// What a page sends from its controls, recorded for the engine's check of calls from an app
// (internal/appdeclaration, Check and CheckSuggestion): its queries, and its filters' suggestions as
// the backend sends them to the server. The Go test reads this file and requires each call to conform
// to the declaration beside it, so a change here to what the SDK sends fails there until the check
// takes it. Run with UPDATE_CONFORMANCE=1 to write the file again after such a change.
const FIXTURE = resolve(__dirname, '../../../../../internal/appdeclaration/testdata/conformance.json');

const rows: BackendQueryResult = {
  values: [['APAC', '181']],
  columns: [
    {
      name: 'region', fieldName: 'region', modelId: 'users', label: 'Region', adhoc: false, isMeasure: false,
      ...textTypes,
    },
    {
      name: 'total', fieldName: 'amount', label: 'Sum of Amount', adhoc: false, isMeasure: true, aggregation: 'sum',
      ...numberTypes,
    },
  ],
  meta: { numRows: 1 },
};

const AQL = `
  explore {
    dimensions { region: users.region, month: orders.created_at | month() }
    measures { total: orders | sum(orders.amount) }
  }
`;

/** The calls an app with one control of each kind makes as a reader uses them. */
async function record () {
  const stub = stubBackend({ submitQuery: rows, fieldSuggestions: [] });
  const sdk = createSdk({ datasets: { sales: salesDataset }, user: testUser, backend: stub.backend });
  const app = sdk.createApp({ title: 'Revenue', timezone: 'Asia/Singapore', weekStartDay: 'sunday' });
  const query = app.createQuery('revenue', { dataset: 'sales', aql: AQL, pageSize: 50 });

  const region = app.createFilter('region', { dataset: 'sales', field: 'users.region' });
  const dates = app.createFilter('dates', { type: 'date' });
  const big = app.createFilter('big', { type: 'number' });
  const grain = app.createDateDrill('grain', { default: 'month' });
  app.mapControl(region, query, { field: 'users.region' });
  app.mapControl(dates, query, { field: 'orders.created_at' });
  app.mapControl(big, query, { field: 'orders.id', aggregation: 'count' });
  app.mapControl(grain, query, { field: 'orders.created_at' });

  await app.execute();
  await region.loadSuggestedOptions();
  await region.loadSuggestedOptions(' ap ');
  region.setCondition({ operator: 'is', values: ['APAC', 'EMEA'] });
  dates.setCondition({ operator: 'last', values: [7], modifier: 'day' });
  big.setCondition({ operator: 'greater_than', values: ['5'] });
  grain.setGrain('week');
  query.setSort([{ field: 'total', direction: 'desc' }]);
  await app.execute();

  const suggestions = stub.calls.flatMap((c) => (c.method === 'fieldSuggestions' ? [c.request] : []));
  return {
    app: app.toJSON(),
    calls: stub.queries.map((request) => ({
      query: 'revenue', dataset: request.dataset, aql: request.aql, input: request.input,
    })),
    suggestions: await Promise.all(suggestions.map(sent)),
  };
}

/** What the backend sends the server for a filter's suggestions, from the page's request. */
async function sent (request: FieldSuggestionsRequest) {
  let body: Record<string, unknown> = {};
  const fetchImpl = async (input: Request) => {
    body = await input.clone().json() as Record<string, unknown>;
    const end = `${JSON.stringify({ type: 'end', status: 'succeeded' })}\n`;
    return new Response(end, { status: 200, headers: { 'Content-Type': 'application/x-ndjson' } });
  };
  const datasets: Record<string, DatasetDescriptor> = { sales: salesDataset };
  const backend = coreApiBackend(coreClient('http://host/api', fetchImpl as unknown as typeof fetch), { datasets, dataApp: { id: 'apps/revenue.html' } });
  await backend.fieldSuggestions(request, new AbortController().signal).catch(() => undefined);
  const origin = (body.call_origin as { data_app: { filter: string } }).data_app;
  return { filter: origin.filter, dataset: body.dataset, aql: body.query, input: body.input };
}

describe('what a page sends from its controls', () => {
  it('is what the engine checks calls from an app against', async () => {
    const recorded = `${JSON.stringify(await record(), null, 2)}\n`;
    if (process.env.UPDATE_CONFORMANCE || !existsSync(FIXTURE)) {
      writeFileSync(FIXTURE, recorded);
    }
    expect(recorded).toBe(readFileSync(FIXTURE, 'utf8'));
  });
});
