import { describe, expect, it } from 'vitest';
import type { ColumnMeta, QueryRequest } from '../../common/types';
import {
  combinedDetectionRequest, comparisonRequest, detectionAql, detectionPlan as planOfColumns,
} from './request';

const period = {
  name: 'period', fieldName: 'ordered_at', modelId: 'orders', label: 'Ordered At', adhoc: false, isMeasure: false, semantic_type: 'date',
} as ColumnMeta;
const revenue = {
  name: 'revenue', fieldName: 'revenue', label: 'Revenue', adhoc: false, isMeasure: true, expression: 'revenue', semantic_type: 'number',
} as ColumnMeta;

const chart = (overrides: Partial<QueryRequest> = {}, input: Partial<QueryRequest['input']> = {}): QueryRequest => ({
  dataset: 'ecommerce',
  aql: 'explore {\n  dimensions { period: orders.ordered_at }\n  measures { revenue: revenue }\n  sorts { period asc }\n}',
  input: {
    filters: [], conditions: [], sorts: [], dateDrills: [], ...input,
  },
  ...overrides,
});

/** The plan for a chart whose columns are its date and the one measure. */
const detectionPlan = (request: Parameters<typeof planOfColumns>[0], date: ColumnMeta, measure: ColumnMeta, rowsGrain: Parameters<typeof planOfColumns>[4]) => planOfColumns(request, date, measure, [date, measure], rowsGrain);

describe('detectionAql', () => {
  it('is the skill\'s query, with the measure in a metric of its own', () => {
    const aql = detectionAql({
      preamble: '', measure: 'revenue', time: 'orders.ordered_at', grain: 'week', k: 3, filters: [],
    });
    expect(aql).toContain('metric anomaly_actual     = revenue;');
    expect(aql).toContain('window_avg(anomaly_actual, -1..-1, order: orders.ordered_at | week() | asc(), partition: [])');
    expect(aql).toContain('window_stdev(anomaly_delta, ..-1, order: orders.ordered_at | week() | asc(), partition: [])');
    expect(aql).toContain("when: abs(anomaly_z) > 3,  then: 'unusual',");
    expect(aql).toContain('bucket: orders.ordered_at | week()');
    // No time filter: the baseline reaches the start of the series.
    expect(aql).not.toContain('filters {');
  });
});

describe('combinedDetectionRequest', () => {
  const planOf = (measure: ColumnMeta) => {
    const plan = detectionPlan(chart({}, { filters: [{ field: 'orders.country', operator: 'is', values: ['VN'] }] }), period, measure, 'week');
    if ('refused' in plan) throw new Error(plan.refused);
    return plan;
  };

  it('is one measure\'s own query for one measure', () => {
    const plan = planOf(revenue);
    expect(combinedDetectionRequest([plan])).toEqual(plan.request);
  });

  it('checks several measures in one query, each one\'s part as its own query has it, its names numbered', () => {
    const orders = { ...revenue, name: 'orders', fieldName: 'order_count', expression: 'order_count' } as ColumnMeta;
    const plans = [planOf(revenue), planOf(orders)];
    const request = combinedDetectionRequest(plans);
    expect(request.input).toEqual(plans[0].request.input);
    expect(request.aql).toContain('metric anomaly_1_actual     = revenue;');
    expect(request.aql).toContain('metric anomaly_2_actual     = order_count;');
    expect(request.aql).toContain('metric anomaly_2_prev       = window_avg(anomaly_2_actual, -1..-1, order: orders.ordered_at | week() | asc(), partition: [])');
    expect(request.aql).toContain('actual_1: anomaly_1_actual,');
    expect(request.aql).toContain('verdict_2: anomaly_2_verdict\n');
    // Each measure's part is its own query's, renamed.
    const own = plans[1].request.aql.split('\n').filter((line) => line.startsWith('metric') || line.startsWith('  when') || line.startsWith('  else') || line === ');');
    const part = own.map((line) => line.replace(/anomaly_/g, 'anomaly_2_'));
    expect(request.aql.split('\n')).toEqual(expect.arrayContaining(part));
  });
});

