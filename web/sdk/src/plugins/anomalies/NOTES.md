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
| Where the panel lives | A floating card of its own | A popover anchored to the chart's block, which the SDK draws in the frame's plugin layer (`kernel.popover`), as anfra-host-example's Ask AI card is anchored. It has a grip bar (`grip: true`) the reader drags it by, with its close button | Decided 1 Dec 2026: not a tab in the host's side panel. The popover is the SDK's existing surface for UI about the page's content, so it works in every host. The grip, added 4 Dec 2026 after the prototype, is the kernel's, so any plugin's popover can have one. Its limits are in section 5 |
| The panel's layout | One popover: a 420px list and a 520px week page. Method & limitations, and the field picker, open as a 420px panel on the popover's left. The week page has Breakdown, Details and Query & data as tabs under its card | The same, except the field picker, a popover under the button that opens it (15 Dec 2026 testing feedback, after the prototype's 7 Dec change) | Decided 4 Dec 2026; the week page narrowed from 640px on 21 Dec 2026 testing feedback |
| Where detection runs | The skill's query | The skill's AQL, run on the server as a variant of the chart's query | Matches the skill. An earlier version computed in the browser from the chart's rows and was changed |
| How much history a bucket needs | The skill: a bucket with fewer than 6 earlier buckets can't be decided | The same. The skill's query gives a verdict from the 4th bucket, and the plugin leaves the 4th to the 6th not assessed, for too little history | Matches the skill, since the review of 1 Dec 2026. Before, the plugin judged from the 4th |
| Which history the check uses | The baseline reaches back to the start of the series. The page's dates set only what shows | The same. Filters on the chart's date field are dropped, matched by the exact field name. Every other filter is kept | Matches. See section 5 for the cases this can't handle |
| A chart of several measures | Not covered: the prototype's charts have one measure each | `detect()` checks every measure, up to 5, in one query: each measure's part of the skill's query side by side, each judged on its own. Query & data shows a measure's own rows and its own part as a query of its own, and the SQL of the query that ran, for all of them. The panel shows one measure at a time: the app offers each measure from its controls (a count per measure, calling `showDetails({ measure })`), the panel's title has a menu of them, and a mark's click opens its own measure. Every measure's marks show; the expected range shows for the measure the panel shows only. The count button's label counts a week unusual in two measures once | Decided 1 Dec 2026, with the panel unchanged rather than given a tab per measure, so the plugin's component needs no new UI. Joint detection across measures (a week unusual because two measures moved together) is a different method, and isn't planned. A measure split by a dimension (a line per channel) is the next step: the skill's query can partition its windows by that dimension |
| The breakdown's results | The change, the key finding with "Also concentrated in …", "Break down by N dimensions" (the count reopens the picker), then a row per field under Field, Value and Contribution: its top value and that value's share as a bar and a number. A row opens to every value, and hovering one shows a table | The same, with "N fields" for "N dimensions", since the picker and the rest of the panel say fields. An open row lists its first 4 values, then Show all, and the skill's notes | Built 4 Dec 2026 after the prototype. The bars are the panel's own, not an ECharts chart |
| The list's head | The title names the measure: "6 unusual weeks of Revenue", with a menu of the chart's measures when it has several, and ", above range" under a filter. The dates checked under it. Sort and a filter icon at the right of "All unusual weeks", each with a menu; the filter menu counts each kind, and a dot on the icon shows a filter is on | The same, the title at 20px | Built 4 Dec 2026. The prototype's title is 16px, which isn't on anfra-design's type scale |

## 2. In the design, not built yet

| Item | Design | Notes |
|---|---|---|
| Rebounds folded under their event | A rebound sits under the week before it, with its tag | The list is flat |
| Re-run from Query & data | The query can be run again | Shows the rows, AQL and SQL only |
| Money and units | "$X", and changes in points for a rate | Plain numbers. The plugin doesn't read the measure's format yet. The plan is [value formats](../../../../../docs/implementations/value-formats.md) |
| Default breakdown fields | The app's own list (`BD_DIMS`) when the catalog has none | No API for an app to supply fields |

## 3. Smaller UI differences from the prototype

The panel was compared with the prototype's code on 27 Nov 2026. These differences remain. They are smaller than those in section 2, and most need a change outside this plugin.

| Item | Prototype | Plugin | What it needs |
|---|---|---|---|
| Filters (i) | "Dashboard filters applied", one row per filter with its name and value, "All" when not set, at most 3 values then "+N more", and "Not" for an exclusion | "Filters applied", a list of the filters that are set | A small change in `filtersTip` |
| The step charts in Details | ECharts minis with axes, gridlines and tooltips, over the whole history ("The 79 week-to-week changes before this week") | SVG marks under HTML axes: the values in the measure's format with a gridline each, the first and last buckets named, and a tooltip per bucket. They draw the last 60 buckets at most (`CHART_BUCKETS` in `explain.ts`), more than a year of weeks. 120, then 80, made the bars too thin and the bucket explained too hard to see, so the design's 79 weekly changes are cut. A chart cut short says so in its title ("The last 59 of 912 day-to-day changes …"), since the average and the usual swing use the whole history | Built 21 Dec 2026, without ECharts, which the SDK doesn't ship. The values chart starts at zero for a measure that can't go below it |
| Query & data columns | "Low", "High", "× off" | "Lower bound", "Upper bound", "Usual swings off" | Kept on purpose: these read more plainly |
| A rate's change | "↑ 1.2 points week over week" | A % change of the value | The measure's format ([value formats](../../../../../docs/implementations/value-formats.md)) |
| Key finding extras | "The increase is spread across …: no single one dominates" | Not shown. "Also concentrated in …" is | The skill's "spread" rule has no threshold (section 4); the prototype's own is a guess for the logic owner to confirm |
| The count button | Clicking it again closes the panel, with `aria-expanded` | It only opens the panel | A way for the app to know whether the panel is open |

Aligned in the same pass:
- **List:** Sort shows only with 2 or more weeks, and the row gauges reach at least 6 usual swings. A row's Rebound tag is quiet text.
- **Details view:** the header gives way to the back link, and the week line reads "Week of …". The finding sits in a grey card with text-only Details and Query & data. The pager's tooltips also show on disabled arrows, and the tooltip copy follows the prototype.
- **Details:** step 1's and step 3's copy follow the prototype.
- **Breakdown:**
  - The section folds, with no rule above it.
  - The key finding names the value only.
  - The rate caveat sits behind an (i), and the extra overview sentence is gone.
  - Four values show first, with Show all and Show top 4.
  - The hover table names the value.
- **Picker:** a popover under the button that opens it (Break down, or the count of fields), or above it when there's more room there, as the prototype's since 7 Dec 2026. "Break down by" and the dataset's name, a search that takes focus, the models with a cube and a plain muted count of the fields ticked, then "N selected", a Clear that hides at 0, and Break down. A press outside, Escape (the panel stays), another bucket or tab, or its button again closes it. Clearing every field is a pick too, which the prototype has no way to make: with a breakdown on the page, the button reads Remove breakdown and takes it off, and a press outside keeps the clear, though it drops other changes to the ticks. Either way the saved picks are forgotten (21 Dec 2026 testing feedback). "No fields match" shows for an empty search.
- **Apps:** the count button reads "Detecting…" while a check runs.
- **The open week on the chart:** `query.anomalies.selected` names the week open in the panel, and its measure, and the skill's `drawSelected` shades its column, labels it with its period and value, and draws its dot larger. The panel clears it when the reader goes back to the list or closes the panel, and keeps it while the field picker is open. Since 21 Dec 2026 it also names the list row the reader hovers or focuses, as the prototype's row hover does; leaving the row clears it. Query & data's table has no hover, as in the prototype: most of its rows are usual weeks, which `selected` can't name.

### Type and spacing, measured

On 27 Nov 2026 a script measured the prototype and the plugin side by side, both running locally. It read the computed font size, weight, line height, colour and position of each text element, in the list, the details view, both modals, the picker and the breakdown.

Fixed, so they now match the prototype and the anfra-design tokens:

| What | Was | Now |
|---|---|---|
| Base text in the panel | 13px on a 1.45 line height, the shared panel's base | 14/20, the `body` token |
| "Anomaly detection" label | 10px, weight 600, because the shared panel also styles `.kind` | 12/16 mono, weight 400, the `mono-label` token, under a class of its own |
| Counts, list heading, week line, "What's behind the change?" | Weight 400 or 600 | Weight 500, the `label` token |
| Row values | Weight 500 | Weight 600, then 400 on 16 Dec (below) |
| Usual swing, gauge labels, prompt | `fg-weak` colour | `muted`, as the prototype has |
| Verdict line, change sentence, Details and Query & data, the Details modal's paragraphs | `fg-weak` colour | `fg`. Since 17 Dec 2026, Details' explanations are `muted` again, as the testers asked |
| Gaps | The label to the period was 32px, and the back link to the week 37px | 52px and 56px |
| Details | A 220px step list with a violet selected step, and no chart titles | Chart titles such as "Revenue over time, up to this week". The 264px step list on a sunken column was replaced when Details became a tab (4 Dec 2026): a 160px list of steps on a line, the open step's number violet |
| Query & data | 12px rows, plain verdicts, a bold selected row, no footer | 14px rows, verdict badges, a plain selected row, and a footer such as "Ran at 4:51 PM · 130 rows · 0.5 s" |
| Picker footer | 28px buttons, a black Break down | 32px buttons, the accent colour for Break down |

Left for a decision:

| What | Prototype | Plugin | Why |
|---|---|---|---|
| The count ("6 unusual weeks") and the value in the details view | 24/36, the count in violet | 20/28, both in ink | 24/36 isn't on anfra-design's type scale. `AGENTS.md` says to add a size to the design package before using it. Ink for the count was decided earlier |
| The shared panel's base size | Not applicable | 13px on a 1.45 line height, in `inspect/view.ts` | Every inspect tab uses it, and it isn't on the scale either. The Anomalies panel draws with the same stylesheet and sets 14/20 for itself. Changing the shared base would change every tab |

### Testing feedback, 15 Dec 2026

From the Testing page of the plugin's feedback in Notion, the items marked red:

- **List rows:** one line a week, as the prototype's popover: the date (with Rebound under it), the gauge, the value. No grey card, a hover fill instead. The rows share their columns, so every gauge lines up. The "↑ 5.6× usual swing" line is gone; the gauge's tooltip and the row's label say it. The gauges' dots are red, as the week page's is.
- **The early-history note** ("Checked Revenue from … onward") is gone from the list. Limitations says the same under Early data points. The in-progress and no-data notes stay.
- **Method & limitations:** its label sits on the list's 28px label row, its title and tabs on one line beside the list's title, and its first line where the list's head is.
- **The week's value card:** 16px between the verdict and the gauge, and a tick at each end of the range.
- **Breakdown:** the change line at body weight, the sentence muted and ending in a full stop, and the prompt above the Break down button. The 17 Dec round changed the first two: the change line is at the label role, and the sentence has no full stop.
- **Details:** a step's number on the line's colour.

On 16 Dec 2026 every text in the panel was measured against `DESIGN.md` and brought onto its roles: numbers that aren't names (row values, shares, the key finding, sums, "3.9×") at body weight (the 17 Dec round put the sums' answers and "3.9×" at 600, and the key finding at 500), the dates line and the pager count at body, "See method & limitations" as the label role, the selected step in Details as the current nav item (500, in ink), Query & data's rows at body, the pager's arrows as chevron icons, tabular numbers in Details' legend, menu items' corners concentric with their menu, motion at hover's 160ms on `--anfra-ease-out`, and gaps on the 4px grid. Left for a decision: a type role for code (the code box borrows mono-label at 18px leading), the shared tooltip's 12px/1.45 type, focus rings' 3px offset, and violet used as decoration (the bar beside the change and key finding, the list title).

