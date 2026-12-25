# Breakdown

> Status: proof of concept. Off unless a repo turns it on (`apps.plugins.breakdown.enabled: true`). Ported from Holistics' breakdown; how that one works is in [research/breakdown-in-holistics.md](../research/breakdown-in-holistics.md). Code: `web/sdk/src/plugins/breakdown/`.

A reader looking at a chart changes which dimensions its query groups by, without editing the app: Country becomes City, or Category is added as a second breakdown. The change lasts until the page reloads.

## How it maps onto anfra

Holistics keeps a chart's settings as a document with slots (`x_axis`, `series`, pivot `rows`), and breakdown patches that document. A Data App has no such document. Its query is AQL, and its chart is the definition's own code, which reads the result's columns by name. So in anfra:

| Holistics | anfra |
|---|---|
| A breakdown is a field in a slot of the viz settings. | A breakdown is an entry of the query's `explore { dimensions { } }`. |
| A transformation is a list of JSON patches on the settings. | A `Change` is one edit of the dimensions: change an entry's field, add an entry, remove one. |
| The applied settings are the original with each transformation's patches applied. | The applied AQL is the query's own AQL with each change applied, in order. A change that no longer applies (its entry is gone) is skipped, and the rest still are. |
| The viz type says which slots exist and how many breakdowns fit. | The chart's element says it: `data-anfra-breakdown` (below). |
| The chart re-queries when its applied settings change. | The plugin calls `query.update({ aql })` and `query.execute()`, so the chart redraws as for any new result. |

A change keeps the entry's name (its alias). A chart that reads `row.country` keeps drawing when the entry becomes `country: users.city`, so changing a breakdown works on any chart, with no work from the author.

Adding or removing one changes the result's columns, which only a chart written for it can draw. So that is the author's to allow, on the element marked for the query:

| `data-anfra-breakdown` | The reader may |
|---|---|
| absent | change each breakdown to another field |
| `off` | nothing: no Break down item |
| a number, such as `2` | also add breakdowns up to that many, and remove them down to one |

## What the reader sees

"Break down" is on the menu of a chart's point (`query.menu`) and of a block that draws a query. It opens a popover:

- **Current breakdown**: one field box per breakdown, which opens the picker to change it; a remove button and an add button when the chart allows them.
- **The picker**: a search box, suggested fields, then every model's visible dimensions, text first, then true/false, then dates. A field the query names already is greyed out, except a date, which may be wanted at another grain.
- **History**: Back, Forward and Reset, and the list of changes, newest first. A click on one goes to that step.

Suggestions score each pickable text, true/false or date field by how near its model is to the breakdown's, through the dataset's active relationships (100 at its own model, 20 less each join away), plus 120 when another query of the app on the same dataset uses it. Text and true/false come first, then dates, at most five. Fewer than two are not shown.

The definition can offer it from its own button too: `query.breakdown.open()`, `query.breakdown.reset()` and `query.breakdown.changes`.

## The rules

- Each change rewrites the query's AQL and runs it. Nothing is saved: a reload shows the query as the definition wrote it.
- When the definition changes the query's AQL itself (`query.update`), the history starts over from the new AQL.
- A breakdown on a field the definition maps a date drill to (`app.mapControl(drill, query, { field })`) can't be changed or removed, and the popover says why. The API drills only a field the query has as a dimension of its own, and the mapping is the definition's, so the plugin can't move it to the new field.
- A sort on a breakdown that was removed is dropped, since it names a column the result no longer has.
- The AQL is read by a scan, not parsed (`web/sdk/src/app/aqlText.ts`), as `view-underlying-data` reads it. Rewriting the `dimensions { }` block drops comments inside it. A query whose AQL has no `explore { }` has no Break down item.

## Not built yet

From the Holistics feature, still to come:

- Drill down from a point: filter to the point's values and break down by a new field.
- Curated breakdown groups and per-dataset settings, configured by the modeler.
- A date breakdown at a chosen grain (`date_trunc`); a new date field is added as the bare field.
- A title that follows the breakdown. In anfra the title is the definition's own, so it would read `query.breakdown.changes`.
- Teaching the `anfra-build-data-app` skill about `data-anfra-breakdown`.
