/**
 * Reading a page's app declaration, its `<script type="application/anfra-app">`, for
 * `Anfra.loadApp()`. A server reads the same script from the definition's text
 * (shared/repoformat/appdeclaration.go). The two run the same cases
 * (internal/appdeclaration/testdata/text.json), so a change to one is a change to both.
 */
import { ValidationError } from '../common/errors';
import { withSuggestion } from '../common/suggest';
import type { FilterAggregation } from '../common/aggregations';
import type {
  AppDeclaration, AppGuardrails, DateDrillDeclaration, DateGrain, FilterDeclaration, FilterValueType, QueryDeclaration,
} from '../common/types';
import type { App } from './app';
import { assertGrain, type Control, type DateDrillControl, type Filter } from './controls';
import type { CrossFilter, Mapping } from './mapping';
import type { Query } from './query';
import { assertValidFilterAggregation } from './validation';

/* ----------------------------------------------------------------
What a page gets
---------------------------------------------------------------- */

/** A query of an app that was loaded: it runs and pages, and code can't edit or remove it. */
export type DeclaredQuery = Omit<Query, 'update' | 'remove'>;
/** A filter of an app that was loaded: a reader sets its condition, and code can't edit or remove it. */
export type DeclaredFilter = Omit<Filter, 'update' | 'remove'>;
/** A date drill of an app that was loaded: a reader sets its grain, and code can't edit or remove it. */
export type DeclaredDateDrill = Omit<DateDrillControl, 'update' | 'remove'>;
/** A control of an app that was loaded. Narrow on `kind`. */
export type DeclaredControl = DeclaredFilter | DeclaredDateDrill;
/** A control's mapping in an app that was loaded. */
export type DeclaredMapping = Omit<Mapping, 'remove' | 'from' | 'to'> & { readonly from: DeclaredControl, readonly to: DeclaredQuery };
/** A cross-filter in an app that was loaded. */
export type DeclaredCrossFilter = Omit<CrossFilter, 'remove' | 'from' | 'to'> & { readonly from: DeclaredQuery, readonly to: DeclaredQuery };

/**
 * The app `Anfra.loadApp()` returns: an `App` without what creates, maps, edits or removes, since
 * its queries, controls and mappings are the ones the page's app declaration declares.
 */
export type DeclaredApp = Omit<
  App,
  'createQuery' | 'createFilter' | 'createDateDrill' | 'mapControl' | 'mapCrossFilter' | 'queries' | 'controls' | 'mappings' | 'crossFilters'
> & {
  readonly queries: Record<string, DeclaredQuery>;
  readonly controls: Record<string, DeclaredControl>;
  readonly mappings: readonly (DeclaredMapping | DeclaredCrossFilter)[];
  readonly crossFilters: readonly DeclaredCrossFilter[];
};

/* ----------------------------------------------------------------
Reading the script
---------------------------------------------------------------- */

const SCRIPT_TYPE = 'application/anfra-app';

interface ControlTarget {
  query: string;
  field: string;
  aggregation?: FilterAggregation;
}

/** An app declaration, read and checked: what to build the app with. */
export interface AppDeclarationParts {
  app: AppDeclaration;
  queries: [name: string, declaration: QueryDeclaration][];
  filters: [name: string, declaration: FilterDeclaration & { dataset?: string }, appliesTo: ControlTarget[]][];
  dateDrills: [name: string, declaration: DateDrillDeclaration, appliesTo: ControlTarget[]][];
  crossFilters: [from: string, to: string][];
  guardrails: AppGuardrails;
}

/** The app declaration in `doc`, as far as the page is parsed: what is above the running script. */
export function readAppDeclaration (doc: Document): AppDeclarationParts {
  const scripts = [...doc.querySelectorAll('script')]
    .filter((script) => (script.getAttribute('type') ?? '').replace(/^[\t\n\f\r ]+|[\t\n\f\r ]+$/g, '').toLowerCase() === SCRIPT_TYPE);
  if (scripts.length === 0) {
    throw new ValidationError(
      `Anfra.loadApp() found no <script type="${SCRIPT_TYPE}"> above the script that calls it. Declare the app in one, `
      + 'above that script, since a script sees only what comes before it. To create the app in code, use Anfra.createApp().',
    );
  }
  if (scripts.length > 1) {
    throw new ValidationError(`The page has ${scripts.length} <script type="${SCRIPT_TYPE}">, and an app has only one. Put everything in the first.`);
  }
  return partsOf(parse(scripts[0].textContent ?? ''));
}

function parse (text: string): unknown {
  const json = quoteRawStrings(text);
  try {
    return JSON.parse(json) as unknown;
  } catch (err) {
    // The parser's position is in the converted text, not in the page.
    const why = (err as Error).message.replace(/( in JSON)? at (position|line) \d.*$/s, '');
    throw new ValidationError(
      `The app declaration isn't valid JSON: ${why}. Only text between backticks may differ from JSON. `
      + 'Run anfra validate to see which line is wrong.',
    );
  }
}