Not taken from the expected screenshots:

| What | Expected | Plugin | Why |
|---|---|---|---|
| Values | `$278,322`, rounded | `278,322.17`, as the rows carry them | The SDK doesn't know a field's format. A currency or a rounding rule needs the field's format from the core |
| The side panel's label | "Method" | "Method & limitations" | The panel has both tabs; the label names it whichever is open |
| The Break down prompt | "… the change over the period" | "… the change from the week before" | The change broken down is from the week before, not over the chart's period |

### Testing feedback, 17 Dec 2026

From the "New" items of the plugin's second test page in Notion, and the prototype's commit `a76fd0fe` for the offsets line:

- **Breakdown, the key insight:** the change and the key finding share one violet line, their headlines at the label role (500). After a run, the key finding takes the place of the "Revenue increased from … to …" sentence. That sentence, shown before a run, is one sentence, so it has no full stop.
- **Breakdown, a field's values:** an open field lists the values after its top one, which the row's head already shows. "Show top 4" still counts the head's. The values are at body size (14px), not caption.
- **Breakdown, the offsets line:** the values that moved the other way, largest offset first: three named, then how many more ("A, B, C and 4 more moved the other way, offsetting part of the drop"). It is muted caption on a grey line, not a bulleted list. The testers kept the line, so a reader sees offsets without opening every value.
- **Breakdown, a value's tooltip:** one rule, above Change. The shared stylesheet's table rule drew one under every row.
- **The week's value card:** the range and the track at one thickness (6px), the range a solid light violet, and the red dot without its white ring.
- **Details:** the explanation muted, with two lines kept for it so each step's sum starts at the same height. A sum's labels are muted and its values in ink, its answers at 600. The legend is caption, two keys a line, with keys the same colour as the marks: a light violet bar for the weeks' changes. The values chart draws the series in violet and leaves out the expected value's dashed line. The changes chart is titled "The N week-to-week changes before this week". The words follow the prototype: "Expected value ± 3 usual swings …" and "This week was **3.9×** that, outside the allowed expected range of 3×."

