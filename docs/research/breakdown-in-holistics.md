# Breakdown (Change / Add / Remove breakdown): how it works in Holistics

This is a reference for building a similar plugin in Anfra. It describes how the Holistics feature behaves and how it works inside. Holistics file paths are in the last section, in case you want to read the original code. You don't need them to build the plugin.

---

## 1. What the feature is

A viewer is looking at a chart or pivot table on a dashboard. Breakdown lets them **change which dimension the data is grouped by** without editing the chart's saved definition. They can:

- **Change** a breakdown: swap the current dimension for another one (for example, `Country` becomes `City`).
- **Add** a breakdown: add another dimension (for example, add `Category` as the series of a bar chart, or another pivot row).
- **Remove** a breakdown: drop one of the dimensions.

Related feature: **Drill down from a data point.** The user right-clicks a bar or cell, filters to that value, and breaks down by a new dimension (for example, click "Vietnam", then show it by `City`).

Key properties:

- **Changes are temporary and local.** They only change the viz *settings* on the client. The saved dashboard and chart definition never change. Reloading the page restores the original.
- **Each change goes on a per-chart history stack**, with Back, Forward and Reset controls.
- **Each change re-runs the chart's query.** The new settings go through the normal "settings → query → render" path. Breakdown has no special backend endpoint.
- Metrics, filters and other settings stay the same. Only the grouping dimension(s) change.

---

## 2. Core concepts

### 2.1 Breakdown slots per viz type

A "breakdown dimension" is a non-metric field that fills a grouping slot. Which slots exist depends on the viz type:

| Viz type family | Slots treated as breakdowns | Max breakdowns |
|---|---|---|
| Line family: line, column, area, combination, bar | `x_axis`, `series` (legend) | 2 |
| Pie family: pie, pyramid, funnel | `series` | 1 |
| Conversion funnel (new) | `x_axis` | 1 |
| Pivot table | `rows[]` and `columns[]` (ordered lists) | no limit |
| Metric KPI | none (drill down only: turns it into a pivot table) | n/a |
| Everything else (table, maps, scatter, …) | **not supported**: the feature is hidden | n/a |

- **Can change or remove** = the viz type is one of the first four rows.
- **Can add** = the current number of breakdowns is below the max for that type. Pivot tables can always add.
- **Listing current breakdowns** ("dimensions to change"):
  - Line family: `[x_axis, series]`, skipping empty slots and duplicates.
  - Pie family: `[series]`.
  - Conversion funnel: `[x_axis]`.
  - Pivot: `{ rows: [...], columns: [...] }`.

### 2.2 Transformation (the unit of change)

Every breakdown action produces a **transformation** object. Every applied change is one of these objects:

```ts
interface VizSettingTransformation {
  type: 'ChangeDimension' | 'AddDimension' | 'RemoveDimension' | 'DrillDown' | 'ChangeWholeVizSetting' | ...;
  patches: JsonPatchOp[];          // RFC 6902 ops applied to the viz settings document
  metadata: {
    label: string;                 // short HTML label for the history list, e.g. "Breakdown changed: <b>City</b>"
    description: string;           // tooltip text, e.g. "Changed 'Geo.Country' -> 'Geo.City'"
    overrideVizLabel: boolean;     // true: the chart title is regenerated from the new settings
    drill?: { conditions: Filter[] } // drill down only: the filters it added
  };
}
```

**Patches are computed eagerly.** They are computed when the option is built, from the viz settings *at that moment*, through `option.buildTransformation()`. The picker never sees the settings. It only calls `buildTransformation()` on the option the user picked and passes the result up.

### 2.3 Applying transformations

```
appliedVizSetting = originalVizSetting
                    |> apply(transformation_1.patches)
                    |> apply(transformation_2.patches)
                    |> ...                        (the "backward" stack, in order)
                    |> apply dashboard filters / cross-filters
```

- Patches are applied with a JSON-Patch library (`fast-json-patch` `applyPatch`). If a patch fails, the step is skipped and the previous settings are kept. It never throws to the UI.
- `appliedVizSetting` is a computed value. When it changes, the chart re-queries and re-renders on its own.
- A few interaction types (for example, date drill) are applied *after* dashboard filter conditions. Breakdown types are applied *before*.

---

## 3. UI interactions

All entry points open the **same field picker** (section 4). The only difference between them is which `buildTransformation` the options carry.

### 3.1 Block "Analyze" dropdown (dashboard block toolbar, view mode)

A button on each viz block opens a dropdown. Tooltip: "Analyze visualization data".

**For charts (line, pie, funnel families):**

