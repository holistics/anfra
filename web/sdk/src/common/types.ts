/**
 * Public types. Nothing here may leak an internal wire shape: `VizSetting` in particular is never
 * part of this surface, and the query API's payload shapes are built in `execution/submitQuery.ts`
 * rather than exposed. See docs/adr/0001. What is the core API's own shape, as it publishes it
 * (`api/openapi.yaml`), is that shape: taken from `schema.d.ts`, so the two cannot drift. Types
 * only: nothing of the API client reaches `common`, nor the frame.
 */
import type { components } from '../api/schema';
import type { FilterAggregation } from './aggregations';
import type { DataAppError } from './errors';

type Schemas = components['schemas'];

// Derived from the one runtime list `assertValidFilterAggregation` checks against, so the
// published type and the check can never disagree.
export type { FilterAggregation };

/* ----------------------------------------------------------------
Environment
---------------------------------------------------------------- */

/**
 * Metadata for one dataset, supplied by the provisioner. The SDK owns this type, so a provisioner
 * needs no particular metadata library to build one.
 */
export interface DatasetDescriptor {
  id: string | number;
  name: string;
  label?: string;
  data_models: {
    id: string | number;
    name: string;
    label?: string;
    fields: {
      name: string;
      label?: string;
      type: string;
      is_custom_measure: boolean;
      defined_in_dataset?: boolean;
      /** Hidden from readers' field lists by the AML (`hidden: true`); a query can still name it. */
      is_hidden?: boolean;
      /** A param: a value a query passes in, not a column of the model. */
      is_param?: boolean;
    }[];
  }[];
  metrics: {
    name: string;
    label?: string;
    type: string;
  }[];
  /** The relationships between its models. */
  relationships?: DatasetRelationship[];
  /**
   * What the reader may do with this dataset. Absent means everything; the SDK fills in what is
   * left out (see `DatasetPermissions`).
   */
  permissions?: Partial<DatasetPermissions>;
}

/**
 * A dataset as `Anfra.datasets` and plugins see it: the descriptor its host sent, with every
 * permission filled in.
 */
export interface ResolvedDatasetDescriptor extends DatasetDescriptor {
  permissions: Readonly<DatasetPermissions>;
}

/**
 * What a reader may do with a dataset, as hints for what to offer: the backend checks each request
 * itself.
 */
export interface DatasetPermissions {
  /**
   * `partial`: the descriptor holds only the models, fields and metrics the app's filters and
   * control mappings name, and no relationships, so a field it lacks may still exist. A host that
   * leaves it out gets `full`, and one that sends any other value gets `partial`.
   *
   * `none`: the reader may not see what the dataset holds, so the descriptor has only its name. The
   * app's queries and filters on it can still be created: a field it names isn't checked.
   */
  read: 'full' | 'partial' | 'none';
  /**
   * False: offer nothing that queries the dataset on its own, beyond the app's own queries. Only a
   * host's `false` sets it false.
   */
  can_query: boolean;
}

/** A relationship between two of a dataset's models: the field of one that joins to the field of the other. */
export interface DatasetRelationship {
  /** Its name, if the AML gives one. */
  name?: string;
  /** One side's field, as `<model>.<field>`. */
  from: string;
  /** The other side's field, as `<model>.<field>`. */
  to: string;
  /** Its cardinality, `from` side first. */
  type: 'one_to_one' | 'many_to_one' | 'range' | 'many_to_many';
  /** Whether queries join through it by default. */
  active: boolean;
  /** Which way filters pass through it. */
  direction: 'one_way' | 'two_way';
}

/**
 * Who the app is running as, supplied by the provisioner.
 *
 * Every field is copied across deliberately. The provisioner holds a much larger current-user
 * record (personal settings, client IP, shared dataset ids, tokens) and none of it belongs in
 * front of author code, so this is an allowlist rather than a projection of that record.
 *
 * Note what this is *not*: it does not authorise anything. Queries are re-authorised server-side
 * on every call, so `permissions` here is a rendering hint — an app that ignores it renders a
 * button that returns blank values, not a leak.
 */
export interface User {
  id: number;
  name: string;
  /** The external address for an embed user, whose internal one names nothing they'd recognise. */
  email: string;
  /** Free-form rather than a union: the role set is the host's to change, not this package's. */
  role: string;
  /**
   * The user's reporting timezone. Available, but not a default: an app that declares no timezone
   * still sends none and lets the server apply the tenant's. See `AppDeclaration.timezone`.
   */
  timezone: string;
  permissions: {
    canViewGeneratedSql: boolean;
    canExportData: boolean;
  };
}

/**
 * Server-side capabilities the host knows about, so a declaration can fail loudly instead of
 * silently.
 *
 * `dateDrill` mirrors `interactive_control:date_drill`: with it off the `transform_date_drill`
 * condition still reaches the server, which ignores it and answers at the declared grain. Every
 * request succeeds and the grain silently never changes.
 */
/** Server-side capabilities the app model must know of, which a host may turn off. */
export interface SdkFeatures {
  dateDrill?: boolean;
}

export interface SdkEnvironment {
  datasets: Record<string, DatasetDescriptor>;
  user: User;
  /** Where queries and field suggestions go. The SDK knows nothing about the server behind it. */
  backend: Backend;
  /** Absent means the host did not say, and nothing is blocked; only an explicit `false` throws. */
  features?: SdkFeatures;
  /** The plugins the host installed (`Anfra.plugins`). None unless given. */
  plugins?: readonly { name: string, version: string }[];
}

/* ----------------------------------------------------------------
Renderings
---------------------------------------------------------------- */

/** A rendering's file format. A PDF is one page the size of the rendering. */
export type RenderFormat = 'png' | 'pdf';

/**
 * What to render, and how. `block` or `container` names one node of the structure by its id;
 * neither renders the whole app.
 */
