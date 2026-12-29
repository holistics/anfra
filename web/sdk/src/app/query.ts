import { Observable } from './observable';
import { ValidationError, type DataAppError } from '../common/errors';
import { tagCall } from '../common/runtimeErrors';
import { assertCacheDuration, gave, type DatasetIndex, type Giving } from './validation';
import type { AppContext } from './internal';
import type { PluginMembers } from './pluginTypes';
import type { Run } from './execution/submitQuery';
import { resolveAnnotations } from './annotations';
import type {
  Annotation,
  AnnotationInput,
  ColumnMeta,
  ExecuteOptions,
  ExecuteSummary,
  QueryCacheSettings,
  QueryDeclaration,
  QueryResult,
  QuerySort,
  QueryState,
  ReaderChange,
  Row,
} from '../common/types';

/** How a run ended for `execute()`'s summary: undefined when it was aborted or taken over. */
export type RunOutcome = 'succeeded' | 'failed' | undefined;

/** @internal A run from the first page, as the app started it. */
export interface StartedRun {
  controller: AbortController;
  signature: string;
  outcome: Promise<RunOutcome>;
}

/**
 * What `query.update` may change. `pageSize: undefined` drops the paging, and `cache: undefined`
 * goes back to the app's default cache duration.
 */
export interface QueryUpdate {
  dataset?: string;
  aql?: string;
  pageSize?: number;
  cache?: QueryCacheSettings;
  /**
   * For a plugin that lets readers change the query: what the new AQL changes over the definition's.
   * Left out, a new AQL or dataset is the definition's own, and anything else keeps the reader's.
   */
  readerChange?: ReaderChange;
  /** The sort to keep; left out, a new AQL or dataset clears the sort, and anything else keeps it. */
  sort?: readonly QuerySort[];
}

function assertPageSize (name: string, pageSize: number, how: Giving): void {
  if (Number.isInteger(pageSize) && pageSize >= 1) return;
  throw new ValidationError(`${gave(`Query '${name}'`, 'pageSize', pageSize, how)}, but it must be a whole number of at least 1.`, name);
}

/**
 * What `createQuery` and `update` check of a declaration. `how` is how its settings were given:
 * declared by `createQuery`, or set by `update`.
 */
export function assertDeclaration (name: string, declaration: QueryDeclaration, how: Giving = 'declares'): void {
  if (!declaration.aql?.trim()) {
    throw new ValidationError(`Query '${name}' ${how} no AQL.`, name);
  }
  if (declaration.pageSize !== undefined) assertPageSize(name, declaration.pageSize, how);
  assertCacheDuration(declaration.cache?.duration, `Query '${name}'`, 'cache.duration', name, how);
}

/** What a column is called after a reader's change, by the name the definition wrote. */
const renamedTo = (renamed: ReaderChange['renamed'], name: string): string => (Object.hasOwn(renamed, name) ? renamed[name] : name);

const NOT_RENAMED: ReaderChange['renamed'] = {};

export class Query extends Observable {
  readonly kind = 'query' as const;

  readonly name: string;

  /**
   * @internal Which query of its name: its app numbers them as they are created, so one removed and
   * created again by its name is told apart from the first, in the stamp on its calls.
   */
  readonly id: number;

  private _declaration: QueryDeclaration;

  private _dataset: DatasetIndex;

  private _readerChange?: ReaderChange;

  /** What was renamed in the result on screen, which stays there while a newer change runs. */
  private resultRenamed = NOT_RENAMED;

  /** Set once `remove()` took it out of its app; every method then throws. */
  private removed = false;

  private readonly app: AppContext & Observable;

  private _state: QueryState = 'idle';
  /** Its last run failed: not a `fetchMore`, whose failure leaves the pages already loaded to keep. */
  private runFailed = false;

  private _result?: QueryResult;

  private _error?: DataAppError;

  private _page = 1;
  // The input the result's run came back with: its next page and its export replay it.
  private _run: Run | undefined;

  /**
   * A sort applied to the result, independent of the query's own AQL — the same mechanism a click
   * on a table's column header uses. Kept off the declaration so setting it never re-authors the
   * query. See docs/adr/0001.
   */
  private _sort: readonly QuerySort[] = [];