```
↓ Drilled down into:                 (only shown if drill-downs exist in history)
    Geo  Country
    "Vietnam"                         (read-only: the field and the drilled value)
───────────────
⇵ Current breakdown:  [None]          ("None" when there are no dimensions)
    Geo  Country                  >   (hover/click opens the picker: "Change Geo Country")
    Product  Category             >
+ Add breakdown                   >   (only if below the max for this viz type)
```

**For pivot tables:**

```
⇵ Rows:  [None]
    Geo  Country                  >   (shows the drilled value in quotes if this dim was drilled)
+ Add breakdown                   >   (adds a row)
───────────────
⇵ Columns:  [None]
    Time  Month                   >
+ Add breakdown                   >   (adds a column)
```

- Each current-dimension row shows the model label (muted), the field label, and a `>` chevron. It opens the picker to the right.
- Picking a field in the "Change …" picker replaces that dimension. Picking in "Add breakdown" adds one.
- This dropdown has no separate remove item. The picker's sticky footer has "Remove breakdown" (red, trash icon). See 4.4.

### 3.2 Analyze side panel → "Breakdown" section (newer UI)

This is a newer, panel-style version of 3.1. It is one section among others in an Analyze panel (others: anomaly, time comparison, reference line, trend).

```
⇵ Current breakdown                               [+]
  [ ▣ Geo  Country                      ⌄ ]  [−]
  [ ▣ Product  Category                 ⌄ ]  [−]
```

- Each row is a **field box**: type icon, model label, field name (including any aggregation or transformation, like "Month Order Date"), and a dropdown caret. Clicking it opens the picker titled **"Change {label} to"**.
- The **[−]** button (tooltip "Remove breakdown") removes that dimension right away.
- The **[+]** button (tooltip "Add breakdown...") opens the picker titled "Add breakdown". It is hidden when the max is reached.
- Pivot tables show two groups, **Rows** and **Columns**, each with its own [+] ("Add row..." / "Add column..."). Both are always addable.
- A group with no dimensions shows "Current breakdown: None".
- The section only appears when the viz type is supported (section 2.1) and breakdown is enabled (section 6).

### 3.3 Pivot table column/row header context menu

Right-clicking a pivot row or column header gives:

```
⇵ Break down              >
    ⟳ Change breakdown   >   picker titled "Change Geo Country"
    + Add breakdown       >   picker titled "Add breakdown"; inserts right after this header's field
    🗑 Remove breakdown        (immediate, red)
```

- Whether it is a row or a column comes from which list (`rows` or `columns`) holds the clicked header's field.
- The **field index** of the clicked header is passed along, so change, add and remove act at that exact position.

### 3.4 Data point context menu → "Drill down"

This is the related feature. Right-click a bar, slice or pivot cell → **Drill down** → picker titled "Drill down". Picking field F:

1. Adds filters equal to the clicked data point's value(s) on the current dimension (for example, `Country = Vietnam`).
2. Line family: replaces `x_axis` with F (and sets the x-axis title). Pie family: replaces `series` with F. Pivot: inserts F into rows or columns at the computed position (see 5.4).
3. Metric KPI: becomes a pivot table with the KPI's value(s) as values and F as the single row.

Drill-downs go on the same history stack. They show in the Analyze dropdown under "Drilled down into:".

### 3.5 History controls (block header)

These only show when the history has entries:

```
[↶ Back] [↷ Forward] [⟲ Reset] |
```

- **Back** undoes one step. **Forward** redoes one step. **Reset** clears all ad-hoc changes and returns to the original chart.
- **Right-click** the controls to open a popover listing every history entry. Entries use `metadata.label` (HTML, sanitized) with `metadata.description` as the tooltip. Forward (redo-able) entries are at the top and the current state is highlighted. Clicking an entry jumps to that point (undo N or redo N steps).
- When any entry has `overrideVizLabel: true`, the **block title is regenerated** from the applied settings (for example, "Revenue by City"). The saved title is not used, so the title matches what's on screen.

---

## 4. The field picker (shared component)

A ~280px-wide popover. It contains a title row, a search input, and a grouped, scrollable list (max height ~560px, or 320px in the side panel). It opens with search focused.

### 4.1 Layout of the option list

```
Suggested fields                      (only if there are suggestions or curated groups; see 4.2)
  Geo  City
  Product  Category
───────────────
All fields
▸ ⛁ Orders                            (one collapsible group per data model)
     Status
     Created At
▾ ⛁ Geo                               (the first model is expanded when there are no suggestions)
     Country                    ✓     (disabled: already used; see 4.3)
     City
───────────────
🗑 Remove breakdown                   (sticky footer; only in "Change" pickers)
```

