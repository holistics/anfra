/**
 * Queries: every app's queries, controls and selection, one line each until opened, and the
 * requests the frame made, under the query each belongs to or under Other requests. The search,
 * filter, open rows and closed sections are the mount's, so they outlive a switch of tab; what is
 * open inside a row (its sections, code tab, "Show all") is the tab's.
 */
import type {
  ColumnMeta, InspectedApp, InspectedControl, InspectedError, InspectedQuery, InspectedSelection, InspectedStructure, LocateKind, QueryCacheResult,
} from '../../../common/types';
import type { TabContext } from '../../../host/contributions';
import type { Panel } from '../../../host/panel';
import { hasEntity } from '../model/entities';
import { columnKind } from '../model/columns';
import { isChanged } from '../model/changes';
import {
  blockNodeKey, dedent, entityAttribute, entityKey, entityNodeKey, formatAgo, formatCondition, formatIn, formatSelectionCondition, formatTime, plural, usageOf,
} from '../model/format';
import {
  controlTargets, crossFilterTargets, declaredFilters, isActive, queryInputs, type QueryFilterSource,
} from '../model/inputs';
import { queryCounts } from '../model/problems';
import { attributeRequests, type RemovedQuery, type RequestEntry } from '../model/requests';
import { queryTrust } from '../model/trust';
import { QUERIES_TAB, type QueriesFilter } from '../model/types';
import { stateOf, type InspectState } from '../state';
import {
  badge, codeBlock, collapsible, columnIcon, control, copyIcon, drawTab, fields, filterIndicator, flash, h, icon, lineageButton, link, note, stateDot, table, trustIndicator,
  type Children, type CodeSource, type IconName,
} from '../view';

type CodeTab = 'declared' | 'aql' | 'sql' | 'signature';

/** Why a query that ran didn't use the cache, when it didn't ask for it. */
const NO_CACHE_DURATION = 'Neither the query nor the repo sets a cache duration (query.default.cache.duration).';
type Section = 'queries' | 'controls' | 'selection' | 'removed' | 'other';
type Attributed = { entry: RequestEntry };

/** How many requests show before "Show all". */
const FIRST = 5;
const FILTERS: readonly QueriesFilter[] = ['all', 'errors', 'dirty'];
/** Where a filter comes from, as an icon: a control, a cross-filter, or the query's own AQL. */
const SOURCE_ICONS: Record<QueryFilterSource['kind'], IconName> = { control: 'control', crossFilter: 'filter', declared: 'code' };

/** The last reveal each mount's Queries honored, so a remount of the tab doesn't flash it again. */
const handled = new WeakMap<Panel, number>();

const matches = (search: string, ...texts: (string | undefined)[]) => !search || texts.some((text) => text?.toLowerCase().includes(search));

function showQuery (view: InspectState['queries'], app: InspectedApp, name: string, query: InspectedQuery): boolean {
  if (view.filter === 'errors' && query.state !== 'error') return false;
  if (view.filter === 'dirty' && !query.isDirty) return false;
  return matches(view.search.trim().toLowerCase(), name, app.declaration.queries[name]?.dataset);
}

function showControl (view: InspectState['queries'], app: InspectedApp, name: string, control: InspectedControl): boolean {
  // Controls have no error state.
  if (view.filter === 'errors') return false;
  if (view.filter === 'dirty' && !control.isDirty) return false;
  const declaration = app.declaration.filters[name] ?? app.declaration.dateDrills[name];
  const field = declaration && 'field' in declaration ? declaration.field : undefined;
  return matches(view.search.trim().toLowerCase(), name, declaration?.label, field);
}

const errorText = (error: InspectedError) => `${error.code} (${error.scope}${error.status !== undefined ? `, ${error.status}` : ''}): ${error.message}`;

const queriesText = (n: number) => (n === 1 ? '1 query' : `${n} queries`);

/** A signature as code: its JSON, parsed to show as the Declaration's is; as it is if it isn't JSON. */
function signatureSource (signature: string | undefined): CodeSource {
  const source: CodeSource = { label: 'Signature', code: signature, empty: 'No signature.' };
  if (!signature) return source;
  try {
    const value: unknown = JSON.parse(signature);
    return { ...source, code: JSON.stringify(value, null, 2), json: value };
  } catch {
    return source;
  }
}

const CALL_LABELS: Record<string, string> = {
  'core.submitQuery': 'Query',
  'export.query': 'Export',
  'core.fieldSuggestions': 'Suggestions',
  'lineage.trace': 'Lineage',
  'render.save': 'Picture saved',
};

const labelOf = (entry: RequestEntry) => CALL_LABELS[entry.call] ?? entry.call;

/** A request's title: the field it suggests for, the dataset it queries, or what it is. */
const titleOf = (entry: RequestEntry) => (entry.call === 'core.fieldSuggestions' && entry.field ? entry.field : entry.dataset || labelOf(entry));

/** What a request's line says: the plugin's variant of the query it is, if any, then `describeCall`. */
function summaryOf (entry: RequestEntry): string {
  return [entry.stamp?.variant, describeCall(entry)].filter(Boolean).join(' · ');
}