/**
 * `text`, JSON whose strings may be written between backticks, as JSON. Text between backticks is
 * kept exactly as written: it has no escapes, and no `${}`. Every other mistake is left for the
 * JSON parser to refuse. Go's quoteRawStrings (shared/repoformat) is the same scan.
 */
function quoteRawStrings (text: string): string {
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
        throw new ValidationError('The app declaration has a backtick that is never closed. End the text it starts with another backtick.');
      }
      const raw = text.slice(i + 1, close);
      if (raw.includes('${')) {
        throw new ValidationError(
          'The app declaration has a ${ between backticks, but it is read as text, so nothing fills it in. '
          + 'Write the value out, or make it a control.',
        );
      }
      i = close + 1;
      if (/^[ \t\n\r]*:/.test(text.slice(i))) {
        throw new ValidationError(`The app declaration has a key in backticks, which only a value can be in. Write it as ${JSON.stringify(raw)}.`);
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

type Path = readonly string[];

function refuse (path: Path, why: string): never {
  const place = path.length ? path.join('.') : 'the whole of it';
  throw new ValidationError(`In the app declaration, ${place} ${why}${/[.?]$/.test(why) ? '' : '.'}`, path[1]);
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

type JsonObject = Record<string, unknown>;

/** `value` as an object, or an empty one when it is left out. */
function objectAt (value: unknown, path: Path): JsonObject {
  if (value === undefined) return {};
  if (typeof value !== 'object' || value === null || Array.isArray(value)) refuse(path, 'must be an object, { … }');
  return value as JsonObject;
}

/** `value` as an object with only `keys`. */
function objectOf (value: unknown, path: Path, keys: readonly string[]): JsonObject {
  const object = objectAt(value, path);
  const unknown = Object.keys(object).find((key) => !keys.includes(key));
  if (unknown !== undefined) {
    refuse([...path, unknown], withSuggestion(`isn't a key it takes here. Use ${keys.join(', ')}.`, unknown, [...keys]));
  }
  return object;
}

/** `value` when it is a `type`, or undefined when it is left out. */
function valueOf (value: unknown, path: Path, type: 'string'): string | undefined;
function valueOf (value: unknown, path: Path, type: 'number'): number | undefined;
function valueOf (value: unknown, path: Path, type: 'string' | 'number'): unknown {
  // eslint-disable-next-line valid-typeof -- `type` is one of typeof's answers, by its own type
  if (value !== undefined && typeof value !== type) refuse(path, `must be a ${type}`);
  return value;
}

function listAt (value: unknown, path: Path): unknown[] {
  if (value === undefined) return [];
  if (!Array.isArray(value)) refuse(path, 'must be a list, [ … ]');
  return value as unknown[];
}

/** Checks each key of `object` that holds a string. */
function assertStrings (object: JsonObject, path: Path, keys: readonly string[]): void {
  keys.forEach((key) => valueOf(object[key], [...path, key], 'string'));
}

function cacheAt (value: unknown, path: Path): void {
  assertStrings(objectOf(value, path, ['duration']), path, ['duration']);
}

function conditionValueAt (value: unknown, path: Path): void {
  if (typeof value === 'object') refuse(path, 'must be a string, a number, or true or false');
}

const FILTER_TYPES: readonly FilterValueType[] = ['string', 'number', 'date', 'boolean'];

/** What `root` declares, once each part of it is what it has to be. What `App` checks is left to it. */
function partsOf (root: unknown): AppDeclarationParts {
  assertReadable(root, []);
  const declared = objectOf(root, [], ['name', 'title', 'timezone', 'weekStartDay', 'query', 'queries', 'filters', 'dateDrills', 'crossFilters', 'guardrails']);
  const { queries, filters, dateDrills, crossFilters, guardrails, ...app } = declared;

  assertStrings(app, [], ['name', 'title', 'timezone', 'weekStartDay']);
  const defaults = objectOf(objectOf(app.query, ['query'], ['default']).default, ['query', 'default'], ['input', 'cache']);
  const input = objectOf(defaults.input, ['query', 'default', 'input'], ['timezone', 'weekStartDay']);
  assertStrings(input, ['query', 'default', 'input'], ['timezone', 'weekStartDay']);
  cacheAt(defaults.cache, ['query', 'default', 'cache']);
  const { allowPluginExploratoryQueries } = objectOf(guardrails, ['guardrails'], ['allowPluginExploratoryQueries']);
  if (allowPluginExploratoryQueries !== undefined && typeof allowPluginExploratoryQueries !== 'boolean') {
    refuse(['guardrails', 'allowPluginExploratoryQueries'], 'must be true or false');
  }

  const queryEntries = Object.entries(objectAt(queries, ['queries']));
  const queryNames = queryEntries.map(([name]) => name);
  const assertDeclared = (query: string, path: Path): void => {
    if (queryNames.includes(query)) return;
    refuse(path, withSuggestion(`names a query that isn't declared. ${queryNames.length ? `Use ${queryNames.join(', ')}.` : 'It declares none.'}`, query, queryNames));
  };

  const appliesTo = (value: unknown, path: Path, keys: readonly string[]): ControlTarget[] => (
    Object.entries(objectAt(value, path)).map(([query, on]) => {
      const at = [...path, query];
      assertDeclared(query, at);
      if (typeof on !== 'string' && (typeof on !== 'object' || Array.isArray(on))) {
        refuse(at, 'must be a field, such as "orders.amount", or { "field": "orders.amount", "aggregation": "sum" }');
      }
      const target = typeof on === 'string' ? { field: on } : objectOf(on, at, keys);
      assertStrings(target, at, keys);
      if (!target.field) refuse(at, 'has no field. Name the query\'s field it applies to');
      if ('aggregation' in target) assertValidFilterAggregation(target.aggregation as string, path[1]);
      return { query, ...target } as ControlTarget;
    })
  );

  return {
    app: app as AppDeclaration,
    queries: queryEntries.map(([name, value]) => {
      const path = ['queries', name];
      const query = objectOf(value, path, ['dataset', 'aql', 'pageSize', 'cache']);
      assertStrings(query, path, ['dataset', 'aql']);
      if (!query.dataset) refuse(path, 'has no dataset. Name the one it queries');
      const pageSize = valueOf(query.pageSize, [...path, 'pageSize'], 'number');
      if (pageSize !== undefined && !Number.isSafeInteger(pageSize)) refuse([...path, 'pageSize'], 'must be a whole number of at least 1');
      cacheAt(query.cache, [...path, 'cache']);
      return [name, query as unknown as QueryDeclaration];
    }),
    filters: Object.entries(objectAt(filters, ['filters'])).map(([name, value]) => {
      const path = ['filters', name];
      const { appliesTo: targets, ...filter } = objectOf(value, path, ['dataset', 'field', 'type', 'label', 'default', 'suggestedOptions', 'appliesTo']);
      assertStrings(filter, path, ['dataset', 'field', 'type', 'label']);
      if (filter.type !== undefined && !FILTER_TYPES.includes(filter.type as FilterValueType)) {
        refuse([...path, 'type'], `is ${JSON.stringify(filter.type)}. Use ${FILTER_TYPES.join(', ')}`);
      }
      if (filter.field && !filter.dataset) refuse(path, 'names a field but no dataset. Name the field\'s dataset');
      if (filter.default !== undefined) {
        const at = [...path, 'default'];
        const condition = objectOf(filter.default, at, ['operator', 'values', 'modifier']);
        assertStrings(condition, at, ['operator', 'modifier']);
        if (!condition.operator) refuse(at, 'has no operator. Give it one, such as is');
        listAt(condition.values, [...at, 'values']).forEach((v, i) => conditionValueAt(v, [...at, 'values', String(i)]));
      }
      listAt(filter.suggestedOptions, [...path, 'suggestedOptions']).forEach((option, i) => {
        const at = [...path, 'suggestedOptions', String(i)];
        const { value: suggested } = objectOf(option, at, ['value']);
        if (suggested === undefined) refuse(at, 'has no value');
        conditionValueAt(suggested, [...at, 'value']);
      });
      return [name, filter as FilterDeclaration, appliesTo(targets, [...path, 'appliesTo'], ['field', 'aggregation'])];
    }),
    dateDrills: Object.entries(objectAt(dateDrills, ['dateDrills'])).map(([name, value]) => {
      const path = ['dateDrills', name];
      const { appliesTo: targets, ...drill } = objectOf(value, path, ['default', 'label', 'appliesTo']);
      assertStrings(drill, path, ['default', 'label']);
      if (drill.default !== undefined) assertGrain(name, drill.default as DateGrain);
      return [name, drill as DateDrillDeclaration, appliesTo(targets, [...path, 'appliesTo'], ['field'])];
    }),
    crossFilters: Object.entries(objectAt(crossFilters, ['crossFilters'])).flatMap(([from, value]) => {
      const path = ['crossFilters', from];
      assertDeclared(from, path);
      return Object.entries(objectAt(value, path)).map(([to, all]): [string, string] => {
        if (all !== true) {
          refuse([...path, to], 'must be true, which filters by every dimension of the query that the reader picks rows in. '
            + 'Limiting it to some isn\'t supported yet');
        }
        assertDeclared(to, [...path, to]);
        return [from, to];
      });
    }),
    guardrails: { allowPluginExploratoryQueries },
  };
}

/** The app `parts` declares, made by `newApp`, as `createApp` and its methods would build it. */
export function buildDeclaredApp (parts: AppDeclarationParts, newApp: (declaration: AppDeclaration) => App): App {
  const app = newApp(parts.app);
  parts.queries.forEach(([name, declaration]) => app.createQuery(name, declaration));
  const { queries } = app;
  const map = (control: Control, targets: ControlTarget[]): void => {
    targets.forEach(({ query, field, aggregation }) => app.mapControl(control, queries[query], { field, aggregation }));
  };
  parts.filters.forEach(([name, declaration, appliesTo]) => map(app.createFilter(name, declaration), appliesTo));
  parts.dateDrills.forEach(([name, declaration, appliesTo]) => map(app.createDateDrill(name, declaration), appliesTo));
  parts.crossFilters.forEach(([from, to]) => app.mapCrossFilter(queries[from], queries[to]));
  app.markDeclared(parts.guardrails);
  return app;
}
