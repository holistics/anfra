import {
  afterEach, describe, expect, it, vi,
} from 'vitest';
import { testFrame, flush } from '../../app/testFrame';
import type { QueryAnomalies } from '../../common/types';
import ui from '../../app/ui/body';
import setup from './frame';
import body from './body';

const period = {
  name: 'week', fieldName: 'ordered_at', modelId: 'orders', label: 'Week', adhoc: false, isMeasure: false,
  semantic_type: 'date', arrow_type: { type: 'date', label: 'date32' }, db_type: 'date',
};
const measure = (name: string, label: string) => ({
  name, fieldName: name, modelId: 'orders', label, adhoc: false, isMeasure: true, aggregation: 'sum', expression: name,
  semantic_type: 'number', arrow_type: { type: 'decimal', label: 'decimal(38, 2)' }, db_type: 'numeric',
});
const category = { ...period, name: 'country', label: 'Country', semantic_type: 'text', arrow_type: { type: 'utf8', label: 'utf8' } };
const SKILL_COLUMNS = ['bucket', 'actual', 'expected', 'lower_bound', 'upper_bound', 'z_score', 'verdict'].map((name) => ({ name }));

const WEEK = 7 * 86_400_000;
const weekAt = (at: number) => new Date(Date.UTC(2026, 0, 5) + at * WEEK).toISOString().slice(0, 10);
const weeks = (values: number[], from = 0) => values.map((value, at) => [weekAt(from + at), String(value)]);

/**
 * What the skill's query answers for a series: `z` by week (normal elsewhere), a range around 100,
 * timestamps as the server writes them. The query judges from the 4th week, though the plugin
 * judges none before the 7th.
 */
function skillAnswer (values: number[], z: Record<number, number> = {}) {
  return {
    columns: SKILL_COLUMNS,
    values: values.map((value, at) => {
      const judged = at >= 3;
      const score = z[at] ?? 0.5;
      return [`${weekAt(at)}T00:00:00Z`, String(value), judged ? '100' : null, judged ? '70' : null, judged ? '130' : null,
        judged ? String(score) : null, !judged ? 'not assessed' : Math.abs(score) > 3 ? 'unusual' : 'normal'];
    }),
  };
}

/**
 * What the skill's query answers when it checks several measures at once: each measure's columns, by
 * its AQL in the query, as `skillAnswer` answers for its series, named as the query names them.
 */
function skillAnswerOf (request: { aql: string }, series: Record<string, [number[], Record<number, number>?]>) {
  const checked = [...request.aql.matchAll(/metric anomaly(_\d+)?_actual\s+= (\w+);/g)]
    .map(([, suffix = '', name]) => ({ suffix, answer: skillAnswer(...series[name]) }));
  const names = SKILL_COLUMNS.slice(1).map((column) => column.name);
  return {
    columns: [{ name: 'bucket' }, ...checked.flatMap(({ suffix }) => names.map((name) => ({ name: `${name}${suffix}` })))],
    values: checked[0].answer.values.map((row, at) => [row[0], ...checked.flatMap(({ answer }) => answer.values[at].slice(1))]),
  };
}

// Each test's frame lives on in the shared document, so each gets a query name of its own.
let made = 0;
function frame (columns: unknown[], runs: unknown[][][], checks: ((request: { aql: string }) => unknown)[] = [], permissions = {}) {
  made += 1;
  const name = `revenue${made}`;
  // The chart draws both kinds the plugin sets, so the kernel needs no badge (and no UI body) for them.
  document.body.innerHTML = `<section data-anfra-query="${name}" data-anfra-label="Revenue over time" data-anfra-annotations="mark series"></section>`;
  let run = 0;
  let checked = 0;
  const checkRequests: { aql: string, input: unknown }[] = [];
  const compareRequests: { aql: string, input: unknown }[] = [];
  const f = testFrame({
    setups: [['anomalies', setup]],
    bodies: { anfra: ui, anomalies: body },
    datasets: {
      sales: {
        name: 'sales',
        label: 'Sales',
        data_models: [{
          id: 'orders',
          name: 'orders',
          label: 'Orders',
          fields: [
            { name: 'ordered_at', type: 'date', is_custom_measure: false },
            { name: 'country', label: 'Country', type: 'text', is_custom_measure: false },
            { name: 'channel', label: 'Channel', type: 'text', is_custom_measure: false },
          ],
        }],
        metrics: [],
        permissions,
      } as never,
    },
    answers: {
      'core.submitQuery': () => ({ columns, values: runs[Math.min(run++, runs.length - 1)] }),
      'anomalies.runQuery': (request: { aql: string, input: unknown }) => {
        if (request.aql.includes('breakdown_value')) {
          compareRequests.push(request);
          return {
            columns: [{ name: 'bucket' }, { name: 'segment' }, { name: 'value' }],
            values: [[`${weekAt(7)}T00:00:00Z`, 'VN', '60'], [`${weekAt(8)}T00:00:00Z`, 'VN', '140'], [`${weekAt(7)}T00:00:00Z`, 'SG', '41'], [`${weekAt(8)}T00:00:00Z`, 'SG', '40']],
          };
        }
        checkRequests.push(request);
        return checks[Math.min(checked++, checks.length - 1)](request);
      },
    },
  });
  const app = f.anfra.createApp();
  const query = app.createQuery(name, { dataset: 'sales', aql: 'explore {\n  dimensions { week: orders.ordered_at | week() }\n  measures { revenue: revenue }\n}' });
  const anomalies = () => (query as unknown as { anomalies: QueryAnomalies }).anomalies;
  return {
    f, app, query, anomalies, checkRequests, compareRequests,
  };
}

