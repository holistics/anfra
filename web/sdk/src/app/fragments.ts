/**
 * `Anfra.aql` fragments and `Anfra.dataset` handles: AQL and dataset names an app writes as tagged
 * literals, so that every AQL token and dataset name a query runs with can be found in the app's
 * source. The entry points (`createQuery`, `update`, `createFilter`, `mapControl`) turn them into the
 * strings a declaration holds, and refuse plain strings in a strict app.
 */
import { ValidationError } from '../common/errors';
import { literal, type AqlValue } from './aql';

/** AQL text built by `Anfra.aql`. Opaque: it becomes text only where an entry point takes it. */
export class AqlFragment {
  readonly #text: string;

  /** @internal Fragments come from `Anfra.aql` and its helpers. */
  constructor (text: string) {
    this.#text = text;
    Object.freeze(this);
  }

  /** @internal */
  get text (): string {
    return this.#text;
  }

  toString (): string {
    throw new ValidationError(
      'An Anfra.aql fragment can\'t be written into a plain string. Write it as a hole in another '
      + 'Anfra.aql literal, or pass it to createQuery, update, createFilter or mapControl as it is.',
    );
  }
}

/** A dataset named by `Anfra.dataset(name)`. */
export class DatasetHandle {
  readonly name: string;

  /** @internal Handles come from `Anfra.dataset`. */
  constructor (name: string) {
    this.name = name;
    Object.freeze(this);
  }
}

/** What an `Anfra.aql` hole takes: a fragment, spliced as AQL, or a value or list of values, written as a literal. */
export type AqlHole = AqlFragment | AqlValue | readonly AqlValue[];

/** A date for `aql.date`, `aql.datetime` and `aql.dateRange`: a `Date`, read in UTC, or `YYYY-MM-DD[ HH:MM[:SS]]`. */
export type AqlDate = Date | string;

const STAMP = /^(\d{4})-(\d{2})-(\d{2})(?:[T ](\d{2}):(\d{2})(?::(\d{2}))?)?$/;

interface Stamp { day: string, time?: string }

const pad = (value: number): string => String(value).padStart(2, '0');

function stampOf (value: AqlDate, call: string): Stamp {
  if (value instanceof Date) {
    if (Number.isNaN(value.getTime())) {
      throw new ValidationError(`${call} was given an invalid Date.`);
    }
    // UTC getters, as the SDK's own date conditions use: the calendar fields never shift with the
    // browser's zone.
    const time = `${pad(value.getUTCHours())}:${pad(value.getUTCMinutes())}:${pad(value.getUTCSeconds())}`;
    return {
      day: `${value.getUTCFullYear()}-${pad(value.getUTCMonth() + 1)}-${pad(value.getUTCDate())}`,
      ...(time === '00:00:00' ? {} : { time }),
    };
  }
  const match = typeof value === 'string' ? STAMP.exec(value) : null;
  const [, year, month, day, hour, minute, second = '00'] = match ?? [];
  const written = `${year}-${month}-${day}T${hour ?? '00'}:${minute ?? '00'}:${second}`;
  // A date that doesn't exist (2024-02-30) rolls over in Date.UTC, so it comes back different.
  const back = new Date(Date.UTC(Number(year), Number(month) - 1, Number(day), Number(hour ?? 0), Number(minute ?? 0), Number(second)));
  if (!match || Number.isNaN(back.getTime()) || back.toISOString().slice(0, 19) !== written) {
    throw new ValidationError(
      `${call} was given ${JSON.stringify(value)}. Pass a Date, or a string such as "2024-03-31" or "2024-03-31 18:30:00".`,
    );
  }
  return { day: `${year}-${month}-${day}`, ...(hour === undefined ? {} : { time: `${hour}:${minute}:${second}` }) };
}

function holeText (hole: unknown, at: string): string {
  if (hole instanceof AqlFragment) return hole.text;
  if (Array.isArray(hole)) {
    return `[${hole.map((item: unknown, i) => {
      if (Array.isArray(item) || item instanceof AqlFragment) {
        throw new ValidationError(`${at}, item ${i} is a ${Array.isArray(item) ? 'list' : 'fragment'}. A list hole takes values only.`);
      }
      return holeText(item, `${at}, item ${i}`);
    }).join(', ')}]`;
  }
  if (hole === null || typeof hole === 'string' || typeof hole === 'boolean'
    || (typeof hole === 'number' && Number.isFinite(hole))) {
    return literal(hole);
  }
  const hint = hole instanceof Date
    ? ' Write a date with aql.date, aql.datetime or aql.dateRange.'
    : ' A hole takes an Anfra.aql fragment, a string, a finite number, a boolean, null, or a list of those.';
  throw new ValidationError(`${at} is ${describe(hole)}, which has no AQL literal.${hint}`);
}

function describe (value: unknown): string {
  if (value === undefined) return 'undefined';
  if (typeof value === 'number') return String(value);
  if (value instanceof Date) return 'a Date';
  if (value instanceof DatasetHandle) return `the dataset handle '${value.name}'`;
  return `a ${typeof value}`;
}

