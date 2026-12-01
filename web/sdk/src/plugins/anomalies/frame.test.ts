import { afterEach, describe, expect, it } from 'vitest';
import { testFrame, flush } from '../../app/testFrame';
import type { QueryAnomalies } from '../../common/types';
import ui from '../../app/ui/body';
import setup, { DETAILS_TAB } from './frame';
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
 * timestamps as the server writes them. Weeks before the 3rd are not assessed.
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

// Each test's frame lives on in the shared document, so each gets a query name of its own.
let made = 0;
function frame (columns: unknown[], runs: unknown[][][], checks: (() => unknown)[] = []) {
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
      } as never,
    },
    answers: {
      'core.submitQuery': (request: { aql: string, input: unknown }) => {
        if (request.aql.includes('breakdown_value')) {
          compareRequests.push(request);
          return {
            columns: [{ name: 'bucket' }, { name: 'segment' }, { name: 'value' }],
            values: [[`${weekAt(7)}T00:00:00Z`, 'VN', '60'], [`${weekAt(8)}T00:00:00Z`, 'VN', '140'], [`${weekAt(7)}T00:00:00Z`, 'SG', '41'], [`${weekAt(8)}T00:00:00Z`, 'SG', '40']],
          };
        }
        if (request.aql.includes('anomaly_actual')) {
          checkRequests.push(request);
          return checks[Math.min(checked++, checks.length - 1)]();
        }
        return { columns, values: runs[Math.min(run++, runs.length - 1)] };
      },
      'anomalies.report': () => null,
      'anfra.reveal': () => true,
    },
  });
  const app = f.anfra.createApp();
  const query = app.createQuery(name, { dataset: 'sales', aql: 'explore {\n  dimensions { week: orders.ordered_at | week() }\n  measures { revenue: revenue }\n}' });
  const anomalies = () => (query as unknown as { anomalies: QueryAnomalies }).anomalies;
  return {
    f, app, query, anomalies, checkRequests, compareRequests,
  };
}

const reports = (f: ReturnType<typeof frame>['f']) => f.calls.filter((call) => call.name === 'anomalies.report').map((call) => call.request as { findings: unknown });

// Steady weeks, then a spike in week 9 and the return after it.
const SPIKY = [100, 102, 99, 101, 100, 102, 99, 101, 180, 100, 101];
const SPIKES = { 8: 5.6, 9: -3.8 };

