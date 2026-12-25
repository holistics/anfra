import { afterEach, describe, expect, it } from 'vitest';
import { flush, testFrame } from '../../app/testFrame';
import { numberTypes, textTypes } from '../../app/testSupport';
import ui from '../../app/ui/body';
import type { BackendQueryRequest, ColumnMeta, DatasetDescriptor } from '../../common/types';
import { exploreDimensions } from '../../app/aqlText';
import setupBreakdown from './frame';
import body from './body';

afterEach(() => {
  document.body.innerHTML = '';
  document.documentElement.style.overflow = '';
});

const field = (name: string, type: string) => ({
  name, label: name[0].toUpperCase() + name.slice(1), type, is_custom_measure: false,
});

const descriptor: DatasetDescriptor = {
  id: 1,
  name: 'sales',
  data_models: [
    { id: 1, name: 'orders', label: 'Orders', fields: [field('status', 'text'), field('amount', 'number')] },
    { id: 2, name: 'users', label: 'Users', fields: [field('country', 'text'), field('city', 'text')] },
  ],
  metrics: [],
  relationships: [{ from: 'orders.user_id', to: 'users.id', type: 'many_to_one', active: true, direction: 'one_way' }],
};

const aql = 'explore {\n  dimensions { place: users.country }\n  measures { total: sum(orders.amount) }\n}';

function setup (attribute?: string) {
  document.body.innerHTML = `<section data-anfra-block="chart"><div id="chart" data-anfra-query="revenue"${attribute ? ` data-anfra-breakdown="${attribute}"` : ''}>bar</div></section>`;
  const runs: BackendQueryRequest[] = [];
  const frame = testFrame({
    setups: [['breakdown', setupBreakdown]],
    bodies: { anfra: ui, breakdown: body },
    plugins: ['core', 'breakdown'].map((name) => ({ name, version: 'test' })),
    datasets: { sales: descriptor },
    answers: {
      'core.submitQuery': (request: BackendQueryRequest) => {
        runs.push(request);
        const names = (exploreDimensions(request.aql) ?? []).map((entry) => entry.alias!);
        const columns: ColumnMeta[] = [
          ...names.map((name) => ({
            name, modelId: 'users', fieldName: name, label: name, adhoc: false, isMeasure: false, ...textTypes,
          })),
          {
            name: 'total', modelId: 'orders', fieldName: 'amount', label: 'Total', adhoc: false, isMeasure: true, aggregation: 'sum', models: ['orders'], expression: 'sum(orders.amount)', ...numberTypes,
          },
        ];
        return { columns, values: [[...names.map(() => 'x'), '10']] };
      },
    },
  });
  const app = frame.anfra.createApp({ title: 'Sales' });
  const query = app.createQuery('revenue', { dataset: 'sales', aql });
  return {
    frame, app, query, runs,
  };
}

const settle = async () => { for (let i = 0; i < 6; i += 1) await flush(); };
const uiRoot = () => document.querySelector('[data-anfra-layer] [data-part="anfra-ui"]')?.shadowRoot;
const entries = () => [...(uiRoot()?.querySelectorAll<HTMLButtonElement>('[role="menuitem"]') ?? [])];
const content = () => uiRoot()?.querySelector('[role="dialog"] .content')?.shadowRoot
  ?? [...(uiRoot()?.querySelectorAll('.content') ?? [])].map((el) => el.shadowRoot).find(Boolean);
const byTestId = (id: string) => [...(content()?.querySelectorAll<HTMLElement>(`[data-testid="${id}"]`) ?? [])];

function rightClick (query: ReturnType<typeof setup>['query'], row: Record<string, unknown>) {
  const chart = document.getElementById('chart')!;
  chart.addEventListener('contextmenu', (event) => { query.menu(event, row); }, { once: true });
  const event = new MouseEvent('contextmenu', { bubbles: true, cancelable: true });
  chart.dispatchEvent(event);
  return event;
}

async function openPopover (query: ReturnType<typeof setup>['query']) {
  rightClick(query, { place: 'x', total: '10' });
  await settle();
  const entry = entries().find((item) => item.textContent === 'Break down');
  expect(entry).toBeDefined();
  entry!.click();
  await settle();
}

