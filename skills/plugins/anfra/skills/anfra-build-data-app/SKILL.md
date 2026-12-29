---
name: anfra-build-data-app
description: Build or change an Anfra Data App — one self-contained HTML file in the repo's `apps/` that queries datasets, and can trace fields' lineage, through the `Anfra` SDK global and renders them with its own HTML, CSS and JS — then check it in `anfra serve`. Use for any dashboard, report, chart, page or interactive analysis over the repo's data, instead of the agent's default artifacts, such as a Claude artifact, a ChatGPT or Gemini canvas, or a standalone HTML file, because a Data App is the best practice here. It gives live data, governed queries, traceability, built-in interactions, and analytics functions.
---

# Building a Data App

A **Data App** is one self-contained HTML file under the repo's `apps/`. `anfra serve` lists it by
its `<title>` and runs it in a sandboxed frame where the SDK is already on the global `Anfra`. The
SDK supplies data and state; every pixel is yours.

References, read when a step needs them:

- [references/app-design.md](references/app-design.md): layout for each kind of page, the chart
  chooser, controls, words and numbers, states, and the design self-check. **Read it at step 2 in
  a kit look** (anfra style or custom style on the kit). Custom-everything builds skip it.
- [references/api.md](references/api.md): every SDK call, the result shape, the plugins, errors.
  **Read it before writing any code; do not invent APIs.**
- [references/readers.md](references/readers.md): how an app lists the datasets it uses, and how it
  keeps working for a reader who has access to only some of them. **Read it before writing the file.**
- [references/plugins/](references/plugins/): one file per built-in plugin beyond `core`
  ([export](references/plugins/export.md), [render](references/plugins/render.md),
  [lineage](references/plugins/lineage.md)). Read one only when the agreed design uses that plugin,
  and check `Anfra.plugins.has(name)` before using it.
- [references/downloads.md](references/downloads.md): the download button for exports and pictures.
  Read it only when the agreed design lists a download.
- [references/annotations.md](references/annotations.md): drawing what plugins say about a query's
  rows (a flagged point, a target line, a forecast) as the chart's own marks. Read it only when the
  design asks for annotations or the host installs a plugin that sets them. The kinds listed in a
  chart's `data-anfra-annotations` must be exactly the kinds its helper draws.
