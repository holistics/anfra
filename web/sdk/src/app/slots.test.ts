import {
  afterEach, beforeEach, describe, expect, it, vi, type MockInstance,
} from 'vitest';
import type { FrameKernel } from './kernel';
import { parseSlots } from './slots';
import { buildStructure } from './structure';
import { testFrame } from './testFrame';
import { numberTypes, textTypes } from './testSupport';

afterEach(() => { document.body.innerHTML = ''; });

const problemsOf = (text: string) => parseSlots(text).problems;

describe('parseSlots', () => {
  it('reads each slot, its kinds, its mark and its columns, however it is spaced', () => {
    expect(parseSlots('x(date, category): month; series?: split; rows: a b;')).toEqual({
      slots: [
        { name: 'x', declared: ['month'], optional: false, many: false, kinds: ['category', 'date'] },
        { name: 'series', declared: ['split'], optional: true, many: false },
        { name: 'rows', declared: ['a', 'b'], optional: false, many: false },
      ],
      problems: [],
    });
    expect(parseSlots('x :month\n;series:split').slots.map((slot) => [slot.name, slot.declared])).toEqual([['x', ['month']], ['series', ['split']]]);
  });

  it('needs no columns for rows+, which takes them all', () => {
    const rows = { name: 'rows', declared: [], optional: false, many: true };
    expect(parseSlots('rows+')).toEqual({ slots: [rows], problems: [] });
    expect(parseSlots('rows+:')).toEqual({ slots: [rows], problems: [] });
    expect(parseSlots('rows(date)+')).toEqual({ slots: [{ ...rows, kinds: ['date'] }], problems: [] });
    expect(parseSlots('rows+: a')).toEqual({ slots: [{ ...rows, declared: ['a'] }], problems: [] });
  });

  it('needs no column for an empty series?, which waits for the reader', () => {
    expect(parseSlots('x: a; series?')).toEqual({
      slots: [{ name: 'x', declared: ['a'], optional: false, many: false }, { name: 'series', declared: [], optional: true, many: false }],
      problems: [],
    });
  });

  it('says what is wrong, and how to write it', () => {
    expect(problemsOf('x month')).toEqual(['Can\'t read the slot "x month". Write it as "x: month": the slot, a colon, and the query\'s column.']);
    expect(problemsOf('serie: split')).toEqual(['No slot is called "serie", so it is ignored. A slot is one of x, series, rows, and holds dimensions. Did you mean \'series\'?']);
    expect(problemsOf('x')).toEqual(['The slot "x" names no column, so it is ignored. Write it as "x: month", with the query\'s column.']);
    expect(problemsOf(' ')).toEqual(['data-anfra-slots is empty. Declare the chart\'s slots, or remove it.']);
  });

  it('loses only what a mistake is in', () => {
    const x = { name: 'x', declared: ['a'], optional: false, many: false };
    const kept = (text: string) => {
      const { slots, problems } = parseSlots(text);
      expect(problems).toHaveLength(1);
      return slots;
    };
    ['x: a; y: revenue', 'x: a; series split', 'x: a; series', 'x: a; x?', 'x?: a', 'x+: a', 'x: a b', 'x(dates): a', 'x: a; x: b', 'x: a; series: a'].forEach((text) => expect(kept(text), text).toEqual([x]));
    expect(kept('x(date, text): a')).toEqual([{ ...x, kinds: ['date'] }]);
  });
});