  /**
   * The result belongs to the declaration before the last `update`: it stays on screen until the
   * rerun, but its pages can't be continued with the new AQL. Cleared when a run's first page lands.
   */
  private resultSuperseded = false;

  /** The input signature of the last successful run; undefined until one has happened. */
  private lastRunSignature?: string;

  /**
   * Rows in the most recent page, not in the accumulated result. `fetchMore` appends, so comparing
   * the total against the page size would report "more" forever once two pages are held.
   */
  private lastPageRows = 0;

  /** @internal Set by the executor so `abort()` can reach the in-flight request. */
  controller?: AbortController;

  /**
   * @internal The signature the run or page in flight was sent with; set and cleared with
   * `controller`, so a run the reader is waiting on is not counted as a change.
   */
  runningSignature?: string;

  /**
   * @internal The last run from its first page the app started, and what it will come to. Still in
   * flight only while its controller is the query's: whatever ends or takes over the run (its own
   * end, a newer run, a page, `update`, `remove`) replaces or clears `controller`.
   */
  startedRun?: StartedRun;

  /** The signature of its last run, when that run failed. */
  private failedSignature?: string;

  /** Each plugin's annotations on the current result, by plugin, in the order they were first set. */
  private annotationSets = new Map<string, readonly AnnotationInput[]>();

  /**
   * The results that are the current one: the last run's, and each that a page extended it into, so
   * annotations computed before a `fetchMore` still land.
   */
  private currentResults = new WeakSet<QueryResult>();

  /** `annotations` as last read, until a set or the result changes. */
  private resolvedAnnotations?: readonly Annotation[];

  constructor (name: string, app: AppContext & Observable, declaration: QueryDeclaration, id: number) {
    // Parented to the app so one `app.subscribe` sees every entity's changes.
    super(app);
    assertDeclaration(name, declaration);
    this.name = name;
    this.id = id;
    this.app = app;
    this._declaration = declaration;
    this._dataset = app.datasetIndex(declaration.dataset, name);
  }

  /** What it was declared with, or last updated to. */
  get declaration (): QueryDeclaration {
    return this._declaration;
  }

  /** @internal What a reader changed of it, over the AQL its definition wrote; undefined when nothing. */
  get readerChange (): ReaderChange | undefined {
    return this._readerChange;
  }

  /**
   * A column of the current result, by the name this query's AQL gives it: draw from its `name` and
   * `label` (`const x = query.column('country'); row[x.name]`), and the chart follows a reader who
   * changes the column, whatever it is called then. Undefined when the result has none, and before
   * the first result.
   */
  column (name: string): ColumnMeta | undefined {
    const current = this.columnNamed(name);
    return this._result?.columns.find((column) => column.name === current);
  }

  /** @internal What a reader's change renamed in the current result, by the name the definition wrote. */
  get renamedColumns (): ReaderChange['renamed'] {
    return this.resultRenamed;
  }

  /** What the current result calls a column the definition named. */
  private columnNamed (name: string): string {
    return renamedTo(this.resultRenamed, name);
  }

  /** The dataset its declaration names, resolved. */
  get dataset (): DatasetIndex {
    return this._dataset;
  }

  /** False once `remove()` took it out of its app. */
  get isRemoved (): boolean {
    return this.removed;
  }

  /**
   * Swaps what this query is: its dataset, its AQL, its page size, its cache, checked as `createQuery` checks
   * them. Its name, its edges and its result stay; the result until the rerun replaces it, but its
   * annotations go at once, and plugins can't annotate that result any more. Runs
   * nothing: the query is dirty, and the next `app.execute()` reruns it, so several edits go out
   * as one run. Back to the first page. A run or page in flight is aborted, and `fetchMore` does
   * nothing until the rerun. A new AQL or dataset clears the sort (unless `sort` is given) and a
   * selection made in this query, whose rows no longer mean the same.
   */
  update (changes: QueryUpdate): void {
    this.assertLive();
    this.app.updateQuery(this, changes);
  }