describe('detectionPlan', () => {
  it('groups by the chart\'s date field, at its date drill\'s grain', () => {
    const plan = detectionPlan(chart({}, { dateDrills: [{ field: 'orders.ordered_at', grain: 'week' }] }), period, revenue, 'month');
    expect(plan).toMatchObject({ time: 'orders.ordered_at', grain: 'week' });
    if ('refused' in plan) throw new Error(plan.refused);
    expect(plan.request.input.dateDrills).toEqual([]);
  });

  it('takes the grain from the chart\'s dates when it has no date drill', () => {
    expect(detectionPlan(chart(), period, revenue, 'month')).toMatchObject({ grain: 'month' });
  });

  it('keeps the chart\'s filters but drops those on its dates, and its sorts', () => {
    const plan = detectionPlan(chart({}, {
      filters: [
        { field: 'orders.ordered_at', operator: 'last', values: [52], modifier: 'week' },
        { field: 'orders.country', operator: 'is', values: ['VN'] },
      ],
      conditions: [{ expr: 'orders.ordered_at >= @2026-01-01' }, { expr: 'products.category == "Toys"' }],
      sorts: [{ field: 'period', direction: 'desc' }] as never,
      timezone: 'Asia/Ho_Chi_Minh',
    }), period, revenue, 'week');
    if ('refused' in plan) throw new Error(plan.refused);
    expect(plan.request.input).toEqual({
      filters: [{ field: 'orders.country', operator: 'is', values: ['VN'] }],
      conditions: [{ expr: 'products.category == "Toys"' }],
      sorts: [],
      dateDrills: [],
      timezone: 'Asia/Ho_Chi_Minh',
    });
  });

  it('drops a cross-filter\'s "or" that names the date field anywhere, whole, and keeps one that doesn\'t', () => {
    const onDates = { or: [{ filters: [{ field: 'orders.ordered_at', operator: 'is', values: ['2026-01-05'] }, { field: 'orders.country', operator: 'is', values: ['VN'] }] }] };
    const elsewhere = { or: [{ filters: [{ field: 'orders.country', operator: 'is', values: ['VN'] }] }, { filters: [{ field: 'orders.country', operator: 'is', values: ['SG'] }] }] };
    const plan = detectionPlan(chart({}, { filters: [onDates, elsewhere] as never }), period, revenue, 'week');
    if ('refused' in plan) throw new Error(plan.refused);
    expect(plan.request.input.filters).toEqual([elsewhere]);
  });

  it('drops only conditions on the date field itself, not on a field whose name starts with it', () => {
    const plan = detectionPlan(chart({}, {
      conditions: [{ expr: 'orders.ordered_at_utc >= @2026-01-01' }, { expr: "orders.note == 'orders.ordered_at'" }, { expr: 'orders.ordered_at >= @2026-01-01' }],
    }), period, revenue, 'week');
    if ('refused' in plan) throw new Error(plan.refused);
    expect(plan.request.input.conditions).toEqual([{ expr: 'orders.ordered_at_utc >= @2026-01-01' }, { expr: "orders.note == 'orders.ordered_at'" }]);
  });

  it('keeps the chart\'s own conditions and declarations, but not one on its dates or on its aliases', () => {
    const aql = [
      'metric aov = revenue / order_count;',
      'explore {',
      '  dimensions { period: orders.ordered_at }',
      '  measures { aov: aov }',
      "  filters { orders.status != 'cancelled', orders.ordered_at >= @2025-01-01, aov > 10 }",
      '}',
    ].join('\n');
    const plan = detectionPlan(chart({ aql }), period, { ...revenue, name: 'aov', expression: 'aov' }, 'week');
    if ('refused' in plan) throw new Error(plan.refused);
    expect(plan.request.aql.startsWith('metric aov = revenue / order_count;')).toBe(true);
    expect(plan.request.aql).toContain("filters {\n    orders.status != 'cancelled'\n  }");
    expect(plan.request.aql).not.toContain('@2025-01-01');
    expect(plan.request.aql).not.toContain('aov > 10');
  });

  it('takes the grain its query truncates the date to over the one its rows step by: sparse months are still months', () => {
    const monthly = { ...period, transform: { kind: 'date_trunc', grain: 'month' } } as ColumnMeta;
    expect(detectionPlan(chart(), monthly, revenue, 'quarter')).toMatchObject({ grain: 'month' });
    // One row has no step to read.
    expect(detectionPlan(chart(), monthly, revenue, undefined)).toMatchObject({ grain: 'month' });
    expect(detectionPlan(chart(), { ...monthly, transform: { kind: 'date_trunc', grain: 'hour' } }, revenue, 'day')).toMatchObject({ refused: expect.stringContaining('by hour') });
  });

  it('refuses a query with parts it would lose, and keeps to one whose parts only choose which dates show', () => {
    const body = 'dimensions { period: orders.ordered_at }\n measures { revenue: revenue }';
    const plan = (aql: string) => detectionPlan(chart({ aql }), period, revenue, 'week');
    expect(plan(`explore { ${body} relationships { orders.user_id > users.id } }`)).toMatchObject({ refused: expect.stringContaining('`relationships`') });
    expect(plan(`explore { ${body} } | filter(revenue > 10)`)).toMatchObject({ refused: expect.stringContaining('steps after') });
    expect(plan('orders | group(orders.ordered_at) | select(revenue)')).toMatchObject({ refused: expect.stringContaining("isn't an `explore { }`") });
    expect(plan(`explore { ${body} } limit: 100`)).toMatchObject({ grain: 'week' });
    expect(plan(`explore { ${body} having { revenue > 10 } sorts { period asc } limit: 10 }; // by week`)).toMatchObject({ grain: 'week' });
  });

  it('keeps a condition on another date field that counts from now', () => {
    const aql = 'explore { dimensions { period: orders.ordered_at } measures { revenue: revenue } filters { orders.shipped_at >= @now - interval(3 month) } }';
    expect(detectionPlan(chart({ aql }), period, revenue, 'week')).toMatchObject({
      scope: { filters: ['orders.shipped_at >= @now - interval(3 month)'] }, dropped: { dates: false, other: false },
    });
  });

  it('keeps a condition on a name the preamble defines, which the check carries over, and any operator', () => {
    const own = ['products.id in top_5', 'orders.shipped_at match @(last 3 months)'];
    const aql = `metric top_5 = top(5, products.id, by: revenue);\nexplore { dimensions { period: orders.ordered_at } measures { revenue: revenue } filters { ${own.join(', ')} } }`;
    expect(detectionPlan(chart({ aql }), period, revenue, 'week')).toMatchObject({
      scope: { preamble: 'metric top_5 = top(5, products.id, by: revenue);', filters: own }, dropped: { dates: false, other: false },
    });
  });

  it('lists every part it would lose', () => {
    const plan = detectionPlan(chart({ aql: 'explore { dimensions { period: orders.ordered_at } columns { x } relationships { a.b > c.d } } | filter(n > 1)' }), period, revenue, 'week');
    expect(plan).toMatchObject({ refused: expect.stringContaining('has `columns`, `relationships`, and steps after its `explore { }`, which') });
  });

  it('says which filters it dropped: on the dates alone, or on something else too', () => {
    const dropped = (input: Partial<QueryRequest['input']>) => (detectionPlan(chart({}, input), period, revenue, 'week') as { dropped: unknown }).dropped;
    const onDate = { field: 'orders.ordered_at', operator: 'is' as const, values: ['2026-01-05'] };
    const onCountry = { field: 'orders.country', operator: 'is' as const, values: ['VN'] };
    expect(dropped({ filters: [onCountry] })).toEqual({ dates: false, other: false });
    expect(dropped({ filters: [onDate, onCountry] })).toEqual({ dates: true, other: false });
    expect(dropped({ filters: [{ or: [{ filters: [onDate] }] }] })).toEqual({ dates: true, other: false });
    expect(dropped({ filters: [{ or: [{ filters: [onDate, onCountry] }] }] })).toEqual({ dates: false, other: true });
    // A condition on the measure's alias only hides buckets; one that reads another field too may change them.
    const own = (filters: string) => (detectionPlan(chart({ aql: `explore { dimensions { period: orders.ordered_at } measures { revenue: revenue } filters { ${filters} } }` }), period, revenue, 'week') as { dropped: unknown }).dropped;
    expect(own('orders.ordered_at >= @2026-01-01, revenue > 0')).toEqual({ dates: true, other: false });
    expect(own("revenue > 0 or orders.country == 'VN'")).toEqual({ dates: false, other: true });
  });

  it('asks for answers no older than the chart\'s rows, in the check and in a breakdown', () => {
    const plan = detectionPlan({ ...chart(), minCachedAt: '2026-12-30T09:00:00.000Z' }, period, revenue, 'week');
    if ('refused' in plan) throw new Error(plan.refused);
    expect(combinedDetectionRequest([plan]).minCachedAt).toBe('2026-12-30T09:00:00.000Z');
    expect(comparisonRequest(plan.scope, {
      time: plan.time, grain: 'week', field: 'orders.country', from: 0, to: 1, isMeasure: () => false,
    }).minCachedAt).toBe('2026-12-30T09:00:00.000Z');
  });

  it('leaves filters on aggregates out of a breakdown, which would hold each value to them, but not out of the check', () => {
    const country = { field: 'orders.country', operator: 'is', values: ['VN'] };
    const filters = [
      { field: 'orders.amount', aggregation: 'sum', operator: 'greater_than', values: ['1000'] },
      { field: 'revenue', operator: 'greater_than', values: ['1000'] },
      country,
    ] as never;
    const plan = detectionPlan(chart({}, { filters }), period, revenue, 'week');
    if ('refused' in plan) throw new Error(plan.refused);
    expect(plan.request.input.filters).toEqual(filters);
    const request = comparisonRequest(plan.scope, {
      time: plan.time, grain: 'week', field: 'orders.channel', from: 0, to: 1, isMeasure: (field) => field === 'revenue',
    });
    expect(request.input.filters).toEqual([country]);
  });

  it('refuses a date column worked out in the query, and dates of no grain it knows', () => {
    expect(detectionPlan(chart(), { ...period, adhoc: true }, revenue, 'week')).toMatchObject({ refused: expect.stringContaining('worked out in the query') });
    expect(detectionPlan(chart(), period, revenue, undefined)).toMatchObject({ refused: expect.stringContaining('day, week, month') });
    expect(detectionPlan(chart({}, { dateDrills: [{ field: 'orders.ordered_at', grain: 'hour' }] }), period, revenue, 'week'))
      .toMatchObject({ refused: expect.stringContaining('by hour') });
  });

  it('compares two buckets by a field in the chart\'s scope: from the first bucket\'s start to the last one\'s end', () => {
    const aql = "metric aov = revenue / order_count;\nexplore {\n  dimensions { period: orders.ordered_at }\n  measures { aov: aov }\n  filters { orders.status != 'cancelled', orders.ordered_at >= @2025-01-01 }\n}";
    const plan = detectionPlan(chart({ aql }, { filters: [{ field: 'orders.country', operator: 'is', values: ['VN'] }] }), period, { ...revenue, name: 'aov', expression: 'aov' }, 'week');
    if ('refused' in plan) throw new Error(plan.refused);
    const request = comparisonRequest(plan.scope, {
      time: plan.time, grain: 'week', field: 'products.category', from: Date.UTC(2026, 7, 31), to: Date.UTC(2026, 8, 14), isMeasure: () => false,
    });
    expect(request.aql).toBe([
      'metric aov = revenue / order_count;',
      'metric breakdown_value = aov;',
      'explore {',
      '  dimensions {',
      '    bucket: orders.ordered_at | week(),',
      '    segment: products.category',
      '  }',
      '  measures {',
      '    value: breakdown_value',
      '  }',
      '  filters {',
      '    orders.ordered_at >= @2026-08-31,',
      '    orders.ordered_at < @2026-09-14,',
      "    orders.status != 'cancelled'",
      '  }',
      '}',
    ].join('\n'));
    expect(request.input.filters).toEqual([{ field: 'orders.country', operator: 'is', values: ['VN'] }]);
  });
});
