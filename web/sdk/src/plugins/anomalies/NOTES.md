# Anomalies plugin: drift, open questions and decisions

This note records where the `anomalies` plugin differs from its design, what is still open, and which decisions need an owner. Read it before changing the plugin, and update it when an item is settled.

**Sources**

- Design: the prototype and docs on the `uwu/anfra-design` branch of `holistics/anfra-demo-data`:
  - prototype: `apps/dashboards/anomaly-detection.html`;
  - flows, edge cases and design rules: `docs/anomaly-detection/overview.md`;
  - change history and feedback: `docs/anomaly-detection/what-we-did.md`.
- Method, from `holistics/skills`, `native-skills/system/holistics-common/`:
  - detection: `detect-anomaly`;
  - breakdown: `analyze-contribution`, with `analyze-contribution-null-safety`.
- The design doc names Vy as the owner of the logic: the baseline, rebounds and how fields are picked.

## 1. Built differently from the design, on purpose

| What | Design | Plugin | Why |
|---|---|---|---|
| Chart controls | The plugin draws Detect anomalies, the count and Clear anomalies on each chart | Apps draw their own controls with `query.anomalies`, as they do a download button with `query.export()` | Decided: follow the Export plugin's pattern, so apps own their layout. The skill reference (`anfra-build-data-app/references/plugins/anomalies.md`) shows apps how to build the controls |
| Where the panel lives | A floating card of its own | A compact popover anchored to the chart's block, which the SDK draws in the frame's plugin layer (`kernel.popover`), as anfra-host-example's Ask AI card is anchored | Decided 1 Dec 2026: not a tab in the host's side panel, and no new SDK surface. The popover is the SDK's existing surface for UI about the page's content, so it works in every host. Its limits are in section 5 |
| Where detection runs | The skill's query | The skill's AQL, run on the server as a variant of the chart's query | Matches the skill. An earlier version computed in the browser from the chart's rows and was changed |
| How much history a bucket needs | The skill: a bucket with fewer than 6 earlier buckets can't be decided | The same. The skill's query gives a verdict from the 4th bucket, and the plugin leaves the 4th to the 6th not assessed, for too little history | Matches the skill, since the review of 1 Dec 2026. Before, the plugin judged from the 4th |
| Which history the check uses | The baseline reaches back to the start of the series. The page's dates set only what shows | The same. Filters on the chart's date field are dropped, matched by the exact field name. Every other filter is kept | Matches. See section 5 for the cases this can't handle |
| A chart of several measures | Not covered: the prototype's charts have one measure each | `detect()` checks every measure, up to 5, in one query: each measure's part of the skill's query side by side, each judged on its own. Query & data shows a measure's own rows and its own part as a query of its own, and the SQL of the query that ran, for all of them. The panel stays as it is for one measure, and shows one at a time: the app offers each measure from its controls (a count per measure, calling `showDetails({ measure })`), and a mark's click opens its own measure. Every measure's marks show; the expected range shows for the measure the panel shows only. The count button's label counts a week unusual in two measures once | Decided 1 Dec 2026, with the panel unchanged rather than given a tab per measure, so the plugin's component needs no new UI. Joint detection across measures (a week unusual because two measures moved together) is a different method, and isn't planned. A measure split by a dimension (a line per channel) is the next step: the skill's query can partition its windows by that dimension |
| The breakdown's results | One field per page. The bars show the difference, and hovering one shows a table | The same, with the first 8 values and then Show all | Matches. The bars are drawn as the panel's own, not as an ECharts chart |

## 2. In the design, not built yet

| Item | Design | Notes |
|---|---|---|
| Summary filters | Above range, Below range and Rebounds work as filters. The list header names the filter, Clear filter sits by Sort, the pager counts only the filtered weeks, and a filter with no matches is disabled with a tooltip | The counts show as plain text now |
| Rebounds folded under their event | A rebound sits under the week before it, with its tag | The list is flat |
| Sort as a menu | One quiet button with a menu | A toggle button |
| Method & limits as a modal | A modal with Method and Limits tabs, and a key to the gauge | A popover with the same content |
| Modal tabs in the title row | Data / AQL / SQL and Method / Limits sit in the title row | In the modal's body |
| Details modal's first view | Opens on the week's value against the expected range, then the steps | Opens on step 1 |
| Re-run from Query & data | The query can be run again | Shows the rows, AQL and SQL only |
| Money and units | "$X", and changes in points for a rate | Plain numbers. The plugin doesn't read the measure's format yet |
| Default breakdown fields | The app's own list (`BD_DIMS`) when the catalog has none | No API for an app to supply fields |