/** A query of the app, by region and month, on a page with this markup. */
async function page (html: string, pageSize?: number) {
  document.body.innerHTML = html;
  let kernel!: FrameKernel;
  const dimension = (name: string) => ({
    name, modelId: 'users', fieldName: name, label: name, adhoc: false, isMeasure: false, ...textTypes,
  });
  const frame = testFrame({
    setups: [['peak', (k) => {
      kernel = k;
      // A plugin that knows nothing of the chart but its slots: marks its highest point.
      k.onApp((app) => {
        const seen = new WeakSet<object>();
        app.subscribe(() => Object.values(app.queries).forEach((query) => {
          const { result } = query;
          const slots = k.slots(query);
          const x = slots?.find((slot) => slot.name === 'x')?.columns[0];
          const y = result?.columns.find((column) => column.isMeasure);
          if (!result || !x || !y || seen.has(result)) return;
          seen.add(result);
          const top = [...result.rows].sort((a, b) => Number(b[y.name]) - Number(a[y.name]))[0];
          k.annotate(query, [{ kind: 'mark', label: 'Highest', anchor: { rows: [{ [x.name]: top[x.name] }], measure: y.name } }], { result });
        }));
      });
    }]],
    answers: {
      'core.submitQuery': () => ({
        columns: [dimension('region'), dimension('month'), {
          name: 'total', modelId: 'orders', fieldName: 'amount', label: 'Total', adhoc: false, isMeasure: true, aggregation: 'sum', models: ['orders'], expression: 'sum(orders.amount)', ...numberTypes,
        }],
        values: [['APAC', '1', '10'], ['EMEA', '1', '30']],
      }),
    },
  });
  const app = frame.anfra.createApp();
  const query = app.createQuery('revenue', { dataset: 'sales', aql: 'explore { dimensions { region: users.region } }', ...(pageSize ? { pageSize } : {}) });
  const problems = () => {
    const found: string[] = [];
    const walk = (nodes: ReturnType<typeof buildStructure>['nodes']) => nodes.forEach((node) => { found.push(...node.problems); walk(node.children); });
    walk(buildStructure(document, frame.anfra.apps).nodes);
    return found;
  };
  await app.execute();
  return { kernel, query, problems };
}

const marked = (slots?: string, name = 'revenue') => `<div data-anfra-query="${name}"${slots === undefined ? '' : ` data-anfra-slots="${slots}"`}></div>`;

describe('kernel.slots', () => {
  let warn: MockInstance<typeof console.warn>;
  beforeEach(() => { warn = vi.spyOn(console, 'warn').mockImplementation(() => {}); });
  afterEach(() => { warn.mockRestore(); });

  it('gives each slot the columns it holds, an empty one none, and rows+ every dimension no slot names', async () => {
    const chart = await page(marked('x: region; series?: split'));
    expect(chart.kernel.slots(chart.query)?.map((slot) => [slot.name, slot.columns.map((c) => c.name)])).toEqual([['x', ['region']], ['series', []]]);
    expect(chart.problems()).toEqual([]);
    const table = await page(marked('rows+'));
    expect(table.kernel.slots(table.query)?.map((slot) => slot.columns.map((c) => c.name))).toEqual([['region', 'month']]);
    expect(warn).not.toHaveBeenCalled();
  });

  it('is enough for a plugin to find a chart\'s axis', async () => {
    const { query } = await page(marked('x: region'));
    expect(query.annotations).toMatchObject([{ plugin: 'peak', label: 'Highest', anchor: { rows: [{ region: 'EMEA' }], measure: 'total', index: [1] } }]);
  });

  it('is undefined where nothing usable is declared, and the structure says why', async () => {
    const none = await page(marked());
    expect([none.kernel.slots(none.query), none.problems()]).toEqual([undefined, []]);

    const bad = await page(marked('x region'));
    expect(bad.kernel.slots(bad.query)).toBeUndefined();
    expect(bad.problems()).toHaveLength(1);

    const partly = await page(marked('x: region') + marked());
    expect(partly.kernel.slots(partly.query)).toBeUndefined();
    expect(partly.problems()).toEqual(['Another element drawing "revenue" declares slots, but this one doesn\'t, so none are used. Add the same data-anfra-slots here, or take the mark off this one.']);

    const differing = await page(marked('x: region') + marked('x: month'));
    expect(differing.kernel.slots(differing.query)).toBeUndefined();
    expect(new Set(differing.problems())).toEqual(new Set(['The elements drawing "revenue" declare different slots, so none are used. Declare the same ones on each.']));

    const same = await page(marked('x: region; series?: split') + marked('series?:split; x:region;'));
    expect(same.kernel.slots(same.query)).toHaveLength(2);
  });

  it('says which dimension an unnamed series? leaves out', async () => {
    const { problems } = await page(marked('x: region; series?'));
    expect(problems()).toEqual(['The slot "series?" names no column, but the result has the dimension "month" in no slot. If it splits the chart, write "series?: month".']);
  });

  it('checks the columns named against the result, and a series against paging, and says each once in the console', async () => {
    const { query, problems } = await page(marked('x: regoin; series?: total; y: total'), 10);
    const expected = [
      'No slot is called "y", so it is ignored. A slot is one of x, series, rows, and holds dimensions.',
      'Query "revenue" has a pageSize, so readers can\'t fill "series?": a page could cut a group\'s parts off. Remove the pageSize, and have the chart draw only its largest groups.',
      'The slot "x" names the column "regoin", but the result has none called that. Did you mean \'region\'?',
      'The slot "series" holds dimensions, but "total" is a measure.',
    ];
    expect(problems()).toEqual(expected);
    await query.execute({ force: true });
    expect(warn.mock.calls.map(([line]) => line)).toEqual(expected.map((problem) => `[anfra-sdk] The chart of 'revenue': ${problem}`));
  });
});

