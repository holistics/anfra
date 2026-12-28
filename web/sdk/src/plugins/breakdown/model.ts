/**
 * What `breakdown` knows about a query, and what it does to it. Pure: the frame half decides with it,
 * and the body draws what it answers.
 *
 * A query's breakdowns are the entries of its explore's `dimensions { }`. A change to them is a
 * `Change`: one entry's expression swapped for a field, a field added, or an entry removed. The query
 * the reader sees is its own AQL with every change of its history applied, in order; a change that no
 * longer applies (its entry is gone) is skipped, and the rest still are. A change keeps the entry's
 * name (its alias), so a chart that reads `row.country` keeps drawing when Country becomes City.
 *
 * See docs/designs/breakdown.md.
 */
import {
  exploreDimensions, withExploreDimensions, type DimensionEntry,
} from '../../app/aqlText';
import type { ColumnMeta, DatasetDescriptor, DatasetRelationship } from '../../common/types';

type Model = DatasetDescriptor['data_models'][number];
type Field = Model['fields'][number];

/** A `model.field` reference, and nothing else. */
const FIELD_REF = /^([A-Za-z_][A-Za-z0-9_]*)\.([A-Za-z_][A-Za-z0-9_]*)$/;

const DATE_TYPES = new Set(['date', 'datetime', 'timestamp']);

/** What a chart can treat alike: a time axis takes any date, a bar's label any text or true/false. */
export type Kind = 'category' | 'date' | 'number';

const KINDS: Readonly<Record<string, Kind>> = {
  text: 'category', string: 'category', truefalse: 'category', boolean: 'category', date: 'date', datetime: 'date', timestamp: 'date', number: 'number',
};

/** A field's kind, by its type; undefined for a type with none (`json`, `unknown`). */
export const kindOf = (type: string | undefined): Kind | undefined => (type !== undefined && Object.hasOwn(KINDS, type) ? KINDS[type] : undefined);

/** A field of the dataset, as the picker offers it. */
export interface FieldRef {
  model: string;
  field: string;
}

/** One dimension the query groups by: an entry of its `dimensions { }`. */
export interface Breakdown {
  /** Its column in each row: the entry's alias, or the field's own name for a bare `model.field`. */
  name: string;
  /** What it groups by, as the AQL writes it. */
  expression: string;
  /** The dataset's field it is, when the expression is only that field. */
  field?: FieldRef;
  /** What the reader reads: the field's label, or the entry's name when it isn't one field. */
  label: string;
  /** Its model's label, when it is one field. */
  modelLabel?: string;
  /** Its field's kind, or its result column's when it isn't one field; undefined when neither says. */
  kind?: Kind;
  /** Why the reader can't change or remove it, when they can't. */
  locked?: string;
}

/** What one change does to the query's dimensions. */
export type ChangeKind = 'change' | 'add' | 'remove';

/** One step of a query's breakdown history. */
export interface Change {
  kind: ChangeKind;
  /** The breakdown it is about, by its column's name: the one swapped, added, or removed. */
  name: string;
  /** The new expression: a `model.field`. Absent for a remove. */
  expression?: string;
  /** Short, for the history list: `Breakdown changed: City`. */
  label: string;
  /** Long, for its tooltip: `Changed Geo Country to Geo City`. */
  description: string;
}

/** A query's breakdown history: its own AQL, and the changes applied over it and undone from it. */
export interface History {
  /** The query's AQL as its definition wrote it. */
  original: string;
  /** The changes applied, oldest first. */
  applied: readonly Change[];
  /** The changes undone, the next one to redo first. */
  undone: readonly Change[];
}

export const newHistory = (original: string): History => ({ original, applied: [], undone: [] });

/** The history with a change applied: what was undone can't be redone any more. */
export const withChange = (history: History, change: Change): History => ({ ...history, applied: [...history.applied, change], undone: [] });

/** The history with its last `steps` changes undone. */
export function undone (history: History, steps = 1): History {
  const n = Math.min(steps, history.applied.length);
  if (n <= 0) return history;
  return {
    ...history,
    applied: history.applied.slice(0, history.applied.length - n),
    undone: [...history.applied.slice(history.applied.length - n), ...history.undone],
  };
}