/** Where a request's rows came from, the page, and the rows or how it ended. */
function describeCall (entry: RequestEntry): string {
  const ended = entry.status !== 'ok' && entry.status !== 'pending' ? entry.status : undefined;
  if (entry.call === 'core.fieldSuggestions') {
    return `suggestions for ${entry.field}${entry.q ? ` "${entry.q}"` : ''}${entry.numRows === undefined ? '' : ` · ${entry.numRows}`}`;
  }
  if (entry.call === 'export.query') {
    return [`export${entry.format ? ` ${entry.format}` : ''}`, entry.status === 'ok' ? plural(entry.numRows ?? 0, 'row') : ended].filter(Boolean).join(' · ');
  }
  if (entry.call !== 'core.submitQuery') {
    return [entry.targets?.join(', ') ?? entry.filename ?? (entry.caller === 'frame' ? undefined : entry.caller), ended].filter(Boolean).join(' · ');
  }
  return [
    entry.bustCache ? 'refresh' : undefined,
    entry.fromCache === undefined ? undefined : entry.fromCache ? 'cache' : 'database',
    (entry.input?.pagination?.page ?? 1) > 1 ? `page ${entry.input?.pagination?.page}` : undefined,
    entry.status === 'ok' ? plural(entry.numRows ?? 0, 'row') : ended,
  ].filter(Boolean).join(' · ');
}

/** What a request asked, as JSON: its input with the call's other fields merged in, the declared AQL left out. */
function inputOf (entry: RequestEntry): string | undefined {
  const { input, bustCache, minCachedAt, dataset, aql, field, q, format, formatOptions, filename, targets, request } = entry;
  const shown = entry.call === 'core.submitQuery' ? { dataset, bustCache, minCachedAt, ...input }
    : entry.call === 'export.query' ? { dataset, minCachedAt, format, formatOptions, filename, ...input }
      : entry.call === 'core.fieldSuggestions' ? { dataset, field, q }
        : entry.call === 'lineage.trace' ? { targets }
          : entry.call === 'render.save' ? { filename }
            : typeof request === 'object' && request !== null && !Array.isArray(request) ? request as Record<string, unknown> : { request };
  const kept = Object.entries(shown).filter(([, value]) => value !== undefined && !(Array.isArray(value) && value.length === 0));
  return kept.length ? JSON.stringify(Object.fromEntries(kept), null, 2) : aql;
}

/** How many rows a preview holds, of how many came back. */
function rowCount (shown: number, total?: number): string {
  if (shown === 0) return 'No rows.';
  return total !== undefined && total > shown ? `First ${shown} of ${total} rows` : plural(shown, 'row');
}

/** Where a filter comes from, in a sentence. */
function filterSource (input: QueryFilterSource): string {
  if (input.kind === 'declared') return "Declared in this query's AQL filters block";
  if (input.kind === 'control') return `Applied from the control "${input.source}"`;
  return input.self ? "Cross-filter from selecting rows in this query's own result" : `Cross-filter from selecting rows in "${input.source}"`;
}

const fieldOf = (column: ColumnMeta) => (column.modelId ? `${column.modelId}.${column.fieldName}` : column.fieldName);

