/**
 * The data of "What's behind the change?", which compares an unusual bucket with the one before it,
 * split by fields the reader picks: the fields they can pick from, and each field's values in the two
 * buckets, as the comparison's query answers them. How the change splits across them (the ranking,
 * the shares, the key finding) is the analyze-contribution skill's, and not worked out here. Pure.
 */
import type { BackendQueryResult, DatasetDescriptor, QueryRequest } from '../../common/types';
import { periodTime } from './detect';

/** A field the reader can break the change down by, as `model.field`. */
export interface BreakdownField {
  id: string;
  label: string;
  /** Why it can't be picked, when it can't: the chart already narrows it to one value. */
  fixed?: string;
}

/** A model's fields, as the picker groups them. */
export interface FieldGroup {
  model: string;
  label: string;
  fields: BreakdownField[];
}

/** One value of a field, and the measure for it in each bucket; null where it has no rows. */
export interface Segment {
  value: string | null;
  previous: number | null;
  current: number | null;
}

/** A field's values in the bucket and the one before it, as the panel draws them. */
export interface Comparison {
  field: string;
  label: string;
  /** The bucket before, and the bucket, as the chart names them. */
  previousAt: string;
  at: string;
  segments: Segment[];
  /** Why the field wasn't compared, when it wasn't: the chart holds it to one value. */
  fixed?: string;
}

/** The types a field to break down by can be: a text dimension. */
const TEXT_TYPES = new Set(['text', 'string']);

/**
 * The models a query by `model` can split by: it, and those the dataset's active relationships join
 * to it, at any distance. A model joined to nothing else can't split its measure.
 */
export function joinedModels (dataset: DatasetDescriptor | undefined, model: string): Set<string> {
  const joined = new Set([model]);
  const links = (dataset?.relationships ?? []).filter((relationship) => relationship.active !== false)
    .map((relationship) => [relationship.from.split('.')[0], relationship.to.split('.')[0]]);
  for (let grew = true; grew;) {
    grew = false;
    for (const [from, to] of links) {
      if (joined.has(from) !== joined.has(to)) {
        joined.add(joined.has(from) ? to : from);
        grew = true;
      }
    }
  }
  return joined;
}

/**
 * The fields a chart's change can be broken down by: the text dimensions of the models joined to
 * the chart's date field's model, not hidden, not a param, and not that date field. A field the
 * chart's filters hold to one value is listed but fixed, since it would show one value only.
 */
export function fieldCatalog (dataset: DatasetDescriptor | undefined, options: { time: string, input: QueryRequest['input'] }): FieldGroup[] {
  const single = new Map<string, string>();
  for (const filter of options.input.filters) {
    // An "or" (a cross-filter's) holds no field to one value.
    if (!('or' in filter) && filter.operator === 'is' && filter.values.length === 1) single.set(filter.field, String(filter.values[0]));
  }
  const joined = joinedModels(dataset, options.time.slice(0, options.time.indexOf('.')));
  return (dataset?.data_models ?? []).filter((model) => joined.has(String(model.name))).flatMap((model) => {
    const fields = model.fields
      .filter((field) => TEXT_TYPES.has(field.type) && !field.is_custom_measure && !field.is_hidden && !field.is_param)
      .map((field): BreakdownField => {
        const id = `${model.name}.${field.name}`;
        const value = single.get(id);
        return {
          id,
          label: field.label || field.name,
          ...(value !== undefined ? { fixed: `The chart shows ${value} only` } : {}),
        };
      })
      .filter((field) => field.id !== options.time);
    return fields.length ? [{ model: String(model.name), label: model.label || String(model.name), fields }] : [];
  });
}

/** Whether a filter's field is a measure: a dataset metric, named alone, or a measure of a model, as `model.field`. */
export function isMeasureField (dataset: DatasetDescriptor | undefined, id: string): boolean {
  const [model, name] = id.split('.');
  if (name === undefined) return true;
  return !!dataset?.data_models.find((one) => one.name === model)?.fields.find((field) => field.name === name)?.is_custom_measure;
}

/** The field's id, when the catalog lists it. */
export function findField (catalog: readonly FieldGroup[], id: string): BreakdownField | undefined {
  for (const group of catalog) {
    const field = group.fields.find((f) => f.id === id);
    if (field) return field;
  }
  return undefined;
}

/**
 * A field's values in the two buckets, from the comparison query's rows (a bucket, a value of the
 * field and the measure each). Every value either bucket has is kept, ordered by its value in the
 * bucket, then in the one before, largest first.
 */
export function comparisonOf (answer: BackendQueryResult, options: { field: string, label: string, previousAt: string, at: string }): Comparison {
  const column = (name: string) => answer.columns.findIndex((c) => c.name === name);
  const [bucket, segment, value] = ['bucket', 'segment', 'value'].map(column);
  const previousTime = periodTime(options.previousAt);
  const currentTime = periodTime(options.at);
  const byValue = new Map<string, Segment>();
  const number = (raw: unknown) => {
    if (raw === null || raw === undefined || raw === '') return null;
    const n = Number(raw);
    return Number.isFinite(n) ? n : null;
  };
  for (const row of answer.values) {
    const time = periodTime(String(row[bucket] ?? ''));
    const side = time === currentTime ? 'current' : time === previousTime ? 'previous' : undefined;
    if (!side) continue;
    const raw = row[segment];
    const name = raw === null || raw === undefined ? null : String(raw);
    const key = name ?? '\u0000null';
    const entry = byValue.get(key) ?? { value: name, previous: null, current: null };
    entry[side] = number(row[value]);
    byValue.set(key, entry);
  }
  const size = (n: number | null) => n ?? -Infinity;
  const segments = [...byValue.values()].sort((a, b) => size(b.current) - size(a.current) || size(b.previous) - size(a.previous));
  return {
    field: options.field, label: options.label, previousAt: options.previousAt, at: options.at, segments,
  };
}