/** The kernel's UI layer, and the popover's and the modal's content in it. */
const layer = () => document.querySelector('[data-anfra-layer] [data-part="anfra-ui"]')?.shadowRoot;
const panel = () => layer()?.querySelector('.popover .content')?.shadowRoot ?? undefined;
const modal = () => ({ title: layer()?.querySelector('.modal h2')?.textContent, content: layer()?.querySelector('.modal .content')?.shadowRoot ?? undefined });
const closePanel = () => (layer()?.querySelector('.popover .grip .close') as HTMLButtonElement).click();
const press = (root: ShadowRoot | undefined, selector: string) => (root!.querySelector(selector) as HTMLElement).click();

// Steady weeks, then a spike in week 9 and the return after it.
const SPIKY = [100, 102, 99, 101, 100, 102, 99, 101, 180, 100, 101];
const SPIKES = { 8: 5.6, 9: -3.8 };

afterEach(() => {
  layer()?.querySelectorAll<HTMLButtonElement>('.modal .close').forEach((button) => button.click());
  if (layer()?.querySelector('.popover')) closePanel();
  document.body.innerHTML = '';
});

describe('query.anomalies', () => {
  it('says whether a query can be checked: one series over time, and which measures', async () => {
    const over = frame([period, measure('revenue', 'Revenue'), measure('orders', 'Orders')], [weeks(SPIKY).map(([at, value]) => [at, value, '10'])]);
    expect(over.anomalies().available).toBe(false);
    await over.app.execute();
    expect(over.anomalies().available).toBe(true);
    expect(over.anomalies().measures).toEqual(['revenue', 'orders']);
    expect(over.anomalies()).toMatchObject({ status: 'off', summary: undefined });

    const by = frame([category, measure('revenue', 'Revenue')], [[['VN', '1'], ['SG', '2']]]);
    await by.app.execute();
    expect(by.anomalies().available).toBe(false);
    await expect(by.anomalies().detect()).rejects.toMatchObject({ code: 'invalid_request', entity: by.query.name });
  });

  it('offers no check in a declared app that doesn\'t allow exploratory queries, and says how to allow them', async () => {
    const { app, query, anomalies, checkRequests } = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY)]);
    app.markDeclared();
    await app.execute();
    expect(anomalies()).toMatchObject({ available: false, measures: [] });
    await expect(anomalies().detect()).rejects.toMatchObject({
      code: 'invalid_request', entity: query.name, message: expect.stringContaining('"guardrails": { "allowPluginExploratoryQueries": true }'),
    });
    expect(checkRequests).toEqual([]);
  });

  it('checks, and breaks down, in a declared app that allows them', async () => {
    const {
      f, app, anomalies, compareRequests,
    } = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY)], [() => skillAnswer(SPIKY, SPIKES)]);
    app.markDeclared({ allowPluginExploratoryQueries: true });
    await app.execute();
    expect(anomalies()).toMatchObject({ available: true, measures: ['revenue'] });
    await expect(anomalies().detect()).resolves.toMatchObject({ label: '2 unusual weeks' });
    await anomalies().showDetails({ at: weekAt(8) });
    await flush();
    press(panel(), '[data-key="break-down"]');
    await flush();
    press(panel(), '.fp input[value="orders.country"]');
    press(panel(), '.fp .a-button[data-variant="default"]');
    await flush();
    expect(compareRequests).toHaveLength(1);
    // Only the chart's own query goes out as the app's.
    expect(f.calls.filter((call) => call.name === 'core.submitQuery')).toHaveLength(1);
    expect(f.calls.filter((call) => call.name === 'anomalies.runQuery').map((call) => call.stamp)).toEqual([
      expect.objectContaining({ variant: 'anomalies' }), expect.objectContaining({ variant: 'anomalies' }),
    ]);
  });

  it('offers no check for a query it can\'t carry over, and says why, until the query changes', async () => {
    const { app, query, anomalies, checkRequests } = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY)]);
    const parts = 'dimensions { week: orders.ordered_at | week() } measures { revenue: revenue }';
    query.update({ aql: `explore { ${parts} relationships { orders.user_id > users.id } }` });
    await app.execute();
    expect(anomalies()).toMatchObject({ available: false, measures: [] });
    await expect(anomalies().detect()).rejects.toMatchObject({
      code: 'invalid_request',
      entity: query.name,
      message: `Query '${query.name}' can't be checked for anomalies. The chart's query has \`relationships\`, which the check can't carry over, so the check could judge other values than the chart's. To check the chart, write its query without it, unless the chart's numbers depend on it.`,
    });
    expect(checkRequests).toEqual([]);
    query.update({ aql: `explore { ${parts} } limit: 100` });
    await app.execute();
    expect(anomalies()).toMatchObject({ available: true, measures: ['revenue'] });
  });

  it('offers no check by the hour, or by a date worked out in the query', async () => {
    for (const [date, why] of [[{ ...period, transform: { kind: 'date_trunc', grain: 'hour' } }, 'it is by hour'], [{ ...period, adhoc: true }, 'worked out in the query']] as const) {
      const { app, anomalies } = frame([date, measure('revenue', 'Revenue')], [weeks(SPIKY)]);
      await app.execute();
      expect(anomalies()).toMatchObject({ available: false, measures: [] });
      await expect(anomalies().detect()).rejects.toThrow(why);
      expect(anomalies().status).toBe('off');
    }
  });

  it('offers no check to a reader who can\'t query the dataset', async () => {
    const { app, query, anomalies } = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY)], [], { can_query: false });
    app.markDeclared({ allowPluginExploratoryQueries: true });
    await app.execute();
    expect(anomalies()).toMatchObject({ available: false, measures: [] });
    await expect(anomalies().detect()).rejects.toMatchObject({ code: 'invalid_request', entity: query.name, message: expect.stringContaining("can't query its dataset") });
  });

  it('checks with the skill\'s query over the whole series, as a variant of the chart\'s query', async () => {
    const {
      f, app, anomalies, checkRequests,
    } = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY)], [() => skillAnswer(SPIKY, SPIKES)]);
    await app.execute();
    await anomalies().detect();
    expect(checkRequests).toHaveLength(1);
    expect(checkRequests[0].aql).toContain('bucket: orders.ordered_at | week()');
    expect(f.calls.find((call) => call.name === 'anomalies.runQuery')?.stamp)
      .toMatchObject({ variant: 'anomalies' });
  });

  it('marks the unusual weeks the chart shows and sets the expected range, answers a summary, and shows it in the panel', async () => {
    const {
      app, query, anomalies,
    } = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY)], [() => skillAnswer(SPIKY, SPIKES)]);
    await app.execute();
    const statuses: string[] = [];
    anomalies().subscribe(() => statuses.push(anomalies().status));
    const summary = await anomalies().detect();
    await flush();
    expect(statuses).toEqual(['checking', 'ready']);

    expect(summary).toMatchObject({
      measures: ['revenue'],
      grain: 'week',
      label: '2 unusual weeks',
      counts: { above: 1, below: 0, rebounds: 1 },
      unusual: [
        { at: weekAt(8), value: '180', direction: 'above', rebound: false },
        { at: weekAt(9), value: '100', direction: 'below', rebound: true },
      ],
    });
    expect(anomalies()).toMatchObject({ status: 'ready', summary });

    // Anchored on the chart's own periods, as its rows write them, not the check's timestamps.
    const marks = query.annotations.flatMap((annotation) => (annotation.kind === 'mark' ? [annotation] : []));
    expect(marks.map((mark) => [mark.label, mark.anchor.rows])).toEqual([
      ['Unusual', [{ week: weekAt(8) }]],
      ['Rebound', [{ week: weekAt(9) }]],
    ]);
    const band = query.annotations.find((annotation) => annotation.kind === 'series');
    expect(band?.kind === 'series' && band.anchor.points.length).toBe(SPIKY.length - 6);

    await expect(anomalies().showDetails()).resolves.toBe(true);
    await flush();
    expect(panel()?.querySelector('.period')?.textContent).toBe('5 Jan 2026 – 16 Mar 2026');
    expect(panel()?.querySelector('.headline')?.textContent).toBe('2 unusual weeks of Revenue');
  });

  it('reports only the weeks on the chart, judged against the whole series before them', async () => {
    const shown = SPIKY.slice(6);
    const { app, query, anomalies } = frame([period, measure('revenue', 'Revenue')], [weeks(shown, 6)], [() => skillAnswer(SPIKY, SPIKES)]);
    await app.execute();
    const summary = await anomalies().detect();
    expect(summary.unusual.map((bucket) => bucket.at)).toEqual([weekAt(8), weekAt(9)]);
    const band = query.annotations.find((annotation) => annotation.kind === 'series');
    // Every week on the chart has a range, even the first: the history before it is off the chart.
    expect(band?.kind === 'series' && band.anchor.points.map((point) => point.at.week)).toEqual(shown.map((_, at) => weekAt(6 + at)));
  });

  it('draws the range only over the weeks the check judged, not the opening ones or one still in progress', async () => {
    const values = [100, 101, 99, 100, 102, 101, 99, 100];
    const { app, query, anomalies } = frame([period, measure('revenue', 'Revenue')], [weeks(values)], [() => {
      const answer = skillAnswer(values);
      // The opening weeks come back with a range all the same, as the skill's query writes them.
      answer.values[1][3] = '90';
      answer.values[1][4] = '110';
      return answer;
    }]);
    await app.execute();
    await anomalies().detect();
    const band = query.annotations.find((annotation) => annotation.kind === 'series');
    expect(band?.kind === 'series' && band.anchor.points.map((point) => point.at.week)).toEqual([weekAt(6), weekAt(7)]);
  });

  it('opens the panel beside the chart, only once a check has finished', async () => {
    const { app, anomalies } = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY)], [() => skillAnswer(SPIKY, SPIKES)]);
    await app.execute();
    await expect(anomalies().showDetails()).resolves.toBe(false);
    expect(panel()).toBeUndefined();
    await anomalies().detect();
    await expect(anomalies().showDetails()).resolves.toBe(true);
    await flush();
    expect(layer()?.querySelector('.popover')?.getAttribute('role')).toBe('dialog');
    expect(panel()?.querySelectorAll('.bucket')).toHaveLength(2);
    // The close button in its grip closes it.
    closePanel();
    await flush();
    expect(panel()).toBeUndefined();
  });

  it('opens again on the next click after the panel failed to open', async () => {
    const { app, anomalies } = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY)], [() => skillAnswer(SPIKY, SPIKES)]);
    await app.execute();
    await anomalies().detect();
    const draw = vi.spyOn(ui, 'popover').mockImplementationOnce(() => { throw new Error('no room'); });
    await expect(anomalies().showDetails()).rejects.toThrow('no room');
    draw.mockRestore();
    await expect(anomalies().showDetails()).resolves.toBe(true);
    await flush();
    expect(panel()?.querySelectorAll('.bucket')).toHaveLength(2);
  });

  it('warns when the chart shows other values than the ones checked', async () => {
    const other = SPIKY.map((value, at) => (at === 8 ? 90 : value));
    const { app, anomalies } = frame([period, measure('revenue', 'Revenue')], [weeks(other)], [() => skillAnswer(SPIKY, SPIKES)]);
    await app.execute();
    await anomalies().detect();
    await anomalies().showDetails();
    await flush();
    expect(panel()?.querySelector('.notes')?.textContent).toContain('The chart shows other values than the ones checked for 2 Mar 2026.');
  });

  it('checks each new result again until cleared, then clears its annotations and closes the panel', async () => {
    const calm = [100, 101, 100, 101, 100, 101, 100, 101];
    const {
      app, query, anomalies,
    } = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY), weeks(calm)], [() => skillAnswer(SPIKY, SPIKES), () => skillAnswer(calm)]);
    await app.execute();
    await anomalies().detect();
    await anomalies().showDetails();
    await flush();
    expect(panel()?.querySelectorAll('.bucket')).toHaveLength(2);
    await app.refresh();
    await flush();
    expect(anomalies()).toMatchObject({ status: 'ready', summary: { label: 'Nothing unusual', unusual: [] } });
    expect(query.annotations.filter((annotation) => annotation.kind === 'mark')).toEqual([]);
    // The open panel shows the new check.
    expect(panel()?.querySelector('.headline')?.textContent).toBe('No unusual weeks of Revenue');

    anomalies().clear();
    await flush();
    expect(anomalies()).toMatchObject({ status: 'off', summary: undefined });
    expect(query.annotations).toEqual([]);
    expect(panel()).toBeUndefined();
  });

  it('shows "Detecting…" in the open panel while a new result is checked, then why the check failed', async () => {
    let answer: (value: unknown) => void = () => {};
    const { app, anomalies } = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY)], [
      () => skillAnswer(SPIKY, SPIKES),
      () => new Promise((resolve) => { answer = resolve; }),
      () => { throw Object.assign(new Error('boom'), { name: 'DataAppError', code: 'query_failed', scope: 'server', message: 'The warehouse timed out.' }); },
    ]);
    await app.execute();
    await anomalies().detect();
    await anomalies().showDetails();
    await flush();
    expect(panel()?.querySelectorAll('.bucket')).toHaveLength(2);
    // A refresh: the check runs again, and the panel stops showing the last one's weeks.
    const refreshed = app.refresh();
    await flush();
    expect(anomalies().status).toBe('checking');
    expect(panel()?.querySelector('.bucket')).toBeNull();
    expect(panel()?.querySelector('[role="status"]')?.textContent).toMatch(/^Detecting…/);
    answer(skillAnswer(SPIKY, SPIKES));
    await refreshed;
    await flush();
    expect(panel()?.querySelectorAll('.bucket')).toHaveLength(2);
    // The next check fails: the panel says why, rather than showing the weeks of a result it couldn't check.
    await app.refresh();
    await flush();
    expect(anomalies().status).toBe('failed');
    expect(panel()?.querySelector('.bucket')).toBeNull();
    expect(panel()?.querySelector('[role="alert"]')?.textContent).toBe("Couldn't detect anomalies. The warehouse timed out.");
  });

  it('fails when the check fails, and detect() retries', async () => {
    const { app, anomalies } = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY)], [
      () => { throw Object.assign(new Error('boom'), { name: 'DataAppError', code: 'query_failed', scope: 'server', message: 'The warehouse timed out.' }); },
      () => skillAnswer(SPIKY, SPIKES),
    ]);
    await app.execute();
    await expect(anomalies().detect()).rejects.toBeTruthy();
    expect(anomalies().status).toBe('failed');
    expect(anomalies().error).toBeTruthy();
    await expect(anomalies().detect()).resolves.toMatchObject({ label: '2 unusual weeks' });
    expect(anomalies()).toMatchObject({ status: 'ready', error: undefined });
  });

  describe('a query of several measures', () => {
    // Orders jump in week 6, the first one judged; revenue in week 8, and returns in week 9.
    const ORDERS = [10, 11, 10, 11, 10, 11, 30, 11, 10, 11, 10];
    const several = () => frame([period, measure('revenue', 'Revenue'), measure('orders', 'Orders')], [
      weeks(SPIKY).map(([at, value], index) => [at, value, String(ORDERS[index])]),
    ], [(request) => skillAnswerOf(request, { revenue: [SPIKY, SPIKES], orders: [ORDERS, { 6: 6.1 }] })]);

    it('checks every measure in one query, each judged on its own, and sums them up', async () => {
      const {
        app, query, anomalies, checkRequests,
      } = several();
      await app.execute();
      const summary = await anomalies().detect();
      expect(checkRequests).toHaveLength(1);
      expect(checkRequests[0].aql).toContain('metric anomaly_1_actual     = revenue;');
      expect(checkRequests[0].aql).toContain('metric anomaly_2_actual     = orders;');
      expect(checkRequests[0].aql).toContain('verdict_2: anomaly_2_verdict');
      expect(summary).toMatchObject({
        measures: ['revenue', 'orders'],
        label: '3 unusual weeks',
        counts: { above: 2, below: 0, rebounds: 1 },
        unusual: [
          { measure: 'orders', at: weekAt(6), value: '30' },
          { measure: 'revenue', at: weekAt(8), value: '180' },
          { measure: 'revenue', at: weekAt(9), rebound: true },
        ],
      });
      // Every measure's marks, each naming its measure; the expected range of one only.
      const marks = query.annotations.flatMap((annotation) => (annotation.kind === 'mark' ? [annotation] : []));
      expect(marks.map((mark) => [mark.anchor.measure, mark.detail])).toEqual([
        ['revenue', 'Revenue ↑ 5.6× usual swing'],
        ['revenue', 'Revenue ↓ 3.8× usual swing'],
        ['orders', 'Orders ↑ 6.1× usual swing'],
      ]);
      expect(query.annotations.filter((annotation) => annotation.kind === 'series').map((band) => band.anchor.measure)).toEqual(['revenue']);
    });

    it('counts a week unusual in two measures once', async () => {
      const { app, anomalies } = frame([period, measure('revenue', 'Revenue'), measure('orders', 'Orders')], [
        weeks(SPIKY).map(([at, value]) => [at, value, value]),
      ], [(request) => skillAnswerOf(request, { revenue: [SPIKY, { 8: 5.6 }], orders: [SPIKY, { 8: 5.6 }] })]);
      await app.execute();
      expect(await anomalies().detect()).toMatchObject({ label: '1 unusual week', unusual: [{ measure: 'revenue' }, { measure: 'orders' }] });
    });

    it('checks only the measures named, and refuses one the query lacks', async () => {
      const { app, anomalies, checkRequests } = several();
      await app.execute();
      await expect(anomalies().detect({ measures: ['refunds'] })).rejects.toMatchObject({ code: 'invalid_request', message: expect.stringContaining('revenue, orders') });
      await expect(anomalies().detect({ measures: [] })).rejects.toMatchObject({ code: 'invalid_request' });
      expect(await anomalies().detect({ measures: ['orders'] })).toMatchObject({ measures: ['orders'], label: '1 unusual week' });
      expect(checkRequests).toHaveLength(1);
      expect(checkRequests[0].aql).toContain('metric anomaly_actual     = orders;');
    });

    it('fails as a whole when its query fails', async () => {
      const { app, anomalies } = frame([period, measure('revenue', 'Revenue'), measure('orders', 'Orders')], [
        weeks(SPIKY).map(([at, value]) => [at, value, '10']),
      ], [() => { throw new Error('warehouse down'); }]);
      await app.execute();
      await expect(anomalies().detect()).rejects.toBeTruthy();
      expect(anomalies()).toMatchObject({ status: 'failed', summary: undefined });
    });

    it('shows each measure\'s own rows and query in Query & data, and the SQL that ran for all', async () => {
      const { app, anomalies } = frame([period, measure('revenue', 'Revenue'), measure('orders', 'Orders')], [
        weeks(SPIKY).map(([at, value], index) => [at, value, String(ORDERS[index])]),
      ], [(request) => ({
        ...skillAnswerOf(request, { revenue: [SPIKY, SPIKES], orders: [ORDERS, { 6: 6.1 }] }),
        debug: { fromCache: false, executedAql: request.aql, executedSql: 'SELECT both' },
      })]);
      await app.execute();
      await anomalies().detect();
      await anomalies().showDetails({ at: weekAt(6) });
      await flush();
      press(panel(), '[data-key="tab:query"]');
      await flush();
      const content = panel();
      expect(content!.querySelector('.qd-rows tr.on')?.textContent).toContain('30');
      expect(content!.querySelector('.ran')?.textContent).toContain('checked with 1 other measure in one query');
      const aql = content!.querySelector('.qd-code')?.textContent ?? '';
      expect(aql).toContain('anomaly_actual     = orders;');
      expect(aql).not.toContain('revenue');
      press(content, '[data-key="code:sql"]');
      expect(content!.querySelector('.qd-code')?.textContent).toContain('SELECT both');
    });

    it('shows one measure in the panel, the one the app asks for; a mark\'s click opens its measure, and the chart draws that one\'s range', async () => {
      const { app, query, anomalies } = several();
      await app.execute();
      await anomalies().detect();
      const bands = () => query.annotations.filter((annotation) => annotation.kind === 'series').map((band) => band.anchor.measure);
      // The first measure with an unusual week, as the panel always drew: no tabs.
      await anomalies().showDetails();
      await flush();
      expect(panel()?.querySelector('.headline')?.textContent).toBe('2 unusual weeks of Revenue');
      expect(panel()?.querySelector('[role="tab"]')).toBeNull();

      // The app's own control for orders: the panel opens again on it, and the range moves to its line.
      await anomalies().showDetails({ measure: 'orders' });
      await flush();
      expect(panel()?.querySelector('.headline')?.textContent).toBe('1 unusual week of Orders');
      expect(layer()?.querySelectorAll('.popover')).toHaveLength(1);
      expect(bands()).toEqual(['orders']);
      // The title's measure menu switches back: the panel opens again on revenue, and the range moves with it.
      press(panel(), '.headline button.metric');
      press(panel(), '[data-key="metric:revenue"]');
      await flush();
      expect(panel()?.querySelector('.headline')?.textContent).toBe('2 unusual weeks of Revenue');
      expect(bands()).toEqual(['revenue']);
      await anomalies().showDetails({ measure: 'orders' });
      await flush();
      press(panel(), '.bucket');
      await flush();
      expect(anomalies().selected).toMatchObject({ measure: 'orders', at: weekAt(6) });

      // A mark of revenue's: the panel shows revenue, at that week.
      await anomalies().showDetails({ at: weekAt(8) });
      await flush();
      expect(anomalies().selected).toMatchObject({ measure: 'revenue', at: weekAt(8) });
      expect(panel()?.querySelector('.week')?.textContent).toContain('2 Mar 2026');
      expect(bands()).toEqual(['revenue']);
      // With no week, a measure opens at its list, as showDetails() does.
      await anomalies().showDetails({ measure: 'orders' });
      await flush();
      expect(panel()?.querySelectorAll('.bucket')).toHaveLength(1);
      expect(anomalies().selected).toBeUndefined();
      await expect(anomalies().showDetails({ measure: 'refunds' })).resolves.toBe(false);
    });

    it('draws no marks from the last check while a new result is checked, even when the app shows another measure', async () => {
      let answer: (value: unknown) => void = () => {};
      const respond = (request: Parameters<typeof skillAnswerOf>[0]) => skillAnswerOf(request, { revenue: [SPIKY, SPIKES], orders: [ORDERS, { 6: 6.1 }] });
      const { app, query, anomalies } = frame([period, measure('revenue', 'Revenue'), measure('orders', 'Orders')], [
        weeks(SPIKY).map(([at, value], index) => [at, value, String(ORDERS[index])]),
      ], [respond, (request) => new Promise((resolve) => { answer = () => resolve(respond(request)); })]);
      await app.execute();
      await anomalies().detect();
      expect(query.annotations.length).toBeGreaterThan(0);
      const refreshed = app.refresh();
      await flush();
      expect(anomalies().status).toBe('checking');
      await anomalies().showDetails({ measure: 'orders' });
      expect(query.annotations).toEqual([]);
      answer(undefined);
      await refreshed;
      await flush();
      expect(query.annotations.filter((annotation) => annotation.kind === 'series').map((band) => band.anchor.measure)).toEqual(['orders']);
    });

    it('closes a panel on a measure detection no longer checks', async () => {
      const { app, anomalies } = several();
      await app.execute();
      await anomalies().detect();
      await anomalies().showDetails({ measure: 'orders' });
      await flush();
      expect(panel()).toBeDefined();
      await anomalies().detect({ measures: ['revenue'] });
      await flush();
      expect(panel()).toBeUndefined();
    });
  });

  it('says when the series has too few weeks to check', async () => {
    const { app, anomalies } = frame([period, measure('revenue', 'Revenue')], [weeks([1, 2, 3])], [() => skillAnswer([1, 2, 3])]);
    await app.execute();
    expect(await anomalies().detect()).toMatchObject({ label: 'Not enough history', unjudged: 'history' });
    await anomalies().showDetails();
    await flush();
    expect(panel()?.querySelector('.line')?.textContent).toContain('The first 6 weeks of the data aren\'t checked');
  });

  it('refuses before the query has run', async () => {
    const { anomalies } = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY)]);
    await expect(anomalies().detect()).rejects.toMatchObject({ code: 'invalid_request', message: expect.stringContaining('no result yet') });
  });

  describe('the panel', () => {
    const ready = async () => {
      const made = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY)], [() => ({
        ...skillAnswer(SPIKY, SPIKES), debug: { fromCache: false, executedAql: 'explore { ... }', executedSql: 'SELECT 1' },
      })]);
      await made.app.execute();
      await made.anomalies().detect();
      return made;
    };
    /** The panel open at the spike's week. */
    const atSpike = async () => {
      const made = await ready();
      await made.anomalies().showDetails({ at: weekAt(8) });
      await flush();
      return made;
    };

    it('opens at the bucket the app names, which the app draws highlighted until the panel closes', async () => {
      const { anomalies } = await ready();
      let heard = 0;
      anomalies().subscribe(() => { heard += 1; });
      await anomalies().showDetails({ at: weekAt(8) });
      await flush();
      expect(panel()?.querySelector('.week')?.textContent).toContain('2 Mar 2026');
      expect(anomalies().selected).toMatchObject({ measure: 'revenue', at: weekAt(8) });
      expect(heard).toBe(1);
      // Open already: a mark's click moves it to that bucket; the count's, to the list.
      await anomalies().showDetails({ at: weekAt(9) });
      await flush();
      expect(panel()?.querySelector('.week')?.textContent).toContain('9 Mar 2026');
      expect(anomalies().selected).toMatchObject({ measure: 'revenue', at: weekAt(9) });
      await anomalies().showDetails();
      await flush();
      expect(panel()?.querySelectorAll('.bucket')).toHaveLength(2);
      expect(anomalies().selected).toBeUndefined();
      press(panel(), '.bucket');
      await flush();
      expect(anomalies().selected).toMatchObject({ measure: 'revenue', at: weekAt(8) });
      closePanel();
      await flush();
      expect(anomalies().selected).toBeUndefined();
    });

    it('states the week before each unusual week, and leaves the weeks not judged for history to Limitations', async () => {
      const { anomalies } = await ready();
      await anomalies().showDetails();
      await flush();
      // The weeks with too little history before them go unsaid in the list: Limitations names them.
      expect(panel()?.querySelector('.notes')).toBeNull();
      await anomalies().showDetails({ at: weekAt(8) });
      await flush();
      expect(panel()?.querySelector('.finding .sentence')?.textContent).toBe('Revenue increased from 101 to 180 between the week of 23 Feb 2026 and the week of 2 Mar 2026');
    });

    it('explains a bucket in its Details tab, with the check\'s own numbers', async () => {
      const { anomalies } = await atSpike();
      press(panel(), '[data-key="tab:details"]');
      await flush();
      const content = panel();
      expect(modal().content).toBeUndefined();
      expect(anomalies().selected).toMatchObject({ measure: 'revenue', at: weekAt(8) });
      expect([...content!.querySelectorAll('.cd-item')].map((item) => item.textContent)).toEqual(['1. Expected value', '2. Expected range', '3. Flag']);
      // The skill's rows: previous 101, expected 100, range 70 to 130 (a swing of 10), actual 180.
      const rows = (step: number) => [...content!.querySelectorAll('.cd-panel')[step].querySelectorAll('.calc-row')].map((row) => [...row.children].map((cell) => cell.textContent));
      expect(rows(0)).toEqual([['', 'Previous week\'s revenue', '101'], ['−', 'Average weekly change', '1'], ['=', 'Expected value', '100']]);
      expect(rows(2).at(-1)).toEqual(['=', 'Usual swings off', '8×']);
      expect(content!.querySelectorAll('.cd-panel')[0].querySelector('svg')).not.toBeNull();
      expect(content!.querySelectorAll('.cd-panel')[1].querySelector('svg')).not.toBeNull();
    });

    it('shows the check\'s rows, with the bucket\'s highlighted, and its AQL and SQL', async () => {
      await atSpike();
      press(panel(), '[data-key="tab:query"]');
      await flush();
      const content = panel();
      expect(modal().content).toBeUndefined();
      // The class layer draws the tabs and badges; the panel's own styles read anfra-design's type tokens, with fallbacks.
      const css = [...content!.querySelectorAll('style')].map((style) => style.textContent).join('');
      expect(css).toContain('.a-tab');
      expect(css).toContain('var(--anfra-type-body, ');
      expect(content!.querySelector('tr.on .a-badge')?.getAttribute('data-variant')).toBe('destructive');
      expect([...content!.querySelectorAll('.qd-head .a-tab')].map((tab) => tab.textContent)).toEqual(['AQL', 'SQL']);
      expect(content!.querySelectorAll('.qd-rows tbody tr')).toHaveLength(SPIKY.length);
      expect(content!.querySelector('tr.on td')?.textContent).toBe('2 Mar 2026');
      expect(content!.querySelector('.copy')?.getAttribute('aria-label')).toBe('Copy the AQL');
      press(content, '[data-key="code:sql"]');
      expect(content!.querySelector('.qd-code pre')?.textContent).toBe('SELECT 1');
      // Coloured as the panel's code blocks are, from the same tokenizer and colours.
      expect(content!.querySelector('.qd-code pre .tok-kw')?.textContent).toBe('SELECT');
      expect(css).toContain('.tok-kw');
      // The copy button copies the shown code, as a selection does (the frame may not use the Clipboard API).
      const copied: string[] = [];
      // jsdom has no execCommand: stand one in that records what was selected when it copied.
      Object.defineProperty(document, 'execCommand', {
        configurable: true,
        value: (command: string) => {
          copied.push(`${command}:${(document.querySelector('body > textarea') as HTMLTextAreaElement | null)?.value}`);
          return true;
        },
      });
      const copy = content!.querySelector('.copy') as HTMLButtonElement;
      expect(copy.hidden).toBe(false);
      expect(copy.getAttribute('aria-label')).toBe('Copy the SQL');
      copy.click();
      expect(copied).toEqual(['copy:SELECT 1']);
      expect(copy.getAttribute('aria-label')).toBe('Copied');
      delete (document as { execCommand?: unknown }).execCommand;
    });

    it('breaks a bucket down by the fields picked under the button, in the chart\'s scope, and ticks them next time', async () => {
      const { f, query, anomalies, compareRequests } = await atSpike();
      press(panel(), '[data-key="break-down"]');
      await flush();
      // A popover in the panel, not a modal: the panel stays open under it.
      expect(modal().content).toBeUndefined();
      const picker = panel()!.querySelector('.fp')!;
      expect(picker.querySelector('.fp-head h3')?.textContent).toBe('Break down by');
      expect([...picker.querySelectorAll('.fp-field')].map((label) => label.textContent)).toEqual(['Country', 'Channel']);
      const box = (id: string) => picker.querySelector(`input[value="${id}"]`) as HTMLInputElement;
      // Nothing is ticked the first time.
      expect(picker.querySelector('.fp-foot .picked')?.textContent).toBe('0 selected');
      box('orders.country').click();
      (picker.querySelector('.a-button[data-variant="default"]') as HTMLButtonElement).click();
      await flush();
      expect(panel()?.querySelector('.fp')).toBeNull();

      // Broken down by Country: VN rose 80 and SG fell 1, against a net rise of 79.
      expect(compareRequests).toHaveLength(1);
      expect(compareRequests[0].aql).toContain('segment: orders.country');
      expect(compareRequests[0].aql).toContain(`orders.ordered_at >= @${weekAt(7)}`);
      expect(compareRequests[0].aql).toContain(`orders.ordered_at < @${weekAt(9)}`);
      expect(f.calls.find((call) => call.request === compareRequests[0])?.stamp).toMatchObject({ query: query.name, variant: 'anomalies' });
      expect(panel()?.querySelector('.field-head .field-name')?.textContent).toBe('Country');
      press(panel(), '[data-key="field:orders.country"]');
      // VN is the row's head, so the list under it starts at SG.
      expect([...panel()!.querySelectorAll('.bar-name')].map((name) => name.textContent)).toEqual(['SG']);

      // Another bucket's picker opens on the same fields. The frame keeps them, and asks the host for nothing.
      await anomalies().showDetails({ at: weekAt(9) });
      await flush();
      press(panel(), '[data-key="break-down"]');
      await flush();
      expect([...panel()!.querySelectorAll<HTMLInputElement>('.fp input:checked')].map((input) => input.value)).toEqual(['orders.country']);
      expect(new Set(f.calls.map((call) => call.name).filter((name) => name.startsWith('anomalies.')))).toEqual(new Set(['anomalies.runQuery']));
    });

    it('opens with a grip to drag it by, and stays where it was dropped while the field picker opens and closes', async () => {
      const { anomalies } = await atSpike();
      const box = () => layer()!.querySelector<HTMLElement>('.popover')!;
      const grip = box().querySelector<HTMLElement>('.grip')!;
      expect(grip.querySelector('.close')?.getAttribute('aria-label')).toBe('Close');
      const placed = [box().style.left, box().style.top];
      grip.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, button: 0, clientX: 10, clientY: 10 }));
      grip.dispatchEvent(new MouseEvent('pointermove', { bubbles: true, clientX: 210, clientY: 130 }));
      grip.dispatchEvent(new MouseEvent('pointerup', { bubbles: true, clientX: 210, clientY: 130 }));
      await new Promise((resolve) => { requestAnimationFrame(resolve); });
      const dropped = [box().style.left, box().style.top];
      expect(dropped).not.toEqual(placed);

      press(panel(), '[data-key="break-down"]');
      await flush();
      expect(panel()?.querySelector('.fp')).not.toBeNull();
      press(panel(), '[data-key="break-down"]');
      await flush();
      expect(panel()?.querySelector('.fp')).toBeNull();
      expect([box().style.left, box().style.top]).toEqual(dropped);
      expect(panel()?.querySelector('.week')?.textContent).toContain('2 Mar 2026');

      // Closed by the reader, it opens beside the chart again.
      closePanel();
      await anomalies().showDetails();
      await flush();
      expect([box().style.left, box().style.top]).toEqual(placed);
    });

    it('leaves the breakdown as it was when the picker closes with nothing picked', async () => {
      const { compareRequests } = await atSpike();
      press(panel(), '[data-key="break-down"]');
      await flush();
      expect((panel()!.querySelector('.fp .a-button[data-variant="default"]') as HTMLButtonElement).disabled).toBe(true);
      panel()!.querySelector('.fp input')!.dispatchEvent(new KeyboardEvent('keydown', {
        key: 'Escape', bubbles: true, composed: true, cancelable: true,
      }));
      await flush();
      expect(panel()?.querySelector('.fp')).toBeNull();
      expect(compareRequests).toHaveLength(0);
      expect(panel()?.querySelector('[data-key="break-down"]')).not.toBeNull();
    });

    it('compares nothing by a field the chart holds to one value, once its filters change', async () => {
      const { f, query, compareRequests } = await atSpike();
      press(panel(), '[data-key="break-down"]');
      await flush();
      (panel()!.querySelector('.fp input[value="orders.country"]') as HTMLInputElement).click();
      (panel()!.querySelector('.fp .a-button[data-variant="default"]') as HTMLButtonElement).click();
      await flush();
      expect(compareRequests).toHaveLength(1);

      const filter = f.anfra.apps[0].createFilter('country', { type: 'string' });
      f.anfra.apps[0].mapControl(filter, query, { field: 'orders.country' });
      filter.setCondition({ operator: 'is', values: ['VN'] });
      await f.anfra.apps[0].execute();
      await flush();
      await flush();
      expect(compareRequests).toHaveLength(1);
      expect(panel()?.querySelector('.field-row.note .field-note')?.textContent).toBe('The chart shows VN only, so there\'s no split by Country');
    });
  });
});