export interface RenderRequest {
  block?: string;
  container?: string;
  format: RenderFormat;
  /** The file's name, with the format's extension added when it has none. */
  filename?: string;
  /** Device pixels per CSS pixel. Defaults to the screen's, at least 2, lowered to fit a canvas. */
  pixelRatio?: number;
}

/** A picture of the app, or of one node, as the reader saw it: saved for them, and handed back. */
export interface Rendering {
  filename: string;
  format: RenderFormat;
  /** In CSS pixels: what was drawn, before `pixelRatio`. */
  width: number;
  height: number;
  blob: Blob;
  /**
   * Images left blank in the picture, by URL: their servers send no CORS headers, so the browser
   * won't let them be drawn. Their space is kept. Empty when nothing was left out.
   */
  omitted: string[];
}

/* ----------------------------------------------------------------
Conditions
---------------------------------------------------------------- */

export type ConditionValue = string | number | boolean;

/**
 * Mirrors the operator discriminator of the public query API, in full — including operators no
 * control constructs. `transform_date_drill` is what `createDateDrill` spells so an author never
 * has to; the `transform_pop_*` family has no constructor here at all and is reachable only by
 * writing the condition out, which is the point of mirroring the published list rather than the
 * subset this package happens to build.
 */
export type Operator =
  | 'is' | 'is_not' | 'is_null' | 'not_null'
  | 'greater_than' | 'less_than' | 'between'
  | 'contains' | 'does_not_contain' | 'starts_with' | 'ends_with' | 'matches'
  | 'is_true' | 'is_false'
  | 'last' | 'next' | 'before' | 'after'
  | 'matches_user_attribute'
  | 'transform_pop_relative' | 'transform_pop_absolute' | 'transform_pop_none'
  | 'transform_date_drill'
  | 'none';

export interface Condition {
  operator: Operator;
  values?: ConditionValue[];
  /** Date unit for relative operators (`last`, `next`, `transform_pop_relative`). */
  modifier?: string;
}

export type DateGrain = 'year' | 'quarter' | 'month' | 'week' | 'day' | 'hour' | 'minute';
export type DateTransformation = `datetrunc ${DateGrain}`;

export type Aggregation =
  | 'sum' | 'avg' | 'max' | 'min' | 'count' | 'count distinct' | 'median'
  | 'stdev' | 'stdevp' | 'var' | 'varp'
  | 'running sum' | 'running avg' | 'running max' | 'running min'
  | 'custom';

/* ----------------------------------------------------------------
Declaration
---------------------------------------------------------------- */

/**
 * A query is a dataset and a raw AQL body — nothing else. The SDK does not parse or validate the
 * AQL: a syntax error, an unknown field, or an ambiguous name surfaces as a `query_invalid` error at
 * execute, not as a `ValidationError` here. See docs/adr/0001.
 *
 * Everything the AQL text can say — dimensions, measures, adhoc fields, static filters, its own
 * sort or limit — belongs in the AQL. `pageSize` is the one exception: paging through a result is
 * a viewer interaction, not part of what the query means, so it is declared here rather than
 * re-authored on every page turn. A query that declares none isn't paged and gets every row.
 *
 * ```ts
 * app.createQuery('revenue', {
 *   dataset: 'sales',
 *   aql: `
 *     explore {
 *       dimensions { month: date_trunc(orders.created_at, "month") }
 *       measures { total: orders | sum(orders.amount) }
 *       filters { orders.status is "completed" }
 *     }
 *   `,
 * });
 * ```
 */
export interface QueryDeclaration {
  dataset: string;
  aql: string;
  /**
   * Rows per page, a whole number of at least 1. Past the first page, use `fetchMore()`. Leave it
   * out to get every row in one result. A pivot query's (`rows { }` / `columns { }`) page is
   * `pageSize` rows of its grid, each with every cell it has, and the grid's header rows:
   * `fetchMore()` adds the next grid rows, without repeating the header rows or a grand total, and
   * `result.meta.pivot` says how big the grid is.
   */
  pageSize?: number;
  /** How this query uses the backend's result cache. Without it, the app's default. */
  cache?: QueryCacheSettings;
}

/** The day a week starts on, as the core API's `input.weekStartDay` takes it. */
export type WeekStartDay = 'monday' | 'tuesday' | 'wednesday' | 'thursday' | 'friday' | 'saturday' | 'sunday';

/**
 * What an app's queries get in their input when they set none, overriding the app's own
 * `timezone` and `weekStartDay` for its queries only.
 */
export interface QueryInputDefaults {
  timezone?: string;
  weekStartDay?: WeekStartDay;
}

/** How a query uses the backend's result cache, as the core API's `cache` takes it. */
export interface QueryCacheSettings {
  /**
   * How old a cached result the query accepts, and how long the result it caches is kept: a
   * duration such as `30s`, `10m` or `2h`, at most `168h` (7 days). `0s` runs it on the warehouse,
   * uncached.
   */
  duration?: string;
}

/**
 * A sort applied to a query's result, independent of the query itself — the same mechanism a
 * click on a table's column header uses, and one that never re-runs the query against the
 * warehouse. `field` is a result column name, as `ColumnMeta.name` reports it, not a field
 * reference. See docs/adr/0001.
 */
export interface QuerySort {
  field: string;
  direction?: 'asc' | 'desc';
}

export type FilterValueType = 'string' | 'number' | 'date' | 'boolean';

export interface FilterDeclaration {
  /** Present for a field-backed filter: where suggested options come from. Absent means a manual filter. */
  field?: string;
  /** Required for a manual filter; inferred from `field` otherwise. */
  type?: FilterValueType;
  /**
   * The values the app's UI offers a reader, such as a dropdown's items. They don't limit the
   * filter: a reader's condition may hold any value, with any operator. Absent or empty, the UI
   * offers none, and a field-backed filter can load some with `loadSuggestedOptions()`.
   */
  suggestedOptions?: SuggestedOption[];
  /** @deprecated Use `suggestedOptions`, as `[{ value }]`. `createFilter` and `update` turn this into it. */
  options?: ConditionValue[];
  label?: string;
  default?: Condition;
}