/** The history with the next `steps` undone changes applied again. */
export function redone (history: History, steps = 1): History {
  const n = Math.min(steps, history.undone.length);
  if (n <= 0) return history;
  return { ...history, applied: [...history.applied, ...history.undone.slice(0, n)], undone: history.undone.slice(n) };
}

/** An entry's column name: its alias, or a bare reference's field name. */
const nameOf = (entry: DimensionEntry): string => entry.alias ?? FIELD_REF.exec(entry.expression)?.[2] ?? entry.expression;

/** The column names of the query's breakdowns; empty when its AQL has no explore this can read. */
export function exploreAliases (aql: string): Set<string> {
  return new Set((exploreDimensions(aql) ?? []).map(nameOf));
}

/** The AQL with one change applied; undefined when it can't be, as when its breakdown is gone. */
export function changedAql (aql: string, change: Change): string | undefined {
  const entries = exploreDimensions(aql);
  if (!entries) return undefined;
  const at = entries.findIndex((entry) => nameOf(entry) === change.name);
  if (change.kind === 'add') {
    if (at >= 0 || !change.expression) return undefined;
    return withExploreDimensions(aql, [...entries, { alias: change.name, expression: change.expression }]);
  }
  if (at < 0) return undefined;
  if (change.kind === 'remove') return withExploreDimensions(aql, entries.filter((_, i) => i !== at));
  if (!change.expression) return undefined;
  // The alias stays, so the chart's column keeps its name: a bare reference gets its own as one.
  const next = entries.map((entry, i) => (i === at ? { alias: change.name, expression: change.expression! } : entry));
  return withExploreDimensions(aql, next);
}

/** The query's AQL with the history's changes applied, in order; one that no longer applies is skipped. */
export function appliedAql (history: History): string {
  return history.applied.reduce((aql, change) => changedAql(aql, change) ?? aql, history.original);
}

const modelOf = (dataset: DatasetDescriptor, name: string) => dataset.data_models.find((model) => model.name === name);

function fieldOf (dataset: DatasetDescriptor, ref: FieldRef): { model: Model, field: Field } | undefined {
  const model = modelOf(dataset, ref.model);
  const field = model?.fields.find((candidate) => candidate.name === ref.field);
  return model && field ? { model, field } : undefined;
}

const refOf = (expression: string): FieldRef | undefined => {
  const match = FIELD_REF.exec(expression);
  return match ? { model: match[1], field: match[2] } : undefined;
};

/**
 * Why a breakdown on a field a date drill is mapped to can't change: the API drills only a field the
 * query has as a dimension of its own, so the drill would fail. The mapping is the definition's,
 * so the plugin can't move it to the new field.
 */
export const DATE_DRILLED = (control: string) => `The date drill "${control}" sets this field's grain, so it can't be changed or removed.`;

/**
 * The query's breakdowns, in its `dimensions { }` order; undefined when its AQL has no explore this
 * can read. `columns` are the result's, which describe an entry that isn't one field; `locks`, why a
 * `model.field` can't change, for those that can't.
 */
export function breakdownsOf (
  aql: string,
  dataset: DatasetDescriptor,
  columns: readonly Pick<ColumnMeta, 'name' | 'label' | 'semantic_type'>[] = [],
  locks: ReadonlyMap<string, string> = new Map(),
): Breakdown[] | undefined {
  return exploreDimensions(aql)?.map((entry) => {
    const name = nameOf(entry);
    const ref = refOf(entry.expression);
    const found = ref && fieldOf(dataset, ref);
    if (ref && found) {
      const locked = locks.get(keyOf(ref));
      const kind = kindOf(found.field.type);
      return {
        name,
        expression: entry.expression,
        field: ref,
        label: found.field.label || found.field.name,
        modelLabel: found.model.label || found.model.name,
        ...(kind ? { kind } : {}),
        ...(locked ? { locked } : {}),
      };
    }
    const column = columns.find((candidate) => candidate.name === name);
    const kind = kindOf(column?.semantic_type);
    return {
      name, expression: entry.expression, label: column?.label || name, ...(kind ? { kind } : {}),
    };
  });
}

