import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import { createSdk } from '../sdk';
import { numberTypes, salesDataset, stubBackend, testUser, textTypes } from '../testSupport';
import type { BackendQueryResult } from '../../common/types';

// What a page sends from its controls, recorded for the engine's check of calls from an app
// (internal/appdeclaration, Check). The Go test reads this file and requires each call to conform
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
  const stub = stubBackend({ submitQuery: rows });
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
  region.setCondition({ operator: 'is', values: ['APAC', 'EMEA'] });
  dates.setCondition({ operator: 'last', values: [7], modifier: 'day' });
  big.setCondition({ operator: 'greater_than', values: ['5'] });
  grain.setGrain('week');
  query.setSort([{ field: 'total', direction: 'desc' }]);
  await app.execute();

  return {
    app: app.toJSON(),
    calls: stub.queries.map((request) => ({
      query: 'revenue', dataset: request.dataset, aql: request.aql, input: request.input,
    })),
  };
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