## 3. Smaller UI differences from the prototype

The panel was compared with the prototype's code on 27 Nov 2026. These differences remain. They are smaller than those in section 2, and most need a change outside this plugin.

| Item | Prototype | Plugin | What it needs |
|---|---|---|---|
| A re-run in the panel | "Detecting…" shows while the check runs again after a filter change | The old findings show until the new ones arrive | The watch's status, which the panel can read now that both are in the frame |
| A failed check in the panel | "Couldn't detect anomalies: <message>" | The panel keeps the last findings. Only the app's count button says "Couldn't detect" | The same status as the row above |
| Row hover | Hovering or focusing a row highlights its point on the chart | No link from a row to the chart | An annotation state the app draws, set from the panel (both are in the frame now) |
| Filters (i) | "Dashboard filters applied", one row per filter with its name and value, "All" when not set, at most 3 values then "+N more", and "Not" for an exclusion | "Filters applied", a list of the filters that are set | A small change in `filtersTip` |
| Modal head | A mono label ("Details", "Query", "Breakdown"), a larger title, a muted "Revenue · Week of 5 Jan 2026" line, and an icon-only close with no rule under the head. Query & data is titled with the week's value | A plain title in a bordered head. The "measure · week" line sits in the body | A label and subtitle option on `kernel.modal`, in the kernel's shared modal (`app/ui/body.ts`) |
| Modal close | The backdrop, the close button or Escape closes a modal | The close button or Escape | A backdrop click in the kernel's shared modal |
| Picker focus | The search box takes focus | The kernel focuses the modal's close button | A way for modal content to take focus, in the kernel |
| The step charts in Details | ECharts minis with axes, gridlines and tooltips, in the app's chart colours | Plain SVG with no axes or hover | A chart library in the frame body, or richer SVG |
| Step 1 legend | Two keys, the previous and this week, in two columns | A third key for the expected value's dashed line | A copy and layout decision |
| Query & data columns | "Low", "High", "× off" | "Lower bound", "Upper bound", "Usual swings off" | Kept on purpose: these read more plainly |
| A rate's change | "↑ 1.2 points week over week" | A % change of the value | The measure's format |
| Picker head | A dataset badge beside the title, and a cube icon on each model | Neither | The same label option as the modal head |
| Breakdown toolbar | The script heads it "Breakdown by dimension", with an "N fields selected" button that reopens the picker | "By Country", a ‹ 1/N › pager and Change fields | A decision: the docs describe one field per page, which the plugin follows. The prototype's script draws an accordion row per field instead |
| Key finding extras | "Also concentrated in …" naming other fields' top values, and "The increase is spread across …: no single one dominates" | The key finding only | The skill's "spread" rule has no threshold (section 4) |
| The count button | Clicking it again closes the panel, with `aria-expanded` | It only opens the panel | A way for the app to know whether the panel is open |

Aligned in the same pass:
- **List:** the header reads "Revenue: dates (i)", and Method & limits sits by "All unusual weeks", or in the label row when nothing is unusual. Sort shows only with 2 or more weeks, and the row gauges reach at least 6 usual swings. A row's Rebound tag is quiet text, and the early-history note shows under the summary.
- **Details view:** the header gives way to the back link, and the week line reads "Week of …". The finding sits in a grey card with text-only Details and Query & data. The pager's tooltips also show on disabled arrows, and the tooltip copy follows the prototype.
- **Details modal:** step 1's and step 3's copy follow the prototype.
- **Breakdown:**
  - The section folds, with no rule above it.
  - The key finding names the value only.
  - The rate caveat sits behind an (i), and the extra overview sentence is gone.
  - Four values show first, with Show all and Show top 4.
  - The hover table names the value.
