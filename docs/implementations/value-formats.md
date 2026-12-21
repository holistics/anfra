# Implementation: showing a value in its field's format

A field or metric in AML can declare how its values display: `format: "[$$]#,###0"` shows `278322.17` as `$278,322`. anfra's core already reads that format, but the SDK drops it, so no Data App or plugin can show a value the way the modeler declared. This doc plans carrying the format through the SDK, and using it first in the anomalies plugin, which today shows `278,322.17` where its designs show `$278,322`.

It's written as a handoff: what exists, what is missing, the order to build it in, and what to check before starting.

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
| The SDK's descriptor carries it | anfra, `web/sdk/src/common/types.ts`, `api/datasets.ts` | Done |
| A shared number-pattern formatter | anfra, `web/sdk/src/common/numberFormat.ts`: `numberFormatter`, exported from `@holistics/anfra-sdk/common` | Done |
| The anomalies plugin formats by the measure's format | anfra, `web/sdk/src/plugins/anomalies/` (`MeasureFormat` in `findings.ts`) | Done |
| Formats on the demo repo's revenue metrics | anfra-demo-data | Done: every metric of `anomaly_samples` has one, and the samples page has two cards for it (Revenue in thousands, a model measure's `[$$]#,###0.0,"K"`; Revenue written in the query, with none) |
| anfra Cloud's provisioner passes `format` | anfra-cloud | Not started. Needed only for apps on anfra Cloud. |