/** A value the app's UI offers a reader for a filter. An object, so a label can join it later. */
export interface SuggestedOption {
  value: ConditionValue;
}

export interface DateDrillDeclaration {
  default?: DateGrain;
  label?: string;
}

export interface AppDeclaration {
  /**
   * What tells the app from the page's others. A page with one app needs none. With several, each
   * has its own, and only one can leave it out. A letter, then letters, digits, `_` and `-`.
   */
  name?: string;
  title?: string;
  /**
   * The app's timezone: for its own UI (`app.timezone`), and for its queries unless
   * `query.default.input.timezone` says otherwise. Omitted means the server's default, such as the
   * tenant's reporting timezone — the SDK does not guess the browser's. Part of the declaration, not
   * the environment: two apps in one host may differ.
   */
  timezone?: string;
  /**
   * The day the app's weeks start on: for its own UI (`app.weekStartDay`), such as a date picker,
   * and for its queries unless `query.default.input.weekStartDay` says otherwise. Omitted means the
   * server's default (monday on anfra, unless the repo sets another).
   */
  weekStartDay?: WeekStartDay;
  /**
   * What the app's queries get when they set none, in the shape `.anfra/config.yml`'s `query` has
   * for a repo. `default.input` overrides the app's own `timezone` and `weekStartDay`, for its
   * queries only. `default.cache.duration`: the cache duration of each query that declares none,
   * such as `5m`. Without either, the repo's defaults, if any.
   *
   * ```ts
   * Anfra.createApp({ title: 'Sales', query: { default: { cache: { duration: '5m' } } } });
   * ```
   */
  query?: { default?: { input?: QueryInputDefaults, cache?: QueryCacheSettings } };
}

/* ----------------------------------------------------------------
Results
---------------------------------------------------------------- */

/**
 * Describes one result column. Classified server-side, since the SDK never parses the AQL that
 * produced it: an adhoc field first, else a real dataset field — the same order a filter's target
 * resolves in. This is what lets a control mapping or cross-filter know which columns it can
 * target. See docs/adr/0001.
 */
export interface ColumnMeta {
  /** This column's key in each result row — see `Row`. Can differ from `fieldName`; see there. */
  name: string;
  /**
   * This column's own field name — always the real one, regardless of what `name` resolved to.
   * Paired with `modelId`, this is what a control mapping or cross-filter actually targets.
   * Diverges from `name` exactly when the compiled query declared its own alias for an existing
   * field or a transformed dimension (`orders: count_i`, or
   * `time: date_trunc(beer_orders.order_time, "month")`).
   */
  fieldName: string;
  /** The model this column's field is attached to, absent for a metric-shaped reference. */
  modelId?: string;
  label: string;
  /** True when this column is a query-local AQL expression, not a field the dataset defines. */
  adhoc: boolean;
  isMeasure: boolean;
  aggregation?: string;
  /** The models a measure aggregates. Absent for a dimension. */
  models?: string[];
  /** A measure's AQL, as the query wrote it. Absent for a dimension. */
  expression?: string;
  /**
   * The function of its field a dimension shows, such as `{ kind: 'date_trunc', grain: 'month' }`.
   * Absent when it shows the field itself. Treat a `kind` you don't know as not the field itself.
   */
  transform?: Schemas['ColumnTransform'];
  /**
   * What the column's values mean: decide by it, never by `typeof`. A `number` column's values are
   * strings with every digit (`"9007199254740993"`, `"12345.67"`, `"NaN"`). `unknown` when the
   * query's type has no meaning in AML yet. See docs/designs/result-values.md.
   */
  semantic_type: SemanticType;
  /** The Arrow type the values were read as: whether a JS number would keep every digit, say. */
  arrow_type: ArrowType;
  /** The database's own name of the type: for debugging, never to decide on. */
  db_type: string;
}

/**
 * What a column's values mean, in AML's types, plus `bit`: a true or false stored as a bit, written
 * as `true` and `false` or as `"1"` and `"0"` by how the database produced it. `unknown` for a type
 * AML gives no meaning yet.
 */
export type SemanticType = 'text' | 'number' | 'date' | 'datetime' | 'truefalse' | 'json' | 'bit' | 'unknown';

/**
 * An Arrow type: Arrow's `Type` of format/Schema.fbs as JSON. `type` is its name (`int`,
 * `floating_point`, `decimal`, `utf8`, `timestamp`, …), its other keys that type's fields in
 * snake_case (`bit_width`, `scale`, `unit`, …), and `label` how arrow-go spells it, for people.
 */
export interface ArrowType {
  type: string;
  label: string;
  [field: string]: unknown;
}

export type Row = Record<string, unknown>;

/**
 * Where a result came from.
 *
 * `executedAql` and `executedSql` are present only for readers permitted to see generated SQL —
 * absent means not permitted, rather than "there was none". `executedAt` on a cached result is
 * when the *cached* run happened, which may be hours earlier, so it should be labelled rather
 * than shown as if it just ran — the figures can be stale even though they are this reader's own.
 */
export interface QueryDebug {
  executedAql?: string;
  executedSql?: string;
  /** Whether the rows came from the backend's result cache. The same as `cache.hit`, where the backend says. */
  fromCache: boolean;
  executedAt?: Date;
  /** What the backend's result cache did for this result. Absent when the query didn't use one. */
  cache?: QueryCacheResult;
  /** How the run's time went, where the server reports it. */
  timings?: QueryTimings;
}

/**
 * What the backend's result cache did for a result: whether its rows came from the cache, and when
 * they were read from the warehouse.
 */