- Each model group lists only its **dimensions**: it skips measures/aggregated fields and hidden fields. Fields are sorted by type priority: **text → boolean → date/datetime → others**.
- Each field row shows the model label (muted) and the field label. During search, matches are highlighted and the technical field/model name is shown as a hint.
- Search is debounced. It filters fields while keeping their group headers, and matches labels and technical names.
- **Dataset views** (optional Holistics extra): if the dataset defines a curated "custom view" (a folder tree over the fields), the picker shows a toggle to switch between *Custom view* and *Original (by model)*. Suggestions are computed for each view. During search, a footer shows "N matches in other view. [Switch]". **For Anfra this is optional.** It is only worth building if Anfra datasets have curated field folders.

### 4.2 "Suggested fields" section: where suggestions come from

The suggestions come from the first source that has entries:

1. **Curated breakdown groups.** These are configured by the modeler, on the viz first and then on the dataset:
   `viz.context.analysis.breakdown.groups` or `dataset.context.analysis.breakdown.groups`.
   Each group is `{ uname, label, fields: [ {model, field} ...] }` and renders as an expanded folder. Measures and hidden fields inside it are dropped. If these exist, smart suggestions are **not** used.
2. **Smart suggestions.** Used only if there are no curated groups and smart suggestions are not disabled (6.2). Algorithm:
   - **Base dimension:** the dimension being changed. For "add", it's the viz's first field. For drill down, it's the drilled dimension.
   - **Related fields:** all fields used by *other vizzes on the same dashboard that use the same dataset*.
   - **Candidates:** every visible, non-aggregated dimension in the dataset that is not excluded (4.3). Split into text/boolean fields and date/datetime fields.
   - **Score each candidate by join distance.** Build an undirected graph of models using the dataset's **active** relationships, then BFS from the base dimension's model.
     `score = max(0, 100 − 20 × hops)`, plus **+120** if the field is one of the related fields. Fields with score 0 or unreachable fields are dropped.
   - Sort each list by score. Take **text/boolean first, then dates**, and keep the top **5**.
   - **If fewer than 2 remain, show no suggestions.** A single suggestion is treated as noise.
3. Otherwise: no Suggested section. The "All fields" list still shows, with the first model expanded.

### 4.3 Excluded (disabled) fields

Excluded fields still show, but greyed out with a ✓ and the tooltip *"This field is already in the drill-down path"*. Exclusion rules:

| Picker | A field is excluded if… |
|---|---|
| Change | it's the field being changed, or it's already used anywhere in the viz (**date/datetime fields are never excluded**, because a date may be used at a different grain) |
| Add | it's already used anywhere in the viz (same date exception) |
| Drill down | it's the drilled dimension, or it was used in an earlier drill-down in history, or it's already used in the viz (same date exception) |

Fields are matched by `(model_id, field_name)`.

### 4.4 Selection

- Clicking an enabled field calls `option.buildTransformation()`. If the result is not null, it is emitted to the host, and the picker and parent menu close.
- "Remove breakdown" works the same way: its `buildTransformation` builds a RemoveDimension transformation.

---

## 5. Transformation rules (what each action does to the settings)

`F` = the new field object (built from `{model_id, field_name}` with default formatting). `label(F)` = `"{Model label}.{Field label}"`. History labels use only the part after the last dot.

### 5.1 Change breakdown