  /**
   * Changes how many rows a page has, for a "rows per page" picker: a whole number of at least 1.
   * Runs nothing: the next `app.execute()` gets the first page at the new size, with the sort kept.
   */
  setPageSize (pageSize: number): void {
    this.assertLive();
    assertPageSize(this.name, pageSize, 'sets');
    if (pageSize !== this.pageSize) this.app.setPageSize(this, pageSize);
  }

  /**
   * Takes this query out of its app: its control mappings and cross-filters go with it, a run in
   * flight is aborted, a selection made in it is cleared, and its name is free again. The queries
   * it cross-filtered rerun without it at the next `app.execute()`. Every method of it throws from
   * then on.
   */
  remove (): void {
    this.assertLive();
    this.app.removeEntity(this);
  }

  /** @internal Throws once the query was removed. */
  assertLive (): void {
    if (this.removed) {
      throw new ValidationError(`Query '${this.name}' was removed from its app; it can't be used any more.`, this.name);
    }
  }

  /** @internal The app's half of `update`, checked by then: swap the declaration. */
  replaceDeclaration (declaration: QueryDeclaration, dataset: DatasetIndex, sort: readonly QuerySort[], readerChange?: ReaderChange): void {
    // A run or page in flight is for the old declaration: its answer must not land.
    this.controller?.abort();
    this.controller = undefined;
    this.runningSignature = undefined;
    if (this._state === 'executing') this._state = this._result ? 'success' : 'idle';
    this.resultSuperseded = true;
    // What plugins said was about the old declaration's result: it goes now, and a plugin still
    // computing from that result finds it no longer current.
    this.clearAnnotations();
    this.currentResults = new WeakSet();
    this._declaration = declaration;
    this._dataset = dataset;
    this._readerChange = readerChange;
    this._sort = this.renamedSort(sort);
    // The last run's input belongs to the old declaration: replaying it with the new AQL would
    // bring back a sort the edit cleared. Pages and exports build from the applied state instead.
    this._run = undefined;
    this.resetPage();
    this.notify();
  }

  /** @internal The app's half of `remove`: stop what is in flight, and stay quiet from then on. */
  markRemoved (): void {
    this.removed = true;
    this.clearAnnotations();
    this.controller?.abort();
    this.controller = undefined;
    this.runningSignature = undefined;
  }

  /**
   * Bring the elements marked `data-anfra-query` with this query's name into view: scroll to the
   * first and show them all for a moment. False, and nothing done, when no element on the page is
   * marked with it yet; never throws, so an author's own button is safe.
   */
  locate (): boolean {
    this.assertLive();
    return this.app.locate('query', this.name);
  }

  get state (): QueryState {
    return this._state;
  }

  get result (): QueryResult | undefined {
    return this._result;
  }

  get error (): DataAppError | undefined {
    return this._error;
  }

  /** Rows per page, or undefined for a query that isn't paged and gets every row. */
  get pageSize (): number | undefined {
    return this.declaration.pageSize;
  }

  get page (): number {
    return this._page;
  }

  get sort (): readonly QuerySort[] {
    return this._sort;
  }

  /** Replaces the sort applied to this query's result. Pass `[]` to clear it back to the AQL's own. */
  setSort (sort: readonly QuerySort[]): void {
    this.assertLive();
    this._sort = this.renamedSort(sort);
    this.notify();
  }

  /** A sort by the names the query's columns have now, whichever names it was given. */
  private renamedSort (sort: readonly QuerySort[]): QuerySort[] {
    const renamed = this._readerChange?.renamed ?? NOT_RENAMED;
    return sort.map((each) => ({ ...each, field: renamedTo(renamed, each.field) }));
  }

  /**
   * Whether another page may follow: as the backend said of the last page, or, when it did not
   * say, whether that page came back full. False after `update` until the rerun.
   */
  get hasMore (): boolean {
    if (!this._result || this.pageSize === undefined || this.resultSuperseded) return false;
    return this._result.meta.hasMore ?? this.lastPageRows >= this.pageSize;
  }