- **Picker:** the title reads "Choose fields to break down by". The footer has "N selected", a Clear that hides at 0, and a bordered Cancel beside a filled Break down. The count pills show only for ticked fields, and "No fields match" shows for an empty search.
- **Apps:** the count button reads "Detecting…" while a check runs.
- **The open week on the chart:** `query.anomalies.selected` names the week open in the panel, and its measure, and the skill's `drawSelected` shades its column, labels it with its period and value, and draws its dot larger. The panel clears it when the reader goes back to the list or closes the panel, and keeps it while one of its modals is open.

### Type and spacing, measured

On 27 Nov 2026 a script measured the prototype and the plugin side by side, both running locally. It read the computed font size, weight, line height, colour and position of each text element, in the list, the details view, both modals, the picker and the breakdown.

Fixed, so they now match the prototype and the anfra-design tokens:

| What | Was | Now |
|---|---|---|
| Base text in the panel | 13px on a 1.45 line height, the shared panel's base | 14/20, the `body` token |
| "Anomaly detection" label | 10px, weight 600, because the shared panel also styles `.kind` | 12/16 mono, weight 400, the `mono-label` token, under a class of its own |
| Counts, list heading, week line, "What's behind the change?" | Weight 400 or 600 | Weight 500, the `label` token |
| Row values | Weight 500 | Weight 600 |
| Usual swing, gauge labels, prompt | `fg-weak` colour | `muted`, as the prototype has |
| Verdict line, change sentence, Details and Query & data, the Details modal's paragraphs | `fg-weak` colour | `fg` |
| Gaps | The label to the period was 32px, and the back link to the week 37px | 52px and 56px |
| Details modal | A 220px step list with a violet selected step, and no chart titles | A 264px step list on a sunken column, a white selected step, and titles such as "Revenue over time, up to this week" |
| Query & data | 12px rows, plain verdicts, a bold selected row, no footer | 14px rows, verdict badges, a plain selected row, and a footer such as "Ran at 4:51 PM · 130 rows · 0.5 s" |
| Picker footer | 28px buttons, a black Break down | 32px buttons, the accent colour for Break down |

Left for a decision:

| What | Prototype | Plugin | Why |
|---|---|---|---|
| The count ("6 unusual weeks") and the value in the details view | 24/36, the count in violet | 20/28, both in ink | 24/36 isn't on anfra-design's type scale. `AGENTS.md` says to add a size to the design package before using it. Ink for the count was decided earlier |
| The shared panel's base size | Not applicable | 13px on a 1.45 line height, in `inspect/view.ts` | Every inspect tab uses it, and it isn't on the scale either. The Anomalies panel draws with the same stylesheet and sets 14/20 for itself. Changing the shared base would change every tab |
| Modal head | A mono label, a 20px title, a subtitle, no rule | A 14px title, weight 600, in a bordered bar | The kernel's shared modal (section 3) |

## 4. Open questions that need an owner

**For the logic owner (Vy) or the skill owners**

1. **The detect-anomaly skill's first change.** On this engine, the first week's previous value is treated as 0, so the first change is the whole first value. That change stays in every later spread, so early ranges are too wide, and "No change to judge" (a spread of 0) can never appear. A fix would skip the first change, by computing it only when the previous value isn't null.
2. **Should rebounds be flagged at all?** The algorithm is unchanged for now, and the UI marks rebounds as secondary. Raised by Vy, Di and Thống (S1).
3. **Which week the breakdown compares with.** The plugin and the skill use the week just before. Thống suggested the nearest normal week, since the week before can itself be unusual (I6). The change would be in one place: `previousOf` in `breakdowns.ts`.
4. **Rates in a breakdown.** When a rate's parts aren't clear, the skill says to ask the user, but a panel can't. The plugin checks whether the values add up to the total in both weeks, and shows "Shares are approximate" when they don't. Is that the rule we want?
5. **Who picks the fields.** The design's phase 1 has the reader pick them, and the plugin does the same. The skill picks the top 3 itself, which code can't reproduce. Automatic picking (phase 2) needs a dependency graph.
6. **"Spread broadly" note.** The skill flags a change with no dominant value, but gives no threshold. The plugin doesn't show this note.
7. **Breakdown detail and mixed units.** Thống asked for each field's detail to open step by step, and for % and $ shown together. Neither is designed yet.
8. **A new breakdown requirement.** `what-we-did.md` says one is coming. Check it before extending the breakdown.

**For product and design**