/**
 * The kinds of field a breakdown may be swapped for: its own only, so the chart's axis, formatting
 * and sorting still fit. The one place that decides it, so a setting that allows more (for a column,
 * a repo or a host) goes here. None for a breakdown whose kind isn't known.
 */
export function acceptedKinds (breakdown: Breakdown): ReadonlySet<Kind> {
  return new Set(breakdown.kind ? [breakdown.kind] : []);
}

const KIND_NAMES: Readonly<Record<Kind, string>> = { category: 'text or true/false', date: 'date', number: 'number' };

/** Why a field of a kind the breakdown doesn't accept can't be picked. */
export function wrongKind (breakdown: Breakdown): string {
  const accepted = [...acceptedKinds(breakdown)].map((kind) => KIND_NAMES[kind]);
  return accepted.length
    ? `${breakdown.label} can only change to a ${accepted.join(' or ')} field, so the chart can still draw it`
    : `${breakdown.label} can't be changed, because the type of its values isn't known`;
}

/**
 * What the reader's changes come to, for the tag on the chart: `By City instead of Country`. It
 * compares the query's breakdowns as written with those it has now, so going to City and back says
 * nothing. Undefined when they are the same.
 */
export function changeNote (written: readonly Breakdown[], now: readonly Breakdown[]): string | undefined {
  const parts = written.flatMap((before) => {
    const after = now.find((candidate) => candidate.name === before.name);
    if (!after) return [`without ${before.label}`];
    if (after.expression === before.expression) return [];
    // Two models' Name fields read the same, so each says its model.
    const same = after.label === before.label;
    const read = (breakdown: Breakdown) => (same ? titled(breakdown.modelLabel, breakdown.label) : breakdown.label);
    return [`by ${read(after)} instead of ${read(before)}`];
  });
  now.filter((after) => !written.some((before) => before.name === after.name)).forEach((added) => parts.push(`also by ${added.label}`));
  if (!parts.length) return undefined;
  const note = parts.join(', ');
  return note[0].toUpperCase() + note.slice(1);
}

/**
 * What a definition lets the reader do to a query's breakdowns, by the `data-anfra-breakdown` of the
 * element marked for it: nothing (`off`); change them only (no attribute), since the chart keeps its
 * columns; or also add and remove them, up to the number of dimensions the chart draws (`2`). The
 * number is experimental: how a chart allows adding and removing isn't decided (docs/designs/breakdown.md).
 */
export interface Allowance {
  enabled: boolean;
  /** The most breakdowns the chart draws; absent when it draws exactly the ones it has. */
  max?: number;
}

/** The allowance an element's `data-anfra-breakdown` gives; `undefined` (no attribute) is change only. */
export function allowanceOf (attribute: string | null | undefined): Allowance {
  if (attribute === null || attribute === undefined) return { enabled: true };
  const value = attribute.trim();
  if (value === 'off') return { enabled: false };
  const max = Number(value);
  return Number.isInteger(max) && max >= 1 ? { enabled: true, max } : { enabled: true };
}

export const canAdd = (allowance: Allowance, breakdowns: readonly Breakdown[]) => allowance.enabled && allowance.max !== undefined && breakdowns.length < allowance.max;

/** Whether the reader can do anything here: a query with no breakdown (a KPI) has none to change. */
export const offered = (allowance: Allowance, breakdowns: readonly Breakdown[]) => allowance.enabled && (breakdowns.length > 0 || canAdd(allowance, breakdowns));

/** A breakdown can be removed only from a chart that draws a varying number, and never the last. */
export const canRemove = (allowance: Allowance, breakdowns: readonly Breakdown[]) => allowance.enabled && allowance.max !== undefined && breakdowns.length > 1;

/** A field as the picker lists it. */
export interface FieldOption {
  ref: FieldRef;
  label: string;
  modelLabel: string;
  type: string;
  /** Why it can't be picked: the query has it already, or it is of another kind. */
  excluded?: string;
  /** It is in the query already. */
  used?: boolean;
}

/** One model's fields in the picker. */
export interface ModelGroup {
  model: string;
  label: string;
  fields: FieldOption[];
}