export interface QueryCacheResult {
  /** Whether the rows came from the cache. `false`: they came from the warehouse. */
  hit: boolean;
  /** When the rows were read from the warehouse, on a hit or a miss. Absent when the result wasn't cached. */
  cachedAt?: Date;
  /** When the cached result stops being used. Absent when the result wasn't cached. */
  expiresAt?: Date;
  /** The query's key in the cache. Absent when the backend couldn't make one. */
  key?: string;
  /** Why the query ran without the cache, though it asked for it. */
  warning?: { code: string, message: string };
}

/**
 * When each step of a query's run started, in order, in milliseconds since the run started; and
 * when it ended. A step ends where the next step at its level or above starts — a child step,
 * `executing_query.poll_query`, is within its parent — or at `endMs`. A step run again after a
 * retry is listed again. Steps: `compiling_query`; canal-query's `connecting_to_dw`,
 * `executing_query`, `fetching_query_result` and their children; `retrying_query`.
 */
export interface QueryTimings {
  steps: { step: string, startMs: number }[];
  endMs: number;
}

export interface QueryResult {
  columns: ColumnMeta[];
  rows: Row[];
  meta: {
    /** Present only for a query that declares a `pageSize`. */
    page?: number;
    /** Present only for a query that declares a `pageSize`. */
    pageSize?: number;
    numRows: number;
    /**
     * For a query that declares a `pageSize`: whether rows may follow this page, as its backend
     * knows it. Absent when the backend does not say; `query.hasMore` then takes a full page to
     * mean more may follow.
     */
    hasMore?: boolean;
    /** For a paged pivot query: how big its grid is, across every page. */
    pivot?: QueryPivot;
  };
  debug?: QueryDebug;
}

/**
 * How big a paged pivot's grid is, across every page: its rows (`__pivot_row__` 1 and up), the
 * grand total not counted, and its columns, the total column not counted. Divide `rows` by the
 * page size to number its pages.
 */
export interface QueryPivot {
  rows: number;
  columns: number;
}

/* ----------------------------------------------------------------
Annotations
---------------------------------------------------------------- */

/** How much an annotation matters: the theme's colour for it, and the badge's dot. */
export type AnnotationSeverity = 'info' | 'warning' | 'critical';

/** The kinds the SDK defines; a plugin can't add one. */
export type AnnotationKind = 'mark' | 'focus' | 'line' | 'band' | 'series';

/**
 * Rows of the query's result, each named by its dimension values (`{ month: '2026-03-01' }`), as
 * `query.selectedRows` matches them; `measure`, the measure column meant when a chart draws several.
 */
export interface RowsAnchor {
  rows: readonly Row[];
  measure?: string;
}

/** A value on one column, a dimension's or a measure's, whether or not a row has it. */
export interface ValueAnchor {
  column: string;
  value: string;
}

/** A range on one column, from one value to another. */
export interface RangeAnchor {
  column: string;
  from: string;
  to: string;
}

/**
 * One point of a series, at dimension values the result may lack (a future month): a `value`, or
 * both bounds (`lower`, `upper`), or both.
 */
export interface SeriesPoint {
  at: Row;
  value?: string;
  lower?: string;
  upper?: string;
}

/** New points through one measure, shaped like the query's rows. */
export interface SeriesAnchor {
  measure: string;
  points: readonly SeriesPoint[];
}

interface AnnotationText {
  /** The plugin's own name for it, unique in its set: its `key` is made from it. */
  id?: string;
  /** Short, for a chart's label. */
  label?: string;
  /** Longer, for a tooltip or a list. */
  detail?: string;
  severity?: AnnotationSeverity;
}

/**
 * Something a plugin says about a query's data, as its frame half sets it with `kernel.annotate`:
 * a kind, an anchor in the query's own column aliases, and optionally a label, a detail and a
 * severity. Values are strings, as rows carry them. See docs/designs/sdk-plugins.md.
 */
export type AnnotationInput = AnnotationText & (
  | { kind: 'mark' | 'focus', anchor: RowsAnchor }
  | { kind: 'line', anchor: ValueAnchor }
  | { kind: 'band', anchor: RangeAnchor }
  | { kind: 'series', anchor: SeriesAnchor }
);

/** A rows anchor as `query.annotations` has it: with `index`, the rows' positions in `query.result.rows`. */
export interface ResolvedRowsAnchor extends RowsAnchor {
  index: number[];
}

interface AnnotationMeta {
  /** The plugin that set it. */
  plugin: string;
  /** Stable across reads: the plugin and its `id`, or its position in the plugin's set. */
  key: string;
}

/**
 * An annotation as the definition reads it, from `query.annotations`: what a plugin set, with its
 * plugin, its key, and a rows anchor's positions in the current result.
 */
export type Annotation = AnnotationText & AnnotationMeta & (
  | { kind: 'mark' | 'focus', anchor: ResolvedRowsAnchor }
  | { kind: 'line', anchor: ValueAnchor }
  | { kind: 'band', anchor: RangeAnchor }
  | { kind: 'series', anchor: SeriesAnchor }
);

export type QueryState = 'idle' | 'executing' | 'success' | 'error';

export interface ExecuteSummary {
  succeeded: string[];
  failed: string[];
}

export interface ExecuteOptions {
  /** Re-run every query, not only dirty ones. */
  force?: boolean;
  /** Ask the server to skip its result cache. */
  bustCache?: boolean;
}

export type Unsubscribe = () => void;
export type Listener = () => void;

/* ----------------------------------------------------------------
Selection
---------------------------------------------------------------- */

/**
 * One condition derived from a selection.
 *
 * A selection's values are never absent — a condition with nothing to match is not emitted at all —
 * and it never carries a modifier: the three operators a selection produces — `is`, `is_null` and
 * `matches` — take none.
 */
export interface SelectionCondition {
  field: string;
  operator: Operator;
  values: ConditionValue[];
}