| Viz type | Patches | History label |
|---|---|---|
| Line family | replace `/fields/x_axis` **or** `/fields/series` with F. It targets `x_axis` if the changed field *is* the current x_axis, otherwise `series`. If it is x_axis: also replace `/settings/x_axis/title` with `label(F)` | `Breakdown changed: <b>City</b>` / `Changed 'Geo.Country' -> 'Geo.City'` |
| Pie family | replace `/fields/series` with F | same |
| Conversion funnel | replace `/fields/x_axis` with F | same |
| Pivot | `rows[idx] = F` (or `columns[idx]`). **Also remove every sort entry that referenced the replaced field** (matched by the field's uuid) | same |
| Metric KPI | whole-settings replace: turn into a pivot table, `values = [metric_value, metric_comparison_value?]`, `rows = [F]` | `Drilled down: <b>City</b>` |

### 5.2 Add breakdown

- **Line family**: if `x_axis` is empty, set `x_axis = F` (and its title). Otherwise set `series = F`. Only offered while there are fewer than 2 dimensions.
- **Pie / conversion funnel**: set `series` / `x_axis` = F (only offered when empty).
- **Pivot**: insert F into `rows` or `columns`. If the action came from a header (index `i`), insert at `i + 1`. Otherwise append at the end.
- Label: `Breakdown added: <b>Category</b>` / `Added 'Product.Category'`.

### 5.3 Remove breakdown

- **Line family**: set `x_axis` or `series` (whichever was removed) to empty `{}`.
- **Pie**: `series = {}`. **Conversion funnel**: `x_axis = {}`.
- **Pivot**: delete `rows[idx]` / `columns[idx]` **and** drop sorts that referenced it.
- Label: `Breakdown removed: <b>Country</b>` / `Removed 'Geo.Country'`.

### 5.4 Drill down (from a data point)

- Filters: keep the viz's own filters (drop the ones injected from dashboard and cross-filters, since those are re-applied later), then append the drill conditions (`field = clicked value`).
- Line family: `x_axis = F` and title. Pie family: `series = F`. Pivot: insert F at a computed spot:
  - If the user clicked a **row-total** cell (no row values, but has column values), add F as a **column** at index = number of column conditions.
  - Otherwise add F as a **row** at index = number of row conditions. So clicking a row-subtotal at depth 1 inserts at row position 1.
  - Which conditions to keep depends on the clicked cell type (row total, column total, subtotal, normal cell).
- `metadata.drill.conditions` stores the added filters. The Analyze dropdown uses this to list "Drilled down into: Country "Vietnam"". The picker uses it to exclude already-drilled fields.
- Label: `Drilled down: <b>City</b>` / `Drilled down into 'Geo.City'`.

---

## 6. Gating and configuration

### 6.1 When breakdown shows at all

All of these must be true:

1. A global feature flag is on (Holistics: `breakdown:enabled`).
2. The viz type is supported (2.1).
3. Breakdown is not disabled in config. It is **enabled unless set to `false`**, checked at the viz level and the dataset level:
   - `dataset.settings.analysis_interactions.breakdown.enabled`
   - `viz.settings.analysis_interactions.breakdown.enabled`
   If either is `false`, it's off.
4. For the pivot header menu: the general interaction rules for that viz context allow it (for example, not in a read-only or pending-render state).
5. Drill down additionally needs a clickable data point. Some embed contexts or older viz versions show it disabled, with a tooltip and a docs link.

### 6.2 Smart suggestions toggle

`analysis_interactions.breakdown.smart_suggestions_enabled = false` (dataset or viz) turns off the scoring algorithm. Curated groups and the All-fields list still show.

### 6.3 Curated breakdown groups

`context.analysis.breakdown.groups` (viz overrides dataset). See 4.2.

---

## 7. State and data flow

```
 ┌──────────────┐   option.buildTransformation()   ┌──────────────────────────┐
 │ Field picker │ ───────────────────────────────▶ │ host: onTransform(t)     │
 └──────────────┘                                  │  backward.push(t)        │
        ▲ options (each with buildTransformation)  │  forward = []            │
        │                                          └────────────┬─────────────┘
 ┌──────┴──────────────────────────┐                            │
 │ option builders                  │            appliedVizSetting = reduce(original, backward)
 │  in: appliedVizSetting, dataset, │                            │  (+ dashboard filters)
 │      field being changed/added,  │                            ▼
 │      related vizzes, drill hist. │                  re-query + re-render chart
 └──────────────────────────────────┘                            │
                                                                 ▼
                                    history UI reads backward/forward; title regenerated
```

- **Per-chart state**: two stacks, keyed by block id:
  - `backward: Transformation[]` holds the applied changes, in order.
  - `forward: Transformation[]` holds undone changes that can be redone.
  - New change: `backward.push(...)`, `forward = []`.
  - Undo(n): pop n from `backward`, unshift onto `forward`.
  - Redo(n): shift n from `forward`, push onto `backward`.
  - Reset: clear both.
- State lives in memory only (dashboard session). It is not in the URL and is not persisted.
- **Option lists are built lazily**, when the menu opens. Building them for every block up front was too expensive on large datasets. Build them through getter functions, not computed values.
- Options are always built from the **currently applied** settings, not the original. So the second change builds on the first.
- **Export** of a chart with ad-hoc changes sends the full applied settings (with filters already inside) instead of the saved chart id and dashboard filters. This avoids applying filters twice.
- **Telemetry** (optional): events for opening the Analyze menu, opening the change/add picker, selecting a field (smart suggestion or not), removing, and history navigation. Properties: viz type, whether smart suggestions are disabled, and the source of the field list (viz config / dataset config / default).

---

## 8. Edge cases to keep

- Changing the dimension that is the **x_axis** also updates the x-axis title. Changing `series` does not touch titles.
- Pivot change/remove **must clean up sorts** that reference the old field. Otherwise sorting points at a column that no longer exists.
- **Date fields stay pickable** even when already in the viz. This allows "Month → Week" style changes and adding the same date as a second grain.
- **Legacy/ad-hoc (custom) dimensions** defined only inside the viz can still be changed or removed. They have no exclusion logic, and their label falls back to the ad-hoc field's label.
- If the field being changed can't be resolved in the dataset, return an empty option list (show nothing). Don't crash.
- The pivot settings may be briefly empty while the viz type is changing. Treat a missing `pivot_data` as "no dimensions".
- A failed patch application keeps the last good settings.
- Smart suggestions with fewer than 2 results are hidden.

---

## 9. What to port vs. skip (suggested scope for Anfra)

**Core (port):**
- Slot model per viz type (2.1), the transformation object (2.2), the reduce-over-stack apply (2.3).
- Change / add / remove rules (5.1–5.3), including pivot index handling and sort cleanup.
- The field picker with search, model-grouped dimensions, exclusions, and the Remove footer.
- The history stack with Back / Forward / Reset and a regenerated title.
- One entry point: the "Breakdown" panel (3.2) is the cleanest UI to copy.

**Second pass:**
- Smart suggestions (4.2 step 2). It needs the model/relationship graph plus "other charts on the same dashboard using this dataset".
- Curated breakdown groups and the enable/disable config (6).
- Drill down from a data point (3.4 / 5.4).
- Pivot header context menu (3.3).

**Holistics-specific (skip unless Anfra has the same concept):** dataset custom views toggle, Metric KPI → pivot conversion, the old vs. new Analyze menu feature flag split, Snowplow tracking.

---

## Appendix: Holistics source map

All under `app/javascript/modules/`:

| Concern | File |
|---|---|
| Supported viz types / can-add rule | `Viz/utils/changeDimensions/allowChangeDimensionOnVizType.ts` |
| Current dimensions per viz type | `Viz/utils/changeDimensions/calcDimensionsToChange.ts` |
| "Change" option list + exclusions | `Viz/utils/changeDimensions/buildChangeDimensionOptions.ts` |
| "Add" option list | `Viz/utils/changeDimensions/buildAddDimensionOptions.ts` |
| Transformation builder (labels, per-type routing, pivot sorts) | `Viz/utils/changeDimensions/buildChangeDimensionVsTransformation.ts` |
| Patch generation (Change/Add/Remove/DrillDown) | `Viz/services/transformVizSetting.ts` (`updateChangeDimension`, `updateAddDimension`, `updateRemoveDimension`, `updateDrillDown`) |
| Picker list layout (suggested / all fields / model groups) | `Viz/utils/changeDimensions/buildDataModelHierarchyOptions.ts` |
| Smart suggestion scoring | `Viz/utils/drillDown/buildDimensionSuggestions.ts`, `Viz/utils/changeDimensions/buildSuggestedFields.ts` |
| Curated groups | `Viz/utils/drillDown/buildBreakdownGroupsOptions.ts`, `Drills/services/buildAnalysisViews.ts` |
| Enable / smart-suggestion config | `Drills/services/checkAnalysisInteractionsFeatureEnabled.ts` |
| Field picker component | `Viz/components/result/contextMenu/DimensionSelectMenu.vue` |
| Block Analyze dropdown | `DashboardAsCode/utils/analyzeDropdown.ts`, `DashboardAsCode/components/blocks/customControls/ChangeDimension.vue` |
| Analyze panel Breakdown section | `DataSets/components/analyzeMenu/breakdown/BreakdownSection.vue`, `.../breakdown/section.ts` |
| Pivot header menu | `Table/composables/useBreakdownOptions.ts` |
| Data point drill down | `Viz/components/result/contextMenu/VizResultContextMenuWrapper.vue`, `Viz/utils/drillDown/buildDrillDimensionOptions.ts`, `.../buildDrillDownVsTransformation.ts`, `.../calDrillDimensionPositionInPivotTable.ts` |
| History stacks | `Viz/composables/useVizAdhocTransformations.ts`, `DashboardAsCode/composables/useBlockAdhocInteractions.ts` |
| Applying stack + filters | `DashboardAsCode/composables/useVizBlockStates.ts` (`getAppliedVizSetting`) |
| History UI | `DashboardAsCode/components/blocks/customControls/BaseHistoryNavigation.vue` |
| Related vizzes for suggestions | `DashboardAsCode/utils/blocks.ts` (`getRelatedVizSettings`) |
| Telemetry | `Viz/utils/drillDown/breakdownUsageTracking.ts` |