Not taken from the expected screenshots:

| What | Expected | Plugin | Why |
|---|---|---|---|
| A value's tooltip | Dark, "Week of 2 Feb 2026" | Light, "2 Feb 2026" | The item asked for the rules only. The tooltip's look is shared with the inspect tabs |
| "3.9×" in the Flag step | Bold | 600, as the sums' answers | `DESIGN.md` has no inline emphasis. 600 is the heading role's weight |

### Re-runs and failures in the panel, 21 Dec 2026

From section 3, where the prototype differed:

- **A check running again** (a filter or a refresh changed the chart): the panel shows "Detecting… The chart changed, so it is being checked again" in place of the last check's weeks, and the chart highlights none. Before, the last check's weeks showed as if they were the chart's. The week open stays chosen, and its page opens again when the new check still flags it. The field picker closes.
- **A failed check:** the panel shows "Couldn't detect anomalies." and the error's message, in place of the last check's weeks. Before, only the app's count button said so.

The detection controller now tells the panel controller when a check starts or fails (`statusChanged`), not only when one finishes.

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
- **More than 5 measures does nothing a reader sees.** `detect()` with no measures named, on a chart of more than 5, rejects before it starts, so `status` stays `off`. The skill's controls ignore `detect()`'s rejection and draw from `status`, so Detect anomalies looks dead. A fix would set `failed`, so Couldn't detect shows the reason, or check the first 5 and say so. Unknown or misnamed measures reject the same way, but those are the app's mistake, and the promise tells its developer.
- **The reader sees the query's name in a refusal.** A chart the check refuses fails with "Query 'hourlySales' can't be checked for anomalies. …", and Couldn't detect's tooltip and the panel show that message as it is. The query's name is the app's, not the reader's. They should show the reason alone.
- **A refusal offers Retry.** A chart the check refuses (dates by hour, say) fails the same way on Retry until the chart changes. The design gives every failure a Retry, so this is the design's call.
- **A measure the check can't reuse fails the check.** A measure worked out in the query with no AQL to reuse refuses the whole check, with its name in the error. Name the other measures with `detect({ measures })` to check them.
- **Which fields the picker offers.** Only text fields of the models the dataset's active relationships join to the chart's date field's model. A field of an unjoined model couldn't split the measure.
- **ID fields.** The field picker offers every text field the reader can see. The dataset metadata has no flag for an ID, so IDs can't be left out.
- **Picks live on the host.** The app's frame is sandboxed without storage, so the host half keeps the reader's picks in the host page's storage, by dataset (`anomalies.picks`).
- **One popover at a time.** Another plugin's popover or menu opened over the page closes the panel. The field picker is the panel's own, drawn in it, so it doesn't count.
- **The panel's size and place.** The list is 420px wide and the week page 520px, both 520px tall (less in a short frame), scrolling inside; the week page's head (back to the list, the week, its pager) stays put while the rest scrolls. Method & limitations adds 420px on the list's left. It opens beside the chart's block, on the right or else the left, and follows it as the page scrolls; it keeps its right edge, so the week page and the side panel widen it to the left. Beside a chart as wide as the page there's no room, so it covers the chart's right side until the reader drags it away by its grip. Once dropped, it stays where it was dropped until the reader closes it; it then opens beside the chart again.
- **Dragging by pointer only.** The grip has no keyboard way to move the panel.
- **No outline.** Ask AI outlines its node while its card is open. The panel doesn't: the SDK's overlay tints the whole chart, which hides the highlighted bucket.
- **No block, no anchor.** A chart in no block and with no `data-anfra-query` element gets the panel in the frame's top right corner.

## 6. Where to try it

`apps/anomaly-detection/samples.html` in `anfra-demo-data`, on the `anomaly_samples` dataset, has one chart for each state:

- weekly revenue with spikes and rebounds;
- daily sign-ups;
- monthly orders with a yearly pattern;
- a flat plan price;
- a new product with too little history;
- revenue by country, with Country and date filters for the breakdown;
- sales by week or by hour: by hour the check fails, as detection can't group by hours. Switch to it with the panel open to see the failure there.