/** What the picker lists: the fields it suggests, if any, and every dimension by model. */
export interface PickerOptions {
  suggested: FieldOption[];
  groups: ModelGroup[];
}

/** What the picker picks for: to swap one breakdown, or to add one. */
export type PickerPurpose = { kind: 'change', breakdown: Breakdown } | { kind: 'add' };

export const EXCLUDED = 'This field is in the query already';

/** text, then true/false, then dates, then the rest. */
function typeRank (type: string): number {
  if (type === 'text' || type === 'string') return 0;
  if (type === 'truefalse' || type === 'boolean') return 1;
  if (DATE_TYPES.has(type)) return 2;
  return 3;
}

/** A model's fields a reader can break down by: its dimensions, not hidden. */
const isDimension = (field: Field) => !field.is_custom_measure && !field.is_hidden && !field.is_param;

/** A text key, such as `id` or `order_id`: a group for each row, which no chart is read by. */
const isTextId = (field: Field) => (field.type === 'text' || field.type === 'string') && /(^|_)id$/i.test(field.name);

/** The `model.field` references an AQL text makes: a scan, not a parse, so one in a string counts too. */
export function fieldRefsIn (aql: string): Set<string> {
  return new Set(aql.match(/\b[A-Za-z_][A-Za-z0-9_]*\.[A-Za-z_][A-Za-z0-9_]*\b/g) ?? []);
}

function keyOf (ref: FieldRef): string {
  return `${ref.model}.${ref.field}`;
}

/**
 * How many joins away from `from` each of the dataset's models is, through its active relationships,
 * either way: `from` is 0, and a model it can't reach has none.
 */
export function hopsFrom (from: string, relationships: readonly DatasetRelationship[]): Map<string, number> {
  const next = new Map<string, Set<string>>();
  const link = (a: string, b: string) => {
    if (!next.has(a)) next.set(a, new Set());
    next.get(a)!.add(b);
  };
  relationships.filter((relationship) => relationship.active).forEach((relationship) => {
    const a = relationship.from.split('.')[0];
    const b = relationship.to.split('.')[0];
    link(a, b);
    link(b, a);
  });
  const hops = new Map([[from, 0]]);
  const queue = [from];
  while (queue.length) {
    const model = queue.shift()!;
    next.get(model)?.forEach((neighbour) => {
      if (hops.has(neighbour)) return;
      hops.set(neighbour, hops.get(model)! + 1);
      queue.push(neighbour);
    });
  }
  return hops;
}

/** How many fields the picker suggests at most, and the fewest it shows: one alone is noise. */
const MOST_SUGGESTED = 5;
const FEWEST_SUGGESTED = 2;

/**
 * The fields to suggest: the pickable text, true/false and date fields, scored by how near their
 * model is to the breakdown's (100 at its own model, 20 less each join away), plus 120 for one that
 * the app's other queries on the dataset use. Text and true/false first, then dates, best first, at
 * most five; none when fewer than two score.
 */
function suggestedFields (options: readonly FieldOption[], base: string | undefined, dataset: DatasetDescriptor, related: ReadonlySet<string>): FieldOption[] {
  if (!base) return [];
  const hops = hopsFrom(base, dataset.relationships ?? []);
  const scored = options
    .filter((option) => !option.excluded && typeRank(option.type) <= 2)
    .map((option) => {
      const away = hops.get(option.ref.model);
      const near = away === undefined ? 0 : Math.max(0, 100 - 20 * away);
      return { option, score: near + (related.has(keyOf(option.ref)) ? 120 : 0) };
    })
    .filter(({ score }) => score > 0);
  const byScore = (a: { score: number }, b: { score: number }) => b.score - a.score;
  const dates = scored.filter(({ option }) => DATE_TYPES.has(option.type)).sort(byScore);
  const others = scored.filter(({ option }) => !DATE_TYPES.has(option.type)).sort(byScore);
  const picked = [...others, ...dates].slice(0, MOST_SUGGESTED).map(({ option }) => option);
  return picked.length >= FEWEST_SUGGESTED ? picked : [];
}