export default function queriesTab (root: ShadowRoot, context: TabContext): () => void {
  const doc = context.document;
  const { panel } = context;
  const state = stateOf(context.mount);
  const view = state.queries;
  const canViewSql = context.mount.user.permissions.canViewGeneratedSql;
  const hasLineage = context.plugins.some((plugin) => plugin.name === 'lineage');
  // What is open inside a row, kept while the tab is up: inner sections by key, each query's code
  // tab, the rows showing all their filters and all their requests.
  const inner = new Map<string, boolean>();
  const codeTabs = new Map<string, CodeTab>();
  const allFilters = new Set<string>();
  const allRequests = new Set<string>();

  const toggle = (set: Set<string>, key: string) => {
    if (set.has(key)) set.delete(key);
    else set.add(key);
    tab.redraw();
  };

  const iconButton = (name: IconName, label: string, onclick: () => void, attributes: Record<string, string> = {}) => h(doc, 'button', {
    type: 'button',
    ...control('row-action'),
    'data-tip': label,
    'aria-label': label,
    ...attributes,
    onclick: (event: Event) => {
      event.stopPropagation();
      onclick();
    },
  }, icon(doc, name));

  /** A section of an app: its count, "N of M" while a search or filter hides some. */
  function section (id: Section, app: string | undefined, title: string, count: number, shown: number | undefined, empty: string, body: () => Children): HTMLElement {
    // `<app>:<id>`, or `other` for the frame's other requests.
    const closedId = app === undefined ? id : `${app}:${id}`;
    const details = collapsible(doc, app === undefined ? `section:${id}` : `section:${id}:${app}`,
      [title, h(doc, 'span', { class: 'count' }, shown === undefined ? String(count) : `${shown} of ${count}`)],
      () => ((shown ?? count) === 0 ? note(doc, empty) : body()),
      { open: !view.closed.has(closedId), onToggle: (open) => (open ? view.closed.delete(closedId) : view.closed.add(closedId)), class: 'section' });
    details.dataset.testid = app === undefined ? `section-${id}` : `section-${id}-${app}`;
    return details;
  }

  /** A query's or control's row, open as the mount keeps it. */
  function entityRow (key: string, summary: Children, body: () => Children): HTMLElement {
    const row = collapsible(doc, key, summary, body, {
      open: view.open.has(key),
      onToggle: (open) => (open ? view.open.add(key) : view.open.delete(key)),
      class: 'row entity',
    });
    row.dataset.testid = key.replace(':', '-');
    return row;
  }

  /** A titled part of an opened row. */
  function sub (key: string, title: Children, body: () => Children, open = true): HTMLElement {
    const details = collapsible(doc, key, title, body, { open: inner.get(key) ?? open, onToggle: (o) => inner.set(key, o), class: 'sub' });
    details.dataset.testid = key.slice(key.lastIndexOf(':') + 1);
    return details;
  }

  /** Where an entity is drawn: "In N places", opening to its blocks, each to highlight or show in Structure. */
  function drawn (structure: InspectedStructure | undefined, kind: LocateKind, app: string, name: string): Children {
    const usage = usageOf(structure, kind, app, name);
    if (!usage) return h(doc, 'span', { class: 'muted' }, 'Not on the page yet');
    const entity = entityKey(kind, app, name);
    return collapsible(doc, `${entity}:places`, [
      `In ${plural(usage.markers, 'place')}${usage.blocks.length ? '' : ', outside any block'}`,
      copyIcon(doc, 'Copy the handle', () => entityAttribute(kind, app, name)),
    ], () => h(doc, 'ul', { class: 'places' },
      usage.blocks.length === 0 && h(doc, 'li', {},
        h(doc, 'span', { class: 'muted' }, 'Outside any block'),
        iconButton('locate', 'Highlight on the page', () => panel.locate({ app, kind, name }), { 'data-testid': 'locate-entity' })),
      usage.blocks.map((block) => {
        const node = blockNodeKey(structure, block, kind, app, name);
        return h(doc, 'li', { onmouseenter: () => node && panel.highlight(node), onmouseleave: () => panel.highlight(null) },
          h(doc, 'span', {}, block),
          node && [
            iconButton('locate', 'Highlight on the page', () => panel.locate({ node }), { 'data-testid': 'locate-block' }),
            iconButton('tree', 'Show in Structure', () => state.reveal(panel, { node }), { 'data-testid': 'show-in-structure' }),
          ]);
      })), { class: 'inline' });
  }

  /**
   * What the cache did for a query's result, as one line: a hit or a miss, when its rows were read
   * from the warehouse, when they expire, and its key to copy; or why it wasn't used. `refreshed`:
   * the request skipped the cache (`refresh()`).
   */
  function cacheLine (cache: QueryCacheResult | undefined, refreshed: boolean | undefined): Children {
    if (!cache) return h(doc, 'span', { class: 'muted', 'data-tip': NO_CACHE_DURATION }, 'Not used');
    // The repo turning the cache off is its own choice, not a problem to flag.
    if (cache.warning) return h(doc, 'span', { class: cache.warning.code === 'cache_disabled' ? 'muted' : 'tone-warn' }, `Not used: ${cache.warning.message}`);
    const { key, cachedAt, expiresAt } = cache;
    const parts: Children[] = [
      cache.hit ? 'Hit' : refreshed ? 'Refreshed' : 'Miss',
      cachedAt ? h(doc, 'span', { 'data-tip': formatTime(cachedAt) }, `read ${formatAgo(cachedAt)}`) : 'not cached',
      expiresAt && h(doc, 'span', { 'data-tip': formatTime(expiresAt) }, `expires ${formatIn(expiresAt)}`),
    ].filter(Boolean);
    return h(doc, 'span', { 'data-testid': 'cache' },
      parts.flatMap((part, i) => (i === 0 ? [part] : [' · ', part])),
      key && copyIcon(doc, 'Copy the cache key', () => key, { 'data-testid': 'copy-cache-key' }));
  }

  /** The queries something reaches: a count that opens to a link to each. */
  function mapsTo (key: string, app: string, targets: { query: string, field?: string, self?: boolean }[], empty: Children): Children {
    if (targets.length === 0) return empty;
    return collapsible(doc, key, queriesText(targets.length), () => h(doc, 'ul', { class: 'places' }, targets.map((target) => h(doc, 'li', {},
      h(doc, 'span', {}, target.query,
        target.field && h(doc, 'span', { class: 'muted' }, ` on ${target.field}`),
        target.self && h(doc, 'span', { class: 'muted' }, ' (itself)')),
      iconButton('query', 'Show query', () => panel.show(QUERIES_TAB, { entity: 'query', app, name: target.query }), { 'data-testid': 'show-query' })))), { class: 'inline' });
  }

  function requestList (scope: string, items: readonly Attributed[], card: boolean): Children {
    const all = allRequests.has(scope);
    return [
      h(doc, 'div', { class: card ? 'request-cards' : 'requests' }, (all ? items : items.slice(0, FIRST)).map((item) => requestRow(scope, item, card))),
      items.length > FIRST && link(doc, all ? 'Show fewer' : `Show all ${items.length}`, () => toggle(allRequests, scope), { 'data-testid': 'requests-more' }),
    ];
  }

  /** One request: in a query, its time, how it ended and how long it took; on its own, a card like a query's row. */
  function requestRow (scope: string, { entry }: Attributed, card: boolean): HTMLElement {
    const dot = h(doc, 'span', { class: `dot ${entry.status}`, role: 'img', 'aria-label': `Status: ${entry.status}`, 'data-tip': entry.status });
    const summary = card
      ? h(doc, 'span', { class: 'entry' },
        h(doc, 'span', { class: 'line' },
          h(doc, 'span', { class: 'name' }, titleOf(entry)),
          h(doc, 'span', { class: 'condition' }, summaryOf(entry)),
          h(doc, 'span', { class: 'spacer' }), dot),
        entry.error && h(doc, 'span', { class: 'error-text', role: 'alert' }, entry.error))
      : h(doc, 'span', { class: 'line' },
        dot,
        h(doc, 'span', { class: 'time' }, formatTime(entry.at)),
        h(doc, 'span', { class: 'condition' }, summaryOf(entry)),
        h(doc, 'span', { class: 'spacer' }),
        h(doc, 'span', { class: 'rows' }, entry.durationMs === undefined ? '…' : `${entry.durationMs} ms`));
    const details = collapsible(doc, `${scope}:request:${entry.id}`, summary, () => [
      card ? fields(doc, [
        ['Type', labelOf(entry)],
        (entry.call === 'core.submitQuery' || entry.call === 'export.query') && entry.status === 'ok' && ['Cache', cacheLine(entry.cache, entry.bustCache)],
        ['Call', entry.call],
        !!entry.dataset && ['Dataset', entry.dataset],
        ['Caller', entry.caller],
        !!entry.trace && ['Middleware', entry.trace.join(' → ')],
        ['Sent at', formatTime(entry.at)],
        ['Duration', entry.durationMs === undefined ? 'Still running' : `${entry.durationMs} ms`],
      ]) : [
        entry.error && h(doc, 'p', { class: 'error-text' }, entry.error),
        (entry.call === 'core.submitQuery' || entry.call === 'export.query') && entry.status === 'ok' && fields(doc, [['Cache', cacheLine(entry.cache, entry.bustCache)]]),
      ],
      entry.preview && entry.columns && [
        h(doc, 'p', { class: 'preview-count' }, rowCount(entry.preview.length, entry.numRows)),
        entry.preview.length > 0 && table(doc, entry.columns, entry.preview, { 'data-testid': 'request-preview' }),
      ],
      codeBlock(doc, { input: { label: 'Input', code: inputOf(entry), lang: 'js', empty: 'No input.' } }, 'input'),
    ], { class: card ? 'row entity' : 'row request' });
    details.dataset.testid = `request-${entry.id}`;
    return details;
  }

  /** The metrics or dimensions a query returns, each opening to what its column says of it. */
  function columnList (key: string, title: string, columns: ColumnMeta[]): Children {
    if (columns.length === 0) return null;
    return sub(`${key}:${title.toLowerCase()}`, [title, h(doc, 'span', { class: 'count' }, `· ${columns.length}`)], () => h(doc, 'div', { class: 'list' },
      columns.map((column) => {
        const unlabelled = !column.label || column.label === column.name;
        return collapsible(doc, `${key}:column:${column.name}`, [
          h(doc, 'span', { class: 'type', 'aria-hidden': 'true' }, columnIcon(doc, column)),
          h(doc, 'span', { class: 'name', 'data-tip': columnKind(column) }, column.name),
          column.adhoc && h(doc, 'span', { ...badge('warn') }, 'ad hoc'),
          h(doc, 'span', { class: 'spacer' }),
          unlabelled ? h(doc, 'span', { ...badge('warn') }, 'no label') : h(doc, 'span', { class: 'label' }, column.label),
        ], () => fields(doc, [
          ['Label', column.label || h(doc, 'span', { class: 'muted' }, 'None')],
          ['Type', columnKind(column)],
          ['Field', h(doc, 'code', { class: 'wrap' }, fieldOf(column))],
          column.adhoc && ['Ad hoc', "The query's own AQL expression, not a field the dataset defines"],
          ['Database type', column.db_type],
        ]), { class: 'item' });
      })));
  }

  /** Every input that filters a query, its active ones first: each one's source, field and value. */
  function filterList (key: string, app: string, filters: QueryFilterSource[], active: QueryFilterSource[]): Children {
    if (filters.length === 0) return null;
    const all = allFilters.has(key);
    const shown = all ? filters : active;
    // In the heading: a click on it would also open or close the section.
    const choose = (wanted: boolean) => (event: Event) => {
      event.preventDefault();
      event.stopPropagation();
      if (all !== wanted) toggle(allFilters, key);
    };
    return sub(`${key}:filters`, ['Filters', h(doc, 'span', { class: 'count' }, `· ${shown.length}`), h(doc, 'span', { class: 'spacer' }),
      h(doc, 'span', { class: 'a-tabs segments', 'data-size': 'sm', role: 'group', 'aria-label': 'Which filters' },
        h(doc, 'button', { type: 'button', class: 'a-tab', 'aria-pressed': String(!all), 'data-testid': 'filters-active', onclick: choose(false) }, `Active (${active.length})`),
        h(doc, 'button', { type: 'button', class: 'a-tab', 'aria-pressed': String(all), 'data-testid': 'filters-all', onclick: choose(true) }, `All (${filters.length})`))],
    () => (shown.length === 0 ? h(doc, 'p', { class: 'muted' }, 'No active filters.') : h(doc, 'ul', { class: 'list filters', 'data-testid': 'filter-list' }, shown.map((input) => h(doc, 'li', { 'data-tip': filterSource(input) },
      h(doc, 'span', { class: 'type', 'aria-hidden': 'true' }, icon(doc, SOURCE_ICONS[input.kind])),
      h(doc, 'span', { class: 'field' }, input.field),
      h(doc, 'span', { class: `value${isActive(input) ? '' : ' muted'}` }, input.value,
        input.pending && h(doc, 'span', { class: 'pending' }, ` · pending: ${input.pending}`)),
      h(doc, 'span', { class: 'source' },
        input.kind === 'declared' ? h(doc, 'span', { class: 'muted' }, 'query')
          : input.self ? h(doc, 'span', { class: 'muted' }, 'itself')
            : link(doc, input.source, () => panel.show(QUERIES_TAB, { entity: input.kind === 'control' ? 'control' : 'query', app, name: input.source }), { 'data-testid': 'filter-source' })))))));
  }

  function queryRow (app: InspectedApp, name: string, query: InspectedQuery, requests: readonly Attributed[], structure: InspectedStructure | undefined): HTMLElement {
    const key = entityKey('query', app.name, name);
    const declaration = app.declaration.queries[name];
    const marker = structure && entityNodeKey(structure.nodes, 'query', app.name, name);
    const filters = [...declaredFilters(declaration?.aql), ...queryInputs(app, name)];
    const active = filters.filter(isActive);
    // What the author wrote: a reader's change replaces the query's own AQL.
    const declaredAql = query.readerChange?.aql ?? declaration?.aql;
    const summary = h(doc, 'span', { class: 'entry' },
      h(doc, 'span', { class: 'line' },
        h(doc, 'span', { class: 'name' }, name),
        h(doc, 'span', { class: 'rows', 'data-tip': query.state === 'success' ? plural(query.rowCount, 'row') : 'No rows yet' },
          query.state === 'success' ? query.rowCount.toLocaleString() : '—'),
        query.isDirty ? h(doc, 'span', { ...badge('warn') }, 'dirty')
          : query.debug?.fromCache ? h(doc, 'span', { ...badge() }, 'cache')
            : query.debug?.cache?.warning && query.debug.cache.warning.code !== 'cache_disabled'
              && h(doc, 'span', { ...badge('warn'), 'data-tip': query.debug.cache.warning.message }, 'no cache'),
        h(doc, 'span', { class: 'spacer' }),
        filterIndicator(doc, active),
        hasLineage && lineageButton(doc, panel, marker),
        trustIndicator(doc, queryTrust(declaration, query)),
        stateDot(doc, query.state)),
      // An error shows open or not: it is what a failing app is inspected for.
      query.error && h(doc, 'span', { class: 'error-text', role: 'alert', 'data-testid': 'query-error' }, errorText(query.error)));

    return entityRow(key, summary, () => {
      // The newest run of the query itself that ended: not a plugin's variant of it.
      const latest = requests.find(({ entry }) => entry.call === 'core.submitQuery' && !entry.stamp?.variant && entry.status !== 'pending')?.entry;
      const notRun = query.state === 'success' || query.state === 'error' ? 'Not returned.' : 'Not run yet.';
      const lastRun = [
        query.debug && (query.debug.fromCache ? 'cache' : 'database'),
        query.debug?.executedAt && formatAgo(query.debug.executedAt),
        latest?.durationMs !== undefined && `${latest.durationMs} ms`,
      ].filter(Boolean).join(' · ');
      return [
        sub(`${key}:general`, 'General', () => [
          fields(doc, [
            ['Dataset', declaration?.dataset || h(doc, 'span', { class: 'muted' }, 'none declared')],
            !!query.readerChange && ['Changed by the reader', query.readerChange.note],
            !!lastRun && ['Last run', lastRun],
            !!query.debug && ['Cache', cacheLine(query.debug.cache, latest?.bustCache)],
            ['On the page', drawn(structure, 'query', app.name, name)],
            ['Cross-filters', mapsTo(`${key}:cross`, app.name, crossFilterTargets(app, name), h(doc, 'span', { class: 'muted' }, 'No query'))],
            query.selectedRowCount > 0 && ['Selected', plural(query.selectedRowCount, 'row')],
            (query.hasMore || query.page > 1) && ['Page', `${query.page}${query.hasMore ? ', more available' : ''}`],
          ]),
          h(doc, 'div', { class: 'detail-actions' },
            link(doc, [icon(doc, 'table'), 'Show data'], () => state.reveal(panel, { table: name, app: app.name }), { 'data-testid': 'show-data' })),
        ]),
        query.columns.length === 0
          ? sub(`${key}:definition`, 'Definition', () => h(doc, 'p', { class: 'muted' }, notRun === 'Not run yet.' ? 'Known once it runs.' : 'No fields.'))
          : [
            columnList(key, 'Metrics', query.columns.filter((column) => column.isMeasure)),
            columnList(key, 'Dimensions', query.columns.filter((column) => !column.isMeasure)),
          ],
        filterList(key, app.name, filters, active),
        sub(`${key}:code`, 'Query', () => codeBlock(doc, {
          declared: { label: 'Declared AQL', code: declaredAql ? dedent(declaredAql) : undefined, lang: 'aql', empty: 'Not declared.' },
          aql: { label: 'Executed AQL', code: query.debug?.executedAql, lang: 'aql', empty: notRun },
          sql: { label: 'Executed SQL', code: query.debug?.executedSql, lang: 'sql', empty: canViewSql ? notRun : 'Needs canViewGeneratedSql.' },
          signature: signatureSource(query.signature),
        }, codeTabs.get(key) ?? 'aql', (t) => codeTabs.set(key, t)), false),
        requests.length > 0 && sub(`${key}:requests`, ['Requests', h(doc, 'span', { class: 'count' }, `· ${requests.length}`)],
          () => requestList(key, requests, false), false),
      ];
    });
  }

  function controlRow (app: InspectedApp, name: string, control: InspectedControl, structure: InspectedStructure | undefined): HTMLElement {
    const key = entityKey('control', app.name, name);
    const declaration = app.declaration.filters[name] ?? app.declaration.dateDrills[name];
    const filter = declaration && 'field' in declaration ? declaration : undefined;
    const targets = controlTargets(app, name);
    const options = control.suggestedOptions?.map((option) => option.value);
    const fallback = declaration?.default;
    const summary = h(doc, 'span', { class: 'line' },
      h(doc, 'span', { class: 'name' }, name),
      h(doc, 'span', { class: 'condition' }, control.condition.values?.length ? formatCondition(control.condition) : ''),
      control.isDirty && h(doc, 'span', { ...badge('warn') }, 'unapplied'),
      h(doc, 'span', { class: 'spacer' }),
      isChanged(app, name, control) && h(doc, 'span', { class: 'changed', role: 'img', 'aria-label': 'Changed from the default', 'data-tip': 'Changed from the default value' }, 'M'),
      h(doc, 'span', {
        class: 'indicator targets',
        'data-tip': targets.length ? `Applies to ${queriesText(targets.length)}\n${targets.map((t) => `${t.query} on ${t.field}`).join('\n')}` : 'Applies to no query',
      }, String(targets.length), icon(doc, 'query')));
    return entityRow(key, summary, () => fields(doc, [
      ['Kind', [control.kind === 'dateDrill' ? 'Date drill' : 'Filter',
        filter?.field && h(doc, 'span', { class: 'muted' }, ` on ${filter.field}`),
        filter?.type && h(doc, 'span', { class: 'muted' }, ` · ${filter.type}`)]],
      !!declaration?.label && ['Label', declaration.label],
      ['Set to', formatCondition(control.condition)],
      ['Applied', formatCondition(control.appliedCondition)],
      !!fallback && ['Default', typeof fallback === 'string' ? fallback : formatCondition(fallback)],
      options
        ? ['Suggested options', collapsible(doc, `${key}:options`, `${options.length}`, () => {
          const selected = control.condition.values?.map(String) ?? [];
          return h(doc, 'ul', { class: 'chips' }, options.map((option) => h(doc, 'li', { class: selected.includes(String(option)) ? 'selected' : undefined }, String(option))));
        }, { class: 'inline' })]
        : control.kind === 'filter' && ['Suggested options', h(doc, 'span', { class: 'muted' }, 'none declared or loaded')],
      ['Maps to', mapsTo(`${key}:maps`, app.name, targets, h(doc, 'span', { class: 'tone-warn' }, 'No query, so it has no effect'))],
      ['On the page', drawn(structure, 'control', app.name, name)],
    ]));
  }

  function selectionCard (label: string, selection: InspectedSelection): HTMLElement {
    return h(doc, 'div', { class: 'card', 'data-testid': `selection-${label.toLowerCase()}` },
      h(doc, 'header', {}, h(doc, 'strong', {}, label), selection.lossy && h(doc, 'span', { ...badge('warn') }, 'lossy')),
      selection.lossy && h(doc, 'p', { class: 'tone-warn lossy' },
        "Some selected values can't be expressed as a filter, so the queries it filters see less than was selected."),
      fields(doc, [
        ['From', selection.source],
        ['Rows', String(selection.rowCount)],
        ...selection.conditions.map((condition) => ('or' in condition
          ? ['Any of', h(doc, 'code', { class: 'wrap' }, formatSelectionCondition(condition))] as const
          : [condition.field, formatCondition(condition)] as const)),
      ]));
  }

  /** A query the app removed, with the requests it made while it was there. */
  function removedRow (app: string, name: string, requests: readonly Attributed[]): HTMLElement {
    const key = `removed:${app}/${name}`;
    const summary = h(doc, 'span', { class: 'line' },
      h(doc, 'span', { class: 'name' }, name),
      h(doc, 'span', { ...badge(), 'data-tip': 'The app removed this query; these are the requests it made' }, 'removed'),
      h(doc, 'span', { class: 'spacer' }),
      h(doc, 'span', { class: 'rows' }, plural(requests.length, 'request')));
    return entityRow(key, summary, () => requestList(key, requests, false));
  }

  function appSection (app: InspectedApp, index: number, several: boolean, byQuery: Map<string, Attributed[]>, removed: readonly RemovedQuery[], structure: InspectedStructure | undefined): HTMLElement {
    const gone = removed.filter((ref) => ref.app === app.name);
    const search = view.search.trim();
    const filtering = search !== '' || view.filter !== 'all';
    const queries = Object.entries(app.queries);
    const controls = Object.entries(app.controls);
    const shownQueries = queries.filter(([name, query]) => showQuery(view, app, name, query));
    const shownControls = controls.filter(([name, control]) => showControl(view, app, name, control));
    const none = (what: string) => (search ? `No ${what} match "${search}".` : `No ${what} match the filter.`);
    const selections = ([['Current', app.selection], ['Applied', app.appliedSelection]] as const).filter(([, selection]) => selection);
    return h(doc, 'div', { class: 'app', 'data-testid': `app-${index}` },
      h(doc, 'p', { class: 'app-line', 'data-testid': 'app-line' },
        several && h(doc, 'strong', {}, `App ${index + 1} · `),
        `${app.title || 'Untitled'} · ${app.queryInput?.timezone ?? (app.timezone || 'tenant timezone')} · `,
        app.hasChanges ? h(doc, 'span', { class: 'tone-warn' }, 'unapplied changes') : 'no unapplied changes'),
      section('queries', app.name, 'Queries', queries.length, filtering ? shownQueries.length : undefined, filtering ? none('queries') : 'None.',
        () => shownQueries.map(([name, query]) => queryRow(app, name, query, byQuery.get(`${app.name}/${name}`) ?? [], structure))),
      section('controls', app.name, 'Controls', controls.length, filtering ? shownControls.length : undefined,
        view.filter === 'errors' ? 'Controls have no error state.' : filtering ? none('controls') : 'This app declares no controls.',
        () => shownControls.map(([name, control]) => controlRow(app, name, control, structure))),
      selections.length > 0 && section('selection', app.name, 'Selection', selections.length, undefined, 'None.',
        () => selections.map(([label, selection]) => selectionCard(label, selection!))),
      // Not filtered: what a removed query asked is history, kept until the log drops it.
      view.filter === 'all' && gone.length > 0 && section('removed', app.name, 'Removed queries', gone.length, undefined, 'None.',
        () => gone.map((query) => removedRow(app.name, query.name, query.requests))));
  }

  // The head stays as it is, so typing keeps its focus: a redraw sets its value and counts.
  const input = h(doc, 'input', {
    type: 'search',
    placeholder: 'Search names, datasets, labels',
    'aria-label': 'Search queries and controls',
    'data-testid': 'queries-search',
    oninput: () => {
      view.search = input.value;
      tab.redraw();
    },
    onkeydown: (event: Event) => {
      if ((event as KeyboardEvent).key !== 'Escape' || !input.value) return;
      view.search = '';
      tab.redraw();
    },
  }) as HTMLInputElement;
  const buttons = FILTERS.map((filter) => h(doc, 'button', {
    type: 'button',
    class: 'a-tab',
    'data-testid': `queries-filter-${filter}`,
    onclick: () => {
      view.filter = filter;
      tab.redraw();
    },
  }));
  const head = h(doc, 'div', { class: 'toolbar' },
    h(doc, 'label', { class: 'a-input search' }, icon(doc, 'search'), input),
    h(doc, 'div', { class: 'a-tabs segments', role: 'group', 'aria-label': 'Filter' }, buttons));

  const tab = drawTab(root, context, () => {
    const snapshot = panel.snapshot;
    const counts = queryCounts(snapshot?.apps ?? []);
    const labels: Record<QueriesFilter, string> = { all: 'All', errors: `Errors (${counts.error})`, dirty: `Dirty (${counts.dirty + counts.dirtyControls})` };
    if (input.value !== view.search) input.value = view.search;
    buttons.forEach((button, i) => {
      const filter = FILTERS[i]!;
      button.textContent = labels[filter];
      button.setAttribute('aria-pressed', String(view.filter === filter));
    });
    if (!snapshot) return note(doc, 'Waiting for the Data App…', { 'data-testid': 'inspect-waiting' });
    if (!snapshot.apps.length) return note(doc, "This Data App hasn't created an SDK app.", { 'data-testid': 'queries-no-app' });
    const { byQuery, other, removed } = attributeRequests(state.requests.entries(), snapshot.apps);
    return [
      snapshot.apps.map((app, index) => appSection(app, index, snapshot.apps.length > 1, byQuery, removed, snapshot.structure)),
      // At the end, so nothing the frame asked is hidden.
      other.length > 0 && section('other', undefined, 'Other requests', other.length, undefined, 'None.',
        () => requestList('other', other.map((entry) => ({ entry })), true)),
    ];
  }, { head, also: [state.subscribe] });
  root.append(h(doc, 'style', {}, CSS));

  // The panel's reveal of a query or control: open its row, clear what hides it, and bring it into
  // view, once a snapshot has it.
  const reveal = () => {
    const revealed = panel.revealed;
    if (!revealed || revealed.tab !== context.tab || handled.get(panel) === revealed.nonce) return;
    if (!panel.snapshot || !hasEntity(panel.snapshot.apps, revealed.entity, revealed.app, revealed.name)) return;
    handled.set(panel, revealed.nonce);
    const key = entityKey(revealed.entity, revealed.app, revealed.name);
    view.open.add(key);
    view.closed.delete(`${revealed.app}:${revealed.entity === 'query' ? 'queries' : 'controls'}`);
    view.search = '';
    view.filter = 'all';
    tab.redraw();
    const row = [...root.querySelectorAll<HTMLElement>('details[data-key]')].find((element) => element.dataset.key === key);
    if (row) flash(row);
  };
  reveal();
  const stops = [state.subscribe(reveal), panel.subscribe(reveal)];
  return () => {
    stops.forEach((stop) => stop());
    tab.dispose();
    panel.highlight(null);
  };
}

