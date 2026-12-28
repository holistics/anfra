# Breakdown

> Status: 2026-12-28. The swap is built and on by default. `input.dimensions`, and adding and removing breakdowns, are not. Ported from Holistics' breakdown; how that one works is in [research/breakdown-in-holistics.md](../research/breakdown-in-holistics.md). Code: `web/sdk/src/plugins/breakdown/`.

A reader looking at a chart changes which field its query groups by, without editing the app. Country becomes City, or Category becomes Brand. Adding and removing breakdowns (Category *and* Status) is designed for, but not decided yet.

## How it maps onto anfra

Holistics keeps a chart's settings as a document with slots (`x_axis`, `series`, pivot `rows`), and breakdown patches that document. A Data App has no such document. Its query is AQL, and its chart is the definition's own code, which reads the result's columns by name. So in anfra:

| Holistics | anfra |
|---|---|
| A breakdown is a field in a slot of the viz settings. | A breakdown is an entry of the query's `explore { dimensions { } }`. |
| A transformation is a list of JSON patches on the settings. | A `Change` is one edit of the dimensions: swap an entry's field for another. |
| The applied settings are the original with each transformation's patches applied. | The applied query is the query's own AQL with each change applied, in order. A change that no longer applies (its entry is gone) is skipped, and the rest still are. |
| The viz type says which slots exist and how many breakdowns fit. | Nothing says it yet. See [Adding and removing](#adding-and-removing-not-decided). |
| The chart re-queries when its applied settings change. | The plugin reruns the query, so the chart redraws as for any new result. |

**A swap keeps the column's name** (its alias). The entry `country: customers.country` becomes `country: customers.city`. The result still has a `country` column, now holding cities, so a chart that reads `row.country` keeps drawing. That is why the swap works on every chart with no work from the author.

What the name staying means, concretely:

- **It stays** in the AQL, in each row's key (`row.country`), and in the app's code that reads that column (its renderer, its click handlers, a sort on it).
- **It follows the new field** in the column's description in `query.result.columns`: its `label` becomes "City" and its real field `customers.city`. Cross-filters follow the real field too, so a click on a bar now filters other charts by city.
- **The reader can see the old name** only where the author typed it into the page: a title such as "Top countries", a hint, a fixed axis title. The [stale-title tag](#what-the-reader-sees) covers that.

## Decisions

Settled in a design review on 2026-12-25. Each says whether it is built.

1. **Every chart gets the swap, with no work from the author.** Anything more, adding or removing breakdowns, needs the author to opt in. Most Data Apps are written by agents, so "the author opts in" means the `anfra-build-data-app` skill teaches it once.
2. **Adding and removing are deferred.** Nothing below may close the door on them. The POC's `data-anfra-breakdown="N"` (add up to N) is experimental and is removed or replaced once that design is decided.
3. **A swap only offers fields of the same kind as the one it replaces.** The kinds are categories (text and true/false), dates, and numbers. The picker still lists fields of other kinds, greyed out, with the reason ("Order Date is a date; this chart groups by text"). This is what keeps the promise that a swap never breaks a chart: a time axis keeps getting dates, a date formatter keeps getting dates. The rule is one function that says which kinds a column accepts, so that a later setting can widen it per column (the author's markup), per repo (`.anfra/config.yml`), or per host, without touching the picker. A breakdown that is a formula (`date_trunc(…)`) takes its kind from its result column. *Built.*
4. **Stale titles get a tag, and the skill teaches titles that follow the breakdown.** The plugin pins a small tag on the chart while a breakdown is swapped: "By City instead of Country · Reset". It says what the changes come to, not each step. It sits on the element's bottom edge, clear of the title and of the annotations badge at the top right. While that edge is below the window, it sits at the window's. It lives in the plugin layer, as the badge does, so a download's picture leaves it out. The skill teaches building titles from the column's label (`` `Top ${labelOf(query, 'country')}` ``). Letting an author whose title already follows turn the tag off waits for the opt-in markup of decision 2. *Built.*
5. **A swap lasts until the page reloads.** Nothing is saved. The plugin's state is the query's original AQL plus a list of changes, small enough to write out as text, so a host can save it later: appserve in the page's link, a platform per user or as saved views. Saving stays out of core, which keeps no users or history ([philosophy.md](philosophy.md)). *Built.*
6. **For now the plugin rewrites the AQL text, behind one function.** The decided target is a Query Input entry, `input.dimensions` (below), applied by anfra-node before the query compiles. Only that function (`applyChanges`, in `apply.ts`) changes when the target lands. *Built.*
7. **When the definition changes the query itself** (`query.update` with new AQL, or a new dataset), the reader's swaps are cleared. Keeping the swaps that still apply is possible later, and simpler once swaps are Query Input entries keyed by column. *Built.*
8. **A swap clears the selection on that chart**, and the plugin reruns the charts it cross-filtered, now unfiltered. A filter must stay visible, and undoable, on the chart it came from, and after a swap that chart no longer shows the selected values. Today the clearing follows from rewriting the AQL: the SDK drops a query's selection when its AQL changes. Once swaps go through the Query Input, the AQL stays the same, so the plugin must clear the selection itself. *Built.*
9. **Break down appears on every chart whose query groups by a field** in `explore { dimensions { } }`. Not on a query with no dimensions (the KPIs), not on a pivot query (`rows { }` / `columns { }`) yet, and a date breakdown with a drill mapped to it shows locked. `data-anfra-breakdown="off"` hides it. `off` is reserved: whatever the attribute says later, `off` means no Break down. *Built.*
10. **On by default**, since the change that built decisions 3 and 4, so no repo gets the unchecked swap. A repo turns it off with `apps.plugins.breakdown.enabled: false`. *Built.*

Settled on 2026-12-28, against the [design mock-up](#the-design-mock-up):

11. **The picker looks like the mock-up's, and a breakdown changes the chart in place.** It doesn't open separate charts in a popover, as the mock-up's code does. A click on a field applies it, with no checkboxes, since a swap replaces one field with one field. *Built.*
12. **A "Break down" button shows on the chart under the pointer.** The mock-up puts it in the chart's header, but the plugin can't know where an app's header is. So the button straddles the top right edge of the chart's element, where it covers little of the app, and needs nothing from the author. A tap brings it on a touch screen. An element under 160 by 80 pixels gets none, since a title or a number can be marked with a query too. `data-anfra-breakdown="off"` hides it with the rest. *Built.*
13. **Text keys (`id`, `order_id`) are left out of the picker**, unless the query groups by one already. *Built.*

## The target: `input.dimensions`

The [Query Input](query-input.md) already holds what a reader changes about a query, applied to its `explore { }` before it compiles: `filters`, `conditions`, `sorts`, `dateDrills`. A date drill already works like a swap: it changes a field's grain and the field keeps its column name. A swap belongs beside it:

```json
"dimensions": [
  { "column": "category", "field": "products.brand" },
  { "column": "stack",    "field": "orders.status" },
  { "column": "country",  "field": null }
]
```

Each entry is the end state of one column: after the input, column `category` groups by `products.brand`. Whether that is a swap, an add or a remove follows from the AQL:

- a column the query has is **swapped**;
- a column it doesn't have is **added**, after its other dimensions;
- a `null` field **removes** the column.

So adding and removing need no new entry kind when they come. The order of entries doesn't matter, so the input means the same however it was built, replayed, or saved. Back, Forward and Reset stay the plugin's: it folds its changes into one end state per column before each run.

What anfra-node enforces, for every caller (the CLI and agents included, not just the plugin):

- An entry can't name a measure column, or add a column whose name a measure has.
- The field must be a dimension the dataset reaches.
- A removed column's sort in the query's own AQL is dropped, since the caller can't fix the author's sort. A sort in the input on a removed column is refused, since that one is the caller's.
- The entries apply first, so filters and date drills see the new columns. A drill on `orders.ordered_at` therefore still fails when that column now groups by another date, and the lock in [the rules](#the-rules) stays until drills can follow a column instead of a field.

A refusal names the entry, such as `input.dimensions[1].field`, as `input.dateDrills[0].field` does today. "Keep at least one breakdown" is a plugin rule. anfra-node allows removing every dimension, which gives one total row.

This changes the core API's contract (regenerate it and the SDK's types), and the transform is anfra-node's, built in `holistics-core`.

## What the reader sees

"Break down" is a button on the chart under the pointer. It is also on the menu of a chart's point (`query.menu`) and of a block that draws a query. It opens a popover:

- **Current breakdown**: one field box per breakdown, which opens the picker to swap it. A remove button and an add button too, when the chart's element allows them (experimental, decision 2).
- **The picker**, headed "Break down by" ("Change Category to" when the query has several breakdowns) and the dataset's name: a search box, suggested fields, then every model's visible dimensions, text first, then true/false, then dates. A field the query names already is greyed out, except a date, which may be wanted at another grain. Fields of another kind are greyed out too, listed last, with the reason (decision 3).
- **History**: Back, Forward and Reset breakdown, and the list of changes, newest first. A click on one goes to that step.
- **The tag** on the chart while a breakdown is swapped, with its own Reset. A click on it opens the popover (decision 4).

Suggestions score each pickable field by how near its model is to the breakdown's, through the dataset's active relationships (100 at its own model, 20 less each join away), plus 120 when another query of the app on the same dataset uses it. At most five. Fewer than two are not shown.

The definition can offer it from its own button too: `query.breakdown.open()`, `query.breakdown.reset()` and `query.breakdown.changes`.

## The rules

- Each change reruns the query with the changes applied. Nothing is saved.
- A breakdown on a field the definition maps a date drill to (`app.mapControl(drill, query, { field })`) can't be swapped or removed, and the popover says why. The API drills only a field the query groups by, and the mapping is the definition's, so the plugin can't move it to the new field.
- A sort on a removed breakdown is dropped, since it names a column the result no longer has.
- Until `input.dimensions` lands, the AQL is read by a scan, not parsed (`web/sdk/src/app/aqlText.ts`), as `view-underlying-data` reads it. Rewriting the `dimensions { }` block drops comments inside it. A query whose AQL has no `explore { }` has no Break down item.

## Adding and removing (not decided)

Adding a breakdown changes the result's columns, so the chart has to know the new column's name ahead of time. Three shapes were weighed for what the author declares:

| Shape | Example | Trade-off |
|---|---|---|
| **Column names** | `data-anfra-breakdown="category stack?"`: the chart reads `category`, and `stack` if it's there | One concept, the chart code's own. Says nothing about what the chart does with each column. |
| **Chart slots from a fixed list** | `category` is the `x` slot, the chart also has a `series` slot | Plugins learn the chart's structure. anfra owns a vocabulary that could grow with every chart type. |
| **A count** | `data-anfra-breakdown="2"`, the POC's | Only charts that draw whatever columns arrive (a generic table). |

### Under consideration: a chart slot contract

The [annotations](sdk-plugins.md#annotations) design already solved a problem of the same shape. Plugins needed to put things on charts they don't draw. The answer was a contract, not a document: a fixed SDK vocabulary (the kinds), the element declaring which kinds its definition draws (`data-anfra-annotations="mark line band"`), the definition drawing them with its own library, the skill teaching one helper per chart library, and the runtime covering what the chart doesn't draw (the badge).

The same contract for a chart's structure would be **slots**: what each column does in the chart.

| Annotations | Slots |
|---|---|
| Kinds: `mark`, `focus`, `line`, `band`, `series`. A new kind is an SDK change. | Slots: a small set of data roles, such as `x`, `series`, `y`, a table's `rows`. A new slot is an SDK change. |
| The element declares the kinds it draws. | The element declares which column fills each slot, and which slots may be empty. |
| Anchors use the query's own column aliases. | Slots point at the query's own column aliases. The names stay the definition's. |
| The definition draws; plugins never paint. | The definition draws; plugins only read the slots. |
| The badge covers kinds the chart doesn't draw. | Apps that declare nothing still get the swap (decision 1). |
| The skill teaches `drawAnnotations(chart, query)`. | The skill teaches reading columns by slot. |

What it would give breakdown:

- **Adding and removing, answered.** Adding fills a declared empty slot (`series`), and removing empties it. The chart already reads that slot, so ordinary chart code draws it.
- **Swaps across kinds, where the chart can draw them.** The slot's name isn't enough to say so: a bar chart's `x` can take almost any field, a time axis only a date. So a slot also says which kinds it accepts, and the same kind as the original is the default, so declaring a slot loosens nothing by accident. Decision 3's one function would read them. The chart's code has to keep that promise, by choosing its axis and formats from the column's `semantic_type`, and nothing can check that it does. A chart that declares nothing stays on the same kind.
- **A tag that names what changed** ("Colour: by Status"), and titles the skill builds from slots.
- **Parity with Holistics**, whose breakdown is defined on viz slots in the first place.

What it would give others, which is the stronger argument for it being an SDK concept rather than breakdown's markup:

- Drill down from a point knows which column to drill (`x`).
- Anomalies and other annotating plugins know which measure a chart draws on its value axis.
- Explain and insight features, and agents inspecting the page's structure, know what a chart shows without reading its code.
- Export can title a download from what the chart shows.

What it costs, and the risks:

- **A vocabulary to keep small.** Maps, sankeys, heatmaps and pies each want their own slots. The line to hold is data roles (what a column means to the chart), never drawing settings (colours, positions, scales). Past that line it becomes the viz-settings document this design avoids.
- **Two places say the same thing.** The markup says `series` is `stack`, and the chart's code must actually draw `stack` as its series. Nothing can check the second half. The runtime can check the first, as annotations check their anchors: a slot naming a column the result lacks is a problem on the node, never thrown.
- **Another attribute grammar.** `data-anfra-annotations` has a list, and slots would need a mapping. A typo is silently ignored by a host that doesn't know the attribute. That is the portability we want, and the feedback we don't. The runtime should report malformed slot markup on the node, as the structure does.
- **It's an SDK change**, not a plugin's: the kernel would read and expose the slots, as it does annotations. It is not a change to the core API.

The open questions, for when adding and removing are designed:

1. The starting vocabulary. Probably `x`, `series` and `y` for charts, and `rows` and `columns` for tables, and no more until a plugin needs one.
2. Where slots are declared: markup on the query's element (static, readable from the file, like annotations), or a declaration in JavaScript (checked, but invisible to tools that don't run the app).
3. How a definition reads them: `query.slots` (the kernel's), or only the markup, with helpers in the skill.
4. What happens when one query is drawn by two elements that declare different slots.
5. How a slot says which kinds it accepts, and whether the skill's helper for each chart library handles the common switches (a time axis to a category axis).

Slots are designed next, and built with adding and removing, not with the swap. The swap needs none, and the vocabulary is a public contract once it ships, so it is tried first on a prototype: a chart with an optional `series`, one whose `x` accepts dates and categories, and a second plugin that reads slots.

## Approaches weighed

Besides the slot contract above, these were weighed for how far breakdown can go when the chart is the definition's code:

| Approach | Verdict |
|---|---|
| **Rewrite the query and keep the column name** | Kept as the default: the swap on every chart. |
| **Draw from column roles**: charts read `query.result.columns` and their `isMeasure`, so any number of dimensions draws | Worth teaching in the skill anyway. It helps only apps written that way. |
| **Show the new shape in the plugin**: when the chart can't draw an add, the plugin shows the result in its own table, as `view-underlying-data` does | A fallback to keep in mind for adding and removing on charts that declare nothing. |
| **A viz document anfra draws** (Holistics' model) | Decided against: anfra would draw the chart instead of the definition, which is against how Data Apps work ([data-apps.md](data-apps.md)). |

## The design mock-up

The mock-up is `apps/dashboards/breakdown.html` on the `uwu/anfra-design` branch of `holistics/anfra-demo-data`. In its code, the chart on the page never changes. The reader ticks several fields, and a popover draws a new chart for each, one at a time ("‹ 1 of 3 ›"). Its text still describes changing the chart itself. The plugin changes the chart in place (decision 11) and takes the parts of the mock-up that fit that (decisions 11 to 13).

These parts are left out for now, because they need several fields picked at once or a chart the plugin draws:

- Checkboxes with a **Break down** and a **Clear** button, a count for each model, and the pager.
- "Show as legend", which keeps the chart's own field and splits it by the picked one. In place, that is [adding a breakdown](#adding-and-removing-not-decided).
- A date on a category chart, or a trend split into lines by a text field. The mock-up draws a new chart to suit; in place, the app's own chart has to cope (decision 3).
- The 480px window the reader can drag, which holds those charts.

Three parts could be taken but aren't, for now:

- The count on the button: the tag already says what changed.
- The (i) with the chart's filters and settings: the chart is in view, and the plugin doesn't know settings such as its type.
- Leaving number fields out: a chart grouped by a number would have nothing to swap to.

The mock-up has no design for what only a swap needs: the tag, the greyed-out fields and their reason, the locked breakdown, the history, and choosing among several breakdowns. Those are ours, in the same style.

Separate charts could still come later, beside the swap ("explore by other fields"). What that would have to answer first: how the plugin knows the chart's type, measures, sort and number formats, which the mock-up writes by hand.

## Not built yet

- Hiding the hover button on a chart whose author opens the popover from a button of their own (`query.breakdown.open()`).
- `input.dimensions` in anfra-node.
- Letting an author turn the stale-title tag off, for a title that follows the breakdown.
- Adding and removing (above).
- Drill down from a point: filter to the point's values and break down by a new field.
- Curated breakdown groups and per-dataset settings, configured by the modeler.
- A date breakdown at a chosen grain (`date_trunc`); a new date field is added as the bare field.
- Letting date drills follow a column instead of a field, which would lift the drill lock.