/**
 * The rows a reader picked, said exactly: a row matches when it matches any one group, and a group
 * when it matches each of its conditions, one group per row picked. Derived when conditions field
 * by field would admit combinations the reader didn't pick: `(APAC, Jan)` and `(EMEA, Feb)` as
 * `region IN (APAC, EMEA) AND month IN (Jan, Feb)` also admit `(APAC, Feb)`.
 */
export interface SelectionOrCondition {
  or: readonly { filters: readonly SelectionCondition[] }[];
}

/**
 * What the reader has picked out of one query's results, and the conditions it puts on that
 * query's cross-filter targets.
 *
 * App-scoped and singular: a selection belongs to no single query, and picking rows in a second
 * query replaces it. Held on the app for that reason alone — every control still owns its own
 * condition.
 */
export interface Selection {
  /** Name of the query the rows came from. */
  source: string;
  /** The rows as the author passed them, verbatim. */
  rows: readonly Row[];
  /**
   * The dimension aliases the conditions were derived from — every declared one, or those
   * `select` narrowed to. What makes a re-run of the source comparable against `rows`.
   */
  fields: readonly string[];
  /**
   * What the selection puts on each cross-filter target, ANDed: a condition per field, or, when
   * those would admit combinations the reader didn't pick, one `or` of the rows picked.
   */
  conditions: readonly (SelectionCondition | SelectionOrCondition)[];
  /**
   * True when the conditions admit rows the reader did not pick.
   *
   * Mostly because a column was dropped: a column the query computes itself (an adhoc column)
   * exists only in its result, so no condition can name it in a target, which then shows every
   * value of it. Reported rather than hidden, because otherwise it reads as a data bug. Rarely,
   * because a picked value can't be sent as a condition's value, so the conditions fall back to one
   * per field, which admit combinations the reader didn't pick.
   */
  lossy: boolean;
}

/* ----------------------------------------------------------------
Serialised form
---------------------------------------------------------------- */

export type EntityKind = 'query' | 'filter' | 'dateDrill';

export interface EntityRef {
  kind: EntityKind;
  name: string;
}

/**
 * One directed edge in the app's entity graph, tagged by kind.
 *
 * A single list rather than one per kind, mirroring Dashboard as Code's `definition.interactions`,
 * which carries all five of its interaction kinds discriminated by `type`. The tag is what makes
 * that workable: a consumer branches explicitly instead of inferring the kind from which optional
 * fields happen to be present. See docs/adr/0005.
 */
/** A control conditioning one field of one query. */
export interface ControlMappingJson {
  kind: 'control';
  id: string;
  from: EntityRef;
  to: EntityRef;
  field: string;
  aggregation?: FilterAggregation;
}

/**
 * A query that may cross-filter another. Deliberately carries no field: which fields a selection
 * conditions is decided when the reader clicks, not when the edge is declared — the same asymmetry
 * that makes `CrossFilterInteraction` the one Dashboard as Code interaction without a `field_path`.
 */
export interface CrossFilterJson {
  kind: 'crossFilter';
  id: string;
  from: EntityRef;
  to: EntityRef;
}

export type MappingJson = ControlMappingJson | CrossFilterJson;

export interface AppJson {
  /** Absent for the app without a name. */
  name?: string;
  title?: string;
  timezone?: string;
  weekStartDay?: WeekStartDay;
  /** As `createApp` took it. Absent when the app declares no `query.default`. */
  query?: AppDeclaration['query'];
  queries: Record<string, QueryDeclaration>;
  filters: Record<string, FilterDeclaration>;
  dateDrills: Record<string, DateDrillDeclaration>;
  mappings: MappingJson[];
  /** Absent when the app declares none, or only their defaults. */
  guardrails?: AppGuardrails;
}

/**
 * What an app declaration lets a page do beyond what it declares. A guardrail, not access control:
 * the server still decides what the reader may query.
 */
export interface AppGuardrails {
  /**
   * Whether the host's plugins may run queries the app doesn't declare, such as the rows behind a
   * chart's point. False when it's left out.
   */
  allowPluginExploratoryQueries?: boolean;
}

/* ----------------------------------------------------------------
Inspection
---------------------------------------------------------------- */

/**
 * An app's declaration and runtime state as plain data, for a host to render outside the sandbox.
 *
 * Built by reading the live objects rather than serialising them. Everything worth showing sits
 * behind a getter, and getters do not survive a structured clone; the objects holding them carry
 * an `AbortController`, a backend and a bag of closures, which do not survive one either. So this
 * is written out field by field, and stays plain all the way down. See docs/adr/0007.
 */
export interface InspectedError {
  name: string;
  /** What happened, and who must act: the error's `code` and `scope`. */
  code: string;
  scope: string;
  message: string;
  requestId?: string;
  /** The query or control the error is about. Lost if the error itself is cloned. */
  entity?: string;
  status?: number;
  stack?: string;
}

/** The two kinds of entity a marked element can be drawn by. */
export type LocateKind = 'query' | 'control';

/* ----------------------------------------------------------------
Structure: the semantic parts a definition marks on its own elements
---------------------------------------------------------------- */

export type StructureKind = 'container' | 'block' | LocateKind;

/**
 * One node of the structure. A container or block has an `id`; a query or control node has the
 * entity's `name`, and the name of its `app`, empty for the app without one. `key` is the node's index path in the tree (`0.2.1`), what a
 * host uses to point at it; it is stable while the tree is unchanged.
 */
export interface StructureNode {
  key: string;
  kind: StructureKind;
  id?: string;
  label?: string;
  app?: string;
  name?: string;
  /** What is wrong with this node's markup, in words. Reported, never thrown. */
  problems: string[];
  children: StructureNode[];
}

/** Where one entity is drawn: how many marked elements, and which blocks they are in. */
export interface EntityUsage {
  markers: number;
  blocks: string[];
}

export interface InspectedStructure {
  nodes: StructureNode[];
  /** Keyed `query:<app>/<name>` or `control:<app>/<name>`; only entities that exist. */
  usage: Record<string, EntityUsage>;
}

