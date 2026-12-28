/**
 * Reading a page's app declaration, its `<script type="application/anfra-app">`, for
 * `Anfra.loadApp()`. A server reads the same script from the definition's text
 * (shared/repoformat/appdeclaration.go). The two run the same cases
 * (internal/appdeclaration/testdata/text.json), so a change to one is a change to both.
 */
import { withSuggestion } from '../common/suggest';
import type { FilterAggregation } from '../common/aggregations';
import type {
  AppDeclaration, AppGuardrails, DateDrillDeclaration, DateGrain, FilterDeclaration, FilterValueType, QueryDeclaration,
} from '../common/types';
import type { App } from './app';
import { assertGrain, type Control, type DateDrillControl, type Filter } from './controls';
import type { CrossFilter, Mapping } from './mapping';
import {
  assertStrings, objectAt, objectOf, readDataScript, refuse, valueOf, type DataScript, type Path,
} from './dataScript';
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

const APP_DECLARATION: DataScript = {
  type: 'application/anfra-app',
  name: 'app declaration',
  reader: 'Anfra.loadApp()',
  missingAdvice: 'Declare the app in one, above that script, since a script sees only what comes before it. '
    + 'To create the app in code, use Anfra.createApp().',
  fillAdvice: 'Write the value out, or make it a control.',
};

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
  return readDataScript(doc, APP_DECLARATION, partsOf);
}

/* ----------------------------------------------------------------
Checking what it says
---------------------------------------------------------------- */

function listAt (value: unknown, path: Path): unknown[] {
  if (value === undefined) return [];
  if (!Array.isArray(value)) refuse(path, 'must be a list, [ … ]');
  return value as unknown[];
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