  /**
   * Everything that changes the rows: the declaration, the conditions reaching this query through
   * mappings, the conditions reaching it from the selection, the sort override, the app's timezone,
   * and the page. Compared against the last successful run to decide whether re-running would
   * produce anything new. `pending` reads the controls and selection as the reader has them,
   * `applied` as the app last applied them; they differ only between a change and `app.execute()`.
   */
  signature (phase: 'pending' | 'applied' = 'pending'): string {
    const conditions = this.app.mappingsTo(this.name)
      .map((mapping) => ({
        field: mapping.field,
        aggregation: mapping.aggregation,
        condition: phase === 'pending' ? mapping.from.condition : mapping.from.appliedCondition,
      }))
      // Field alone is not a stable key: one query may take two conditions on the same field from
      // different controls, and their order must not flip between two otherwise identical runs.
      .sort((a, b) => a.field.localeCompare(b.field) || JSON.stringify(a).localeCompare(JSON.stringify(b)));

    return JSON.stringify({
      declaration: this.declaration,
      conditions,
      selection: this.app.selectionConditionsFor(this.name, phase),
      sort: this._sort,
      inputDefaults: this.app.queryInputDefaults,
      page: this._page,
    });
  }

  /**
   * False before the first run: with nothing applied there is nothing to have changed. Distinct
   * from `shouldRun`, which is true in that case precisely because there is no result yet.
   */
  get isDirty (): boolean {
    return this.lastRunSignature !== undefined && this.signature() !== this.lastRunSignature;
  }

  /**
   * @internal For `app.hasChanges`: whether the next `app.execute()` would run it with inputs no run
   * of it has had. Not when its pending inputs are those of its run in flight, its last successful
   * run or, when it last failed, its failed run: a failure is not a change. Never attempted, only
   * once `executed` (the app has run): before that, nothing has been applied to differ from.
   */
  hasUnappliedChange (executed: boolean): boolean {
    const pending = this.signature();
    if (pending === this.runningSignature) return false;
    if (this.runFailed) return pending !== this.failedSignature;
    if (this.lastRunSignature === undefined) return executed && this.runningSignature === undefined;
    return pending !== this.lastRunSignature;
  }

  /**
   * @internal Also when its last run failed, whatever its inputs: so `execute()` is the retry, of
   * the failed queries only, even after a forced run (`refresh()`) failed with unchanged inputs. Not
   * after a failed `fetchMore`: rerun, it would drop the pages already loaded; `fetchMore` is its retry.
   */
  shouldRun (force = false): boolean {
    return force || this.runFailed || this.lastRunSignature === undefined || this.isDirty;
  }

  /**
   * @internal What its run in flight will come to, when that run was sent with `signature`: an
   * `execute()` asking for the same inputs waits for it rather than sending them again. Not once
   * aborted: `abort()` leaves the controller in place until the run's own end clears it.
   */
  runInFlightWith (signature: string): Promise<RunOutcome> | undefined {
    const run = this.startedRun;
    if (!run || run.controller !== this.controller || run.controller.signal.aborted) return undefined;
    return run.signature === signature ? run.outcome : undefined;
  }

  /**
   * @internal For `query.execute()`: like `shouldRun`, but against what is applied, since applying
   * the reader's pending changes is the app's, for every query at once. Its own sort and the
   * timezone count; a control or selection the reader changed and the app has not applied does not.
   */
  shouldRunAlone (force = false): boolean {
    return force || this.runFailed || this.lastRunSignature === undefined
      || this.signature('applied') !== this.lastRunSignature;
  }

  /**
   * Runs this query alone, with the inputs the app last applied, if that would produce something
   * new; with `force`, whatever its inputs (a paged query starts over at its first page). Applies
   * none of the reader's pending changes: that is `app.execute()`'s, so the query stays dirty and
   * the next `app.execute()` runs it with them. Never rejects, as `app.execute()` doesn't.
   */
  execute (options: ExecuteOptions = {}): Promise<ExecuteSummary> {
    this.assertLive();
    return this.app.executeQuery(this, options);
  }