/** What a host asks a frame to locate: a node of the structure, or an entity wherever it is drawn. */
export type LocateTarget =
  | { node: string }
  | { app: string, kind: LocateKind, name: string };

export interface InspectedQuery {
  /** Which query of its name, as its calls are stamped; absent from an older frame. */
  id?: number;
  state: QueryState;
  /** True when re-running would produce something new. */
  isDirty: boolean;
  page: number;
  hasMore: boolean;
  /** Column metadata only. Rows are deliberately absent — see docs/adr/0007. */
  columns: ColumnMeta[];
  rowCount: number;
  selectedRowCount: number;
  /** Everything that decides whether this query re-runs, which is the question a stale panel asks. */
  signature: string;
  error?: InspectedError;
  debug?: QueryDebug;
}

export interface InspectedControl {
  kind: EntityKind;
  /** What the reader has set. */
  condition: Condition;
  /** What the query last ran with, absent before the first execution. */
  appliedCondition?: Condition;
  isDirty: boolean;
  /** A filter's suggested options: its declared ones, or the last ones it loaded. */
  suggestedOptions?: SuggestedOption[];
}

export interface InspectedSelection {
  source: string;
  fields: readonly string[];
  rowCount: number;
  conditions: readonly (SelectionCondition | SelectionOrCondition)[];
  /** Surfaced here because it otherwise only ever reaches a `console.warn`. */
  lossy: boolean;
}

export interface InspectedApp {
  /** Empty for the app without a name. */
  name: string;
  title?: string;
  timezone?: string;
  weekStartDay?: WeekStartDay;
  /** The app's `query.default.input`, which its queries use over its own timezone and week start day. */
  queryInput?: QueryInputDefaults;
  hasChanges: boolean;
  declaration: AppJson;
  queries: Record<string, InspectedQuery>;
  controls: Record<string, InspectedControl>;
  selection?: InspectedSelection;
  appliedSelection?: InspectedSelection;
}

/* ----------------------------------------------------------------
Backend
---------------------------------------------------------------- */

/** One control-mapping or cross-filter condition on a query, as structured data. */
export interface BackendFilter {
  /** `model.field` for a dataset field, or a bare name for a dataset metric. */
  field: string;
  operator: Operator;
  values: ConditionValue[];
  /** Date unit for relative operators (`last`, `next`). */
  modifier?: string;
  /** Present on an aggregated mapping: the condition applies to this aggregate of `field`. */
  aggregation?: FilterAggregation;
}

/** A filter a row matches when it matches any group, and a group when it matches each of its filters. */
export interface BackendOrFilter {
  or: { filters: BackendFilter[] }[];
}

/** An AQL condition applied on top of the query. The SDK sends none: a plugin may. */
export type BackendCondition = Schemas['QueryCondition'];

/** A reader's sort, naming a result column. Replaces the query's own `sorts` when present. */
export type BackendSort = Schemas['QuerySort'];

/** Redraw every dimension built directly on `field` at `grain`, keeping its alias. Not a filter. */
export interface BackendDateDrill {
  field: string;
  grain: DateGrain;
}

/**
 * A query's input: everything a run chooses about the query other than its AQL, in one object, as
 * the core API takes it (`input`). A query's next page and its export send the input its run came
 * back with, so they continue the result on screen.
 */
export interface QueryInput {
  /** What reaches the query: mapped controls and the selection, ANDed on top of its AQL. */
  filters: (BackendFilter | BackendOrFilter)[];
  conditions: BackendCondition[];
  /** The reader's sort, replacing the AQL's own. */
  sorts: BackendSort[];
  dateDrills: BackendDateDrill[];
  /** One page of rows. Absent for an unpaged query: the backend returns every row. */
  pagination?: QueryPagination;
  /** Absent when the app declares none, leaving the backend's default. */
  timezone?: string;
  /** Absent when the app declares none, leaving the backend's default. */
  weekStartDay?: WeekStartDay;
  /** Absent for a fresh run, which runs as of now. */
  seeds?: QuerySeeds;
}

/** One page of a query's rows. */
export interface QueryPagination {
  /** 1-based. */
  page: number;
  pageSize: number;
}

/**
 * A query's seeds: values a backend generates for each run when they're unset, so a run sent
 * again with them compiles the same way: a page fetched after midnight continues the same last 7
 * days.
 */
export interface QuerySeeds {
  /** The time the query runs as of: relative dates, such as last 7 days, are counted from it. */
  referenceTime?: string;
}

export interface BackendQueryRequest {
  /** The dataset's `name`, as in `DatasetDescriptor.name`. */
  dataset: string;
  /** The query's AQL, verbatim. */
  aql: string;
  input: QueryInput;
  /** Present on `refresh()`: skip any result cache. */
  bustCache?: boolean;
  /** The query's cache duration, its own or its app's default. Absent: the backend's default. */
  cacheDuration?: string;
  /**
   * Present on a run's later page: the time its first page's rows were read (its
   * `debug.cache.cachedAt`), as an ISO 8601 time. A result cached before it isn't used, so no page
   * is older than the first.
   */
  minCachedAt?: string;
}

/**
 * What a query runs with now, apart from its page and seeds: its dataset, its AQL, its input
 * (what reaches it: mapped controls, the selection, the reader's sort, date drills; and the
 * timezone), and its cache duration. A run and an export are both built on it.
 */
export type QueryRequest = Pick<BackendQueryRequest, 'dataset' | 'aql' | 'input' | 'cacheDuration'>;

/** One page of a query's rows. `values` is positional: each row lines up with `columns`. */
export interface BackendQueryResult {
  columns: ColumnMeta[];
  values: unknown[][];
  meta?: {
    page?: number;
    pageSize?: number;
    numRows?: number;
    /** For a paged query: whether rows may follow this page. Omit it when not known. */
    hasMore?: boolean;
    /** For a paged pivot query: how big its grid is. Omit it for any other query. */
    pivot?: QueryPivot;
  };
  debug?: QueryDebug;
  /** The input as the query ran, its seeds filled in: for its next page and its export. Omit it when not known. */
  input?: QueryInput;
}

