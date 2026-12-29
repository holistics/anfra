import {
  afterEach, describe, expect, it, vi,
} from 'vitest';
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
    { id: 1, name: 'orders', label: 'Orders', fields: [field('status', 'text'), field('amount', 'number'), field('weight', 'number')] },
    { id: 2, name: 'users', label: 'Users', fields: [field('country', 'text'), field('city', 'text')] },
  ],
  metrics: [],
  relationships: [{ from: 'orders.user_id', to: 'users.id', type: 'many_to_one', active: true, direction: 'one_way' }],
};

const aql = 'explore {\n  dimensions { place: users.country }\n  measures { total: sum(orders.amount) }\n}';

/** `slots` are the chart's, or `off` for no Break down. */
function setup (slots?: string, name = 'revenue', text = aql) {
  document.body.innerHTML = `<section data-anfra-block="chart"><div id="chart" data-anfra-query="${name}"${slots === undefined ? '' : ` data-anfra-${slots === 'off' ? 'breakdown' : 'slots'}="${slots}"`}>bar</div></section>`;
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
  const query = app.createQuery(name, { dataset: 'sales', aql: text });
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
    // Any kind of field can take its place, a number too.
    expect(byTestId('breakdown-rule')).toEqual([]);
    expect(byTestId('breakdown-option').find((el) => el.textContent === 'Weight')?.hasAttribute('disabled')).toBe(false);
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

  it('adds and removes rows of a table that takes any number', async () => {
    const { app, query } = setup('rows+');
    await app.execute();
    await openPopover(query);

    byTestId('breakdown-add')[0].click();
    byTestId('breakdown-option').find((el) => el.textContent === 'Status')!.click();
    await settle();
    expect(exploreDimensions(query.declaration.aql)).toEqual([
      { alias: 'place', expression: 'users.country' },
      { alias: 'status', expression: 'orders.status' },
    ]);
    // Either can go, and there is always room for one more.
    expect(byTestId('breakdown-add').map((el) => el.textContent)).toEqual(['Add breakdown']);
    expect(byTestId('breakdown-remove')).toHaveLength(2);

    byTestId('breakdown-remove')[0].click();
    await settle();
    expect(exploreDimensions(query.declaration.aql)).toEqual([{ alias: 'status', expression: 'orders.status' }]);
  });

  it('splits a chart by a field in its series, and takes it back', async () => {
    const { app, query } = setup('x: place; series?: split');
    await app.execute();
    await openPopover(query);

    expect(byTestId('breakdown-add').map((el) => el.textContent)).toEqual(['Split by']);
    byTestId('breakdown-add')[0].click();
    byTestId('breakdown-option').find((el) => el.textContent === 'Status')!.click();
    await settle();
    expect(exploreDimensions(query.declaration.aql)).toEqual([
      { alias: 'place', expression: 'users.country' },
      { alias: 'status', expression: 'orders.status' },
    ]);
    expect(query.column('split')?.name).toBe('status');
    expect(query.readerChange?.note).toBe('Split by Status');
    // One series only, and the axis can't go.
    expect(byTestId('breakdown-add')).toEqual([]);
    expect(byTestId('breakdown-remove').map((el) => el.getAttribute('aria-label'))).toEqual(['Remove Status']);

    byTestId('breakdown-remove')[0].click();
    await settle();
    expect(exploreDimensions(query.declaration.aql)).toEqual([{ alias: 'place', expression: 'users.country' }]);
    expect(query.readerChange).toBeUndefined();
  });

  it('names a changed column for its field in a chart with slots, with its sorts, and the rows still answer to the old name', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const { app, query } = setup('x: place', 'renamed', aql.replace('\n}', '\n  sorts { place asc }\n}'));
    query.setSort([{ field: 'place', direction: 'desc' }]);
    await app.execute();
    expect(query.column('place')?.name).toBe('place');
    await swapToCity(query);

    expect(exploreDimensions(query.declaration.aql)).toEqual([{ alias: 'city', expression: 'users.city' }]);
    expect(query.declaration.aql).toContain('sorts { city asc }');
    expect(query.sort).toEqual([{ field: 'city', direction: 'desc' }]);
    expect([query.column('place')?.name, query.column('city')?.name, query.column('total')?.name]).toEqual(['city', 'city', 'total']);
    expect(query.breakdown!.changes.map((change) => change.name)).toEqual(['place']);

    const [row] = query.result!.rows;
    expect(warn).not.toHaveBeenCalled();
    expect([row.city, row.place, row.place]).toEqual(['x', 'x', 'x']);
    expect(warn.mock.calls).toEqual([["[anfra-sdk] A row of 'renamed' was read by the column 'place', which a reader's change renamed to 'city'. The row still answers, but read row[query.column('place').name], so the chart follows the change."]]);
    expect({ ...row }).toEqual({ city: 'x', total: '10' });
    // Code that names the column as it wrote it still selects by it.
    query.select(row, { fields: ['place'] });
    expect(app.selection?.fields).toEqual(['city']);
    expect(app.toInspectJSON().queries.renamed.readerChange).toMatchObject({ note: 'By City instead of Country' });

    byTestId('breakdown-back')[0].click();
    await settle();
    expect(query.column('place')?.name).toBe('place');
    expect(query.sort).toEqual([{ field: 'place', direction: 'desc' }]);
    expect(query.readerChange).toBeUndefined();
    expect(Object.getPrototypeOf(query.result!.rows[0])).toBe(Object.prototype);
    warn.mockRestore();
  });

  it('keeps finding the columns of the result on screen until the rerun lands', async () => {
    const { app, query } = setup('x: place', 'landing');
    await app.execute();
    const names: (string | undefined)[] = [];
    query.subscribe(() => {
      const x = query.column('place');
      names.push(x?.name);
      expect(Object.keys(query.result!.rows[0])).toContain(x?.name);
    });
    await swapToCity(query);
    expect([names[0], names.at(-1)]).toEqual(['place', 'city']);
  });

  it('locks a breakdown a date drill is mapped to, since the drill needs it, and leaves the rest', async () => {
    const { app, query } = setup('rows+');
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

  it('isn\'t offered in an app from Anfra.loadApp(), which can run only the AQL it declares', async () => {
    const { app, query } = setup(undefined, 'declared');
    await app.execute();
    app.markDeclared();
    expect(rightClick(query, { place: 'x', total: '10' }).defaultPrevented).toBe(false);
    await expect(query.breakdown!.open(document.body)).rejects.toThrow('in an app from Anfra.loadApp()');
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

  const swapToCity = async (query: ReturnType<typeof setup>['query']) => {
    await openPopover(query);
    byTestId('breakdown-field')[0].click();
    byTestId('breakdown-option').find((el) => el.textContent === 'City' && !el.hasAttribute('disabled'))!.click();
    await settle();
  };
  it('draws nothing on a changed chart: Reset is in the popover', async () => {
    const { app, query } = setup();
    await app.execute();
    await swapToCity(query);
    const chart = document.getElementById('chart')!;
    chart.getBoundingClientRect = () => new DOMRect(0, 0, 400, 300);
    chart.dispatchEvent(new MouseEvent('pointerover', { bubbles: true }));
    await settle();
    expect(document.querySelector('[data-anfra-layer] [data-part="breakdown"]')?.shadowRoot?.childElementCount ?? 0).toBe(0);

    byTestId('breakdown-reset')[0].click();
    await settle();
    expect(query.declaration.aql).toBe(aql);
    expect(query.breakdown!.changes).toEqual([]);
  });

  it('clears a selection made in the chart, and reruns the queries it filtered without it', async () => {
    const { app, query, runs } = setup();
    const other = app.createQuery('other', { dataset: 'sales', aql: aql.replace('place: users.country', 'state: orders.status') });
    app.mapCrossFilter(query, other);
    await app.execute();
    query.select([query.result!.rows[0]]);
    await app.execute();
    const filtered = runs.at(-1)!;
    expect(filtered.aql).toContain('orders.status');

    runs.length = 0;
    await swapToCity(query);
    expect(app.selection).toBeUndefined();
    const rerun = runs.filter((run) => run.aql.includes('orders.status'));
    expect(rerun).toHaveLength(1);
    expect(rerun[0]).not.toEqual(filtered);
    expect(JSON.stringify(rerun[0])).not.toContain('"x"');
    expect(JSON.stringify(filtered)).toContain('"x"');
  });

  it('is left out for a query with no breakdown, such as a KPI', async () => {
    const { app } = setup();
    // Its own name: the frames of earlier tests still listen, and know a query named revenue.
    const kpi = app.createQuery('kpi', { dataset: 'sales', aql: 'explore { measures { total: sum(orders.amount) } }' });
    document.getElementById('chart')!.setAttribute('data-anfra-query', 'kpi');
    await app.execute();
    expect(rightClick(kpi, { total: '10' }).defaultPrevented).toBe(false);
  });

  describe('query.breakdown.open, from a button of the definition\'s', () => {
    const buttonFor = (query: ReturnType<typeof setup>['query']) => {
      const button = document.createElement('button');
      button.addEventListener('click', () => { void query.breakdown!.open(button); });
      document.body.append(button);
      return button;
    };
    const press = async (element: Element) => {
      element.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, composed: true }));
      (element as HTMLElement).click();
      await settle();
    };
    const isOpen = () => byTestId('breakdown-field').length > 0;

    it('opens the popover, closes it when pressed again, and opens it once more', async () => {
      const { app, query } = setup(undefined, 'ownA');
      await app.execute();
      const button = buttonFor(query);
      const seen: boolean[] = [];
      for (let i = 0; i < 3; i += 1) {
        await press(button);
        seen.push(isOpen());
      }
      expect(seen).toEqual([true, false, true]);
      // A key press on it is a click with no pointer.
      button.click();
      await settle();
      expect(isOpen()).toBe(false);
      button.click();
      await settle();
      expect(isOpen()).toBe(true);
    });

    it('opens again after a press elsewhere closed it, and from another button in its place', async () => {
      const { app, query } = setup(undefined, 'ownB');
      await app.execute();
      const [first, second] = [buttonFor(query), buttonFor(query)];
      await press(first);
      await press(document.body);
      expect(isOpen()).toBe(false);
      await press(first);
      expect(isOpen()).toBe(true);
      await press(second);
      expect(isOpen()).toBe(true);
      await press(first);
      expect(isOpen()).toBe(true);
    });

    it('opens clear of the button, and goes with it', async () => {
      const { app, query } = setup(undefined, 'ownD');
      await app.execute();
      const button = buttonFor(query);
      button.getBoundingClientRect = () => new DOMRect(200, 100, 80, 28);
      await press(button);
      const popover = uiRoot()!.querySelector<HTMLElement>('[role="dialog"]')!;
      expect(popover.style.left).toBe('200px');
      expect(parseFloat(popover.style.top)).toBeGreaterThanOrEqual(128);

      button.remove();
      window.dispatchEvent(new Event('resize'));
      await new Promise((resolve) => { requestAnimationFrame(resolve); });
      expect(isOpen()).toBe(false);
    });

  });
});