  /** Stops the in-flight request for this query. The pending `execute()` resolves without it. */
  abort (): void {
    this.assertLive();
    this.controller?.abort();
  }

  /** Fetches the next page and appends it. Rejects rather than swallowing, unlike `execute()`. */
  async fetchMore (): Promise<void> {
    try {
      this.assertLive();
      if (this.pageSize === undefined) {
        throw new ValidationError(`Query '${this.name}' declares no pageSize, so it has no more pages.`, this.name);
      }
      if (!this.hasMore) return;
      this._page += 1;
      await this.app.fetchPage(this);
    } catch (err) {
      // Left unhandled, it is reported as `call.fetch_more`.
      tagCall(err, 'fetch_more');
      throw err;
    }
  }

  /**
   * Opens the host's panel at this query, as a reader asked to inspect it: wire it to your own
   * button, badge or menu. `tab` names the panel's tab by its full id (`inspect.queries`); left out,
   * or one the host doesn't show, the host picks its own (Data, which shows its rows unless it set another).
   * Call it from a reader's click: without one it opens nothing and reports a problem. Resolves
   * true when the panel opened.
   */
  async inspect (options: { tab?: string } = {}): Promise<boolean> {
    this.assertLive();
    return this.app.inspect('query', this.name, options.tab);
  }

  /**
   * Opens the menu on these rows of this query: the items plugins and the host offer for a point
   * of data, such as "View underlying data". Call it from your chart's own right-click handler,
   * with the event and the rows under the pointer, as for `select`; `fields` narrows the dimensions
   * that take part, and `measure` names the measure column the point shows (a chart's series), for
   * items that are about one measure. Whether a menu opens: when one does, the event's default (the
   * browser's menu) is prevented, and when none would (no plugin offers one), nothing happens.
   */
  menu (event: Event, rows: Row | readonly Row[], options: { fields?: readonly string[], measure?: string } = {}): boolean {
    this.assertLive();
    return this.app.menu(this, event, Array.isArray(rows) ? rows : [rows as Row], options.fields?.map((name) => this.columnNamed(name)), options.measure);
  }

  /**
   * Cross-filters this query's targets by the rows the reader picked.
   *
   * Replaces whatever was selected, here or in another query: an app holds one selection at a time.
   * Pass no rows to clear it. The SDK never sees the click, so the author calls this from their own
   * chart's handler, passing the result rows they rendered.
   *
   * `fields` narrows which result columns take part, for a chart that renders fewer than the query
   * returned. A measure or an adhoc column never takes part, whether or not it is named here.
   */
  select (rows: Row | readonly Row[], options: { fields?: readonly string[] } = {}): void {
    this.assertLive();
    this.app.select(this, Array.isArray(rows) ? rows : [rows as Row], options.fields?.map((name) => this.columnNamed(name)));
  }

  /**
   * The rows of this query's current result that the reader has selected, for redrawing its own
   * highlight. Empty unless this query is the selection's source.
   *
   * Matched by value rather than by object identity. A source is never filtered by its own
   * selection, but it does re-run when it stops being some *other* query's target — which is
   * exactly what happens when the reader moves their selection from another panel to this one. Its
   * rows come back as new objects, and identity would drop the highlight at that moment.
   *
   * `app.selection.rows` still holds what the author passed, verbatim.
   */
  get selectedRows (): readonly Row[] {
    const { selection } = this.app;
    if (selection?.source !== this.name) return [];

    const rows = this._result?.rows;
    // Before a result arrives there is nothing to match against, so the author's own rows are it.
    if (!rows) return selection.rows;

    const key = (row: Row): string => JSON.stringify(
      selection.fields.map((alias) => row[alias] ?? null),
    );
    const picked = new Set(selection.rows.map(key));
    return rows.filter((row) => picked.has(key(row)));
  }

  /**
   * What plugins say about this query's current result, every plugin's merged: draw the kinds your
   * chart declares in `data-anfra-annotations`, by `index` for a rows anchor. Each has its plugin
   * and a stable `key`. A change notifies through `subscribe`; they go when the result is replaced.
   */
  get annotations (): readonly Annotation[] {
    this.resolvedAnnotations ??= Object.freeze(resolveAnnotations(this.annotationSets, this._result?.rows ?? []));
    return this.resolvedAnnotations;
  }