afterEach(() => { document.body.innerHTML = ''; });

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

  it('checks with the skill\'s query over the whole series, as a variant of the chart\'s query', async () => {
    const {
      f, app, anomalies, checkRequests,
    } = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY)], [() => skillAnswer(SPIKY, SPIKES)]);
    await app.execute();
    await anomalies().detect();
    expect(checkRequests).toHaveLength(1);
    expect(checkRequests[0].aql).toContain('bucket: orders.ordered_at | week()');
    expect(f.calls.find((call) => call.name === 'core.submitQuery' && (call.request as { aql: string }).aql.includes('anomaly_actual'))?.stamp)
      .toMatchObject({ variant: 'anomalies' });
  });

  it('marks the unusual weeks the chart shows and sets the expected range, answers a summary, and tells the panel', async () => {
    const {
      f, app, query, anomalies,
    } = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY)], [() => skillAnswer(SPIKY, SPIKES)]);
    await app.execute();
    const statuses: string[] = [];
    anomalies().subscribe(() => statuses.push(anomalies().status));
    const summary = await anomalies().detect();
    await flush();
    expect(statuses).toEqual(['checking', 'ready']);

    expect(summary).toMatchObject({
      measure: 'revenue',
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
    expect(band?.kind === 'series' && band.anchor.points.length).toBe(SPIKY.length - 3);

    expect(reports(f).at(-1)?.findings).toMatchObject({
      title: 'Revenue over time', measure: 'revenue', timeField: 'orders.ordered_at', grain: 'week', from: weekAt(0), to: weekAt(10),
    });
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
    const values = [100, 101, 99, 100, 102];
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
    expect(band?.kind === 'series' && band.anchor.points.map((point) => point.at.week)).toEqual([weekAt(3), weekAt(4)]);
  });

  it('opens the panel\'s tab at the query', async () => {
    const { f, app, anomalies } = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY)], [() => skillAnswer(SPIKY, SPIKES)]);
    await app.execute();
    await anomalies().detect();
    await anomalies().showDetails();
    expect(f.calls.find((call) => call.name === 'anfra.reveal')?.request).toMatchObject({ entity: 'query', tab: DETAILS_TAB });
  });

  it('checks each new result again until cleared, then clears its annotations and closes the panel', async () => {
    const calm = [100, 101, 100, 101, 100, 101];
    const {
      f, app, query, anomalies,
    } = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY), weeks(calm)], [() => skillAnswer(SPIKY, SPIKES), () => skillAnswer(calm)]);
    await app.execute();
    await anomalies().detect();
    await app.refresh();
    await flush();
    expect(anomalies()).toMatchObject({ status: 'ready', summary: { label: 'Nothing unusual', unusual: [] } });
    expect(query.annotations.filter((annotation) => annotation.kind === 'mark')).toEqual([]);

    anomalies().clear();
    await flush();
    expect(anomalies()).toMatchObject({ status: 'off', summary: undefined });
    expect(query.annotations).toEqual([]);
    expect(reports(f).at(-1)).toMatchObject({ findings: null, cleared: true });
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

  it('asks which measure to check on a query with several, and checks the one named', async () => {
    const { app, anomalies, checkRequests } = frame([period, measure('revenue', 'Revenue'), measure('orders', 'Orders')], [
      weeks(SPIKY).map(([at, value]) => [at, value, '10']),
    ], [() => skillAnswer(SPIKY, SPIKES)]);
    await app.execute();
    await expect(anomalies().detect()).rejects.toMatchObject({ code: 'invalid_request', message: expect.stringContaining('revenue, orders') });
    await expect(anomalies().detect({ measure: 'refunds' })).rejects.toMatchObject({ code: 'invalid_request' });
    await anomalies().detect({ measure: 'orders' });
    expect(checkRequests[0].aql).toContain('metric anomaly_actual     = orders;');
  });

  it('says when the series has too few weeks to check', async () => {
    const { f, app, anomalies } = frame([period, measure('revenue', 'Revenue')], [weeks([1, 2, 3])], [() => skillAnswer([1, 2, 3])]);
    await app.execute();
    expect(await anomalies().detect()).toMatchObject({ label: 'Not enough history', unjudged: 'history' });
    expect(reports(f).at(-1)?.findings).toMatchObject({ unjudged: 'history' });
  });

  it('refuses before the query has run', async () => {
    const { anomalies } = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY)]);
    await expect(anomalies().detect()).rejects.toMatchObject({ code: 'invalid_request', message: expect.stringContaining('no result yet') });
  });

  describe('the Details view\'s modals', () => {
    const modal = () => {
      const uiRoot = document.querySelector('[data-anfra-layer] [data-part="anfra-ui"]')?.shadowRoot;
      const content = uiRoot?.querySelector('[role="dialog"] .content')?.shadowRoot;
      return { title: uiRoot?.querySelector('[role="dialog"] h2')?.textContent, content };
    };
    const ready = async () => {
      const made = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY)], [() => ({
        ...skillAnswer(SPIKY, SPIKES), debug: { fromCache: false, executedAql: 'explore { ... }', executedSql: 'SELECT 1' },
      })]);
      await made.app.execute();
      await made.anomalies().detect();
      return made;
    };

    it('explains a bucket: how it was flagged, in three steps with its own numbers', async () => {
      const { f, query } = await ready();
      await f.call('anomalies.explain', { app: 0, query: query.name, at: weekAt(8) });
      await flush();
      const { title, content } = modal();
      expect(title).toBe('How this week was flagged');
      expect([...content!.querySelectorAll('.cd-item-t')].map((item) => item.textContent)).toEqual(['Expected value', 'Expected range', 'Flag']);
      expect(content!.querySelector('.sub')?.textContent).toBe('Revenue · 2 Mar 2026');
      // The skill's rows: previous 101, expected 100, range 70 to 130 (a swing of 10), actual 180.
      const rows = (panel: number) => [...content!.querySelectorAll('.cd-panel')[panel].querySelectorAll('.calc-row')].map((row) => [...row.children].map((cell) => cell.textContent));
      expect(rows(0)).toEqual([['', 'Previous week\'s revenue', '101'], ['−', 'Average weekly change', '1'], ['=', 'Expected value', '100']]);
      expect(rows(2).at(-1)).toEqual(['=', 'Usual swings off', '8×']);
      expect(content!.querySelectorAll('.cd-panel')[0].querySelector('svg')).not.toBeNull();
      expect(content!.querySelectorAll('.cd-panel')[1].querySelector('svg')).not.toBeNull();
    });

    it('shows the check\'s rows, with the bucket\'s highlighted, and its AQL and SQL', async () => {
      const { f, query } = await ready();
      await f.call('anomalies.queryData', { app: 0, query: query.name, at: weekAt(8) });
      await flush();
      const { title, content } = modal();
      expect(title).toBe('Query & data');
      // The class layer draws the tabs and badges; the modal's own styles read anfra-design's type tokens, with fallbacks.
      const css = content!.querySelector('style')?.textContent ?? '';
      expect(css).toContain('.a-tab');
      expect(css).toContain('var(--anfra-type-body, ');
      expect(content!.querySelector('tr.on .a-badge')?.getAttribute('data-variant')).toBe('destructive');
      expect([...content!.querySelectorAll('.a-tabs .a-tab')].map((tab) => tab.textContent)).toEqual(['Data', 'AQL', 'SQL']);
      expect(content!.querySelectorAll('tbody tr')).toHaveLength(SPIKY.length);
      expect(content!.querySelector('tr.on td')?.textContent).toBe('2 Mar 2026');
      expect((content!.querySelector('.copy') as HTMLButtonElement).hidden).toBe(true);
      (content!.querySelectorAll('.a-tabs .a-tab')[2] as HTMLButtonElement).click();
      expect(content!.querySelector('pre')?.textContent).toBe('SELECT 1');
      // Coloured as the panel's code blocks are, from the same tokenizer and colours.
      expect(content!.querySelector('pre .tok-kw')?.textContent).toBe('SELECT');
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

    it('reports the week before each unusual week, for the change a breakdown splits', async () => {
      const { f } = await ready();
      const last = reports(f).at(-1)?.findings as { assessedFrom?: string, unusual: { at: string, previousAt?: string, previous?: number | null }[] };
      // The first 3 weeks have no range, so the chart is judged from the 4th.
      expect(last.assessedFrom).toBe(weekAt(3));
      expect(last.unusual.map((bucket) => [bucket.at, bucket.previousAt, bucket.previous])).toEqual([
        [weekAt(8), weekAt(7), 101], [weekAt(9), weekAt(8), 180],
      ]);
    });

    it('compares a bucket with the one before by a field, in the chart\'s scope', async () => {
      const { f, query, compareRequests } = await ready();
      const comparison = await f.call('anomalies.compare', {
        app: 0, query: query.name, at: weekAt(8), field: 'orders.country',
      });
      expect(comparison).toEqual({
        field: 'orders.country',
        label: 'Country',
        previousAt: weekAt(7),
        at: weekAt(8),
        segments: [{ value: 'VN', previous: 60, current: 140 }, { value: 'SG', previous: 41, current: 40 }],
      });
      expect(compareRequests).toHaveLength(1);
      expect(compareRequests[0].aql).toContain('segment: orders.country');
      expect(compareRequests[0].aql).toContain(`orders.ordered_at >= @${weekAt(7)}`);
      expect(compareRequests[0].aql).toContain(`orders.ordered_at < @${weekAt(9)}`);
      expect(f.calls.find((call) => call.request === compareRequests[0])?.stamp).toMatchObject({ query: query.name, variant: 'anomalies' });
    });

    it('refuses a field the dataset has no text field for, and the first bucket, which has none before it', async () => {
      const { f, query } = await ready();
      await expect(f.call('anomalies.compare', {
        app: 0, query: query.name, at: weekAt(8), field: 'orders.ordered_at',
      })).rejects.toMatchObject({ message: expect.stringContaining('can\'t be broken down by') });
      await expect(f.call('anomalies.compare', {
        app: 0, query: query.name, at: weekAt(0), field: 'orders.country',
      })).rejects.toMatchObject({ message: expect.stringContaining('no week before') });
    });

    it('compares nothing by a field the chart holds to one value', async () => {
      const { f, query, compareRequests } = await ready();
      query.update({ aql: 'explore {\n  dimensions { week: orders.ordered_at | week() }\n  measures { revenue: revenue }\n}' });
      const filter = f.anfra.apps[0].createFilter('country', { type: 'string' });
      f.anfra.apps[0].mapControl(filter, query, { field: 'orders.country' });
      filter.setCondition({ operator: 'is', values: ['VN'] });
      await f.anfra.apps[0].execute();
      await flush();
      await expect(f.call('anomalies.compare', {
        app: 0, query: query.name, at: weekAt(8), field: 'orders.country',
      })).resolves.toMatchObject({ segments: [], fixed: 'The chart shows VN only' });
      expect(compareRequests).toHaveLength(0);
    });

    it('picks the fields in a modal, in the order they were ticked, or none when cancelled', async () => {
      const { f, query } = await ready();
      const picked = f.call('anomalies.pickFields', {
        app: 0, query: query.name, at: weekAt(8), picked: ['orders.channel', 'orders.gone'],
      });
      await flush();
      let { title, content } = modal();
      expect(title).toBe('Choose fields to break down by');
      expect([...content!.querySelectorAll('.fp-field')].map((label) => label.textContent)).toEqual(['Country', 'Channel']);
      const box = (id: string) => content!.querySelector(`input[value="${id}"]`) as HTMLInputElement;
      expect(box('orders.channel').checked).toBe(true);
      expect(content!.querySelector('.fp-count')?.textContent).toBe('1');
      expect(content!.querySelector('.fp-foot .picked')?.textContent).toBe('1 selected');
      box('orders.country').click();
      (content!.querySelector('.a-button[data-variant="default"]') as HTMLButtonElement).click();
      await expect(picked).resolves.toEqual(['orders.channel', 'orders.country']);

      const cancelled = f.call('anomalies.pickFields', {
        app: 0, query: query.name, at: weekAt(8), picked: [],
      });
      await flush();
      ({ content } = modal());
      expect((content!.querySelector('.a-button[data-variant="default"]') as HTMLButtonElement).disabled).toBe(true);
      [...content!.querySelectorAll<HTMLButtonElement>('.a-button')].find((button) => button.textContent === 'Cancel')!.click();
      await expect(cancelled).resolves.toBeNull();
    });

    it('keeps the bucket the panel has open, for the app to highlight, and tells the app each change', async () => {
      const { f, query, anomalies } = await ready();
      let heard = 0;
      anomalies().subscribe(() => { heard += 1; });
      expect(anomalies().selected).toBeUndefined();
      await expect(f.call('anomalies.highlight', { app: 0, query: query.name, at: weekAt(8) })).resolves.toBe(true);
      expect(anomalies().selected).toBe(weekAt(8));
      expect(heard).toBe(1);
      // The same again changes nothing; a bucket that isn't unusual isn't highlighted.
      await expect(f.call('anomalies.highlight', { app: 0, query: query.name, at: weekAt(8) })).resolves.toBe(false);
      await expect(f.call('anomalies.highlight', { app: 0, query: query.name, at: weekAt(2) })).resolves.toBe(true);
      expect(anomalies().selected).toBeUndefined();
      await f.call('anomalies.highlight', { app: 0, query: query.name, at: weekAt(9) });
      await f.call('anomalies.highlight', { app: 0, query: query.name, at: null });
      expect(anomalies().selected).toBeUndefined();
      await f.call('anomalies.highlight', { app: 0, query: query.name, at: weekAt(9) });
      anomalies().clear();
      expect(anomalies().selected).toBeUndefined();
    });

    it('refuses a query with no check to show', async () => {
      const { f, query } = frame([period, measure('revenue', 'Revenue')], [weeks(SPIKY)]);
      await expect(f.call('anomalies.explain', { app: 0, query: query.name, at: weekAt(8) })).rejects.toBeTruthy();
    });

    it('opens the panel at a bucket the app names', async () => {
      const { f, anomalies } = await ready();
      await anomalies().showDetails({ at: weekAt(8) });
      expect(f.events.find((event) => event.name === 'anomalies.select')?.payload).toMatchObject({ at: weekAt(8) });
      expect(f.calls.find((call) => call.name === 'anfra.reveal')?.request).toMatchObject({ tab: DETAILS_TAB });
    });
  });
});
