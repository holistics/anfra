# Implementation: showing a value in its field's format

A field or metric in AML can declare how its values display: `format: "[$$]#,###0"` shows `278322.17` as `$278,322`. anfra's core already reads that format, but the SDK drops it, so no Data App or plugin can show a value the way the modeler declared. This doc is the handoff for carrying it through the SDK to every plugin that writes values: one format resolver in the kernel, with AML's format as its default and the app able to override it. Its first users are the anomalies plugin, which shows `278,322.17` where its designs show `$278,322`, and view-underlying-data, whose table writes plain numbers too.

It's written as a handoff: what exists, what is missing, the order to build it in, and what to check before starting.

**Status (23 Dec 2026): split into its own work.** Steps 1 to 3 below were built in `70837e56` on the anomalies branch (`feat/sdk-anomalies-plugin`), then reverted in `68e5f0f9`: a reader of AML's patterns that only the anomalies panel uses was the wrong base, and how an app sets a format of its own was still open. Value formats are now a separate piece of work, and the anomalies plugin ships writing plain numbers. The SDK drops the format again.

**Start here:** "[Direction: one format resolver in the SDK](#direction-one-format-resolver-in-the-sdk)" is where the discussion ended. It says what to build, in which order, what can start now and what waits on a decision. The sections before it are the record it builds on: the AML grammar, what the wire carries, and how the reverted reader worked (`git show 70837e56` has the code, a starting point for approach A).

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

## The first plan (built in `70837e56`, then reverted)

Kept as the record, and as approach A's starting point below. Step 3 is the part that changes: the decision moves out of the anomalies plugin into a resolver in the kernel.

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

## Approaches for a format the app sets

With the first plan, a plugin writes a measure in the format AML declares for its field or metric, and as a plain number when there is none. An app has no say, though it draws its own charts in a format of its own, and AML has nothing for a measure the query writes itself. These are the approaches considered on 21 Dec 2026, from the narrowest to the broadest. None is built. Approaches 2, 3, 5 and 6 live on in the direction below; 1, 4 and 7 were set aside.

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
- **Step 2's reader was small:** 89 lines in `common/numberFormat.ts` that read the common grammar and hand the writing to `Intl.NumberFormat`, giving up on a pattern they can't fully read. The anomalies panel was its only user.
- **View-underlying-data has the same gap.** Its table writes every number with `Intl.NumberFormat(undefined, { maximumFractionDigits: 20 })`, so a revenue shows "278,322.17" and a rate "0.123". Export writes raw values on purpose, for other tools; inspect is a developer's view; render pictures what the app drew.
- **`app-design.md` says the SDK doesn't carry a measure's format.** With step 1 reverted that is true again; it goes out of date when the descriptor carries the format.

### Set aside: approach 1, `detect({ formats })`

Suggested on 22 Dec 2026, then dropped: the app passes the Intl options its charts use to `query.anomalies.detect({ formats: { revenue: { style: 'currency', currency: 'USD' } } })`. It's the smallest change, but it helps one plugin, and view-underlying-data can't use it: its table shows the model's fields, not the query's columns. A later move to the query would also deprecate it. Some of its concerns carry over to any design, and are listed under "Decisions" below: a compact formatter passed by mistake, a format change on a query already checked, rates and rounding.

## Direction: one format resolver in the SDK

Agreed on 22 Dec 2026: no plugin takes a format option of its own. The SDK decides a value's format once, and every plugin that writes values (anomalies, view-underlying-data, later ones such as forecasts or a drill-down table) asks it and gets the same answer.

### The two levels a format attaches to

| Level | Keyed by | Set where | Needed for |
|---|---|---|---|
| 1. A column of one query's result | The column's alias in the result (`revenue`) | `app.createQuery(name, { …, formats: { revenue: {…} } })` | A measure the query writes itself (AML has no format for it); one metric written two ways on one page (a KPI "$1.2M", a table "$1,234,567"); the chart's own measure, which is what the anomalies panel and view-underlying-data's title write |
| 2. A field or metric, app-wide | The field's path (`orders.amount`) or a metric's name | `Anfra.createApp({ formats: { 'orders.amount': {…} } })` | Values a plugin shows that aren't columns of the query: view-underlying-data's table, a drill-down's records. Also an app-wide override of AML (the modeler wrote cents, the app wants none) |

Neither level is enough alone. Level 1 can't name the fields a plugin shows outside the query. Level 2 has no key for a measure the query writes, and can't write one metric two ways.

**Precedence, most specific first:** the query's column format, then the app's field format, then AML's format, then a plain number. AML's format acts as a level 2 set by the modeler.

| Shown where | Found at | Written as |
|---|---|---|
| Anomalies panel on the `weeklyRevenue` chart | Level 1, `revenue` | $54,624 |
| view-underlying-data's title for a point on that chart | Level 1, `revenue` | $54,624 revenue |
| The `amount` column in view-underlying-data's table | Level 2, `orders.amount` | $312.50 |
| `orders.quantity` in the same table, nothing set | No AML format | 3 |