  /** @internal Whether `result` is this query's current result, or one a page has since extended. */
  isCurrentResult (result: QueryResult): boolean {
    return this.currentResults.has(result);
  }

  /** @internal `kernel.annotate`'s, checked by then: replace one plugin's set, `[]` clearing it. */
  setAnnotations (plugin: string, annotations: readonly AnnotationInput[]): void {
    if (annotations.length) this.annotationSets.set(plugin, annotations);
    else if (!this.annotationSets.delete(plugin)) return;
    this.resolvedAnnotations = undefined;
    this.notify();
  }

  /** Every plugin's annotations go, with the result they were about. */
  private clearAnnotations (): void {
    this.annotationSets.clear();
    this.resolvedAnnotations = undefined;
  }

  /** @internal */
  markExecuting (): void {
    if (this.removed) return;
    this._state = 'executing';
    this._error = undefined;
    this.notify();
  }

  /** @internal The cache duration it runs with: its own, or its app's default. Absent: the backend's default. */
  get cacheDuration (): string | undefined {
    return this.declaration.cache?.duration ?? this.app.queryCacheDefaultDuration;
  }

  /** @internal The run the result on screen came from, for its next page and its export. */
  get run (): Run | undefined {
    return this._run;
  }

  /** @internal */
  markSuccess (result: QueryResult, signature: string, append: boolean, run?: Run): void {
    if (this.removed) return;
    this._state = 'success';
    if (!append) {
      this._run = run;
      this.resultSuperseded = false;
      this.resultRenamed = this._readerChange?.renamed ?? NOT_RENAMED;
    }
    this._error = undefined;
    if (!append) this.runFailed = false;
    this.lastRunSignature = signature;
    this.lastPageRows = result.rows.length;

    // A new result: what plugins said goes with the old one. A page extends it, and keeps them.
    if (!append) this.clearAnnotations();
    else this.resolvedAnnotations = undefined;

    if (append && this._result) {
      const added = result.meta.pivot ? newGridRows(this._result.rows, result.rows) : result.rows;
      const rows = [...this._result.rows, ...added];
      this._result = { ...result, rows, meta: { ...result.meta, numRows: rows.length } };
    } else {
      this._result = result;
      this.currentResults = new WeakSet();
    }
    this.currentResults.add(this._result);

    this.notify();
  }

  /**
   * @internal `page` when it is a `fetchMore` that failed, not a run; `signature`, a failed run's
   * inputs.
   */
  markError (error: DataAppError, page = false, signature?: string): void {
    if (this.removed) return;
    if (!page) {
      this.runFailed = true;
      this.failedSignature = signature;
    }
    this._state = 'error';
    this._error = error;
    this.notify();
  }

  /** @internal Reverts an optimistic page bump when a `fetchMore` fails. */
  rewindPage (): void {
    if (this._page > 1) this._page -= 1;
  }

  /** @internal */
  resetPage (): void {
    this._page = 1;
    this.lastPageRows = 0;
  }

  toJSON (): QueryDeclaration {
    return this._declaration;
  }
}

/** A pivot's result column that ranks each row in its grid: 0 for a header row. */
const PIVOT_ROW = '__pivot_row__';

/**
 * The rows of a pivot's page that add to those loaded: its grid rows. Every page repeats the
 * header rows, and a rolled-up grand total, which those loaded have already, by rank; a grid row
 * is on one page only.
 */
function newGridRows (loaded: readonly Row[], page: readonly Row[]): Row[] {
  const ranks = new Set(loaded.map((row) => String(row[PIVOT_ROW])));
  return page.filter((row) => !ranks.has(String(row[PIVOT_ROW])));
}

/** What the installed plugins add to every query (`AnfraPlugins`): each member is there only where its plugin is. */
// eslint-disable-next-line @typescript-eslint/no-unsafe-declaration-merging -- plugins' members, on the class they are added to
export interface Query extends PluginMembers<'query'> {}
