# Implementation: showing a value in its field's format

A field or metric in AML can declare how its values display: `format: "[$$]#,###0"` shows `278322.17` as `$278,322`. anfra's core already reads that format, but the SDK drops it, so no Data App or plugin can show a value the way the modeler declared. This doc plans carrying the format through the SDK, and using it first in the anomalies plugin, which today shows `278,322.17` where its designs show `$278,322`.

It's written as a handoff: what exists, what is missing, the order to build it in, and what to check before starting.

**Status (22 Dec 2026): built, then reverted.** Steps 1 to 3 were built in `70837e56` and reverted from the anomalies branch, while how an app sets a format of its own (see "Next: a format the app sets") is decided first: a reader of AML's patterns that only the anomalies panel uses may not be the right base. The SDK drops the format again, and the panel writes plain numbers. The plan, what the wire carries and how the reader worked stay below as the record; `git show 70837e56` has the code.

## Why

- **The anomalies panel shows money as bare numbers.** Its testers' expected screenshots show `$178,540`, `± $52,311` and `$0 … $300,000` on chart axes. The plugin shows `178,540.37`, because all it has is the number. The gap is logged in [the plugin's notes](../../web/sdk/src/plugins/anomalies/NOTES.md), under "Not taken from the expected screenshots".
- **The modeler already said how the value reads.** A currency, the decimals, a percentage, a `K`/`M` scale: AML declares these once per field, and every surface should follow them rather than guess.
- **Any app could use it.** A KPI tile or a chart's axis has the same need. The SDK change below is general. The anomalies plugin is its first user.

## What exists today

| Piece | Where | What it does |
|---|---|---|
| The AML `format` | a field or metric in a `*.model.aml` or `*.dataset.aml` | A pattern string, or `{ pattern, groupSeparator, decimalSeparator }`. Grammar below. |
| The core sends it | `internal/sidecar/anfranode/show.go:135`, `ShowField.Format` (`any`, `json:"format,omitzero"`) | `core.show` returns each field's and metric's `format`. In the SDK's generated types it's `format?: unknown` (`web/sdk/src/api/schema.d.ts`). |
| The SDK drops it | `toDescriptor` in `web/sdk/src/api/datasets.ts` | Maps `ShowDataset` to `DatasetDescriptor` and copies a field's name, label, type and flags, and a metric's name, label and type. `format` is not copied. |
| The descriptor has no room for it | `DatasetDescriptor` in `web/sdk/src/common/types.ts` | No `format` on a field or a metric. |
| A result column names its field | `ColumnMeta` in `web/sdk/src/common/types.ts`, from `Column` in `internal/command/query/result.go` | `fieldName`, `modelId` (absent for a metric) and `adhoc`. The plugin can find a measure's field without reading the AQL. |
| The anomalies plugin formats every number one way | `formatValue` and `formatChange` in `web/sdk/src/plugins/anomalies/findings.ts` | `Intl.NumberFormat('en-US', { maximumFractionDigits: 2 })`. About 34 call sites across `panel.ts`, `explainView.ts` and `queryView.ts`. |
| A reference formatter | the holistics repo, `app/javascript/modules/Formatting/utils/` (`toNumberFormat.ts` parses a pattern, `formatNumber.ts` formats) | How Holistics itself reads these patterns. Use it to match behaviour, not as code to copy: it depends on lodash, bignumber.js and feature toggles. |
| The demo repo declares no formats | `anfra-demo-data` | No `format:` in any `.aml`, so the test page can't show a currency until one is added. |

### The pattern grammar

