# Breakdown

> Status: 2026-12-29. The swap is built and on by default. So are adding and removing breakdowns, on charts that declare their [slots](#adding-and-removing-slots). `input.dimensions` is not. Ported from Holistics' breakdown; how that one works is in [research/breakdown-in-holistics.md](../research/breakdown-in-holistics.md). Code: `web/sdk/src/plugins/breakdown/`.

A reader looking at a chart changes which field its query groups by, without editing the app. Country becomes City, or Category becomes Brand. On a chart whose author says it can take it, the reader also adds and removes breakdowns (Category *and* Status).

## How it maps onto anfra

Holistics keeps a chart's settings as a document with slots (`x_axis`, `series`, pivot `rows`), and breakdown patches that document. A Data App has no such document. Its query is AQL, and its chart is the definition's own code, which reads the result's columns by name. So in anfra:

| Holistics | anfra |
|---|---|
| A breakdown is a field in a slot of the viz settings. | A breakdown is an entry of the query's `explore { dimensions { } }`. |
| A transformation is a list of JSON patches on the settings. | A `Change` is one edit of the dimensions: swap an entry's field for another. |
| The applied settings are the original with each transformation's patches applied. | The applied query is the query's own AQL with each change applied, in order. A change that no longer applies (its entry is gone) is skipped, and the rest still are. |
| The viz type says which slots exist and how many breakdowns fit. | The chart's element says it, with `data-anfra-slots`. See [slots](#adding-and-removing-slots). |
| The chart re-queries when its applied settings change. | The plugin reruns the query, so the chart redraws as for any new result. |

**A swapped column is named for its field, where the chart can follow.** `country: customers.country` becomes `city: customers.city` on a chart that declares its [slots](#adding-and-removing-slots), because its code reads the column with `query.column('country')`, which finds it under any name. The rename reaches the query's `sorts` and the reader's own sort. The rest of the contract is the SDK's ([sdk-plugins.md](sdk-plugins.md#slots)).

- **The name is the field's**, with a number (`status_2`) when a measure has it or another breakdown has it or had it first. So an old name never means another column.
- **It keeps the old name** when something else in the query reads it, such as a filter or a measure, since that would fail.
- **The history keeps the name the entry had first**, whatever it is called now. So Back, Forward and Reset find it at every step. The rename is one last step over the history (`namedByField`).

**On a chart that declares no slots, the name stays.** `country: customers.country` becomes `country: customers.city`, so a chart that reads `row.country` keeps drawing, now with cities. That is why the swap works on every chart, with no change to its code. In the result, the column's `label` ("City") and its real field (`customers.city`) follow the swap, and cross-filters go by the real field. The old name shows in the AQL and in Inspect, which says "By City instead of Country" beside it.

Either way, the reader can see the old name where the author typed it into the page: a title such as "Top countries", a hint, a fixed axis title. Nothing on the chart corrects it, so the skill teaches titles that follow the column (decision 4).

## Decisions

Settled in a design review on 2026-12-25. Each says whether it is built.

1. **The swap works on every chart, with no change to how it draws,** in an app its code makes ([not in a declared app](#not-in-a-declared-app)). The author only adds a button for it (decisions 9 and 12). Anything more, adding or removing breakdowns, needs the chart's code to handle it. Most Data Apps are written by agents, so "the author opts in" means the `anfra-build-data-app` skill teaches it once.
2. **Adding and removing need the chart's slots.** They were deferred at first, then designed with the slot contract, which replaced the proof of concept's `data-anfra-breakdown="N"`. *Built.*
3. **Any field can take any breakdown's place.** Changed on 2026-12-29. At first a swap offered only fields of the same kind (text and true/false, dates, or numbers), so that it never broke a chart. That hid most of the dataset from the reader, and authors had to opt in to each kind. Now the default is open, and the author narrows it for a chart that can draw only some kinds, by listing them in its [slot](#adding-and-removing-slots): `x(date): month`. Fields of other kinds are then greyed out, with the reason. The cost: a chart whose code assumes a kind (a time axis, a date formatter) can draw a swap badly until its author handles the others, lists the kinds, or leaves the button off. The popover's Reset takes the reader back. The rule is one function (`acceptedKinds`). *Built.*
4. **The plugin draws nothing on a changed chart, and the skill teaches titles that follow the breakdown.** Changed on 2026-12-29. At first it pinned a small tag on the chart, "By City instead of Country · Reset", for titles that still name the old field. But it lay over the app's own design, as the plugin's button did (decision 12). What changed, and Reset, are in the popover. The skill teaches building titles from the column's label (`` `Top ${query.column('country').label}` ``). The cost: a title the author typed can name the old field with nothing on the chart to say so. *Built.*
5. **A swap lasts until the page reloads.** Nothing is saved. The plugin's state is the query's original AQL plus a list of changes, small enough to write out as text, so a host can save it later: appserve in the page's link, a platform per user or as saved views. Saving stays out of core, which keeps no users or history ([philosophy.md](philosophy.md)). *Built.*
6. **For now the plugin rewrites the AQL text, behind one function.** The decided target is a Query Input entry, `input.dimensions` (below), applied by anfra-node before the query compiles. Only that function (`applyChanges`, in `apply.ts`) changes when the target lands. *Built.*
7. **When the definition changes the query itself** (`query.update` with new AQL, or a new dataset), the reader's swaps are cleared. Keeping the swaps that still apply is possible later, and simpler once swaps are Query Input entries keyed by column. *Built.*
8. **A swap clears the selection on that chart**, and the plugin reruns the charts it cross-filtered, now unfiltered. A filter must stay visible, and undoable, on the chart it came from, and after a swap that chart no longer shows the selected values. Today the clearing follows from rewriting the AQL: the SDK drops a query's selection when its AQL changes. Once swaps go through the Query Input, the AQL stays the same, so the plugin must clear the selection itself. *Built.*
9. **The author's button is the only way in.** Changed on 2026-12-29. "Break down" was also on the right-click menu of a chart's point and of its block, so that every chart had it with no work from the author. For now the button is enough: readers rarely found the menu entry, and it showed on charts whose author hadn't thought about it. `data-anfra-breakdown="off"`, which only took a chart off that menu, went with it. The cost: an app has no breakdown until its author adds a button. The popover changes the fields in `explore { dimensions { } }`: a query with none (a KPI) says it has no breakdown, a pivot query (`rows { }` / `columns { }`) isn't handled yet, and a date breakdown with a drill mapped to it shows locked. *Built.*
10. **On by default**, since the change that built decisions 3 and 4, so no repo gets the unchecked swap. A repo turns it off with `apps.plugins.breakdown.enabled: false`. *Built.*

Settled on 2026-12-28, against the [design mock-up](#the-design-mock-up):

11. **The picker looks like the mock-up's, and a breakdown changes the chart in place.** It doesn't open separate charts in a popover, as the mock-up's code does. A click on a field applies it, with no checkboxes, since a swap replaces one field with one field. *Built.*
12. **The app draws the "Break down" button, and the plugin gives it `query.breakdown.open(button)`.** Changed on 2026-12-29. This is how `export` works: a plugin adds an API, and the author decides where its control goes and what it looks like, as the mock-up puts it in the chart's header. At first the plugin drew a button on the chart under the pointer, which needed nothing from the author. But it lay over the app's own design, on charts whose author hadn't thought about it. The popover opens under the button, and pressing the button again closes it. *Built.*
13. **Keys (`id`, `order_id`) are left out of the picker**, whatever their type, unless the query groups by one already. Only text keys were at first; number keys joined them once numbers could be picked everywhere. *Built.*

## The target: `input.dimensions`

The [Query Input](query-input.md) already holds what a reader changes about a query, applied to its `explore { }` before it compiles: `filters`, `conditions`, `sorts`, `dateDrills`. A date drill already works like a swap: it changes a field's grain and the field keeps its column name. A swap belongs beside it:

```json
"dimensions": [
  { "column": "category", "field": "products.brand", "name": "brand" },
  { "column": "stack",    "field": "orders.status",  "name": "status" },
  { "column": "country",  "field": null }
]
```

Each entry is the end state of one column: after the input, column `category` groups by `products.brand` and is called `brand`. Without a `name` the column keeps its own. Whether that is a swap, an add or a remove follows from the AQL:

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

It doesn't bring breakdown to [declared apps](#not-in-a-declared-app): the server's check has to refuse `dimensions` there. What it brings is a change that is compiled rather than scanned from text, and the same feature for the CLI and agents.

This changes the core API's contract (regenerate it and the SDK's types), and the transform is anfra-node's, built in `holistics-core`.

## Not in a declared app

Breakdown isn't supported in a declared app (`Anfra.loadApp()`), by design. Such an app gives everyone who opens it what a viewer gets: they use the queries its author declared, and can't change them. The server holds every call to the declared AQL, an Admin's included ([app-declaration.md](app-declaration.md#checking-a-call)), and a breakdown is another query. So `query.breakdown.open()` throws there, saying why. `view-underlying-data` is left out there for the same reason.

In an app its code makes (`Anfra.createApp()`), what a reader may do depends on their own permissions. A platform asks for access to the dataset for any of its queries, so whoever can see a chart there can also break it down.

## What the reader sees

The app's own "Break down" button, where its author adds one, opens a popover:

- **Current breakdown**: one field box per breakdown, which opens the picker to swap it. Remove and add buttons too, where the chart's slots allow them.
- **The picker**, headed "Break down by" ("Change Category to" when the query has several breakdowns) and the dataset's name: a search box, suggested fields, then every model's visible dimensions, text first, then true/false, then dates. A field the query names already is greyed out, except a date, which may be wanted at another grain. Where the chart's slot lists the kinds it takes, fields of other kinds are greyed out too, listed last, with the reason (decision 3).
- **History**: Back, Forward and Reset breakdown, and the list of changes, newest first. A click on one goes to that step.

Suggestions score each pickable field by how near its model is to the breakdown's, through the dataset's active relationships (100 at its own model, 20 less each join away), plus 120 when another query of the app on the same dataset uses it. At most five. Fewer than two are not shown.

The definition's API is `query.breakdown`: `open(button)`, `reset()` and `changes`.

## The rules

- Each change reruns the query with the changes applied. Nothing is saved.
- A breakdown on a field the definition maps a date drill to (`app.mapControl(drill, query, { field })`) can't be swapped or removed, and the popover says why. The API drills only a field the query groups by, and the mapping is the definition's, so the plugin can't move it to the new field.
- A sort on a removed breakdown is dropped, since it names a column the result no longer has.
- Until `input.dimensions` lands, the AQL is read by a scan, not parsed (`web/sdk/src/app/aqlText.ts`), as `view-underlying-data` reads it. Rewriting the `dimensions { }` block drops comments inside it. A query whose AQL has no `explore { }` has no breakdown to change.

## Adding and removing: slots

A swap needs nothing from the author. Adding a breakdown gives the chart a new column, so the author has to say that the chart can draw it. They say it with **slots**, an SDK contract that any plugin can read ([sdk-plugins.md](sdk-plugins.md#slots)):

```html
<div data-anfra-query="byCategory" data-anfra-slots="x: category; series?: split"></div>
<table data-anfra-query="detail" data-anfra-slots="rows+"></table>
```

What breakdown does with them:

- **Add.** An empty `series?` can be filled: the popover offers "Split by", and the chart reads the new breakdown with `query.column('split')`, the name its slot gives. `rows+` always takes one more: "Add breakdown", under a free column name.
- **Remove.** A breakdown can go when its slot is `series?`, or `rows+` with another left in it. Never the last one, never a locked one, and never one that the rest of the query names, such as in its `sorts`, since the query would fail without it.
- **Only some kinds.** A slot that lists kinds takes only those, for a swap and for a new breakdown: `x(category date)`. Without a list it takes any field (decision 3).

Two rules came from trying it on the sample app:

- **A date needs a grain.** In place of a category, a bare date field gave 459 daily bars. So a date that comes where there was none is grouped by month (`date_trunc(…, 'month')`). A date that replaces a date keeps the grain the author wrote.
- **A paged query's `series` can't be filled.** A page counts rows, so with a second dimension it can hold some of a bar's parts and not the rest, and the bar would show a wrong total. The author drops the `pageSize` and draws only the largest groups. A `limit` in the AQL has the same problem, and the plugin can't see it, so the skill warns about it.

Three other shapes were weighed for what the author declares. Bare **column names** (`category stack?`) say nothing about what the chart does with each. **A count** (`data-anfra-breakdown="2"`, the proof of concept's) fits only charts that draw whatever columns arrive. It is gone. **A setting of `createQuery`** (`slots: { x: 'category' }`) was built and taken back: a query declares data, and this is about how a chart draws it.

## Approaches weighed

Besides the slot contract above, these were weighed for how far breakdown can go when the chart is the definition's code:

| Approach | Verdict |
|---|---|
| **Rewrite the query and keep the column name** | Kept for charts that declare no slots, so the swap works on every chart. |
| **Draw from column roles**: charts read `query.result.columns` and their `isMeasure`, so any number of dimensions draws | Worth teaching in the skill anyway. It helps only apps written that way. |
| **Show the new shape in the plugin**: when the chart can't draw an add, the plugin shows the result in its own table, as `view-underlying-data` does | A fallback to keep in mind for adding and removing on charts that declare nothing. |
| **A viz document anfra draws** (Holistics' model) | Decided against: anfra would draw the chart instead of the definition, which is against how Data Apps work ([data-apps.md](data-apps.md)). |

## The design mock-up

The mock-up is `apps/dashboards/breakdown.html` on the `uwu/anfra-design` branch of `holistics/anfra-demo-data`. In its code, the chart on the page never changes. The reader ticks several fields, and a popover draws a new chart for each, one at a time ("‹ 1 of 3 ›"). Its text still describes changing the chart itself. The plugin changes the chart in place (decision 11) and takes the parts of the mock-up that fit that (decisions 11 to 13).

These parts are left out for now, because they need several fields picked at once or a chart the plugin draws:

- Checkboxes with a **Break down** and a **Clear** button, a count for each model, and the pager.
- The 480px window the reader can drag, which holds those charts.

"Show as legend" is there as "Split by", on a chart that declares its [slots](#adding-and-removing-slots). A date can go on a category chart.

Three parts could be taken but aren't, for now:

- The count on the button: the button is the app's, which can read `query.breakdown.changes`.
- The (i) with the chart's filters and settings: the chart is in view, and the plugin doesn't know settings such as its type.
- Leaving number fields out: any field can be picked (decision 3).

The mock-up has no design for what only a swap needs: the greyed-out fields and their reason, the locked breakdown, the history, and choosing among several breakdowns. Those are ours, in the same style.

Separate charts could still come later, beside the swap ("explore by other fields"). What that would have to answer first: how the plugin knows the chart's type, measures, sort and number formats, which the mock-up writes by hand.

## Not built yet

- `input.dimensions` in anfra-node. An entry's `field` would then need a grain beside it, for a category swapped to a date.
- Drill down from a point: filter to the point's values and break down by a new field.
- Curated breakdown groups and per-dataset settings, configured by the modeler.
- Choosing the grain of a date breakdown. The picker has none to choose: a date keeps the grain it replaces, or is grouped by month.
- Slots for pivots (`rows { }` / `columns { }`), and for charts such as maps and heatmaps.
- Letting date drills follow a column instead of a field, which would lift the drill lock.
