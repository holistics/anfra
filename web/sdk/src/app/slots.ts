/**
 * Slots: what each dimension of a query does in the chart that draws it, declared by the definition
 * on the query's element (`data-anfra-slots="x: month; series?"`). The chart's own code reads its
 * columns from them with `query.slots`, and plugins with `kernel.slots`; the runtime draws and
 * changes nothing by them. A problem in the markup is reported on the element's node in
 * the structure and once in the console, never thrown: what can't be used is ignored, the rest counts.
 * See docs/designs/sdk-plugins.md, Slots.
 */
import type {
  FieldKind, QuerySlots, ReaderChange, Slot, SlotDeclaration, SlotName,
} from '../common/types';
import type { FrameKernel } from './kernel';
import type { Query } from './query';
import { ATTR, markersFor } from './structure';
import { withSuggestion } from '../common/suggest';

/** Where an element declares what each dimension of its query does in its chart. */
export const SLOTS_ATTRIBUTE = 'data-anfra-slots';

/** What each slot allows. A new slot is an SDK change. */
const SLOTS: Readonly<Record<SlotName, { several: boolean, mark?: '?' | '+' }>> = {
  x: { several: false },
  series: { several: false, mark: '?' },
  rows: { several: true, mark: '+' },
};
const NAMES = Object.keys(SLOTS) as SlotName[];

const KINDS: readonly FieldKind[] = ['category', 'date', 'number'];

/** `name(kinds)?: columns`. Only the name is always there: `rows+` and `series?` need no columns. */
const PART = /^([^\s(:?+]+)\s*(?:\(([^)]*)\))?\s*([?+])?\s*(?::\s*(.*))?$/s;

const words = (text: string): string[] => text.split(/[\s,]+/).filter(Boolean);

/**
 * The slots an attribute declares, and what is wrong with it. A mistake costs only what it is in: a
 * slot that can't be read is left out, and a wrong mark, kind or extra column is ignored.
 */
export function parseSlots (text: string): { slots: SlotDeclaration[], problems: string[] } {
  const slots: SlotDeclaration[] = [];
  const problems: string[] = [];
  const placed = new Set<string>();
  for (const part of text.split(';').map((each) => each.trim()).filter(Boolean)) {
    const match = PART.exec(part);
    if (!match) {
      problems.push(`Can't read the slot "${part}". Write it as "x: month": the slot, a colon, and the query's column.`);
      continue;
    }
    const [, name, kindList, mark, columnList = ''] = match;
    if (!Object.hasOwn(SLOTS, name)) {
      problems.push(withSuggestion(`No slot is called "${name}", so it is ignored. A slot is one of ${NAMES.join(', ')}, and holds dimensions.`, name, name.length > 1 ? NAMES : []));
      continue;
    }
    if (slots.some((slot) => slot.name === name)) {
      problems.push(`The slot "${name}" is declared twice, so only the first counts. Declare it once, with every column it holds.`);
      continue;
    }
    const allows = SLOTS[name as SlotName];
    if (mark && mark !== allows.mark) {
      problems.push(mark === '?'
        ? `The slot "${name}" can't be optional, so its "?" is ignored. Only "series?" can be empty.`
        : `The slot "${name}" can't take any number of columns, so its "+" is ignored. Only "rows+" can.`);
    }
    const many = mark === '+' && allows.mark === '+';
    const optional = mark === '?' && allows.mark === '?';
    const named = words(columnList);
    if (!named.length && !many && !optional) {
      problems.push(`The slot "${name}" names no column, so it is ignored. Write it as "${name}: month", with the query's column.`);
      continue;
    }
    if (named.length > 1 && !allows.several) problems.push(`The slot "${name}" holds one column, but it names ${named.length}, so only "${named[0]}" counts.`);
    const columns = (allows.several ? named : named.slice(0, 1)).filter((column) => {
      if (!placed.has(column)) {
        placed.add(column);
        return true;
      }
      problems.push(`The column "${column}" is in the slots twice, so only the first counts. A column goes in one slot.`);
      return false;
    });
    if (!columns.length && !many && !(optional && !named.length)) continue;
    const kindNames = kindList === undefined ? [] : words(kindList);
    const kinds = KINDS.filter((kind) => kindNames.includes(kind));
    kindNames.filter((kind) => !KINDS.includes(kind as FieldKind)).forEach((kind) => problems.push(withSuggestion(`The slot "${name}" lists the kind "${kind}", which is ignored. A kind is one of ${KINDS.join(', ')}.`, kind, [...KINDS])));
    slots.push({
      name: name as SlotName, declared: columns, optional, many, ...(kinds.length ? { kinds } : {}),
    });
  }
  if (!slots.length && !problems.length) problems.push(`${SLOTS_ATTRIBUTE} is empty. Declare the chart's slots, or remove it.`);
  return { slots, problems };
}