1. **Marks on load.** Notion intends the marks to show without a click (F1). Today a reader or the app has to call `detect()`.
2. **Other chart engines.** The skill's `drawAnnotations` helper draws on ECharts only (U7). Annotations themselves are engine-neutral.
3. **Acting on a flag.** Marking a flag as a known event, sharing it, or adding a note (F6).
4. **Copy review.** The design doc asks for copy to be proposed before it changes. The breakdown's sentences in `panel.ts` (`behindView`, `fieldNotes`) were adapted from the skill and haven't been reviewed. These include the overview line, the offsets, new and gone values, the share past 100% and the "approximate" note.
5. **An API for default fields.** Whether apps can pass their own breakdown fields, and how (see `BD_DIMS` in section 2).

## 5. Known limits and bugs

- **A date range on another date field stays.** Only filters on the chart's own date field are dropped. A range on a different date field still narrows the check's history.
- **A date range inside the measure stays.** If the chart's measure or one of its metrics filters dates itself, the check reuses it as written, and the history is cut short.
- **Filters on the chart's own names are dropped.** A condition that names something only the chart declares, such as `revenue > 100` on its measure's alias, has no meaning in the check's query, so it is dropped and the check sees more rows than the chart. The panel's filter list still shows it.
- **No `anomaly_flag` column.** The skill's query has one, a 1 or 0 for its own chart. The plugin draws with annotations from `verdict`, so it leaves the column out.
- **When the last bucket ends.** It ends at midnight in the timezone of the chart's query. When neither the app nor the host sets one, the server uses the repo's default, which the frame can't see, so the plugin uses UTC: in a repo whose default is behind UTC, a day can count as finished a few hours early.
- **Mixed conditions are dropped whole.** A condition like `date > X or country = 'VN'` is dropped, country part included, so that no date range gets back into the check.
- **Breakdown cost.** Each picked field runs one query, on top of the check.
- **Several measures, one query.** Every measure checked is in one query, so it fails or succeeds as a whole, and a measure added or dropped makes a new query the server's cache hasn't seen. Its SQL covers every measure: the server compiles no SQL for one measure's part alone.
- **More measures, more false alarms.** Each measure is judged at k = 3 on its own, with no correction for checking several. A chart of 5 measures flags a usual week by chance more often than a chart of one. The cap of 5 keeps this in bounds.
- **A measure the check can't reuse fails the check.** A measure worked out in the query with no AQL to reuse refuses the whole check, with its name in the error. Name the other measures with `detect({ measures })` to check them.
- **Which fields the picker offers.** Only text fields of the models the dataset's active relationships join to the chart's date field's model. A field of an unjoined model couldn't split the measure.
- **ID fields.** The field picker offers every text field the reader can see. The dataset metadata has no flag for an ID, so IDs can't be left out.
- **Picks live on the host.** The app's frame is sandboxed without storage, so the host half keeps the reader's picks in the host page's storage, by dataset (`anomalies.picks`).
- **One popover or modal at a time.** Details, Query & data and Break down open modals in the panel's place, and the panel opens again as it was when the modal closes. Another plugin's popover or menu opened over the page closes the panel.
- **The panel's size and place.** The panel is 340px wide, where the prototype's drawer is 440px, and as tall as its content, up to the frame's height. It opens beside the chart's block, on the right or else the left, and follows it as the page scrolls; the kernel's popover places it again as its content grows. Beside a chart as wide as the page there's no room, so it covers the chart's right side: the newest buckets and the app's controls in the chart's header sit under it until the reader closes it. Beside a narrower chart it covers the chart next to it.
- **No outline.** Ask AI outlines its node while its card is open. The panel doesn't: the SDK's overlay tints the whole chart, which hides the highlighted bucket.
- **No block, no anchor.** A chart in no block and with no `data-anfra-query` element gets the panel in the frame's top right corner.
- **Console error on modals.** Opening any of the plugin's modals from the panel logs "focus-without-user-activation". The kernel's modal focuses its close button (`app/ui/body.ts`). This is not specific to this plugin.

## 6. Where to try it

`apps/anomaly-detection/samples.html` in `anfra-demo-data`, on the `anomaly_samples` dataset, has one chart for each state:

- weekly revenue with spikes and rebounds;
- daily sign-ups;
- monthly orders with a yearly pattern;
- a flat plan price;
- a new product with too little history;
- revenue by country, with Country and date filters for the breakdown.