### Design principles to keep

From anfra's design docs (`docs/designs/philosophy.md`, `sdk-plugins.md`, `sdk-numbers.md`, `result-values.md`, `data-apps.md`) and the SDK's types:

| Principle | Where it's written | What it means for formats |
|---|---|---|
| Frame halves don't depend on each other; what they share comes from the kernel | `sdk-plugins.md`, "The frame side" | The resolver lives in the kernel (`FrameKernel`), not in a plugin. Moving the reverted `measureFormat` into `common/` alone isn't enough |
| A plugin adds API only under its own name (`query.<plugin>`) | `sdk-plugins.md` | An app-wide format can't be a plugin's option. It belongs on the app model: `createApp`, `createQuery`, `query.update` |
| Semantics now, convenience later: "a helper exposed is an API kept" | `sdk-numbers.md` | Expose a format as data (Intl options). A `format(value)` helper is convenience: wait until apps show they repeat it |
| Values stay strings; the SDK doesn't convert them | `sdk-numbers.md`, `result-values.md` | Format the decimal string as it arrives (`Intl.NumberFormat` formats a decimal string exactly), not `Number(v)` first. view-underlying-data already does this |
| The timezone precedent: declared, layered, never guessed | `AppDeclaration.timezone`, `QueryInputDefaults` in `common/types.ts` | Formats layer the same way: app, then `query.default`, then the query. The SDK doesn't guess the browser's locale, as it doesn't guess its timezone. `User.timezone` is "available, not a default"; a user locale would be the same |
| The host's theme precedent | `sdk-plugins.md`, "The theme" | A host sets theme tokens once and plugins read them. An org's locale or currency could come in the same way, below the app |
| Plugins choose no colours or shapes; the definition draws | `sdk-plugins.md`, "Annotations" | Annotation values stay raw, and the app formats what it draws. The resolver covers what plugins draw themselves: panels and modals |
| Interfaces work for agents: typed, inspectable, serializable | `philosophy.md` | Options, not functions. A function doesn't survive `postMessage` into the host's inspect snapshot, so agents and the Declaration tab couldn't see it |
| Interfaces, not implementations | `philosophy.md` | A field's format is part of its interface, so `core.show` and a result column may carry it. How AML's grammar is read is an implementation detail, which argues for approach E |
| Convenient for most, locked for none | `philosophy.md` | The default needs no setup (AML's format, then plain), and every layer can be overridden by a setting named for what it does |
| Fail where the problem is | `philosophy.md` | Bad Intl options throw a `ValidationError` at `createApp` or `createQuery`, naming the key. A column name can be checked only once a result arrives, so an unknown one is a warning or an inspect note, not a throw |
| An edit keeps the entity; the declaration is the query's signature | `data-apps.md`, lifecycle | A format is display only: changing it through `query.update` must not dirty or rerun the query, only notify, so plugins redraw. A deliberate exception to "declaration = signature", to be written down in `data-apps.md` |
| Define once | `philosophy.md` | One resolver and one precedence, so plugins can't drift apart |

### Approaches, by layer

These aren't alternatives. Each adds a layer, and the plugins' calls to the resolver stay the same as layers are added.

- **A. A kernel resolver, AML only, no public API.** The descriptor carries `format` again (first plan, step 1). The kernel answers a query column's format and a field's format, as a resolved format: Intl options, plus the AML extras Intl lacks (a prefix or suffix text, a K/M/B scale). Plugins build their value and change writers from it. Anomalies uses it at the one place a measure's format was decided (`detection.ts`, in `70837e56`), and view-underlying-data for its table (`view.ts:61`, `model.ts:169`) and title. A query column takes a format only when its expression is the bare field or metric (see "What the wire carries"). About a day: `70837e56`'s code moved into the kernel, plus view-underlying-data.
- **B. The app's overrides, levels 1 and 2.** `formats` on `createApp` (by field) and `createQuery` (by column), and through `query.update`; `query: { default: { formats } }` if a default for all queries is wanted, in `QueryInputDefaults`' shape. Public types, `query.update`, inspect's Declaration tab and the skill's docs. One to two days.
- **C. A host or platform default.** `createHost({ locale, formats? })`, set the way a platform sets the theme; anfra Cloud would map an org's settings to it. The lowest layer, above plain.
- **D. The core puts the format on the result column** (`Column.format` in `internal/command/query/result.go`). The core knows whether a column is a bare reference to a field or metric, and attaches its format only then. That replaces the SDK's expression check, and every reader (SDK, MCP, CLI) gets the same answer. A core and API contract change: `result.go`, the OpenAPI contract, the generated types.
- **E. The core turns AML into Intl options** (approach 6 above). The SDK keeps no AML reader: AML's format arrives in the same shape as the app's. Parts of AML with no Intl equivalent (a text literal, custom separators) need a defined fallback. Pairs with D.
- **F. The resolved format exposed to apps:** `query.formatOf(column)` returns Intl options (data, not a formatter). The app builds its chart's `Intl.NumberFormat` from it, so the chart and the plugins agree and the format is said once. It goes with B: B without F brings back a format said twice that can drift.

**Suggested order:** A, with view-underlying-data as its second user; then B and F together; then D (with E) when the core team agrees; then C when a platform asks.

### What can start now, and what waits

| Work | Can start? | Why |
|---|---|---|
| **A**, the kernel resolver, AML only | Now | No public API: its decisions (the resolved format's shape, `en-US` as the locale, the bare-field rule) stay inside the SDK and can change later. B and F plug overrides into it, D replaces its lookup, E replaces its AML reader |
| **D as a pass-through**: the core forwards the AML format `core.show` already returns, onto bare-reference columns only | Now, in parallel with A | The core team decides it alone. Nothing breaks if the SDK ignores it at first; when it lands, A swaps its lookup for it |
| **B + F** | After the decisions below, and after A | Public API |
| **E** | Best with or after D | Needs the resolved format's shape, which A settles in practice, and a fallback for what Intl can't express |
| **C** | Last | Needs a public locale decision, B's layering, and a platform asking |
| The stale line in the skill's `app-design.md` | When A lands | It says the SDK doesn't carry a measure's format, which is true again after the revert |

One tension in A: it brings back much of what `68e5f0f9` reverted, now shared in the kernel with a second user. If the objection was to any AML reader in the SDK, rather than one only the anomalies panel used, A waits for E instead.

### Decisions

| Decision | Blocks | Note |
|---|---|---|
| The resolved format's shape: Intl options plus AML's extras | A (internal, reversible) | Settle in A, before E fixes what the core sends |
| The locale default | A (internal), C (public) | `en-US` matches the panel's English words. The browser's is never guessed |
| Level 2's keys: field paths and metric names, beside level 1's column aliases | B | The doc comments must say which is which, or agents mix them up |
| Whether a column's format replaces the field's, or merges into it | B | Merging lets `{ maximumFractionDigits: 0 }` keep AML's currency |
| A format edit through `query.update` notifies but doesn't rerun | B | Write it down in `data-apps.md` as an exception |
| Options only, or an AML pattern string accepted too | B | A pattern lets an app copy the modeler's format exactly, but means the SDK reads AML's grammar for good, which E would otherwise remove |
| How a rate's change is written: "+1.2 pts" or "+1.2%" | Nothing | A product decision, made once for every plugin |
| Should an adhoc measure inherit the format of the one field it wraps (`sum(orders.amount)`)? | Nothing | Left out so far, because it guesses. Level 1 lets the app say it instead |
| Date formats | Nothing | Out of scope. The anomalies plugin writes its own dates ("Week of 7 Sep 2026") |

### Risks carried from the approach-1 discussion

- **A compact formatter passed by mistake.** An app keeps a compact formatter for axes ($1.2M) and a full one for tables. A plugin writing exact values needs the full one, or a breakdown's small changes all read "$1.2M". F makes it visible, since the chart would show it too. The skill has to say which to pass.
- **A format change on a query already checked.** `detect()` returns early when its measures are already checked; a format change (a currency switch on the page) must redraw the panel.
- **Rounding.** With no decimals, a value that moved $0.40 shows "+$0". The app chose the precision; shares and multiples keep their own formatting.

## Where it stands

| Piece | Where | State |
|---|---|---|
| The core returns `format` in `core.show` | anfra, `internal/sidecar/anfranode/show.go` | Done for a pattern. The full form is dropped (see "What the wire carries") |
| The SDK's descriptor carries it | anfra, `web/sdk/src/common/types.ts`, `api/datasets.ts` | Reverted (built in `70837e56`). Part of A |
| A number-pattern reader | anfra, `web/sdk/src/common/numberFormat.ts` | Reverted (built in `70837e56`). Part of A, until E |
| A kernel resolver, used by anomalies and view-underlying-data | anfra, `web/sdk/src/` | Not started (A). The anomalies panel and view-underlying-data write plain numbers |
| The format on a result column | anfra core, `result.go` | Not started (D) |
| The app's overrides and `query.formatOf` | anfra, `web/sdk/src/` | Not started (B and F) |
| Formats on the demo repo's metrics | anfra-demo-data | Done: every metric of `anomaly_samples` has one, and the samples page has two cards for it (Revenue in thousands, a model measure's `[$$]#,###0.0,"K"`; Revenue written in the query, with none). Harmless while the SDK drops them |
| anfra Cloud's provisioner passes `format` | anfra-cloud | Not started. Needed for apps on anfra Cloud once A lands |