/** A file format an export can be written in. CSV is the only one yet; a server may add more. */
export type ExportFormat = 'csv' | (string & {});

/** A format's options. Each applies to the formats it names; the server refuses one given to another. */
export type ExportFormatOptions = Schemas['ExportFormatOptions'];

/** What `query.export()` takes. Every field is optional. */
export interface ExportOptions {
  /**
   * The file's name, with the format's extension added when it has none. Defaults to the app's
   * title and the query's name (`Sales - revenueByMonth.csv`), or the query's name alone.
   */
  filename?: string;
  /** `csv` unless given. */
  format?: ExportFormat;
  /** For CSV, `bom` defaults to `true`: a person opens what a Data App exports. */
  formatOptions?: ExportFormatOptions;
  /** Cancels the export. `query.abort()` does not: an export is not the query's run. */
  signal?: AbortSignal;
}

/**
 * A query's whole result as a file: what the Backend made, and the host has already started
 * saving for the reader. `url` works with a plain `GET` until `expiresAt`.
 */
export interface ExportResult {
  url: string;
  filename: string;
  format: ExportFormat;
  /** The rows the file holds. */
  rowCount: number;
  expiresAt: Date;
  /** What the backend's result cache did for the export's query. Absent when it didn't use one. */
  cache?: QueryCacheResult;
}

/**
 * The size of a series' buckets: the grain the query groups its dates by, or for a query that groups
 * by the date field as it is, the step between them.
 */
export type AnomalyGrain = 'day' | 'week' | 'month' | 'quarter' | 'year';

/** One bucket anomaly detection found unusual in one measure, as `query.anomalies.summary` lists it. */
export interface UnusualBucket {
  /** The measure unusual in the bucket: its column in the result. */
  measure: string;
  /** The bucket's period, as the query's rows carry it. */
  at: string;
  /** The measure's value in the bucket, as the rows carry it. */
  value: string;
  /** Whether the value is above or below the bucket's expected range. */
  direction: 'above' | 'below';
  /** How many usual swings the value is from its expected value. */
  swings: number;
  /** A swing back right after an unusual bucket the other way: the series returning, not a new event. */
  rebound: boolean;
}

/** What `query.anomalies` found on the query's current result: what an app's own controls show. */
export interface AnomalySummary {
  /** The measures checked: their columns in the result, each judged as a series of its own. */
  measures: string[];
  /** The buckets' size, when the dates say it. */
  grain?: AnomalyGrain;
  /**
   * What was found, in a few words, for a button: "6 unusual weeks", "Nothing unusual", "Not enough
   * history". A bucket unusual in several measures counts once.
   */
  label: string;
  /** Why no bucket of any measure could be judged: too little history, or series that never moved. */
  unjudged?: 'history' | 'flat';
  /** The unusual buckets, earliest first, and in the order of `measures` within a bucket: a bucket unusual in two measures is listed for each. */
  unusual: UnusualBucket[];
  /** The unusual buckets by kind, over every measure: a rebound counts as a rebound only, not as above or below. */
  counts: { above: number, below: number, rebounds: number };
}

/** Where a query's anomaly detection is: off, checking a result, done, or failed. */
export type AnomalyStatus = 'off' | 'checking' | 'ready' | 'failed';

/** `query.anomalies`, from the `anomalies` plugin: unusual values in a query that is one series over time. */
export interface QueryAnomalies {
  /**
   * Whether the query's current result is one series over time (one date dimension, number measures),
   * which can be checked. The check is a query the app doesn't declare, so it's false when the
   * reader can't query the dataset, and in an app from `Anfra.loadApp()` whose declaration doesn't
   * set `guardrails.allowPluginExploratoryQueries`. It's false too for a query the check can't carry
   * over: one with `relationships`, a pivot or steps after its `explore { }`, or with no
   * `explore { }`. It's also false when the date is worked out in the query, or grouped by a grain
   * that isn't an `AnomalyGrain`, such as hour. `detect()` rejects with the reason.
   */
  readonly available: boolean;
  /** The measures that can be checked: their columns in the result. */
  readonly measures: readonly string[];
  /**
   * `off` until `detect()`. `checking` while the check's query runs, for the first result or a new
   * one (a filter, a refresh), `ready` once it answers, and `failed` when it can't.
   */
  readonly status: AnomalyStatus;
  /** What the last check found. Kept while a new result is checked, so the app's count doesn't flicker. */
  readonly summary: AnomalySummary | undefined;
  /** Why the last check failed, when `status` is `failed`. */
  readonly error: DataAppError | undefined;
  /**
   * Turn detection on for the query's measures (all of them, up to 5, unless named), and check the
   * current result with the detect-anomaly skill's query, one query for every measure: each measure
   * over the whole series, from its first bucket, with the chart's filters but not its date range.
   * Each measure is judged on its own. Resolves with what it found in the chart's dates; rejects when the
   * check fails. It stays on, so each new result is checked again, until `clear()`. The unusual
   * buckets and the expected range become annotations the chart draws.
   */
  detect: (options?: { measures?: readonly string[] }) => Promise<AnomalySummary>;
  /** Turn detection off: its annotations go, and the Anomalies panel showing them closes. */
  clear: () => void;
  /**
   * Open the Anomalies panel on this query: a popover listing what the last check found, which the
   * SDK draws over the page beside the query's block (or its marked element), following it as the
   * page scrolls until the reader drags it by its grip. It shows one measure: `measure`, or the one
   * the app or the reader last chose, or else the first with an unusual bucket. On a chart of
   * several, offer each from the app's controls. With `at`, an unusual bucket's period as the rows carry it (a click on
   * its mark), it opens at that bucket's details, in `measure`, or the first measure unusual in it. Call it from the reader's click. Resolves false before a check
   * has finished, or for a measure that wasn't checked.
   */
  showDetails: (options?: { at?: string, measure?: string }) => Promise<boolean>;
  /**
   * The unusual bucket the reader has open in the Anomalies panel, or points at in its list, one of
   * `summary.unusual`: its measure, and its period as the rows carry it. Undefined while none is.
   * Draw it highlighted on the chart (its column shaded, its mark on the measure's series larger), so
   * the reader sees which bucket the panel explains.
   */
  readonly selected: UnusualBucket | undefined;
  /** Hear each change of `status`, `summary`, `error` or `selected`, to draw the app's controls and the highlight again. Returns the function that stops it. */
  subscribe: (listener: () => void) => Unsubscribe;
}

