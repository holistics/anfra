# Anfra SDK: author API

Everything hangs off the global `Anfra`. It is ready before your first `<script>` runs: no
import, no setup, no await.

## Environment

- `Anfra.datasets`: `Record<fqn, descriptor>`, the datasets the app lists in its
  `<meta name="anfra-datasets">` ([readers.md](readers.md)), keyed by the dataset's fqn as
  `anfra show` lists it. A descriptor is
  `{ name, label, data_models: [{ name, label, fields: [{ name, label, type, is_custom_measure }] }], metrics: [{ name, label, type }] }`:
  `is_custom_measure` marks a model measure. `permissions.read` is `'none'` for a dataset whose fields
  this reader can't see: it has no models and no metrics.
- `Anfra.user`: `{ id, name, email, role, timezone, permissions: { canViewGeneratedSql, canExportData } }`.
  Under `anfra serve` it is the machine's user, with every permission and the machine's time zone.
  The permissions are rendering hints only: the backend re-checks every query as this reader.
- `Anfra.plugins`: the plugins the host installed. See [Plugins](#plugins).
- `Anfra.theme`: the host's theme, `{ scheme, tokens, subscribe(listener) }`. `scheme` is `'light'`
  or `'dark'`, `'light'` until the host says; `tokens` holds the host's colours and fonts by name
  (`color-bg`, `color-fg`, `color-muted`, `color-border`, `color-accent`, `color-danger`, `radius`,
  `font`, `font-mono`). Nothing is applied to the page: to follow the host's light or dark mode,
  set it yourself and again on each change:

  ```js
  const follow = (theme) => { document.documentElement.dataset.theme = theme.scheme; };
  follow(Anfra.theme);
  Anfra.theme.subscribe(follow);
  ```

## Plugins

Everything the app reaches beyond its own page comes from a **plugin** the host installs. A plugin
adds its API under its own name (`query.export`, `Anfra.render`, `Anfra.lineage`), and **only where
it is installed**: on a host without it, the member is `undefined`, and calling it throws a
`TypeError`.

- `Anfra.plugins.has(name)`: whether the host installed it. Check before using any plugin other
  than `core`, and leave out (or hide) what it would offer when it is missing.
- `Anfra.plugins.list`: `[{ name, version }]`, every installed plugin.

**`core` is always there.** It runs the queries and a filter's suggestions: everything below
(`createApp`, queries, controls, cross-filtering, structure) works through it, on every host. Never
check for it.

The other built-in plugins, each with its own reference. Read one only when the agreed design uses
that plugin:

| Plugin | Adds | Reference |
| --- | --- | --- |
| `export` | `query.export(options?)`: a query's whole result as a file | [plugins/export.md](plugins/export.md) |
| `render` | `Anfra.render(request)`: a PNG or PDF of the app or one of its parts | [plugins/render.md](plugins/render.md) |
| `lineage` | `Anfra.lineage(targets, options?)`: what fields are built from | [plugins/lineage.md](plugins/lineage.md) |
| `breakdown` | `query.breakdown`: the reader swapping the field a chart groups by, or adding and removing one | [plugins/breakdown.md](plugins/breakdown.md) |
| `inspect` | Nothing for the app: the host's Inspect panel reads the app's [structure](#structure) through it. | |

`anfra serve` installs all four unless the repo turns one off: each plugin but `core` has a setting
in `.anfra/config.yml` (`apps.plugins.<name>.enabled`, on by default), and an org can turn one off
for its readers. So a plugin may be missing even on a host that has it: always check
`Anfra.plugins.has(name)`. Another host may install fewer, or plugins of its own.

## Field references

How you name a field **to the SDK** (a filter's `field`, and the field a control applies to):
`model.field` for a model field, a bare `name` for a dataset-level metric. Names come from
`Anfra.datasets`, never from labels. A filter's `field` is checked at once (a `ValidationError`
with a "did you mean"); the field a control applies to is not checked until the query runs, so a typo there
arrives as the query's `validation_failed` error, its violation at `input.filters[N].field`.

## App

An app is made in one of two ways, and one app never mixes them:

- **Declarative**, the default: its queries, controls and mappings are written as data in the page,
  and `Anfra.loadApp()` loads them.
- **Imperative**: code creates them, with `Anfra.createApp()`. For an app whose readers build their
  own charts, or whose AQL depends on what they pick or on an earlier result.

Both filter, page and render the same. Both need the `anfra-datasets` list
([readers.md](readers.md)). They differ in what the server lets them run, for everyone, Admins
included: a declared app runs only the queries it declares, as its controls change them.

### Declarative: `Anfra.loadApp()`

```html
<script type="application/anfra-app">
{
  "title": "Sales",
  "queries": {
    "trend": {
      "dataset": "sales",
      "aql": `
        explore {
          dimensions { month: orders.created_at | month() }
          measures { revenue: sum(orders.amount) }
        }
      `
    },
    "orders": { "dataset": "sales", "aql": `explore { dimensions { id: orders.id, amount: orders.amount } }`, "pageSize": 50 }
  },
  "filters": {
    "region": {
      "dataset": "sales", "field": "users.region", "label": "Region",
      "appliesTo": { "trend": "users.region", "orders": "users.region" }
    },
    "minRevenue": {
      "type": "number",
      "appliesTo": { "trend": { "field": "orders.amount", "aggregation": "sum" } }
    }
  },
  "dateDrills": { "grain": { "default": "month", "appliesTo": { "trend": "orders.created_at" } } },
  "crossFilters": { "trend": { "orders": true } }
}
</script>
<script>
  const app = Anfra.loadApp();
  const { trend, orders } = app.queries;
  const { region, grain } = app.controls;
</script>
```

- **It is JSON, plus one rule: text between backticks is a string, kept exactly as written.** It has
  no escapes, and `${` in it is an error, since nothing runs there. Write AQL that has a backtick of
  its own in a normal JSON string. A key can't be in backticks. No comments or trailing commas.
- **One per page, above the script that calls `loadApp()`,** which is called once.

| Key | Holds |
| --- | --- |
| `name`, `title`, `timezone`, `weekStartDay`, `query.default` | What `createApp` takes, [below](#imperative-anfracreateapp). |
| `queries.<name>` | `dataset`, `aql`, `pageSize?`, `cache?`, as `createQuery` takes. |
| `filters.<name>` | What `createFilter` takes (`dataset`, `field`, `type`, `label`, `default`, `suggestedOptions`; a `field` needs its `dataset`), and `appliesTo`. |
| `dateDrills.<name>` | `default`, `label`, and `appliesTo`. |
| `appliesTo` | For each query the control reaches, the field it conditions: `"model.field"`, or, for a filter, `{ "field", "aggregation" }`. See [Mappings are explicit](#mappings-are-explicit). |
| `crossFilters` | For each source query, the queries its picked rows filter: `{ "source": { "target": true } }`. `true` is the only value. |

Any other key is an error, as is a wrong type, a `null`, a name that isn't declared, or one that
breaks [the rule for names](#names). `loadApp()` throws a `ValidationError` for it, and `anfra validate` gives its line.
Validate also checks each dataset, field and query against the repo, and finds a repeated key, which
the page can't: there the last one wins.

**Code can't change a loaded app's declaration.** The `create…` and `map…` calls, `update()` and
`remove()` throw a `ValidationError`. What the reader does isn't part of the declaration, so
`setCondition`, `setGrain`, `setSort`, `setPageSize`, `select` and `fetchMore` work as in any app. A
value known only at runtime goes in through a control, with `setCondition`. For chart variants ("by
region", "by product"), declare a query for each and show one: `app.execute()` runs them all. "View
underlying data" isn't offered in a declared app and `query.breakdown.open()` throws, since the
queries they run aren't ones it declares.

### Both in one page

A page with a fixed dashboard and a builder loads one app and makes a second with
`createApp({ name: 'builder' })`. The server refuses the second one's queries unless the page's
`<head>` says that it has both:

```html
<meta name="anfra-app-mode" content="mixed">
```

`mixed` is the only value, and a page with one kind of app doesn't need the tag. A control reaches
only its own app's queries. Not mixing the two in one app is a limit for now.

### Imperative: `Anfra.createApp()`

```js
const app = Anfra.createApp({
  title: 'Sales',
  timezone: 'Asia/Singapore',
  weekStartDay: 'sunday',
  query: { default: { cache: { duration: '5m' } } },
}); // all optional
```

Omit `timezone` to use the repo's default (UTC unless the repo sets one); set it to an IANA zone to
evaluate relative dates and date truncation in that zone. `weekStartDay` (`monday` to `sunday`) is
the day weeks start on, for grouping by week, `this week` and the like: omit it for the repo's
(monday unless the repo sets one). Both are the app's own: read them as `app.timezone` and
`app.weekStartDay` for the page's own dates, such as a date picker, and change them with
`app.setTimezone()` and `app.setWeekStartDay()`. To give the queries a different value from the
page, set `query: { default: { input: { timezone, weekStartDay } } }`, which the queries use over
the app's own; you rarely need it. An HTML file may create several apps; one is almost always right.

`query.default.cache.duration` lets the app's queries answer from results cached up to that long
ago, instead of the warehouse: `5m` suits most pages. A query's own `cache.duration` overrides it.
Without either, the repo's `query.default.cache.duration` in `.anfra/config.yml` applies, if it sets
one, and otherwise every query runs on the warehouse. A duration is like `30s`, `10m` or `2h`, at
most `168h`; `0s` runs a query uncached. The reader sees how old the data is in `inspect`, and the
host's Refresh command reads it again from the warehouse.

| Member | Does |
| --- | --- |
| `app.createQuery(name, { dataset, aql, pageSize?, cache? })` | Declares a query. Without `pageSize` it is not paged and returns every row. With one (a whole number of at least 1; anything else throws) it returns a page at a time: page further with `fetchMore()`. A pivot query's (`rows { }` / `columns { }`) page is that many rows of its grid, with their cells and the header rows; `fetchMore()` adds the next grid rows without repeating the header rows or a grand total, and `result.meta.pivot` (`rows`, `columns`) says how big the grid is. `cache: { duration }` is how old a cached result it accepts, overriding the app's default: `'0s'` for a query that must always be live. |
| `app.createFilter(name, decl)` | Declares a filter. See [Filter](#filter). |
| `app.createDateDrill(name, { default?, label? })` | Declares a date grain switch. See [Date drill](#date-drill). |
| `app.mapControl(control, query, { field, aggregation? })` | The control conditions `field` of `query`. Returns the mapping; `mapping.remove()` takes it out. |
| `app.mapCrossFilter(fromQuery, toQuery)` | Rows selected in `fromQuery` filter `toQuery`. Returns the edge; `edge.remove()` takes it out. |
| `await app.execute()` | Runs every query whose inputs changed, and every query whose last run failed: it is also the retry. Resolves `{ succeeded, failed }`, never rejects. |
| `await app.refresh()` | Re-runs every query with its current inputs, whether or not they changed, and a paged query from its first page, on the warehouse rather than from the cache. The host has a Refresh command that does this for the reader, so a page needs no refresh button of its own. |
| `app.subscribe(fn)` | Calls `fn` on any change in the app or its entities. Returns an unsubscribe. An exception `fn` throws is logged to the console and stops nothing else: the queries and the other listeners carry on. |
| `app.hasChanges` | The next `execute()` has something to apply (a changed control or selection, an edited, new or unlinked query). Use it for an "Apply" button. |
| `app.selection` / `app.clearSelection()` | The current cross-filter selection. |
| `app.abort()` | Cancels in-flight queries. |

### Names

- **A name starts with a letter, then has only letters (a to z), digits, `_` and `-`, up to 100
  characters:** `revenue_by_month`, not `Revenue by month` or `sales.trend`. The same goes for an
  app's `name`. In a builder that makes a name from what the reader types, make the name yourself
  (`chart_1`) and keep the reader's text as the title it shows.
- **Names are unique per app** across queries and controls.
- **A page with several apps gives each its own `name`,** and only one can leave it out:
  `Anfra.createApp({ name: 'builder' })`, or `"name": "dashboard"` in the app declaration. A page with one
  app needs none. `app.name` reads it, and is `''` for the app without one.

### Changing the app while it runs

A dynamic app (a chart builder whose reader drags fields, a dashboard builder whose reader adds,
edits and deletes widgets) made with `createApp()` can change what it declared at any time, including after `execute()`:

- **Add**: `createQuery`, `createFilter`, `createDateDrill`, `mapControl`, `mapCrossFilter`.
- **Edit in place**: `query.update({ dataset?, aql?, pageSize?, cache?, sort? })`,
  `filter.update({ field?, dataset?, type?, suggestedOptions?, label?, default? })`,
  `dateDrill.update({ label?, default? })`. The entity keeps its name and its edges.
- **Remove**: `query.remove()`, `filter.remove()`, `dateDrill.remove()` take their edges with them;
  `mapping.remove()` and `edge.remove()` take one edge. An edge never changes: to change one,
  remove it and map again.

Nothing runs until the next `app.execute()`, so edit, then call `execute()` once.

A name is an entity's identity and never changes: name what a reader builds with a stable id
(`widget-7f3a`), and keep the title the reader sees in your own markup.

What to handle:

- `update` is checked as `create…` is, and throws a `ValidationError` without changing anything.
  Moving a query to another dataset throws while a cross-filter would span two datasets: remove
  those edges first.
- A new `aql` or `dataset` clears the query's sort: pass `sort` to keep one.
- A filter's new `field`, `dataset` or `type` resets its condition and drops loaded suggested
  options: call `loadSuggestedOptions()` again, and remap it if its queries should filter another
  field.
- A removed object throws on any call: drop it, its `subscribe` and its markup together.

### Mappings are explicit

Nothing is wired for you. A filter on `users.region` affects no query until you name each query it
should reach: in its `appliesTo`, or with `mapControl(region, query, { field: 'users.region' })` in an
imperative app. The mapped
field need not be selected by the query. With `aggregation` (`'sum'`, `'avg'`, `'count'`,
`'count distinct'`, `'min'`, `'max'`, …) the condition applies to the aggregate, and anfra puts it
in the query's `having`: a "revenue over 1000" filter is
`mapControl(minRevenue, byRegion, { field: 'orders.amount', aggregation: 'sum' })`. A mapping onto
a bare dataset metric is an aggregate condition too.

## Query

| Member | Does |
| --- | --- |
| `query.state` | `'idle' \| 'executing' \| 'success' \| 'error'` |
| `query.result` | `{ columns, rows, meta: { numRows, page?, pageSize?, hasMore?, pivot? }, debug? }` (`page`, `pageSize` and `hasMore` only for a paged query, `pivot` only for a paged pivot), or `undefined` before success. Kept while re-executing, so you can render stale data under a spinner. For a paged query, `rows` and `numRows` count the pages loaded so far, not the whole result, and `debug` describes the latest page's request. |
| `query.error` | The error when `state === 'error'`. |
| `query.setSort([{ field, direction }])` | Sorts by a result column `name`. `[]` restores the AQL's own sort. Re-run with `execute()`. |
| `query.setPageSize(n)` | Changes how many rows a page has, for a "rows per page" picker: a whole number of at least 1. The next `execute()` gets the first page at that size, with the sort kept. |
| `await query.execute({ force? })` | Runs this query alone, with the inputs the app last applied, when its own sort or the timezone changed or its last run failed; with `force`, whatever changed, and a paged query from its first page. Applies none of the reader's pending control or selection changes: `app.execute()` applies those, for every query. Resolves `{ succeeded, failed }`, never rejects. For one block's own refresh or retry. |
| `query.hasMore` / `await query.fetchMore()` | Appends the next page. Unlike `execute`, `fetchMore` rejects on failure. A query with no `pageSize` has no more pages: `fetchMore` rejects with a `ValidationError`. Each page is a query of its own, and a re-execute starts again from page 1, so sort a paged query down to a unique field, or rows can repeat or go missing between pages. |
| `query.select(rows, { fields? })` | Sets the app's selection from rows of this query. `fields` (result column aliases) limits which columns become conditions. See [Cross-filtering](#cross-filtering). |
| `query.selectedRows` | This query's rows that are currently selected, for highlighting. |
| `query.annotations` | What plugins say about the current result (a flagged row, a target line, a forecast), for the chart to draw. Empty until a plugin sets some. See [annotations.md](annotations.md). |
| `await query.export(options?)` | The `export` plugin, where installed: downloads the query's whole result as a file for the reader. See [plugins/export.md](plugins/export.md). |
| `query.abort()` | Cancels this query's in-flight request. |
| `query.update(changes)` / `query.remove()` | Edits the query in place, or takes it out with its edges. See [Changing the app while it runs](#changing-the-app-while-it-runs). |
| `query.subscribe(fn)` | Change listener for just this query. |
| `query.locate()` | Scrolls to the elements marked `data-anfra-query` with this query's name and shows them for a moment. See [Structure](#structure). |
| `await query.inspect({ tab? })` | Opens the host's Inspect panel at this query, for a button of your own. Call it from a click. See [Opening the panel at a query](#opening-the-panel-at-a-query). |

### Result shape

```js
query.result.columns // [{ name, fieldName, modelId?, label, adhoc, isMeasure, aggregation?, models?, expression?, semantic_type, arrow_type, db_type }]
query.slots          // { x, series, rows }: those columns by what each does in the chart, as its element declares. See Slots
query.result.rows    // [{ month: '2026-01-01', total: '1234.5' }, ...]
```

- Row keys are the **aliases your AQL declared** (`month`, `total`), matching `column.name`.
  A field you give without an alias is keyed `model->field` (`orders->status`), in the row and in
  `column.name`, so alias every field. `column.fieldName` is the underlying field, which you only
  need for debugging.
- A measure's column also says which models it aggregates (`models: ['orders']`) and its AQL as
  your query wrote it (`expression: 'sum(orders.amount)'`). A dimension has neither.
- Values are raw, never formatted. Format numbers and dates yourself (`Intl.NumberFormat`,
  `toLocaleDateString`). Log `rows[0]` on first success to confirm the value types rather than
  guessing.
- **Every number arrives as a string**, with every digit: `"9007199254740993"`, `"97537.24"`, and
  a float's `"NaN"`, `"Infinity"` or `"-Infinity"`. Dates arrive as ISO strings
  (`"2025-06-01T00:00:00Z"`), `null` as `null`.
- **Decide by `column.semantic_type`, never by `typeof`**: `number`, `text`, `date`, `datetime`,
  `truefalse`, `json`, `bit` (a true or false stored as a bit: `true`/`false`, or `"1"`/`"0"`), or
  `unknown` (a type AML gives no meaning yet).
- **Display** a number with `Intl.NumberFormat`, which formats the string as it is:
  `money.format(row.revenue)`.
- **Compute, chart or sort** with `Number(v)`. Never do arithmetic or `<` on the strings: `"1" + 2`
  is `"12"`, and `"10" < "9"` is true. Check for `null` first, since `Number(null)` is `0`.
  `Number(v)` keeps every digit of a `floating_point` column (`column.arrow_type.type`). An `int`
  with `bit_width` 64, or a `decimal`, can lose digits past about 15 significant digits: keep an
  ID as its string, and compare IDs with `===` on the strings.
- **Exact arithmetic**: prefer computing it in the query, as an aggregate or a metric (`sum`, `avg`,
  a ratio), which the database computes with every digit. Only when it must happen in the
  browser, give the string to a decimal library instead of `Number(v)` (`new Decimal(row.revenue)`
  with decimal.js or big.js), or to `BigInt` for whole numbers (`BigInt(row.id)`; its division
  drops the remainder).
- `column.label` is a display label; prefer it for axis and header text.
- `result.debug` has `executedAt`, `executedSql`, `fromCache`, and for an AQL query `executedAql`: your AQL
  with the reader's filters, sorts and date drills applied — the first thing to log when a
  control seems to do nothing.

## Structure

A definition can mark its parts in its HTML, so the Inspect panel in `anfra serve` shows them as
a tree (hover to see one on the page, click to scroll to it, Pick to go from the page to the tree),
and so an author can hand an agent a handle for one. Mark every part the app renders; it costs one
attribute each.

```html
<main data-anfra-container="page" data-anfra-label="Overview">
  <div data-anfra-container="controls" data-anfra-label="Controls">
    <label data-anfra-block="region-picker" data-anfra-control="region">…</label>   <!-- a block drawn by a control -->
  </div>
  <div data-anfra-container="kpis">
    <div data-anfra-block="revenue" data-anfra-query="totals">…</div>   <!-- a block drawn by a query -->
    <div data-anfra-block="orders"  data-anfra-query="totals">…</div>   <!-- the same query, another block -->
  </div>
  <section data-anfra-block="trend" data-anfra-label="Revenue over time">
    <div id="trend-chart" data-anfra-query="trend"></div>               <!-- the chart the query draws -->
    <select data-anfra-control="grain"></select>                        <!-- and its control, in the same block -->
  </section>
</main>
```

| Attribute | On | Means |
| --- | --- | --- |
| `data-anfra-container="<id>"` | any element | A container: holds anything. |
| `data-anfra-block="<id>"` | any element | A block: the smallest thing a reader sees as one. Holds no container or block. |
| `data-anfra-label="<text>"` | a container or block | Its display name in the tree. Optional. |
| `data-anfra-query="<name>"` | any element | This element is drawn by that query. Several names space-separated. On a block's own element it means the block is drawn by it. |
| `data-anfra-control="<name>"` | any element | The same, for a filter or date drill. A control lives in a block like a query does: its own block when it stands alone, or the block of the chart it belongs to. |
| `data-anfra-annotations="<kinds>"` | an element marked `data-anfra-query` | The annotation kinds the chart draws (`mark line`), or `off`. The SDK shows a badge for the kinds left out. See [annotations.md](annotations.md). |
| `data-anfra-slots="<slots>"` | an element marked `data-anfra-query` | What each dimension does in the chart (`x: month; series?`), for the chart's code and for plugins. See [Slots](#slots). |
| `data-anfra-render="skip"` | any element | Left out of every [picture](plugins/render.md), with what it holds: a download button, a spinner. |

- Names are the ones the queries, filters and date drills are declared with. For an app with
  a `name`, write that first (`builder/trend`); `trend` alone is of the app without one.
- Ids are required and unique per kind in the document.
- Every query and control marker sits in a block, or on a block's own element. A control that
  stands alone (a filter in a toolbar) gets a block of its own; a control that belongs to one chart
  (a grain switch in a chart's header) goes in that chart's block.
- The markup is optional and partial. A mistake (an
  unknown name, a duplicate id, a block inside a block) is shown on the node in the tree, never
  thrown. Elements added later (a table drawn on the first result) appear once they exist.
- `query.locate()` and `control.locate()` scroll to the elements marked with that entity and show
  them for a moment, for a "find on page" button of the app's own. They return `false` when
  nothing is marked yet, and never throw.

### Slots

`data-anfra-slots` says what each dimension does in the chart, by its alias. Each slot is written
`slot: column`, and slots are separated by `;`. Leave measures out: the result marks its own.

| Slot | Holds |
| --- | --- |
| `x` | The dimension whose groups are side by side: an axis's categories or dates (also on horizontal bars), a pie's slices. |
| `series` | The dimension that splits each group by colour. `series?` when the chart also draws without one. It names no column when your query has none for it. |
| `rows` | A table's dimensions. `rows+`, with no names, when the table draws any number of them. |

```html
<div data-anfra-query="byCountry" data-anfra-slots="x: country"></div>
```

Draw from the slots, with `query.slots`, not from the aliases. A reader may swap a column for another
field, or add one ([plugins/breakdown.md](plugins/breakdown.md)), and the chart then follows:

```js
const { x, series } = byCountry.slots; // series is undefined while it is empty
const names = byCountry.result.rows.map((row) => row[x.name]);
title.textContent = `Revenue by ${x.label.toLowerCase()}`;
```

- `x` and `series` are columns of `query.result.columns`, or `undefined`. `rows` is a list of them.
- **Use a column's `name` only to read rows, its `label` to show, and its `modelId` and `fieldName` to
  know what it holds.** After a swap, the column named `country` may hold cities.
- Read `query.slots` each time you draw or handle a click, once there is a result. Don't keep a column
  from an earlier one.
- The marked element must be on the page by then. Without it, or without slots on it, `query.slots` is
  empty and the console says so.
- Declare only what the code does. Write `series?` or `rows+` only when the chart really handles it,
  because the reader is then offered it.
- A slot takes any kind of field. If the chart can draw only some, list them: `x(date): month`. The
  kinds are `category` (text and true/false), `date` and `number`.
  [plugins/breakdown.md](plugins/breakdown.md#let-readers-split-a-chart-or-add-columns) shows how.
- When several elements draw one query, give each the same `data-anfra-slots`. Otherwise none count.
- A mistake shows in the console and on the element's node in the Inspect panel. Nothing is thrown, and
  the chart's other slots still count.

**Handles.** A user who has picked a node in the panel may paste its handle into a request:
`[Revenue over time](data-anfra-block="trend")`, or just `data-anfra-block="trend"` when the
node has no label. The part in parentheses is the attribute as written in the file: search the
definition for it to find the element the user means, then change that element and what draws it.

## Filter

```js
// In an imperative app. A declarative one has the same keys, and region is app.controls.region.
// Field-backed: suggested options come from the field's values, as the reader may see them.
const region = app.createFilter('region', { dataset: 'sales', field: 'users.region', label: 'Region' });
await region.loadSuggestedOptions();  // or loadSuggestedOptions('ap') to search: [{ value: 'APAC' }, …]
region.suggestedOptions;              // the same list, after it loads

// Manual: you supply the type, and the options your UI offers, if any.
const tier = app.createFilter('tier', { type: 'string', suggestedOptions: [{ value: 'Gold' }, { value: 'Silver' }] });
```

**Suggested options don't limit a filter.** They're what your UI offers, such as a dropdown's
items, but a reader's condition may hold any value, with any operator. `options`, a list of bare
values, and `loadOptions()` are the old names: they still work, and log a deprecation warning.

Always pass `dataset:` alongside `field:`. It is only optional when the app lists exactly one
dataset.

A filter, like a date drill, has `locate()` too: see [Structure](#structure). It has `inspect()`
too: see [Opening the panel at a query](#opening-the-panel-at-a-query).

Set a filter's value with a **condition**, then call `execute()`:

```js
region.setCondition({ operator: 'is', values: ['APAC', 'EMEA'] });  // IN list
region.setCondition({ operator: 'is', values: [] });                // no filter
region.reset();                                                     // back to the declared default
```

Read a filter's value back instead of keeping your own copy, which drifts from the control:

| Member | |
| --- | --- |
| `filter.condition` | The value now set, `{ operator, values, … }`: what the next `execute()` applies. |
| `filter.appliedCondition` | The value its queries last ran with; `undefined` before the first `execute()`. |
| `filter.isDirty` | `condition` differs from `appliedCondition`. |
| `filter.subscribe(fn)` | Calls `fn` whenever its value changes, by the reader's input or by `setCondition()`/`reset()` from code. Returns an unsubscribe. |
| `filter.update(changes)` / `filter.remove()` | Edits the filter in place, or takes it out with its mappings. See [Changing the app while it runs](#changing-the-app-while-it-runs). |

For example, highlight the row a filter is focused on by reading `region.condition.values` in the
render function, and let a row click call `region.setCondition(…)` then `execute()`.

Useful operators by type (the full list is in the SDK's `Operator` type):

- any: `is`, `is_not`, `is_null`, `not_null`
- string: `contains`, `does_not_contain`, `starts_with`, `ends_with` (all case-insensitive)
- number: `greater_than`, `less_than`, `between` (`values: [lo, hi]`). A number filter's values are strings, as results give them: `values: ['100']`. A JS number throws, since it may already have lost digits.
- date: `between` (`['2026-01-01', '2026-03-31']`), `before`, `after`, `last`/`next`
  (`values: [7], modifier: 'day'`), `matches` (`['last 3 months']`, an AQL date phrase)
- boolean: `is_true`, `is_false`

`matches_user_attribute` and the `transform_pop_*` operators are not supported on anfra; a query
they reach fails with a `validation_failed` error, its violation at `input.filters[N].operator`.

A condition with no values (or `operator: 'none'`) sends nothing: the query runs unfiltered. Give a
filter a starting value with `default: { operator, values }`.

## Date drill

```js
const grain = app.createDateDrill('grain', { default: 'month' });
app.mapControl(grain, trend, { field: 'orders.created_at' });
grain.setGrain('week'); // 'year' | 'quarter' | 'month' | 'week' | 'day' | 'hour' | 'minute'
```

anfra finds every dimension of the query built directly on that exact field and redraws it at the
grain, so:

- Map to the **field reference** (`orders.created_at`), never the dimension's alias. A field no
  dimension is built on fails the query with a `validation_failed` error, its violation at
  `input.dateDrills[N].field`.
- The dimension must be **aliased**, and can be the raw field (`period: orders.created_at`) or
  already truncated (`period: date_trunc(orders.created_at, "month")` or
  `period: orders.created_at | month()`); the drill overrides any of them. A computed dimension
  that merely uses the field is left alone.
- The row key stays the alias whatever the grain, so give it a grain-neutral name like `period`.

## Cross-filtering

```js
app.mapCrossFilter(byRegion, trend);                    // one direction
app.mapCrossFilter(trend, byRegion);                    // add the other if both should drive

chart.on('click', (p) => {
  const row = byRegion.result.rows[p.dataIndex];
  const selected = byRegion.selectedRows;
  byRegion.select(selected.includes(row)
    ? selected.filter((picked) => picked !== row)
    : [...selected, row]);
  app.execute();
});
```

- `query.select(rows)` replaces the selection with the full array. Pass multiple rows together;
  the click handler above toggles each row in or out. `query.select([])` clears the selection.
- Conditions are **ANDed within each row, ORed between rows**: `(A and B) or (C and D)`.
  Selecting `(APAC, Aug 2025)` and `(EMEA, Oct 2025)` preserves those pairs rather than matching
  every combination of the two regions and months. Selecting Aug 2025 and Oct 2025 on a monthly
  chart includes those two months, leaving September out. The SDK builds the conditions from the
  selected rows and the applied date grain.
- Pass **row objects from `query.result.rows`**, never rebuilt objects: the SDK reads the dimension
  values off them.
- Only dimension columns become conditions; measures and query-local expressions are skipped. A
  dropped expression column sets `app.selection.lossy` and logs a warning.
- `query.select(rows, { fields: ['region'] })` narrows the conditions to those result column
  aliases (dimensions only). Naming a measure, a query-local expression or an alias missing from
  the last result throws a `ValidationError`.
- One selection per app: selecting in another query replaces it. The source query is never
  filtered by its own selection, so its `result` is the same object after a click. Use
  `query.selectedRows` to dim the unselected marks, and restyle the chart in place: a render that
  rebuilds the series on every change (ECharts' `replaceMerge`, or `clear()` then `setOption`)
  replays the chart's entry animation each time the reader clicks. Rebuild only when `result`
  changed.
- Both queries must use the same dataset. No self-edges.
- Clear with `app.clearSelection(); app.execute();`.

## The menu on the page

The host and its plugins can offer a menu on the page's content, such as "View underlying data"
on a chart's point. A right-click on a marked block (`data-anfra-block`) opens it with no code. For
a chart's points, report the right-click yourself with the rows under the pointer, as for
`select`:

```js
chart.on('contextmenu', (p) => {
  // The DOM event, the row, and the measure the point shows: each series' id is its measure's
  // column name (`series: [{ id: 'revenue', ... }]`).
  byRegion.menu(p.event.event, byRegion.result.rows[p.dataIndex], { measure: p.seriesId });
});
```

- `query.menu(event, rows, { fields, measure })` returns whether a menu opened; when none would
  (nothing is offered), it does nothing and the browser's own menu shows. Pass `result.rows`
  objects, as for `select`; `fields` narrows the dimensions the same way.
- `measure` names the result column of the measure the point shows, for a chart with more than one
  (a series per measure). Entries about one measure, such as "View underlying data", then show for
  that one alone; without it they show once per measure. It throws when the last result has no
  measure of that name.
- Your own right-click handler wins: one that calls `event.preventDefault()` keeps the host's menu
  away. Shift+right-click always gives the browser's menu.
- `data-anfra-menu="off"` on a block keeps the menu off it, for a block that uses right-click
  itself, such as a canvas the reader draws on.
- The menu, and any modal it opens, draw over the page in the host's theme. Don't style or hide
  them.
- The menu on a chart's point already offers "Inspect" where the host has its panel: it opens the
  panel at the point's query. Don't add your own menu entry for it. A block's menu offers no
  "Inspect": for a block with no chart menu, put a button on it that calls `query.inspect()`.

## Opening the panel at a query

The host's Inspect panel shows each query's rows, its AQL and what filters it. To let a reader
open it from the place they are looking at, such as a button on a chart, a trust badge or a "…"
menu of your own, call `query.inspect()` or `control.inspect()` from that element's click:

```js
document.querySelector('#trend .inspect-button').addEventListener('click', async () => {
  const opened = await byMonth.inspect();
  // false: no panel on this host. Leave the button as it is, or hide it.
});
```

- Call it only from a reader's click (or a key press). Called without one, such as on load or
  in a render, it opens nothing, resolves `false`, and reports a `call.inspect` problem that says
  it needs a reader's click.
- It resolves `true` when the panel opened, and `false` when the host has no panel to open. It
  never rejects for that, and the SDK draws no button of its own.
- A query opens on the panel's Data tab, which shows its rows, and a control on Queries, which
  shows what it filters. The host may choose other tabs. To pick one yourself, pass its full id:
  `query.inspect({ tab: 'inspect.queries' })` to show the query's AQL and requests. A tab the
  host doesn't have opens the host's own choice instead, and reports a `call.inspect` problem
  that names the tab.
- Calling it again while the panel is open brings the query into view again. It never closes the
  panel.

## Errors

Every error is the API's error document: branch on `err.scope` (who must act) and `err.code`
(what happened), never on `err.name` or the message.

| Field | |
| --- | --- |
| `scope` | `'user'`: the reader's input or rights refused it. `'client'`: the app's own code is wrong. `'server'`: the server or the host failed; nothing in the app fixes it. |
| `code` | What happened: one of the codes below, or the host's own. |
| `message` | Why, for a person. For a refused query it lists each diagnostic with its line. |
| `details` | Facts to act on, by code: `query_invalid`'s `diagnostics` (`message`, `line`, `column`), `validation_failed`'s `violations` (`field`, `message`), `result_too_large`'s and `page_too_large`'s limits. |
| `entity` | The query or control it concerns. |
| `requestId` | The id `anfra serve`'s log names the request by, where the full cause is. |
| `status` | The HTTP status, when the server answered one. |

| Code | Scope | When | What to do |
| --- | --- | --- | --- |
| `declaration_invalid` | client | Thrown synchronously while declaring (a `ValidationError`): unknown dataset, unknown filter field, a name that is taken or [not allowed](#names), a second app without a `name`, markup that names an app by its position (`1/trend`), invalid mapping, disabled capability. | Fix the declaring line it names. It surfaces as an uncaught error in the console. |
| `query_invalid` | user | Stored on `query.error`: anfra refused the query's AQL. | Read `details.diagnostics` (or the message); fix the AQL. |
| `validation_failed` | user | Stored on `query.error`: anfra refused part of the request a control or a cross-filter added (an unknown mapped field, an unsupported operator, a drill on a field no dimension is built on). `details.violations` names each entry (`input.filters[0].field`). | Fix that mapping or control. |
| `query_failed` | user | The query ran and its data source failed it. | Read the message; it is the data source's. |
| `result_too_large`, `page_too_large` | user | Too many rows or bytes: `details` holds the limit. | Aggregate, filter, or page (`pageSize`). |
| `forbidden` / `unauthenticated` | user | This reader may not see it / their session is gone. Not raised by a local `anfra serve`, whose reader sees everything, but a host that serves other people may. | Render "no access" or "sign in again", not a failure. |
| `dataset_not_listed_in_app` | user | The app used a dataset its `<meta name="anfra-datasets">` doesn't list. | Add the dataset to the tag. |
| `not_declared_in_app` | user | A declared app ran something its app declaration doesn't have, or code made a second app on a page that isn't [mixed](#both-in-one-page). | Declare the query, or map the control it names, or make the page mixed. |
| `app_declaration_invalid` | user | The app declaration has a mistake, so none of the page's queries run. | Fix the line it names. `anfra validate` lists every mistake. |
| `seeds_expired` | client | A declared app asked for more of a result from over a day ago. | Run it again, with `app.execute()`. |
| `invalid_request` | client | A call the app made wrong, which a plugin refused (`Anfra.lineage` with an empty list, `Anfra.render` of a missing block). | Fix the call it names. |
| `connection_failed`, `internal_server_error`, `call_failed` | server | The server could not be reached or failed, or the host failed the call (`call_failed`: its cause is in `anfra serve`'s log, as a `host.internal` line). | Show "couldn't load" with a Retry that calls `app.execute()`. |

Other codes are the host's own: treat them by `scope`. A query's error is stored on the query,
never thrown; `fetchMore`, exports and plugin calls reject with one.

One recipe for every block, in its render function:

```js
if (query.state === 'executing') showLoading();
else if (query.state === 'error') {
  const { code, scope, message } = query.error;
  if (code === 'forbidden') showNoAccess();
  else if (code === 'unauthenticated') showSignInAgain();
  else if (scope === 'server') showRetry(() => app.execute()); // reruns only the failed queries
  else showProblem(message);                                    // user or client: the message says what
} else if (query.result.rows.length === 0) showEmpty();
else draw(query.result);
```

Never throw from a `subscribe()` listener, and guard a library that may load late. What you don't
handle is still seen: every failed query (`call.query`), call you leave unhandled
(`call.fetch_more`, `call.export`), uncaught error or unhandled rejection (`app.uncaught`), and
listener exception (`app.listener`), and `inspect()` call the panel couldn't honor as asked
(`call.inspect`) is reported to the host, which on `anfra serve` lists it in the
panel's Problems and writes it to its log (see the skill's "Run and check it"). An error you catch
yourself (a `fetchMore` or export) is not reported: show it.