function isTemplate (strings: unknown): strings is TemplateStringsArray {
  return Array.isArray(strings) && Array.isArray((strings as { raw?: unknown }).raw);
}

function tag (strings: TemplateStringsArray, ...holes: readonly AqlHole[]): AqlFragment {
  if (!isTemplate(strings)) {
    throw new ValidationError(
      'Anfra.aql is a template tag: write Anfra.aql`orders.status`, not Anfra.aql(\'orders.status\').',
    );
  }
  // The raw strings: the AQL is the text as the app's source has it, backslashes and all, which is
  // what a reader of the source (and the template mapper) sees.
  let text = strings.raw[0];
  holes.forEach((hole, i) => {
    text += holeText(hole, `Anfra.aql hole ${i + 1}`) + strings.raw[i + 1];
  });
  return new AqlFragment(text);
}

/** `Anfra.aql`: the tag, and its helpers. */
export interface AqlTag {
  (strings: TemplateStringsArray, ...holes: readonly AqlHole[]): AqlFragment;
  /** `@YYYY-MM-DD`: the date, without its time. */
  date (value: AqlDate): AqlFragment;
  /** `@YYYY-MM-DD HH:MM:SS`. */
  datetime (value: AqlDate): AqlFragment;
  /** `@(start until end)`: from `start` up to, but not including, `end`. */
  dateRange (start: AqlDate, end: AqlDate): AqlFragment;
  /** The fragments, or values, joined by `separator` (`, ` when left out). */
  join (items: readonly AqlHole[], separator?: string | AqlFragment): AqlFragment;
  /** `text` as AQL, unchecked. An escape hatch: a template with modeling can't use it. */
  raw (text: string): AqlFragment;
}

const withTime = (stamp: Stamp): string => `${stamp.day} ${stamp.time ?? '00:00:00'}`;

export const aql: AqlTag = Object.freeze(Object.assign(tag, {
  date: (value: AqlDate) => new AqlFragment(`@${stampOf(value, 'aql.date').day}`),
  datetime: (value: AqlDate) => new AqlFragment(`@${withTime(stampOf(value, 'aql.datetime'))}`),
  dateRange: (start: AqlDate, end: AqlDate) => {
    const from = stampOf(start, 'aql.dateRange');
    const to = stampOf(end, 'aql.dateRange');
    const timed = from.time !== undefined || to.time !== undefined;
    const write = (stamp: Stamp) => (timed ? withTime(stamp) : stamp.day);
    return new AqlFragment(`@(${write(from)} until ${write(to)})`);
  },
  join: (items: readonly AqlHole[], separator: string | AqlFragment = ', ') => {
    if (!Array.isArray(items)) {
      throw new ValidationError(`aql.join takes a list, but was given ${describe(items)}.`);
    }
    const between = separator instanceof AqlFragment ? separator.text : separator;
    if (typeof between !== 'string') {
      throw new ValidationError(`aql.join's separator is ${describe(separator)}. Pass a string or an Anfra.aql fragment.`);
    }
    return new AqlFragment(items.map((item, i) => holeText(item, `aql.join item ${i + 1}`)).join(between));
  },
  raw: (text: string) => {
    if (typeof text !== 'string') {
      throw new ValidationError(`aql.raw takes a string, but was given ${describe(text)}.`);
    }
    return new AqlFragment(text);
  },
}));

export function dataset (name: string): DatasetHandle {
  if (typeof name !== 'string' || !name) {
    throw new ValidationError(`Anfra.dataset takes a dataset's name, but was given ${describe(name)}.`);
  }
  return new DatasetHandle(name);
}

/** AQL as an entry point takes it: an `Anfra.aql` fragment or, unless the app is strict, a string. */
export type AqlInput = string | AqlFragment;

/** A dataset as an entry point takes it: an `Anfra.dataset` handle or, unless the app is strict, its name. */
export type DatasetInput = string | DatasetHandle;

/** Where an entry point was given a value, for its errors: the call and the key, such as `createQuery('revenue')` and `aql`. */
interface Given {
  call: string;
  key: string;
  entity?: string;
}

/** @internal What an entry point was given as AQL, as the text its declaration holds. */
export function aqlText<T> (value: AqlFragment | T, strict: boolean, given: Given): string | T {
  if (value instanceof AqlFragment) return value.text;
  if (strict && typeof value === 'string') {
    throw new ValidationError(
      `${given.call} was given a plain string as \`${given.key}\`, but the app is strict. `
      + `Write it as an Anfra.aql literal: ${given.key}: Anfra.aql\`…\`.`,
      given.entity,
    );
  }
  return value;
}

/** @internal What an entry point was given as a dataset, as the name its declaration holds. */
export function datasetName<T> (value: DatasetHandle | T, strict: boolean, given: Given): string | T {
  if (value instanceof DatasetHandle) return value.name;
  if (strict && typeof value === 'string') {
    throw new ValidationError(
      `${given.call} was given the string '${value}' as \`${given.key}\`, but the app is strict. `
      + `Pass a handle: ${given.key}: Anfra.dataset('${value}').`,
      given.entity,
    );
  }
  return value;
}