/**
 * An export: the same query a run sends, built by the same code so the two cannot drift, but with
 * no page (an export is every row) and no cache to bust; plus the file's format and name.
 * `minCachedAt` keeps it no older than the result on screen, as a later page's does.
 */
export interface BackendExportRequest {
  /** The dataset's `name`, as in `DatasetDescriptor.name`. */
  dataset: string;
  /** The query's AQL, verbatim. */
  aql: string;
  /** With `pagination`, the file holds that page; without, every row. */
  input: QueryInput;
  /** As a run's. */
  cacheDuration?: string;
  /** As a later page's: a result cached before the run's first page isn't used. */
  minCachedAt?: string;
  format?: ExportFormat;
  formatOptions?: ExportFormatOptions;
  filename?: string;
}

export interface FieldSuggestionsRequest {
  /** The dataset's `name`. */
  dataset: string;
  model: string;
  field: string;
  /** What the reader has typed so far; empty for the first page of options. */
  q: string;
  /**
   * The filter control the suggestions are for: its app's name, and its name. The frame's word, as a stamp is: for showing and logging the call under its filter, never
   * for deciding what it may do.
   */
  filter?: { app: string, name: string };
}

/** What `Anfra.lineage()` takes besides its targets. Every option is optional. */
export interface LineageOptions {
  /** At most this many upstream entities per field. All of them unless given. */
  limit?: number;
  /** Skip this many upstream entities first, to page with `limit`. */
  offset?: number;
  /** Cancels the call. */
  signal?: AbortSignal;
}

/** What to trace: a field, by its parent and its name in it, or a whole parent, without a child. */
export type LineageTarget = Schemas['LineageTarget'];

/** A lineage call: the fields or parents to trace, and the page of what each is built from. */
export type BackendLineageRequest = Omit<Schemas['LineageInput'], 'targets'> & { targets: LineageTarget[] };

/** Each target's lineage, in the order asked. */
export type LineageResult = Schemas['LineageResult'];

/** One target's lineage, or why it could not be traced: exactly one of `diagram` and `error`. */
export type FieldLineage = Schemas['FieldLineage'];

/**
 * A field's lineage, laid out to be drawn, in the API's own names: cards (the entities drawn at the
 * top level, their children nested in `sections`) in layers, upstream first, linked by what uses
 * what. `schema` says which entity types it has and how they connect.
 */
export type LineageDiagram = Schemas['Diagram'];

/** An entity of a lineage diagram. */
export type LineageNode = Schemas['DiagramNode'];

/** A node drawn at the top level, in its layer. */
export type LineageCard = Schemas['DiagramCard'];

/**
 * The query a call is for, as the frame stamps it: a query's run or page (`core.submitQuery`), or its
 * export (`export.query`). The app's name and the query's name. The frame's
 * word: for showing a call under its query, never for deciding what the call may do.
 */
export interface QueryStamp {
  app: string;
  query: string;
  /**
   * Which query of that name: a query removed and created again under its name has a new id. Absent
   * from an older frame's stamp, which is then the name's alone.
   */
  id?: number;
  /**
   * A short name for a variant of the query a plugin sends, such as `underlying` for the rows behind
   * a point: shown under the query, never taken for the query's own result or run.
   */
  variant?: string;
}

/**
 * The stamp a plugin's frame half passes to `kernel.call`: the query's `id` is left out, and the
 * kernel adds the current one of the query by that name when it sends the call.
 */
export type CallStamp = Omit<QueryStamp, 'id'>;

/**
 * What the SDK sends queries to, supplied by the provisioner. Each call either resolves or
 * rejects; how the backend gets there (synchronously, as polled jobs, over a bridge) is its own
 * business. A call whose `signal` aborts may reject with an `AbortError`, and its result is
 * ignored either way. Reject with a `DataAppError` in the API's shape (`code`, `scope`, `message`,
 * using the generic codes where they apply; `fromHttpStatus` maps an HTTP status) to choose the
 * error an author sees; anything else surfaces as `call_failed`.
 */
export interface Backend {
  /**
   * `stamp`: the query the request is for, when a Data App's query sends it. `exploratory`: a
   * plugin's query, opened from that one, which the app doesn't declare. Tell the server so
   * (`parent_call_origin`), or it refuses the query in an app that declares its queries.
   */
  submitQuery (request: BackendQueryRequest, signal: AbortSignal, stamp?: QueryStamp, exploratory?: boolean): Promise<BackendQueryResult>;
  fieldSuggestions (request: FieldSuggestionsRequest, signal: AbortSignal): Promise<ConditionValue[]>;
  /**
   * Export a query's whole result as a file, and answer its link once the file is ready. Optional:
   * the `export` plugin needs it. `stamp` and `exploratory` are `submitQuery`'s.
   */
  exportQuery? (request: BackendExportRequest, signal: AbortSignal, stamp?: QueryStamp, exploratory?: boolean): Promise<ExportResult>;
  /**
   * Trace fields through the catalog: what each is built from. Optional: the `lineage` plugin
   * needs it.
   */
  lineage? (request: BackendLineageRequest, signal: AbortSignal): Promise<LineageResult>;
}