describe('Break down', () => {
  it('changes a breakdown under the same column, reruns the query, and steps back to the AQL as written', async () => {
    const { app, query, runs } = setup();
    await app.execute();
    await openPopover(query);

    expect(byTestId('breakdown-field').map((el) => el.textContent)).toEqual(['UsersCountry']);
    // Change only: the chart draws exactly the breakdowns it has.
    expect(byTestId('breakdown-add')).toEqual([]);
    expect(byTestId('breakdown-remove')).toEqual([]);

    byTestId('breakdown-field')[0].click();
    const city = byTestId('breakdown-option').find((el) => el.textContent === 'City' && !el.hasAttribute('disabled'));
    const country = byTestId('breakdown-option').find((el) => el.textContent === 'Country');
    expect(country?.hasAttribute('disabled')).toBe(true);
    city!.click();
    await settle();

    expect(exploreDimensions(query.declaration.aql)).toEqual([{ alias: 'place', expression: 'users.city' }]);
    expect(exploreDimensions(runs.at(-1)!.aql)).toEqual([{ alias: 'place', expression: 'users.city' }]);
    expect(query.breakdown!.changes.map((change) => change.label)).toEqual(['Breakdown changed: City']);
    expect(byTestId('breakdown-field').map((el) => el.textContent)).toEqual(['UsersCity']);

    byTestId('breakdown-back')[0].click();
    await settle();
    expect(query.declaration.aql).toBe(aql);
    expect(runs.at(-1)!.aql).toBe(aql);

    byTestId('breakdown-forward')[0].click();
    await settle();
    expect(exploreDimensions(query.declaration.aql)).toEqual([{ alias: 'place', expression: 'users.city' }]);

    query.breakdown!.reset();
    await settle();
    expect(query.declaration.aql).toBe(aql);
    expect(query.breakdown!.changes).toEqual([]);
  });

  it('adds and removes breakdowns up to what the chart says it draws', async () => {
    const { app, query } = setup('2');
    await app.execute();
    await openPopover(query);

    byTestId('breakdown-add')[0].click();
    byTestId('breakdown-option').find((el) => el.textContent === 'Status')!.click();
    await settle();
    expect(exploreDimensions(query.declaration.aql)).toEqual([
      { alias: 'place', expression: 'users.country' },
      { alias: 'status', expression: 'orders.status' },
    ]);
    // At its most: no more to add, and either can go.
    expect(byTestId('breakdown-add')).toEqual([]);
    expect(byTestId('breakdown-remove')).toHaveLength(2);

    byTestId('breakdown-remove')[0].click();
    await settle();
    expect(exploreDimensions(query.declaration.aql)).toEqual([{ alias: 'status', expression: 'orders.status' }]);
  });

  it('locks a breakdown a date drill is mapped to, since the drill needs it, and leaves the rest', async () => {
    const { app, query } = setup('2');
    const grain = app.createDateDrill('grain');
    app.mapControl(grain, query, { field: 'users.country' });
    await app.execute();
    await openPopover(query);

    const [field] = byTestId('breakdown-field');
    expect(field.hasAttribute('disabled')).toBe(true);
    expect(byTestId('breakdown-locked').map((el) => el.textContent)).toEqual(['The date drill "grain" sets this field\'s grain, so it can\'t be changed or removed.']);

    byTestId('breakdown-add')[0].click();
    byTestId('breakdown-option').find((el) => el.textContent === 'Status')!.click();
    await settle();
    // The other one can go; the drilled one can't.
    expect(byTestId('breakdown-remove')).toHaveLength(1);
  });

  it('is left out for a chart that turns it off', async () => {
    const { app, query } = setup('off');
    await app.execute();
    expect(rightClick(query, { place: 'x', total: '10' }).defaultPrevented).toBe(false);
  });

  it('starts over when the definition changes the query\'s AQL itself', async () => {
    const { app, query } = setup();
    await app.execute();
    await openPopover(query);
    byTestId('breakdown-field')[0].click();
    byTestId('breakdown-option').find((el) => el.textContent === 'City' && !el.hasAttribute('disabled'))!.click();
    await settle();
    expect(query.breakdown!.changes).toHaveLength(1);

    const written = aql.replace('users.country', 'orders.status');
    query.update({ aql: written });
    expect(query.breakdown!.changes).toEqual([]);
    query.breakdown!.reset();
    expect(query.declaration.aql).toBe(written);
  });
});