/**
 * The slot a dimension goes in: the one a reader `added` it to, or the one that names it, or else the
 * one that takes any number.
 */
export function slotOf<S extends SlotDeclaration> (slots: readonly S[], dimension: string, added: ReaderChange['added'] = {}): S | undefined {
  const filled = Object.hasOwn(added, dimension) ? added[dimension] : undefined;
  return slots.find((slot) => slot.name === filled)
    ?? slots.find((slot) => slot.declared.includes(dimension))
    ?? slots.find((slot) => slot.many);
}

const queriesOn = (element: Element): string[] => (element.getAttribute(ATTR.query) ?? '').split(/\s+/).filter(Boolean);

/** The slots an element declares, in one order; undefined when it declares none that can be used. */
function declaredOn (element: Element): SlotDeclaration[] | undefined {
  const text = element.getAttribute(SLOTS_ATTRIBUTE);
  if (text === null || queriesOn(element).length > 1) return undefined;
  const { slots } = parseSlots(text);
  return slots.length ? slots.sort((a, b) => NAMES.indexOf(a.name) - NAMES.indexOf(b.name)) : undefined;
}

/**
 * The slots a query's elements declare. Every element marked for it has to declare the same ones:
 * they share its result, so a column added for one reaches them all. Undefined when they don't, or
 * when none declares any.
 */
export function declaredSlots (doc: Document, app: string, query: string): readonly SlotDeclaration[] | undefined {
  const [first, ...rest] = markersFor(doc, 'query', app, query).map(declaredOn);
  if (!first) return undefined;
  const same = JSON.stringify(first);
  return rest.every((slots) => JSON.stringify(slots) === same) ? first : undefined;
}

/**
 * Slots with the columns each holds in the query's current result: those it names, those a reader
 * added to it, and for `rows+`, every dimension no other slot has.
 */
export function filledSlots (slots: readonly SlotDeclaration[], query: Query): Slot[] {
  const columns = query.result?.columns ?? [];
  return slots.map((slot) => ({
    ...slot,
    columns: columns.filter((column) => slotOf(slots, column.name, query.addedColumns) === slot && (!column.isMeasure || slot.declared.includes(column.name))),
  }));
}

/** The queries whose code was already told that its chart declares no slots. */
const told = new WeakSet<Query>();

/**
 * `query.slots`: the columns the chart's own code draws. Read on a result with no slots to go by, it
 * says so once: the chart would draw nothing, or fail on `x.name`, with nothing to say why.
 */
export function chartSlots (doc: Document, app: string, query: Query): QuerySlots {
  const declared = declaredSlots(doc, app, query.name);
  if (!declared && query.result && !told.has(query)) {
    told.add(query);
    // eslint-disable-next-line no-console -- the author needs to see this the first time it happens
    console.warn(
      `[anfra-sdk] '${query.name}'.slots is empty: no element on the page declares slots for it that can be used. Add `
      + `${SLOTS_ATTRIBUTE}="x: ..." to the element marked ${ATTR.query}="${query.name}", and have it on the page before reading the slots.`,
    );
  }
  const slots = filledSlots(declared ?? [], query);
  const columnsOf = (name: SlotName) => slots.find((slot) => slot.name === name)?.columns ?? [];
  return { x: columnsOf('x')[0], series: columnsOf('series')[0], rows: columnsOf('rows') };
}

