import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it, vi } from 'vitest';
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

/**
 * The columns of a query that cross-filters others, as the server answers them: a field, a month of
 * one, a field a date drill is mapped to, a column of the query's own, and a measure.
 */
const sourceColumns: BackendQueryResult['columns'] = [
  ...rows.columns.slice(0, 1),
  {
    name: 'month', fieldName: 'created_at', modelId: 'orders', label: 'Month', adhoc: false, isMeasure: false,
    transform: { kind: 'date_trunc', grain: 'month' }, ...textTypes,
  },
  { name: 'size', fieldName: 'size', label: 'Size', adhoc: true, isMeasure: false, ...textTypes },
  ...rows.columns.slice(1),
];

const SOURCE_AQL = `
  explore {
    dimensions { region: users.region, month: orders.created_at | month(), size: case(when: orders.amount > 100, then: 'big', else: 'small') }
    measures { total: orders | sum(orders.amount) }
  }
`;

/** The calls picking rows of one query makes on another, for each shape of selection. */
async function recordPicks () {
  const stub = stubBackend({ submitQuery: { ...rows, values: [['APAC', '2026-01-01', 'big', '181']], columns: sourceColumns } });
  const sdk = createSdk({ datasets: { sales: salesDataset }, user: testUser, backend: stub.backend });
  const app = sdk.createApp({ title: 'Picks', weekStartDay: 'sunday' });
  const source = app.createQuery('source', { dataset: 'sales', aql: SOURCE_AQL });
  const drilled = app.createQuery('drilled', { dataset: 'sales', aql: SOURCE_AQL });
  const target = app.createQuery('target', { dataset: 'sales', aql: AQL });
  const grain = app.createDateDrill('grain', { default: 'week' });
  app.mapControl(grain, drilled, { field: 'orders.created_at' });
  app.mapCrossFilter(source, target);
  app.mapCrossFilter(drilled, target);
  await app.execute();

  const picks: [typeof source, Record<string, string | null>[], string[]][] = [
    [source, [{ region: 'APAC' }, { region: 'EMEA' }], ['region']],
    [source, [{ region: null }], ['region']],
    [source, [{ month: '2026-01-01' }, { month: '2026-02-01' }], ['month']],
    [source, [{ month: '2026-01-01 00:00:00' }], ['month']],
    [source, [{ region: 'APAC', month: '2026-01-01' }, { region: null, month: '2026-03-01' }], ['region', 'month']],
    [drilled, [{ month: '2026-01-04' }], ['month']],
  ];
  for (const [query, picked, fields] of picks) {
    query.select(picked, { fields });
    await app.execute();
  }
  return {
    app: app.toJSON(),
    columns: { source: sourceColumns, drilled: sourceColumns },
    calls: stub.queries.map((request) => ({
      query: request.aql === AQL ? 'target' : 'source', dataset: request.dataset, aql: request.aql, input: request.input,
    })).filter((call) => call.query === 'target'),
  };
}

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

/** A page that writes its app out, for the engine to read from its text and check the page's calls against. */
const DECLARED_PAGE = `<!doctype html>
<title>Declared</title>
<meta name="anfra-datasets" content="sales">
<script type="application/anfra-app">
{
  "timezone": "Asia/Singapore",
  "queries": {
    "revenue": {
      "dataset": "sales",
      "pageSize": 50,
      "aql": \`
        explore {
          dimensions { region: users.region }
          measures { total: orders | sum(orders.amount) }
        }
      \`
    },
    "trend": { "dataset": "sales", "aql": "explore { dimensions { month: orders.created_at | month() } }" }
  },
  "filters": {
    "region": { "dataset": "sales", "field": "users.region", "appliesTo": { "revenue": "users.region" } },
    "big": { "type": "number", "appliesTo": { "revenue": { "field": "orders.id", "aggregation": "count" } } }
  },
  "dateDrills": { "grain": { "default": "month", "appliesTo": { "trend": "orders.created_at" } } },
  "crossFilters": { "revenue": { "trend": true } }
}
</script>`;

/** The calls that page makes through Anfra.loadApp() as a reader uses every control, and changes a page's size. */
async function recordDeclared () {
  const stub = stubBackend({ submitQuery: rows });
  const sdk = createSdk({ datasets: { sales: salesDataset }, user: testUser, backend: stub.backend });
  vi.stubGlobal('document', new DOMParser().parseFromString(DECLARED_PAGE, 'text/html'));
  const app = sdk.loadApp();
  vi.unstubAllGlobals();
  const { revenue } = app.queries;
  const { region, big, grain } = app.controls;

  await app.execute();
  region.setCondition({ operator: 'is', values: ['APAC', 'EMEA'] });
  big.setCondition({ operator: 'greater_than', values: ['5'] });
  if (grain.kind === 'dateDrill') grain.setGrain('week');
  revenue.setSort([{ field: 'total', direction: 'desc' }]);
  await app.execute();
  revenue.setPageSize(10);
  await app.execute();
  revenue.select([{ region: 'APAC' }]);
  await app.execute();
  return {
    definition: DECLARED_PAGE,
    columns: { revenue: rows.columns },
    calls: stub.queries.map((request) => ({
      query: request.aql.includes('month') ? 'trend' : 'revenue', dataset: request.dataset, aql: request.aql, input: request.input,
    })),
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
    const recorded = `${JSON.stringify({ ...await record(), picks: await recordPicks(), declared: await recordDeclared() }, null, 2)}\n`;
    if (process.env.UPDATE_CONFORMANCE || !existsSync(FIXTURE)) {
      writeFileSync(FIXTURE, recorded);
    }
    expect(recorded).toBe(readFileSync(FIXTURE, 'utf8'));
  });
});