const CSS = `
.app + .app, .app + .section { margin-top: 18px; }
.app-line { margin: 8px 0 0; font-size: 12px; color: var(--anfra-color-muted); }
.app-line strong { color: var(--anfra-color-fg); font-weight: 500; }
.count { font-weight: normal; letter-spacing: normal; color: var(--anfra-color-muted); font-variant-numeric: tabular-nums; }
.entity > summary { align-items: center; }
.entry { flex: 1; min-width: 0; display: flex; flex-direction: column; }
.line { flex: 1; min-width: 0; display: flex; align-items: center; gap: 6px; }
.entry .error-text { margin: 2px 0 0; font-size: 12px; }
.rows, .time { flex: none; font-size: 12px; color: var(--anfra-color-muted); font-variant-numeric: tabular-nums; }
.time { color: var(--anfra-color-fg); font-weight: 500; }
.condition { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 12px; color: var(--anfra-color-muted); }
.changed { flex: none; display: grid; place-items: center; width: 16px; height: 16px; border-radius: 4px; background: var(--warn-bg); color: var(--warn); font-size: 10px; font-weight: 600; }
.indicator.targets { width: 32px; }
.inline > summary { display: inline-flex; padding: 0; }
.inline > .collapsible-body { padding: 2px 0 4px 4px; }
.places, .chips, .list { list-style: none; margin: 0; padding: 0; }
.places li { display: flex; align-items: center; gap: 2px; padding-left: 6px; border-radius: 4px; }
.places li:hover { background: var(--hover); }
.places li > span:first-child { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.chips { display: flex; flex-wrap: wrap; gap: 4px; }
.chips li { max-width: 100%; overflow: hidden; text-overflow: ellipsis; padding: 0 6px; border: 1px solid var(--anfra-color-border); border-radius: 4px; font-size: 12px; color: var(--anfra-color-muted); }
.chips li.selected { color: var(--anfra-color-fg); font-weight: 600; border-color: var(--anfra-color-accent); background: var(--accent-bg); }
/* A tile's lists sit on the panel's ground, divided. */
.list { margin-top: 2px; border-radius: 8px; background: var(--anfra-color-bg); box-shadow: inset 0 0 0 1px var(--anfra-color-border); font-size: 12px; }
.list > * + * { border-top: 1px solid var(--anfra-color-border); }
.type { flex: none; display: inline-grid; place-items: center; width: 16px; color: var(--anfra-color-muted); }
.item > summary { padding: 7px 8px 7px 10px; gap: 8px; }
.item > summary > .icon { order: 99; color: var(--anfra-color-muted); }
.item > summary .name { font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
.item > summary .label { min-width: 0; color: var(--anfra-color-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.item > .collapsible-body { padding: 0 10px 10px 34px; }
/* A filter on one line: where it comes from, the field, its value, and its source. */
.filters li { display: grid; grid-template-columns: 16px minmax(0, max-content) minmax(0, 1fr) max-content; align-items: baseline; gap: 8px; padding: 7px 10px; }
.filters .type { align-self: center; }
.filters .field { font-weight: 500; overflow-wrap: anywhere; }
.filters .value { overflow-wrap: anywhere; }
.filters .source { text-align: right; }

.pending { color: var(--warn); font-size: 12px; }
.sub > summary .segments { margin: -2px 0; }
.requests > .row + .row { margin-top: 6px; }
.request > summary { min-height: 36px; padding: 4px 8px 4px 10px; }
.preview-count { margin: 6px 0 4px; font-size: 12px; color: var(--anfra-color-muted); }
.lossy { margin: 0 0 6px; font-size: 12px; }
`;