/** What is wrong with the slots on an element marked for a query, in words, for its node in the structure. */
export function slotProblems (doc: Document, element: Element, app: string, query: Query): string[] {
  const text = element.getAttribute(SLOTS_ATTRIBUTE);
  if (text === null) {
    return markersFor(doc, 'query', app, query.name).some((other) => other.hasAttribute(SLOTS_ATTRIBUTE))
      ? [`Another element drawing "${query.name}" declares slots, but this one doesn't, so none are used. Add the same ${SLOTS_ATTRIBUTE} here, or take the mark off this one.`]
      : [];
  }
  if (queriesOn(element).length > 1) return ['This element draws several queries, so its slots aren\'t used. Give each query an element of its own.'];
  const { slots, problems } = parseSlots(text);
  if (!slots.length) return problems;
  if (!declaredSlots(doc, app, query.name) && markersFor(doc, 'query', app, query.name).every((other) => other.hasAttribute(SLOTS_ATTRIBUTE))) {
    problems.push(`The elements drawing "${query.name}" declare different slots, so none are used. Declare the same ones on each.`);
  }
  if (query.pageSize !== undefined && slots.some((slot) => slot.name === 'series' && slot.optional)) {
    problems.push(`Query "${query.name}" has a pageSize, so readers can't fill "series?": a page could cut a group's parts off. Remove the pageSize, and have the chart draw only its largest groups.`);
  }
  if (!query.result) return problems;
  const names = query.result.columns.map((column) => column.name);
  for (const slot of slots) {
    for (const name of slot.declared) {
      const column = query.result.columns.find((candidate) => candidate.name === name);
      if (!column) {
        if (!slot.optional && !slot.many) problems.push(withSuggestion(`The slot "${slot.name}" names the column "${name}", but the result has none called that.`, name, names));
      } else if (column.isMeasure) {
        problems.push(`The slot "${slot.name}" holds dimensions, but "${name}" is a measure.`);
      }
    }
  }
  // An empty `series?` waits for the reader. A dimension the query has already, in no slot, is drawn by nothing.
  const [stray] = query.result.columns.filter((column) => !column.isMeasure && !slotOf(slots, column.name, query.addedColumns));
  if (stray && slots.some((slot) => slot.name === 'series' && !slot.declared.length)) {
    problems.push(`The slot "series?" names no column, but the result has the dimension "${stray.name}" in no slot. If it splits the chart, write "series?: ${stray.name}".`);
  }
  return problems;
}

/**
 * Says each problem with a chart's slots once in the console, when a result of its query lands: the
 * structure's nodes have them too, but only for someone inspecting.
 */
export function installSlotWarnings (kernel: FrameKernel): void {
  const { document: doc } = kernel.window;
  const said = new Set<string>();
  const checked = new WeakSet<object>();
  kernel.onApp((app) => {
    app.subscribe(() => {
      const landed = Object.values(app.queries).filter(({ result }) => result && !checked.has(result));
      if (!landed.length) return;
      landed.forEach(({ result }) => checked.add(result!));
      // After the definition's own listeners, which may draw the element on this result.
      queueMicrotask(() => landed.filter((query) => !query.isRemoved).forEach((query) => {
        const problems = markersFor(doc, 'query', app.name, query.name).flatMap((element) => slotProblems(doc, element, app.name, query));
        problems.map((problem) => `[anfra-sdk] The chart of '${query.name}': ${problem}`).filter((line) => !said.has(line)).forEach((line) => {
          said.add(line);
          (kernel.window as Window & typeof globalThis).console?.warn(line);
        });
      }));
    });
  });
}