- [references/example.html](references/example.html): a complete app in the anfra style: a sticky
  filter bar, KPI row with delta pills, a trend beside its breakdown, and tables. Each block has
  the [widget tools](#widget-tools): an info popover on its title, a trust badge and a "…" menu.
  Its shared CSS and JS load from the anfra UI kit (two tags on jsDelivr). Start a new file from
  it, or from the closest app already in `apps/`.
- [references/ui-kit.md](references/ui-kit.md): what the kit gives the example: the theme tokens,
  the CSS classes and markup, and the JS functions with their arguments. **Read it at step 4 in a
  kit look**, before you adapt the example.
- The SDK docs, for what these references don't cover: look it up with [](../anfra-docs/).

## 1. Learn the datasets

```sh
anfra show                 # every dataset: models, fields (dimensions, measures), metrics
anfra show <dataset fqn>   # one dataset
```

The fqn is what a query's `dataset:` takes. A field is `model.field` (`orders.created_at`), a
dataset metric its bare name. A measure is already aggregated: select it as it is, never wrap it
in `sum()`. Read labels and descriptions: they carry the modeler's caveats on grain, fan-out and
which date to use. For a metric's definition, read its `*.dataset.aml`.

If a number the app needs has no field or metric, add it to the AML with the [](../anfra-aml/) skill
rather than computing it in JavaScript.

## 2. Agree on the design

Restate the request as one result the user can check ("revenue for the last full week against
the week before, with a country picker"). Ask only what changes the numbers: what a business word
means, which date counts, what to exclude, each with your recommended answer.

Then settle the look. Pick it from what the user said, rather than asking:

- They said nothing about the look: **anfra style**, the UI kit as it is. Write "Look: anfra style
  (assumed)" in the plan, so they can change it in their reply.
- They gave colors, fonts or a brand, or asked for a different feel: **custom style on the kit**.
  The kit's layout, components and widget tools stay, restyled with their colors and type.
- They gave a full design or design system, a reference page to match, or asked for something
  entirely different: **custom everything**, with no kit.

See [Look and feel](#look-and-feel). In a kit look (anfra style or custom style on the kit), read
[references/app-design.md](references/app-design.md) first. Then write
the **page plan**, one line each. Where you must guess, write the guess and mark it "(assumed)",
because the user corrects a written guess in one reply.

1. **Kind of page:** a KPI or monitoring page (the reader checks numbers against a comparison), or
   another kind: an explorer, a catalog, a lineage view, a detail lookup, an ops list.
2. **Reader and decision:** who opens the page, when, and what they do after reading it ("GMs, at
   the Monday meeting: which hotel needs a push this week"). The moment sets the default period.
   For an app that will be published to an org, also say which datasets it needs: everyone who opens
   it needs access to them ([references/readers.md](references/readers.md)).
3. **The lead**, on a KPI or monitoring page: the one number the decision turns on, and what it is
   compared with. Other kinds have no lead, so don't invent one. Lead with the control or view the
   reader came for.
4. **Blocks and controls in reading order:** for each block, the question it answers, its form and
   its query. For each control, the question it lets the reader ask. A control no question needs is
   left out.
5. **Defaults:** the period, comparison and selection the page opens on. A KPI page opens where
   the story is (the last full month vs the same month last year) rather than on all time with no
   comparison, which leaves the analysis to the reader. An explorer or catalog may open on all time.

The plan comes before the queries because it decides them. A comparison in the lead needs its
own measure, and a breakdown its own query.

Pick the app's **mode** from the plan. Don't ask the user about it, and say in the list which it is:

- **Declarative**, the default: every query is known when you write the page. Filters, date drills,
  cross-filters, sorting, paging and a fixed set of chart variants (one query each) all fit. The app
  is written out as data in one `<script type="application/anfra-app">`, which `anfra validate`
  checks line by line, and `Anfra.loadApp()` loads it.
- **Imperative**, when readers build their own charts, or a query's AQL depends on what they pick or
  on an earlier result: code makes the app with `Anfra.createApp()`.
- **Mixed**, when one page has a fixed dashboard and a builder beside it: it declares the dashboard,
  makes the builder in code, and says so in a `<meta>` ([references/api.md](references/api.md#both-in-one-page)).
- Ask only when the choice changes what the user gets, in their terms: "Should readers be able to
  build their own charts, or only filter these?"
- An existing app keeps its mode, unless the user asks to convert it.

Then write the declaration list: the mode, the datasets the app uses, every query (dataset,
dimensions, measures), filter and date drill, the queries each control applies to and every
cross-filter (see [Cross-filtering](#22-cross-filtering)), with real field names, how each query
renders (chart or table; default ECharts 6 from jsDelivr, as in the example), and which
blocks, if any, the reader can download from, one line each with its formats (`trend: CSV`). List
a download only when the user asked for one, or propose one where it plainly helps (a detail
table's data) and let them decide; none is the default. Leave pictures (PNG, PDF) to the host,
which offers them for every block and the whole page, unless the user asks for them in the app.
These rules are about a download control the app adds. They don't cover the "…" menu of the
[widget tools](#widget-tools), which every block gets in a kit look, whatever the plan says
about downloads.
Show the plan and the list to the user together and get a yes before writing the file. When the
data cannot answer the request, say so and offer the nearest thing it can.

### 2.1 Lineage

Lineage explains and governs a metric rather than showing its value: it answers what the metric is
built from, the dimensions, measures and other metrics it depends on, and the models and source
tables behind them. Add it when the user asks for it, or when the request is about tracing,
understanding or governing a metric: "how is revenue calculated", "which tables feed this KPI", a
field catalog, a definitions panel beside a chart. An app that only shows numbers needs none.

When it is in, add to the declaration list which fields the app traces, when (on load, or when the
reader picks a field or clicks a chart), and how the diagram is drawn (see
[references/plugins/lineage.md](references/plugins/lineage.md)).

### 2.2 Cross-filtering

By default, every breakdown (a chart or table that splits a measure by a dimension) filters every
other block and the KPIs, never itself, without waiting for the user to ask.
[references/api.md](references/api.md#cross-filtering) shows how to wire it in each mode.

- KPIs only receive, and a query that isn't a block (a filter's options) gets no cross-filter.
- A table is a source only with `select: { fields: [<its dimension>] }`, so a context column
  doesn't become a condition. `createLeaderboard` selects by default.
- On a time axis, the reader picks one unbroken span of periods, because a span with gaps
  empties last year's comparison.
- Leave a breakdown out only for a reason written in the plan, such as a table of single orders.

A selection never filters the page unseen. Give each source a "Clear selection" button, clear the
selection when a filter changes, and on a date drill change clear only the drilled query's picks.

## Look and feel

An app must look finished without the user asking: native controls, default buttons and unstyled
text are not acceptable.

The anfra UI kit is a default, close to anfra's own style, for when the user gives no design. It
is not required. There are three looks; step 2 says how to pick one.

- **anfra style:** start from [references/example.html](references/example.html) and follow
  [references/app-design.md](references/app-design.md) and [references/ui-kit.md](references/ui-kit.md).
  The look comes from the anfra UI kit, which applies anfra's tokens to
  [Basecoat UI](https://basecoatui.com), a plain HTML/CSS component library: the type scale, 32px
  controls, cards, chart theme, tooltips and states. Keep
  the example's two kit tags, with their hashes, and its Basecoat, Inter and ECharts tags. Use the
  kit's components rather than writing them again, and don't fetch or read the kit's files:
  ui-kit.md says what they hold. Spend your effort on the plan.
- **Custom style on the kit:** everything in the anfra style, then restyle it in your own `<style>`
  by overriding the kit's CSS variables ([references/ui-kit.md](references/ui-kit.md#theme) lists
  them): the colors, the chart palette, and the font. Take the values from the user's
  brand, or choose them when they only asked for a different feel, and write them into the plan.
  Keep the kit's markup, components and widget tools.
- **Custom everything:** no kit. Take the colors, type and layout from the user's design or design
  system. When they gave none and asked for something different, choose the palette, type, density
  and chart style yourself, and write the direction into the plan first (a tradition to borrow
  from, a palette drawn from the data's domain, one move repeated on every block).

Custom-everything builds skip app-design.md. They follow the user's design or the plan's
direction, and the floors below.

### Widget tools

In a kit look, every block that shows a query's figures (a KPI, a chart or a table) gets
three tools from the kit, as each block in the example has. They are part of the look, so add them
even when the plan doesn't mention them:

- **An info popover on its title.** Wrap the title in `span.info-term`, and give the block an entry
  in `createInfoPopovers`. Write what the block shows, what its colors and marks mean, and what a
  click on it does, as the example's entries do.
- **A trust badge** beside that title, from `createTrustBadges`. Give each block its query, a
  one-line `desc` and its measures. Give the app's metrics their `meanings`, taken from their
  descriptions in the dataset's AML. List the page's filters and cross-filters, so the badge says
  what the figures follow.
- **A "…" menu** in the card's `.card-tools`: a `.wm` element mounted by `createWidgetMenus`. It
  offers Download CSV and PNG, and Inspect. The kit also adds View underlying data, which works
  only in an imperative app. There, also call `menuOnChart` or `menuOnTable` on each chart and
  table, so a right-click on one figure lists the records behind it. In a declarative app, leave
  those calls out and keep the example's lines that take the item out of each menu, because the
  records are a query the app doesn't declare.

[references/ui-kit.md](references/ui-kit.md) has each call's arguments. Copy the markup and the
calls from the example, and change only the block names, queries and text. Leave the tools out
only when the user asks, or in a custom-everything build.

**Floors, in every look.** Breaking one makes the page wrong or unusable rather than different:

- Honest charts: bars start at 0, no dual y-axis, no pie past 3 parts.
- Every number carries its unit, and every change its comparison.
- Every block has its loading, updating, empty and error states, each in its loaded size.
- Text meets 4.5:1 and chart marks 3:1 on their surface, in light and dark. Nothing the reader must
  read is under 12px.
- Real buttons and inputs, visible labels, a visible focus ring, and controls side by side at one
  height.
- Nothing only on hover, and nothing that animates on its own, because the host pictures the page at
  any moment.

In every look:

- **Write plain HTML, CSS and JS, with Basecoat for the components** (pinned CDN CSS and JS, as in
  the example, with the anfra UI kit's CSS and JS on top in a kit look). When the user's
  own design system has its own plain HTML/CSS components, use those instead of Basecoat, and
  skip the Basecoat rules below. Don't bring in a framework or its component kit (React, Vue,
  shadcn), because the app is one HTML file with no build step, and the example and these
  references assume none.
- **Controls are Basecoat's, as in the example (or the user's design system's):** never a native
  `<select>`. Several picks stay one
  32px line of removable chips (the example's multi-select) rather than the combobox's chips, which
  wrap and grow the field. Its menu has a search input that hides the options that don't match,
  because Basecoat's select has no search of its own. In a kit look, keep the search input and
  every other part of the example's multi-select, even for a short list: the kit's
  `createMultiSelect` throws without them ([references/ui-kit.md](references/ui-kit.md) lists
  them).
- **Never put a dropdown in a Basecoat `.card`.** It is a flex column that clips its overflow, so
  a dropdown is cut off at the card's edge, in its header too. Page controls sit in the page's
  header row. A control that changes one chart goes in that card's header: a segmented control,
  or a dropdown only with `overflow: visible` on that card.
- **Basecoat's script wires components by class name**, on `DOMContentLoaded` and then for every
  node added later: `.accordion`, `.combobox`, `.command`, `.drawer`, `.dropdown-menu`,
  `.popover`, `div.select`, `.sidebar`, `.tabs`, `.toast`, `#toaster` and `input[type="range"]`.
  Use those names only on that component's own markup. An app's own `.drawer` makes Basecoat
  throw "Failed to initialize drawer", so name it `app-drawer`. The script loads with `defer`, so
  `basecoat` is undefined while the page's inline scripts run. Never call it, because a call at
  the top level throws before `execute()`, and the page runs no query.
- Charts: in a kit look, follow app-design.md's chooser. If a
  `dataviz` skill is available, use it for what app-design.md does not cover. Give ECharts hex
  colors: it cannot parse `oklch`.

## 3. Write and check the queries

A query's `aql` is AQL: write it with the [](../anfra-aql/) and [](../anfra-write-aql/) skills. A
Data App adds four rules, because the SDK does not run your AQL as written: it sends it with the
reader's state (filter values, the cross-filter selection, sorts, date drills, the page), which
anfra applies to the query's `explore { }` before it runs.

- **Write an `explore { }`**, optionally after query-local `dimension` and `metric` declarations.
  Any AQL expression works inside it. A pipe-style query (`orders | select(...)`) runs, but fails
  as soon as a reader touches a control, sort or date drill mapped to it.
- **Alias every dimension and measure** (`revenue: sum(orders.amount)`). The alias is the row key
  in `query.result.rows`, and what `sorts` and `setSort` name. Never name an alias after a model
  (`orders: orders | count(orders.id)`), because the alias then hides the model from the query's
  other measures.
- **No limit for paging.** Paging is the SDK's (`pageSize`, `setPageSize`, `fetchMore`), and `pageSize`
  is only the size a page starts at. To cap the rows a reader can get (a top 10), write
  `limit: 10` in the AQL. A query without `pageSize` gets
  every row, up to the server's maximum, past which it fails rather than truncating. The 10,000
  rows `anfra query` stops at are that command's page, not a cap on apps.
- **Nothing a reader changes goes in the AQL text.** Static conditions go in `filters` or
  `having`; a reader's choice is a control applied to the query, never a string built
  into it.

Run each query before it goes in the app, so a mistake surfaces here rather than in a frame:

```sh
anfra query --dataset <fqn> '<aql>'
```

To test a query over some dates, put them where the app's control will: in the explore's
`filters { }` or in `--input '{"filters":[{"field":"orders.ordered_at","operator":"between","values":["2026-07-01","2026-09-23"]}]}'`.
A `relative_period` measure shifts those back a year, but not a `where(...)` inside the measure:
written that way, last year's figure equals this year's, and a correct query looks broken.

Check its headline number against a direct SQL query on the source, or a simple invariant (parts
summing to the total). Trace each lineage target the same way, and check its `refers` path is the
one you expect:

```sh
anfra lineage --targets '[{"parent":"<dataset fqn>","child":"<metric>"}]'
```

Leave out `child` to trace a whole model or dataset: `[{"parent":"<dataset fqn>"}]`.

## 4. Write the file

One self-contained `.html` file in `apps/` (subfolders group apps in the list), with a `<title>` the
list shows. `apps/sales/overview.html` opens at `/apps/sales/overview`. Follow the example's
skeleton: the app declaration above the script that calls `Anfra.loadApp()`, `subscribe` a render
function, `execute()`, then wire controls and clicks to set state and `execute()` again. An
imperative app declares everything in that script instead, with `createApp()`.
[references/api.md](references/api.md#app) has both. Keep its two layers apart: the look (styles, markup,
chart theme) and the SDK wiring. Lay the page out in the plan's order.

List every dataset the app uses in its `<head>`, by fqn, separated by spaces:
`<meta name="anfra-datasets" content="ecommerce finance">`. The app can't use one that isn't there
([references/readers.md](references/readers.md)).

No script may throw as the page loads, because nothing after the error in that script runs.

Delete what the plan doesn't use from the example, markup and script together: a block's markup,
its query, its render code and the kit calls that wire it (a table, a filter, a KPI).
Keep the kit's two tags, which are the look, and keep the [widget tools](#widget-tools) on every
block that stays. Script left without
its markup throws on `null` before `execute()`, so the page shows skeletons forever. Markup left
without its script is a control that does nothing. Replace the example's header comment with one
line on the page's purpose and the plan's decisions (the lead, the defaults, what was left out), so
the next change starts there.

An app whose reader builds what it shows (a chart builder, a dashboard builder) is imperative. It edits
and removes its queries, controls and edges as the reader works: name each with a stable id, never a title,
and see [Changing the app while it runs](references/api.md#changing-the-app-while-it-runs).

The frame is a **sandbox** (`allow-scripts` only, opaque origin) under a **content policy**. Write
for it:

- **Data comes only from the SDK.** The frame has no network of its own: `fetch`, XHR, WebSocket
  and `sendBeacon` are blocked but to the CDNs below. Never call anfra's API or any other service
  from the app.
- **Libraries, styles and fonts only from cdn.jsdelivr.net, cdnjs.cloudflare.com and Google
  Fonts** (fonts.googleapis.com, fonts.gstatic.com), each by its `https://` URL with a pinned
  version. A script, style or font from anywhere else is blocked, esm.sh and unpkg.com included:
  load an npm package from jsDelivr (`/npm/<pkg>@<version>/<file>`), and an ES module from its
  `+esm` build (`https://cdn.jsdelivr.net/npm/<pkg>@<version>/+esm`). Images may come
  from any `https://` server. When the user needs another origin (their own CDN), add it to the
  repo's `.anfra/config.yml` under `apps.allow_origins` (`[https://cdn.acme.com]`, an origin with
  nothing after it), and tell them anfra Cloud keeps its own list, which an Admin edits in the
  Organization's settings.
- **Every CDN `<script src>` and stylesheet `<link>` carries its hash:** `integrity="sha384-…"
  crossorigin="anonymous"`, as in the example, so a library changed at its CDN fails to load
  rather than runs beside the reader's data. jsDelivr shows a file's hash on its page; otherwise
  `curl -s <url> | openssl dgst -sha384 -binary | openssl base64 -A` gives what follows `sha384-`.
  In PowerShell: `$f = New-TemporaryFile; Invoke-WebRequest -UseBasicParsing <url> -OutFile $f;
  [Convert]::ToBase64String([Security.Cryptography.SHA384]::Create().ComputeHash([IO.File]::ReadAllBytes($f)))`.
  Load fonts from `@fontsource` on jsDelivr, as the example does, rather than Google Fonts' CSS,
  which differs per browser and so cannot be hashed.
- **A library may load after the SDK's first notification.** Load any library a render function
  calls with a plain `<script>` (no `defer`, `async` or `type="module"`), and still guard the
  call: when the library is missing (`typeof echarts === 'undefined'`), the render function
  returns early and the next notification draws.
- `localStorage`, `sessionStorage` and cookies throw: keep state in variables. This includes
  Basecoat's theme switcher, which stores the mode. In a kit look the page follows the host's
  mode, `Anfra.theme` ([references/api.md](references/api.md#environment)). It is light until the
  host says otherwise: the example puts `data-theme="light"` on `<html>`, and the kit updates it
  from `Anfra.theme`. Never use `prefers-color-scheme` there, because the host's mode
  and the reader's system setting differ. In a custom-everything build, follow `Anfra.theme` or
  `prefers-color-scheme`, and set the mode in `<head>` so a dark-mode reader sees no white flash on
  every reload. If the repo's instructions set dark mode another way, follow them, and keep the
  `dark` class in step with it (`classList.toggle('dark', theme.scheme === 'dark')`), because
  Basecoat keys off `.dark`.
- Forms, popups, navigation, `<iframe>` and `<base>` are blocked: use buttons and `change`
  listeners, never `<form>`.
- **The app is its one HTML file: nothing it loads may be a file of the repo.** No relative `src`
  or `href` (`./chart.js`, `logo.png`, `../shared/app.css`). Put your own scripts and styles
  inline (`<script>`, `<style>`), images inline as SVG or a `data:` URI, and libraries and fonts
  from a CDN as above. Never split an app into several files or make one app load another's, and
  never add anything but `.html` apps under `apps/`.
- Every query is an `explore { }`: controls, cross-filters, sorting and date drills only apply to
  one.
- Mark the page's structure in the HTML, as [references/api.md](references/api.md#structure)
  shows: `data-anfra-container` and `data-anfra-block` on the parts of the page, with a
  `data-anfra-label`, and `data-anfra-query` / `data-anfra-control` on the elements each query
  and control draws into. Every query and control sits in a block: a standalone control gets a
  block of its own, a chart's own control goes in the chart's block. The host reads these marks to
  find each part and give the user a handle to it. Mark every part, since each takes one attribute.
- To let a reader open the host's Inspect panel at a chart's query, wire a button or menu of your
  own to `query.inspect()` (`control.inspect()` for a control), called from its click. The menu
  on a chart's point (`query.menu`) already offers "Inspect"; a block's menu doesn't. See
  [references/api.md](references/api.md#opening-the-panel-at-a-query).

Render a selection without rebuilding the chart. A query that drives a cross-filter is not re-run
by its own selection, so its result is unchanged when the reader clicks: restyle the marks it
already draws (dim the unselected ones) rather than recreating the series, which redraws every
mark and drops the hover state on each click. With ECharts, merge with a plain
`setOption(option)` for a selection change and keep `replaceMerge` for a new result.

Add a download control only where the agreed design lists one, never on your own initiative.
The widget tools' "…" menu isn't one of these, and stays on every block. Before adding one, read
[references/downloads.md](references/downloads.md) first: a block gets at most one download
control, in its header, with every agreed format an item of it, never a button per format; a
picture of the whole app is one control in the page's header. Don't build a CSV from
`query.result.rows`: a paged result holds only the pages loaded. Any app may be pictured from the
host's toolbar, so keep every app render-safe: chart entry animations off (ECharts
`animation: false`), images and web fonts from servers that send CORS headers (jsDelivr, Google
Fonts), and `preserveDrawingBuffer: true` on a WebGL chart.

Render each query's states, each in the block's loaded size, as the kit's `renderStatus()` does (the example calls it):
loading (a skeleton), updating (the old result, dimmed), empty (the empty scope in words, never a
bare zero), and error. Render an error by who must act, as
[references/api.md](references/api.md#errors) shows: no access or sign in again for `forbidden` and
`unauthenticated`, the message for any other `user` or `client` error, and for a `server` one
"couldn't load" with a Retry that calls `app.execute()`, which reruns only the failed queries. Log
`result.columns`, `result.rows[0]` and `result.debug?.executedAql` on each query's first success:
the real row keys, value types and the AQL that ran. Keep that log, and a `console.error` for each
failure you catch, since that is what reaches `anfra serve`'s log. Delete other debug logging and
commented-out code before handing over. A `console.log` stays in the browser's console (only
warnings and errors reach `anfra serve`'s log): working from the log alone, run the query with
`anfra query` for its columns.

## 5. Run and check it

First run `anfra validate` and fix every `data_app` warning it reports: a file referenced beside the
app (every `src`, `href` and CSS `url()` must be `https://`, `data:` or a `#` fragment), a CDN
script or stylesheet without `integrity`, or a mistake in the app declaration, with its line: its
format, a dataset that isn't listed, a field that doesn't exist, or AQL that fails its check. It
doesn't read the queries that code makes.

```sh
anfra status               # is a server already running for this repo, and where?
anfra serve                # if not: http://127.0.0.1:7878/apps/ (or the free port it prints)
```

Leave it running: it reloads the open app whenever its file, or the AML, changes. Lineage is the
exception: run `anfra ingest` after an AML change, or it shows the old definitions. Its header shows
the repo's problems (AML that does not compile, a data source not configured).

Ask the user before you start a browser. If they agree, open the app and click every control and
dropdown once. Each click should change the page and log no error. If they don't, ask them to click
through it. Then read what went wrong without the browser: `anfra serve` logs the open app's
runtime errors and console warnings, which you read with `anfra logs` in the repo it serves:

```sh
anfra logs --event app --since 10m --jq '.entries[] | select(.attrs.app == "sales/overview.html")'
```

Read only the entries after the app's last `app.mounted`, since earlier ones are the old file's.
An error's `kind` says whose code failed: `call.*` and `app.*` are the app's to handle or fix
([references/api.md](references/api.md#errors)); `plugin.uncaught` and `host.internal` aren't, so
report them to the user rather than change the app. A stack names the file's own lines as
`definition:<line>:<column>`, and the SDK's as `anfra-sdk.js`. [](../anfra-read-logs/) covers the
rest of the log.

The same errors are in the panel's Overview, under Problems. Read errors against
[references/api.md](references/api.md#errors), by `code`: a `declaration_invalid` error
(`ValidationError`) names a declaring line; `invalid_request` names a call made wrong (an
`Anfra.lineage` call with an empty or malformed target list, while an unknown parent or child
comes back as that target's `error`); `query_invalid` carries anfra's diagnostics for the AQL, with
their lines, and `validation_failed` names the bad entry a control or cross-filter added
(`input.filters[0].field`: a typo in the field a control applies to, an unsupported operator, a drill on a field no
dimension is built on). Compare a misbehaving query's `executedAql` with what you meant, and fix the
smallest thing that explains it. When the server fails a query, its full cause is in the same log:
find the server's line by the app line's `request_id`. A bare "The call failed." is a host-side
error: its app line (`"kind":"host.internal"`) has the original message and the call. If you could
not check the interface, say so rather than claiming it works.

Then read the file against the floors (Look and feel) and, in a kit look, app-design.md's
self-check (section 7). Fix every "no" before you hand over. With a
browser, look at the page in light and dark, and in a narrow frame.

## 6. Hand over

Tell the user, in their terms: what the page leads with and shows, how to use each control, its URL,
the assumptions you made, and what you checked. When a later request names a part by its handle,
`[Revenue over time](data-anfra-block="trend")` or a bare `data-anfra-block="trend"`, search the
file for that attribute: it is the element the user means. A `127.0.0.1` URL opens only on this
machine; `anfra serve` has no authentication, so ask before serving it beyond loopback (`--addr`).
Make each requested change the same way: restate it if it changes what a number means, change the
smallest thing in place (no `renderTrendV2` beside the old function, no commented-out old code), and
check that the agreed result still holds.

When the user says something is wrong ("the chart is empty"), read the app's log entries since its
last `app.mounted` before asking them anything (see "Run and check it"): the error, its `kind` and
the server's entry with the same `request_id` ([](../anfra-read-logs/) shows how to find it)
usually say what. If there is no mount since your last edit, ask
them to reload the app first.

## Related skills
* [](../anfra-aml/) — add the fields and metrics an app needs.
* [](../anfra-write-aql/) — write and validate the queries.
* [](../anfra-setup-repo/) — set up the repo and its data source first.
