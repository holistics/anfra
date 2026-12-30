/**
 * Reading a `<script>` that a page writes data in: its app declaration (loadApp.ts) or its template
 * params block (templateParams.ts). It holds JSON whose strings may be written between backticks. A
 * server reads the same scripts from the definition's text (shared/repoformat/datascript.go), so a
 * change to one is a change to both.
 */
import { ValidationError } from '../common/errors';
import { withSuggestion } from '../common/suggest';

/** A kind of script that holds data. A page has at most one of a kind. */
export interface DataScript {
  type: string;
  /** How a message names it. */
  name: string;
  /** The call that reads it. */
  reader: string;
  /** What to do when the page has none. */
  missingAdvice: string;
  /** What to do about a `${}`. */
  fillAdvice: string;
}

/**
 * What `check` makes of the one `script` in `doc`, as far as the page is parsed: what is above the
 * running script. `check` calls `refuse` for what isn't right.
 */
export function readDataScript<T> (doc: Document, script: DataScript, check: (root: unknown) => T): T {
  const found = [...doc.querySelectorAll('script')]
    .filter((element) => (element.getAttribute('type') ?? '').replace(/^[\t\n\f\r ]+|[\t\n\f\r ]+$/g, '').toLowerCase() === script.type);
  if (found.length === 0) {
    throw new ValidationError(`${script.reader} found no <script type="${script.type}"> above the script that calls it. ${script.missingAdvice}`);
  }
  if (found.length > 1) {
    throw new ValidationError(`The page has ${found.length} <script type="${script.type}">, and an app has only one. Put everything in the first.`);
  }
  const root = parse(found[0].textContent ?? '', script);
  try {
    assertReadable(root, []);
    return check(root);
  } catch (err) {
    if (!(err instanceof Mistake)) throw err;
    const { path, why } = err;
    const place = path.length ? path.join('.') : 'the whole of it';
    throw new ValidationError(`In the ${script.name}, ${place} ${why}${/[.?]$/.test(why) ? '' : '.'}`, path[1]);
  }
}

function parse (text: string, script: DataScript): unknown {
  const json = quoteRawStrings(text, script);
  try {
    return JSON.parse(json) as unknown;
  } catch (err) {
    // The parser's position is in the converted text, not in the page.
    const why = (err as Error).message.replace(/( in JSON)? at (position|line) \d.*$/s, '');
    throw new ValidationError(
      `The ${script.name} isn't valid JSON: ${why}. Only text between backticks may differ from JSON. `
      + 'Run anfra validate to see which line is wrong.',
    );
  }
}

/**
 * `text`, JSON whose strings may be written between backticks, as JSON. Text between backticks is
 * kept exactly as written: it has no escapes, and no `${}`. Every other mistake is left for the
 * JSON parser to refuse. Go's quoteRawStrings (shared/repoformat) is the same scan.
 */
function quoteRawStrings (text: string, script: DataScript): string {
  let json = '';
  let i = 0;
  while (i < text.length) {
    if (text[i] === '"') {
      const end = jsonStringEnd(text, i);
      if (end < 0) return json + text.slice(i);
      json += text.slice(i, end);
      i = end;
    } else if (text[i] === '`') {
      const close = text.indexOf('`', i + 1);
      if (close < 0) {
        throw new ValidationError(`The ${script.name} has a backtick that is never closed. End the text it starts with another backtick.`);
      }
      const raw = text.slice(i + 1, close);
      if (raw.includes('${')) {
        throw new ValidationError(
          `The ${script.name} has a \${ between backticks, but it is read as text, so nothing fills it in. ${script.fillAdvice}`,
        );
      }
      i = close + 1;
      if (/^[ \t\n\r]*:/.test(text.slice(i))) {
        throw new ValidationError(`The ${script.name} has a key in backticks, which only a value can be in. Write it as ${JSON.stringify(raw)}.`);
      }
      json += JSON.stringify(raw);
    } else {
      json += text[i];
      i += 1;
    }
  }
  return json;
}

/** Where the JSON string that starts at `start` ends, or -1 when it isn't closed on its line, as one must be. */
function jsonStringEnd (text: string, start: number): number {
  for (let i = start + 1; i < text.length; i += 1) {
    if (text[i] === '\\') i += 1;
    else if (text[i] === '"') return i + 1;
    else if (text[i] === '\n') return -1;
  }
  return -1;
}

/* ----------------------------------------------------------------
Checking what it says
---------------------------------------------------------------- */

export type Path = readonly string[];

/** What's wrong with the value at a path, before the script it's in is named. */
class Mistake extends Error {
  constructor (readonly path: Path, readonly why: string) {
    super(why);
  }
}

/** Refuses the script for the value at `path`: what `check`, given to `readDataScript`, calls. */
export function refuse (path: Path, why: string): never {
  throw new Mistake(path, why);
}

/** The longest a name can be, in characters. The server's reader has the same limit. */
const MAX_NAME_LENGTH = 100;

/**
 * Refuses what the server's reader does and `JSON.parse` lets through, at any depth: `null`, a
 * number too large to hold, a broken Unicode escape, and a name that's too long.
 */
function assertReadable (value: unknown, path: Path): void {
  if (value === null) refuse(path, 'is null. Give it a value, or leave it out');
  if (typeof value === 'number' && !Number.isFinite(value)) refuse(path, 'is a number too large to hold');
  if (typeof value === 'string' && hasLoneSurrogate(value)) refuse(path, 'has a broken Unicode escape');
  if (typeof value !== 'object') return;
  Object.entries(value as object).forEach(([key, inner]) => {
    if (hasLoneSurrogate(key)) refuse(path, 'has a key with a broken Unicode escape');
    const { length } = [...key];
    if (length > MAX_NAME_LENGTH) refuse(path, `has a name of ${length} characters, and the longest it can be is ${MAX_NAME_LENGTH}. Shorten it`);
    assertReadable(inner, [...path, key]);
  });
}

const hasLoneSurrogate = (text: string): boolean => /[\ud800-\udfff]/u.test(text);

export type JsonObject = Record<string, unknown>;

/** `value` as an object, or an empty one when it is left out. */
export function objectAt (value: unknown, path: Path): JsonObject {
  if (value === undefined) return {};
  if (typeof value !== 'object' || value === null || Array.isArray(value)) refuse(path, 'must be an object, { … }');
  return value as JsonObject;
}

/** `value` as an object with only `keys`. */
export function objectOf (value: unknown, path: Path, keys: readonly string[]): JsonObject {
  const object = objectAt(value, path);
  const unknown = Object.keys(object).find((key) => !keys.includes(key));
  if (unknown !== undefined) {
    refuse([...path, unknown], withSuggestion(`isn't a key it takes here. Use ${keys.join(', ')}.`, unknown, [...keys]));
  }
  return object;
}

/** `value` when it is a `type`, or undefined when it is left out. */
export function valueOf (value: unknown, path: Path, type: 'string'): string | undefined;
export function valueOf (value: unknown, path: Path, type: 'number'): number | undefined;
export function valueOf (value: unknown, path: Path, type: 'string' | 'number'): unknown {
  // eslint-disable-next-line valid-typeof -- `type` is one of typeof's answers, by its own type
  if (value !== undefined && typeof value !== type) refuse(path, `must be a ${type}`);
  return value;
}

/** Checks each key of `object` that holds a string. */
export function assertStrings (object: JsonObject, path: Path, keys: readonly string[]): void {
  keys.forEach((key) => valueOf(object[key], [...path, key], 'string'));
}