/**
 * What the picker lists for a purpose. A field the query names already can't be picked, so the
 * reader doesn't group by it twice; but a date can, since it may be wanted at another grain. Nor can
 * one of a kind the breakdown being changed doesn't accept: it is listed after the rest, and says why.
 * A text key isn't listed, unless the query groups by it already.
 * `related` are the `model.field`s the app's other queries on the dataset use.
 */
export function pickerOptions (purpose: PickerPurpose, aql: string, breakdowns: readonly Breakdown[], dataset: DatasetDescriptor, related: ReadonlySet<string> = new Set()): PickerOptions {
  const used = fieldRefsIn(aql);
  const swapped = purpose.kind === 'change' ? purpose.breakdown : undefined;
  const changing = swapped?.field;
  const accepted = swapped && acceptedKinds(swapped);
  const fits = (type: string) => {
    const kind = kindOf(type);
    return !accepted || (kind !== undefined && accepted.has(kind));
  };
  const groups: ModelGroup[] = dataset.data_models.map((model) => ({
    model: model.name,
    label: model.label || model.name,
    fields: model.fields
      .filter((field) => isDimension(field) && (!isTextId(field) || used.has(keyOf({ model: model.name, field: field.name }))))
      .map((field): FieldOption => {
        const ref = { model: model.name, field: field.name };
        const isChanging = changing !== undefined && keyOf(changing) === keyOf(ref);
        const inQuery = isChanging || (used.has(keyOf(ref)) && !DATE_TYPES.has(field.type));
        const excluded = (inQuery && EXCLUDED) || (swapped && !fits(field.type) && wrongKind(swapped));
        return {
          ref,
          label: field.label || field.name,
          modelLabel: model.label || model.name,
          type: field.type,
          ...(excluded ? { excluded } : {}),
          ...(inQuery ? { used: true } : {}),
        };
      })
      .sort((a, b) => Number(fits(b.type)) - Number(fits(a.type)) || typeRank(a.type) - typeRank(b.type)),
  })).filter((group) => group.fields.length);
  const base = purpose.kind === 'change' ? purpose.breakdown.field?.model : breakdowns.find((breakdown) => breakdown.field)?.field?.model;
  return { suggested: suggestedFields(groups.flatMap((group) => group.fields), base, dataset, related), groups };
}

/** A name for a new breakdown's column, not already one of the query's. */
export function freeName (wanted: string, taken: ReadonlySet<string>): string {
  const base = /^[A-Za-z_][A-Za-z0-9_]*$/.test(wanted) ? wanted : 'breakdown';
  let name = base;
  for (let n = 2; taken.has(name); n += 1) name = `${base}_${n}`;
  return name;
}

function titled (modelLabel: string | undefined, label: string): string {
  return modelLabel ? `${modelLabel} ${label}` : label;
}

/** The change that swaps a breakdown for a field. */
export function changeTo (breakdown: Breakdown, option: FieldOption): Change {
  return {
    kind: 'change',
    name: breakdown.name,
    expression: keyOf(option.ref),
    label: `Breakdown changed: ${option.label}`,
    description: `Changed ${titled(breakdown.modelLabel, breakdown.label)} to ${titled(option.modelLabel, option.label)}`,
  };
}

/** The change that adds a field as a breakdown, under a column name the query doesn't have. */
export function addOf (option: FieldOption, taken: ReadonlySet<string>): Change {
  return {
    kind: 'add',
    name: freeName(option.ref.field, taken),
    expression: keyOf(option.ref),
    label: `Breakdown added: ${option.label}`,
    description: `Added ${titled(option.modelLabel, option.label)}`,
  };
}

/** The change that removes a breakdown. */
export function removalOf (breakdown: Breakdown): Change {
  return {
    kind: 'remove',
    name: breakdown.name,
    label: `Breakdown removed: ${breakdown.label}`,
    description: `Removed ${titled(breakdown.modelLabel, breakdown.label)}`,
  };
}

/** Whether a picker option matches the reader's search, by its labels or its `model.field`. */
export function matchesSearch (option: FieldOption, search: string): boolean {
  const words = search.trim().toLowerCase();
  if (!words) return true;
  return [option.label, option.modelLabel, keyOf(option.ref)].some((text) => text.toLowerCase().includes(words));
}
