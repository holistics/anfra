# The anomalies plugin

`anomalies` finds unusual values in a chart over time, marks them on the chart, and explains each one in a panel beside it. This doc says how it decides, why it is built the way it is, and what it can't do yet.

- The API, member by member: `QueryAnomalies` in `web/sdk/src/common/types.ts`.
- How an app draws the controls, the marks and the highlighted bucket: the build-data-app skill's `references/plugins/anomalies.md`.
- How any plugin reaches the frame, annotates a query or opens a popover: [SDK plugins](sdk-plugins.md).

A **bucket** is one point of the series: a day, week, month, quarter or year.

## What it can check

A query whose result is one series over time: one date dimension and at least one number measure. The date must be a dataset field, not one worked out in the query, and grouped by day, week, month, quarter or year. A chart split by a second dimension can't be checked.

**The app and the reader have to be allowed the check's query, and the check has to be able to carry the chart's query over.** The check and the breakdown are queries the app doesn't declare, so the plugin's host half makes them as [exploratory queries](app-declaration.md#exploratory-queries) (`anomalies.runQuery`), as "View underlying data" does. `available` is `false`, and `detect()` says why:

- in an app loaded with `Anfra.loadApp()`, unless its declaration sets `guardrails.allowPluginExploratoryQueries`. An app made with `Anfra.createApp()` always allows them.
- for a reader who can't query the dataset, even if they may use the app.
- for a query with parts the check would lose ([below](#the-checks-query)).
- for a query whose date is worked out in it, or grouped by another grain, such as hour.

## How a bucket is judged

The method is the detect-anomaly skill's. It judges the **change** from the bucket before, not the value:

| Step | How |
|---|---|
| Expected value | The previous bucket's value, plus the average of all earlier changes |
| Usual swing | The sample standard deviation of all earlier changes |
| Expected range | The expected value ± 3 usual swings (`DEFAULT_K` in `detect.ts`) |
| Unusual | The value is more than 3 usual swings from the expected value |

The skill leaves the rest to its caller, and the plugin decides it:

- **Too little history.** The first 6 buckets get no verdict (`LEAD_IN`). The skill's query answers from the 4th, but its text says fewer than 6 earlier buckets can't decide.
- **A bucket that isn't over** gets no verdict, nor does any after it (a series of bookings has future ones): a part of a week would read as a drop. A bucket ends at midnight in the query's timezone.
- **A rebound** is an unusual bucket right after an unusual one in the other direction. Because the method judges changes, a return to normal looks like a jump too. It is still flagged, but labelled, and counted apart from "above" and "below".
- **A range below zero** is shown from zero when no value of the series is negative.

The Limitations tab also warns when an early flag widened every later range, and when flags fall on the same month or quarter in different years. The list says when buckets are missing.

## The check's query

- **It runs on the server, in AQL,** as a variant of the chart's query (stamped `variant: 'anomalies'`). An earlier version worked it out in the browser from the chart's rows. It moved so that the plugin and the skill give the same answer, and so that the history can reach past the chart's dates.
- **It covers the whole series, not the chart's dates.** Narrowing a page to the last 12 weeks must not change what counts as usual. The chart's dates only decide which verdicts show.
- **So filters on the chart's date field are dropped,** and the chart's other filters are kept. A condition or an "or" filter that names the date field anywhere is dropped whole, so that no date range gets back in.
- **The grain is the query's own:** its date drill's, or the one it truncates the date to. Only a query that groups by the date field as it is has its grain read from the step between its rows.
- **A query with parts the check would lose is refused:** `relationships`, pivot blocks, steps after the `explore`, or no `explore` at all. `having`, `sorts` and `limit` are dropped, since they choose which buckets show and don't change a bucket's value.
- **The check's values are compared with the chart's,** and the panel says for which buckets they differ. This catches what the check can't carry over, such as a cross-filter on dates and countries together. When only a date range was dropped, the first and last buckets are left out of the comparison, since the range may cut them short.
- **An answer cached before the chart's rows were read isn't used** (`minCachedAt`), in the check and in a breakdown, so a refreshed chart isn't judged on old data.
- **Every measure is checked in one query, at most 5** (`MAX_MEASURES`). Each is judged on its own. Two measures that moved together are not detected as such: that is a different method.
- **Each new result of the chart is checked again** until `clear()`. Meanwhile, or when that check failed, the panel says so instead of showing findings that no longer match the chart. The bucket the reader had open opens again if it is still unusual.

## What the app draws, and what the plugin draws

- **The app draws the controls and the marks.** The plugin sets annotations: a `mark` on each unusual bucket of every measure, and a `series` band for the expected range of the measure the panel shows. The app's layout and colours stay its own, as with `query.export()`.
- **`selected` tells the app which bucket to highlight:** the one open in the panel, or the row pointed at in its list.
- **The plugin draws the panel,** a kernel popover beside the chart, not a tab in the host's side panel. A popover works in every host with no host UI of its own. It has a grip because beside a chart as wide as the page it covers part of that chart.
- **The panel shows one measure at a time,** so its layout is the same for one measure and for five. The app offers each measure with `showDetails({ measure })`, and the panel's title has a menu of them.

## The breakdown

The breakdown splits a bucket's change from the bucket before across the values of a field, by the analyze-contribution skill:

- **The net change comes from the check's own rows,** never from adding up the values' changes, which is wrong for a rate or an average.
- **A value's share** is its change divided by the net change. Values are ranked by change, and the key finding is the field whose top value has the largest share.
- **When the values don't add up to the total** in both buckets (within 0.5%), the panel says the shares are approximate.
- **The reader picks the fields.** The skill picks them by judgement, which code can't reproduce. The picker offers the visible text fields of the models that active relationships join to the date field's model, since a field of any other model can't split the measure. A field the chart filters to one value is listed but can't be picked.
- **A filter on an aggregate is left out** ("revenue over 1,000"). The chart holds each bucket's total to it. In a breakdown it would hold each value to it, and hide the small ones.
- **Each field is a query,** so one that fails or is slow doesn't hold back the others.
- **The last picks are ticked again,** per dataset, for the page's other charts and buckets. The frame keeps them in memory, so a reload forgets them.

## Known limits

**The check's history**

- A date range on another date field, or inside the measure itself, still narrows the history.
- A condition on one of the chart's own columns, such as `revenue > 100` on a measure's alias, is dropped, because the check's query has no such column. The check then covers buckets the chart hides, with the same value for those it shows. The panel still lists the filter.
- When neither the app nor the host sets a timezone, the last bucket is taken to end at midnight UTC, because the frame can't see the repo's default. In a repo behind UTC, a day can count as finished a few hours early.
- A chart that groups by the date field as it is, with no truncation or date drill, has its grain guessed from its rows. One row is refused with a message about its grain, and sparse rows can read as a longer grain.

**Several measures**

- The check fails or succeeds for all of them. One measure with no AQL to reuse refuses the whole check: name the others with `detect({ measures })`.
- The more measures, the more flags by chance: nothing corrects for checking several.
- On a chart of more than 5 with none named, `detect()` rejects and `status` stays `off`. A button that reads only `status` looks as if it did nothing. Setting `failed`, with the reason, would fix it.

**The panel**

- The skill's controls offer Retry after any failure. For a chart the check refuses, it fails the same way until the chart changes.
- On a Retry, the panel says the chart changed, even when it didn't.
- The picker can't leave out ID fields: a dataset doesn't say which fields are IDs.
- The grip moves the panel by pointer only, not by keyboard.
- Another plugin's popover or menu closes the panel, since the kernel shows one at a time.
- A chart in no block, with no `data-anfra-query` element, gets the panel in the frame's top right corner.

## Not built yet

- **Values in the measure's format** (`$54,625`, and a rate's change in points). The panel writes plain numbers. This is planned for every plugin at once, as work of its own.
- **Rebounds folded under the bucket they follow.** The list is flat.
- **Running the check's query again from Query & data.**
- **Fields an app suggests for the breakdown.** There is no API for it.
- **A measure split by a dimension,** such as a line per channel. The skill's query can partition its windows by that dimension, so this is the natural next step.

## Open questions

**About the method**

1. The first bucket's previous value reads as 0, so the first change is the whole first value. It stays in every later average and swing, which makes the early ranges too wide, and means a series that never moves still gets a range. Skipping that first change would fix it, in the skill as well as here.
2. Should a rebound be flagged at all?
3. Should a breakdown compare with the nearest usual bucket instead of the one just before, which may be unusual itself? The choice is made in one place, `previousOf` in `breakdowns.ts`.
4. For a rate, is "the shares are approximate" enough? The skill asks the user what the rate is made of, which a panel can't.
5. When is a change "spread broadly", with no main driver? The skill names the case but gives no threshold, so the panel doesn't say it.

**About the product**

1. Should marks show without a click? Today the reader or the app has to call `detect()`.
2. Should a reader be able to act on a flag: mark it as a known event, share it, add a note?
3. The skill's drawing helper covers ECharts only. Annotations work with any chart library, but each needs its own helper.