describe('query.slots', () => {
  let warn: MockInstance<typeof console.warn>;
  beforeEach(() => { warn = vi.spyOn(console, 'warn').mockImplementation(() => {}); });
  afterEach(() => { warn.mockRestore(); });
  const names = ({ slots }: Awaited<ReturnType<typeof page>>['query']) => [slots.x?.name, slots.series?.name, slots.rows.map((column) => column.name)];

  it('gives the chart\'s code its columns by slot', async () => {
    const { query } = await page(marked('x: region; series?: month'));
    expect(query.slots.x).toMatchObject({ name: 'region', label: 'region', isMeasure: false });
    expect(names(query)).toEqual(['region', 'month', []]);
    expect(names((await page(marked('rows+'))).query)).toEqual([undefined, undefined, ['region', 'month']]);
    expect(warn).not.toHaveBeenCalled();
  });

  it('is empty where no slots are declared, and says so once', async () => {
    const { query } = await page(marked());
    expect([names(query), names(query)]).toEqual([[undefined, undefined, []], [undefined, undefined, []]]);
    expect(warn.mock.calls).toEqual([["[anfra-sdk] 'revenue'.slots is empty: no element on the page declares slots for it that can be used. Add data-anfra-slots=\"x: ...\" to the element marked data-anfra-query=\"revenue\", and have it on the page before reading the slots."]]);
  });

  it('has what a reader added while its result is on screen, until the definition writes the query again', async () => {
    const { kernel, query, problems } = await page(marked('x: region; series?'), 2);
    const swapped = 'explore { dimensions { region: users.region, month: orders.month } }';
    expect(names(query)).toEqual(['region', undefined, []]);
    query.update({ aql: swapped, readerChange: { aql: 'written', note: 'Split by Month', added: { month: 'series' } } });
    // The result on screen is still the one from before.
    expect(names(query)).toEqual(['region', undefined, []]);
    await query.execute();
    await query.fetchMore();
    expect(names(query)).toEqual(['region', 'month', []]);
    expect(kernel.slots(query)?.map((slot) => slot.columns.map((column) => column.name))).toEqual([['region'], ['month']]);
    expect(problems()).toHaveLength(1); // only its pageSize

    query.update({ pageSize: 5 });
    expect(query.readerChange?.note).toBe('Split by Month');
    query.update({ aql: `${swapped} ` });
    expect(query.readerChange).toBeUndefined();
  });
});