From [Holistics' number format reference](https://docs.holistics.io/reference/aml/number-format), and the anfra-convert-looker skill's summary in `skills/plugins/anfra/skills/anfra-convert-looker/references/field.md` ("value_format"). A pattern has this order: currency prefix, integer part, decimals, percent, scale letter, suffix.

| Part | Example | Means |
|---|---|---|
| Currency | `[$$]`, `[$€]`, `[$£]` in front | The text between `[$` and `]`, before the number |
| Integer part | `#,###` | Grouped thousands |
| Decimals | `#,###0.00` | Two decimal places. `#,###` alone means none. |
| Percent | `%` | Multiply by 100 and add `%`. `\\%` adds the sign without multiplying. |
| Scale | `,"K"`, `,,"M"`, `,,,"B"` | Divide by 1,000 per comma, then add the letter |
| Auto scale | `"A"` | Pick K, M or B by the value's size |
| Suffix | `[$ GiB]` at the end | Text after the number |

The object form adds `groupSeparator` (`,` by default, or `.` or a space) and `decimalSeparator` (`.` by default, or `,`). A date field's `format` is a date pattern instead. This plan covers number formats only.

## The plan

### 1. The SDK carries the format (SDK only, no core change)

- Add an optional `format` to a field and a metric in `DatasetDescriptor` (`common/types.ts`), with a `doc` comment that says what it is: how a value displays, as the AML declares it.
- Type it as the two AML shapes, not `unknown`: `string | { pattern: string, groupSeparator?: ',' | '.' | ' ', decimalSeparator?: ',' | '.' }`. Check the shape first (below), and drop a value of any other shape rather than pass it on.
- Copy it in `toDescriptor` (`api/datasets.ts`) for fields and metrics.
- Tests: `toDescriptor` keeps a string format and an object format, and leaves `format` out when the core sends none.
- The descriptor is "supplied by the provisioner" (see its doc comment). anfra serve builds it with `toDescriptor`. A host that builds its own, such as anfra Cloud, needs to pass `format` too, or apps there show plain numbers. The field is optional, so nothing breaks meanwhile.

This adds to the SDK's public types without breaking them. No API contract changes, since `core.show` already returns `format`.

### 2. A formatter for number patterns (SDK, shared)

- A function that takes a format and returns a function from a number to its text. Put it where any app or plugin can import it (for example `web/sdk/src/common/`), not inside the anomalies plugin.
- Parse once per format, not once per value: a chart formats hundreds of values.
- Build on `Intl.NumberFormat` for grouping and decimals, then apply the currency, the scale letter, the percent and the separators.
- **Fall back, never guess.** A pattern the parser doesn't fully understand, such as conditional sections (`[>=1000]…;…`), formats as the plugin does today. Showing `$1.2` where the modeler meant `$1.2M` is worse than showing `1,234,567`.
- A negative value keeps the currency after the sign: `−$1,234`. The anomalies plugin writes changes as `+$1,234` and `−$1,234` (see `formatChange`), so the formatter needs a way to format the absolute value and let the caller add the sign.
- Tests: one per grammar row above, the object form's separators, a negative value, zero, and a pattern that falls back.
- Match Holistics: run the same patterns through the reference formatter (holistics repo, above) and compare. Where they differ, follow Holistics, since users see both.

### 3. The anomalies plugin uses it

- **Find the measure's format.** The plugin checks a measure that is a result column (`ColumnMeta`), and knows the dataset (`check.plan.scope.dataset`) and the descriptors (`kernel.sdk.datasets`, already read in `breakdowns.ts` and `panels.ts`).
  - `adhoc: false` with a `modelId`: the field `fieldName` of that model in `data_models`.
  - `adhoc: false` without a `modelId`: the metric `fieldName` in `metrics`.
  - `adhoc: true`, as in `sum(orders.amount)` written in the query: no format. Keep today's formatting. Inheriting the format of the field inside the expression is a guess, so leave it out.
- **Carry it with the findings.** Add the formatter to what the panel already passes around for a measure (`Findings`, built in `findingsOf` in `report.ts`, next to `measureLabel`; and `Explanation` in `explain.ts` for Details). Then `formatValue` and `formatChange` stop being module-level functions and become the measure's.
- **Replace the call sites.** Every number shown is the measure's value or a difference of two (a change, a gap, a usual swing, a range end), so all of them take the measure's format. Shares (`85%`), multiples (`3.9×`) and counts are not the measure's unit and keep their own formatting.
- **Query & data** (`queryView.ts`) shows the check's raw rows. Leave those raw, so a reader can compare them with the SQL's output.
- Tests: a measure with `[$$]#,###0` shows `$278,322` in the list, the value card, the breakdown and Details; an adhoc measure shows today's formatting.

### 4. The demo repo and the test page

- Add a `format` to the revenue metrics in `anfra-demo-data`, such as `format: "[$$]#,###0"` on `revenue` and `regional_revenue`. That's a different repo, so its change goes in its own PR.
- Check the panel on `apps/anomaly-detection/samples` with `make dev`, against the testers' expected screenshots on the Notion page "Anomaly plugin - Test" (16 Dec 2026).

## Before starting

1. **Check the format's shape on the wire.** Add a `format` to a field in a local repo, run `anfra show <dataset fqn> --json`, and look at what `format` holds for a string pattern and for the object form. The plan assumes the core passes the AML value through as it is.
2. **Check that a metric's format comes through.** `ShowField` covers fields and metrics alike. Confirm on a dataset metric, which is what the demo charts use (`measures { revenue: revenue }`).
3. **Read the reference formatter's tests** in the holistics repo, if it has any, for the edge cases Holistics already handles.

## What the wire carries

Checked on 21 Dec 2026 with anfra 0.24.0 and the pinned anfra-node (0.17.0), on a copy of `anfra-demo-data`:

- **A pattern comes through as it is**, on a model's dimension and on a dataset's metric alike: `format: '[$$]#,###0'` on the metric `revenue` shows as `"format": "[$$]#,###0"`.
- **The full form is dropped.** AML writes it as a block, `format { pattern: '#,###0.0' groupSeparator: ' ' decimalSeparator: ',' }` (not `format: { … }`, which fails to compile). It compiles, but `anfra show` has no `format` for that field or metric. So until anfra-node passes it on, a field in the full form shows as if it had no format. The SDK reads the full form already, so nothing in the SDK changes when the core starts sending it.

- **A measure the query writes isn't always marked `adhoc`.** `measures { revenue: sum(daily_metrics.revenue) }` comes back with `adhoc: false`, `modelId: daily_metrics` and `fieldName: revenue`: the dimension inside it. So the plugin takes a column's format only when its `expression` is the field's name and nothing more (`daily_metrics.revenue_k`, or `revenue` for a metric). Otherwise a query-written measure would inherit its field's format, which step 3 rules out.

## How the formatter reads a pattern

`numberFormatter` follows Holistics' reference formatter (`toNumberFormat.ts`, `formatNumber.ts`), and its tests take their cases from Holistics' own:

- Every number has its thousands grouped, with `#,###` in the pattern or not, as Holistics does.
- A pattern with neither an integer part nor decimals (`[$$]` alone) has two decimals.
- A percent shows no currency. A negative number's sign goes before the currency: `-$1,234`.
- Rounding is half up on the decimal the value is written as (`1.005` to two decimals is `1.01`), as Holistics' BigNumber rounds, not on the binary fraction near it.
- `none` writes the number as it is, ungrouped.
- Where it differs: the whole pattern must match, where Holistics reads what it can from the start and ignores the rest. A pattern with a part it doesn't know (a conditional section, a date pattern, two styles such as `\\%,"K"`) gives no formatter, and the caller writes the number its own way.

## Next: a format the app sets

Today a plugin writes a measure in the format AML declares for its field or metric, and as a plain number when there is none. An app has no say, though it draws its own charts in a format of its own, and AML has nothing for a measure the query writes itself. These are the approaches considered on 21 Dec 2026, from the narrowest to the broadest. None is built.

| Approach | Example | For | Against |
|---|---|---|---|
| 1. An option of the plugin's call | `query.anomalies.detect({ formats: { revenue: '[$$]#,##0' } })` | The smallest change: only the anomalies plugin, no core or query API | Helps one plugin. The next plugin that writes values needs its own option, and the app says the same format again |
| 2. A format per column of the query | `app.createQuery('weeklyRevenue', { dataset, aql, formats: { revenue: '[$$]#,##0' } })` | The format sits with the query whose columns it describes, and every plugin reads it the same way. It covers a measure the query writes itself, and one metric written two ways on one page. It fits `query.update()` | Adds to the public query API (`QueryUpdate`, the inspect JSON, the generated types). The app's own chart code says the format too, unless it reads it back from the query |
| 3. A format per field, for the whole app | `Anfra.createApp({ formats: { 'orders.amount': '[$$]#,##0', revenue: '0.0%' } })` | Said once, for every query that uses the field or metric: an app-wide override of AML | By field, so it has AML's gap for a measure the query writes itself, and can't write one metric two ways |
| 4. A function in place of a pattern | `detect({ formatValue: (value, measure) => money.format(value) })` | Full control: the app reuses the `Intl.NumberFormat` its charts use, so the panel matches them exactly. The panel runs in the app's frame, so a function can be handed to it | Not serializable: the inspect JSON, agents and the host can't see it. Its text is opaque, so a rate's change in points or a share can't be derived from it |
| 5. `Intl.NumberFormatOptions` in place of a pattern (a syntax, for 1 to 3) | `formats: { revenue: { style: 'currency', currency: 'USD', maximumFractionDigits: 0 } }` | JavaScript's own options (the `Intl.NumberFormat` built-in), which app developers and agents already write. Locale-aware, and serializable | A second format language beside AML's patterns: the SDK reads both, and a modeler's format and an app's override are written differently |

Two more were weighed, as ways to avoid a pattern reader in the SDK that only one plugin uses:

| Approach | For | Against |
|---|---|---|
| 6. The core turns the AML format into `Intl.NumberFormatOptions` (in `core.show`, beside or in place of the pattern), and the SDK only applies them | AML is read once, in the core, which compiles it already. The SDK has no parser, and apps get the same options to match the modeler's format | A change to the core's API. Parts of the grammar have no Intl equivalent (a text literal such as `"A"`, custom separators), so the core drops or describes them |
| 7. The server writes the values, display strings beside the numbers | No formatter in the SDK at all | The panel works out most of what it shows (changes, shares, sums, ranges, the breakdown), so it needs a formatter anyway. Not workable for the panel |

### Background

- **Apps format their own values, and have from the start.** The anfra-build-data-app skill tells them to: `api.md` since its first version (7 Oct 2026: values arrive raw, display them with `Intl.NumberFormat`), and `app-design.md` and `example.html` since 9 Nov 2026 (one formatter per kind, currency and precision read from the AML by hand, a map from alias to formatter). The anomalies panel came later and was the odd one out: it wrote every value with one fixed formatter, and nothing let an app change it.
- **Before step 3, an app couldn't make the panel follow its format.** What the app draws did follow it: the chart's marks, the expected range in its tooltips (`drawAnnotations`'s `format`), the highlighted bucket's label (`drawSelected`'s `format`) and its own controls. The panel showed "54,624.31" beside a chart that said "$54,624". The only ways round it were rewriting the panel's text in its shadow root, which breaks on every redraw, or drawing a list of its own from `summary.unusual`, which loses everything only the panel has.
- **`Intl.NumberFormatOptions` is a JavaScript built-in,** not something anfra added. Plugins used it inside with fixed options (the anomalies plugin's plain numbers, view-underlying-data's values), and apps write their charts with it. No SDK API has taken it from an app.
- **Step 2's reader is small:** 89 lines in `common/numberFormat.ts` that read the common grammar and hand the writing to `Intl.NumberFormat`, giving up on a pattern they can't fully read. The anomalies panel is its only user.
- **View-underlying-data has the same gap.** Its table writes every number with `Intl.NumberFormat(undefined, { maximumFractionDigits: 20 })`, so a revenue shows "278,322.17" and a rate "0.123". Export writes raw values on purpose, for other tools; inspect is a developer's view; render pictures what the app drew.
- **`app-design.md` says the SDK doesn't carry a measure's format.** With step 1 reverted that is true again; it goes out of date when the descriptor carries the format.

### Suggested: approach 1, with `Intl.NumberFormatOptions`

For the panel, approach 1 fits best: the panel takes the format the app already wrote for its charts. The shape:

```js
query.anomalies.detect({
  formats: { revenue: { style: 'currency', currency: 'USD', maximumFractionDigits: 0 } },
});
```

- **Options, not a function.** Options are plain data, so the inspect JSON and agents can see them, and `style: 'percent'` tells the panel a measure is a rate, so it can write the change in points.
- **The full format, not the compact one.** An app keeps a compact formatter for axes ($1.2M) and a full one for tables and tooltips. The panel shows exact values, so it takes the full one. The skill has to say so.
- **The app's format, then AML's, then a plain number.** Step 2's reader stays as the fallback, so a page that passes nothing still gets the modeler's format. Approach 6 could later replace the reader without losing AML's formats.
- **On `detect()` for now.** The query (approach 2) is the better home once view-underlying-data takes formats too. Give the option the same shape now, so the move changes where it is passed, not what it says.

Effort: half a day to a day, with tests and docs, on top of step 3 (reverted; see Status). Step 3 left one place where a measure's format is decided (`detection.ts`, where each measure's findings take `measureFormat(columnFormat(...))`), and everything the panel and Details write goes through `findings.format`. The work:

1. The type: `detect(options?: { measures?, formats?: Record<string, Intl.NumberFormatOptions & { locale?: string }> })`.
2. `detect()` rejects `invalid_request` for a key that isn't a measure, or for options `Intl.NumberFormat` throws on (`style: 'currency'` with no `currency`).
3. The formats live on the query's watch, so re-checks keep them.
4. The one place: the app's format, else AML's, else plain, with a `MeasureFormat` built from Intl options.
5. Tests, and the docs: the `detect` doc comment, `sdk-plugins.md`, the skill's `anomalies.md`, and NOTES.

No core change, and no API contract change: `detect` is the SDK's alone.

Concerns:

1. **One format, said twice.** The chart's formatter and the options passed to `detect()` can drift. The skill shows one options object used for both.
2. **A compact formatter passed by mistake** writes "$1.2M" everywhere, and the breakdown's smaller changes look alike.
3. **New formats for the same measures.** `detect()` returns early when the measures are already checked; a call with only new formats (a currency switch on the page) must redraw instead. For the first version.
4. **Locale.** Intl options carry none: the shape takes `locale`, or the panel uses `en-US`. Its words are English either way.
5. **Rates.** A percent's change between weeks reads "+1.2%", which looks relative; the design writes "+1.2 pts". For the first version.
6. **Rounding.** With no decimals, a value that moved $0.40 shows "+$0". The app chose the precision; shares are unaffected.
7. **Moving it to the query later** deprecates `detect({ formats })`. The one decision to make before starting: `detect()` now, or the query now for a day or two more.
8. **Visibility.** The query's inspect JSON could show the formats, so agents can see them.

## Open questions

| Question | Who decides | Note |
|---|---|---|
| Should the core put `format` on each result column (`Column` in `result.go`) as well? | anfra core | Then an app gets the format with the rows, with no lookup. It's cleaner for apps, but it's a core and API change. Step 1 is enough for the anomalies plugin, so it can come later. |
| Should an adhoc measure inherit the format of the one field it wraps (`sum(orders.amount)`)? | product | Left out above, because it guesses. |
| Date formats | later | Out of scope. The anomalies plugin writes its own dates ("Week of 7 Sep 2026"). |

## Where it stands

| Piece | Where | State |
|---|---|---|
| The core returns `format` in `core.show` | anfra, `internal/sidecar/anfranode/show.go` | Done for a pattern. The full form is dropped (see "What the wire carries") |
| The SDK's descriptor carries it | anfra, `web/sdk/src/common/types.ts`, `api/datasets.ts` | Reverted (built in `70837e56`) |
| A shared number-pattern formatter | anfra, `web/sdk/src/common/numberFormat.ts`: `numberFormatter`, exported from `@holistics/anfra-sdk/common` | Reverted (built in `70837e56`) |
| The anomalies plugin formats by the measure's format | anfra, `web/sdk/src/plugins/anomalies/` (`MeasureFormat` in `findings.ts`) | Reverted (built in `70837e56`): the panel writes plain numbers |
| Formats on the demo repo's revenue metrics | anfra-demo-data | Done: every metric of `anomaly_samples` has one, and the samples page has two cards for it (Revenue in thousands, a model measure's `[$$]#,###0.0,"K"`; Revenue written in the query, with none) |
| anfra Cloud's provisioner passes `format` | anfra-cloud | Not started. Needed only for apps on anfra Cloud. |
| A format the app sets for the panel (`detect({ formats })`) | anfra, `web/sdk/src/plugins/anomalies/` | Not started. Suggested in "Next: a format the app sets" |
| View-underlying-data writes values in their field's format | anfra, `web/sdk/src/plugins/view-underlying-data/` | Not started: it writes plain numbers |
