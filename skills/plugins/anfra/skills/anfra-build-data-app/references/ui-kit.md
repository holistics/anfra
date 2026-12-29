The anfra UI kit: the default look and widgets that [example.html](example.html) loads from jsDelivr. Read it at step 4 in a kit look (anfra style or custom style on the kit), instead of reading the kit's files.

# anfra-ui-kit

anfra's default Data App look and widgets as two files on jsDelivr, so an app carries only its page,
queries and render code. The anfra-build-data-app skill's `references/example.html` is a complete app on it.
Pin the version: a change is a new tag. Needs Basecoat (CSS + `all.min.js`, defer), Inter and ECharts first.

```html
<link rel="stylesheet" href="https://cdn.jsdelivr.net/gh/holistics/anfra-ui-kit@VERSION/anfra-ui.css"
  integrity="sha384-…" crossorigin="anonymous">   <!-- in <head>, after basecoat.cdn.min.css; before your own <style> -->
<script src="https://cdn.jsdelivr.net/gh/holistics/anfra-ui-kit@VERSION/anfra-ui.js"
  integrity="sha384-…" crossorigin="anonymous"></script>   <!-- end of <body>, before your own <script>; no defer -->
```

Copy both tags, with their hashes, from the example page. The kit holds more than one app uses: load it whole. The JS declares plain top-level globals (no namespace), every function and formatter named below, and the internal ones under "Reserved names". Never declare one of those names again in your own script, even with `const`: the browser throws "Identifier has already been declared" and none of your script runs. Give your own variables other names.
Components act on markup with the ids, classes and `data-anfra-*` attributes below: copy that markup
from the example page.

## Theme
Light is the default (`<html data-theme="light">`). Dark only when `data-theme="dark"` is on `<html>`
(set from the host's `Anfra.theme`; never from `prefers-color-scheme`). Tokens are CSS variables:
Basecoat's (`--background --foreground --card --primary --muted(-foreground) --border --ring --radius`…)
plus `--weak --sunken --success-text/-container --error-text/-container --warn-text --shadow-e1/e2`
and chart hexes `--chart-text --chart-grid --chart-context --chart-cat-1…8 --chart-tooltip-*`. Override
one in your `<style>`. A custom style on the kit overrides these: `--primary` with `--primary-foreground` (the text on it;
check the pair's contrast), `--accent` (the tint on bars and chip hover), `--background`, `--card`,
`--foreground`, `--border` and `--ring`, and `--chart-cat-1…8` for the chart palette (hex, for ECharts),
on `:root` for light and on `:root[data-theme="dark"]` for dark. The kit's radii are fixed (14px cards,
10px controls), so `--radius` changes nothing. To change the font, load it in place of Inter, set
`font-family` on `body`, and pass it to ECharts' `textStyle.fontFamily` instead of `CHART_FONT`, which is
a constant. The chips, the trust popover and the chart tooltip stay in Inter. `onThemeChange(fn)`: call `fn` (re-render charts) when the theme changes.

## CSS classes
- Layout: `.page` > `.page-header` (`.title-block` h1 + `p.caption`, `.page-controls`); `.row` > `.span-3|4|6|8|9|12`
  (12 columns; `.row.kpis`, `.row.charts`, `.row.tables`); `.card` > `header` (`h2`, `.card-tools`).
- `.control` > `.control-label` + control; `.segmented` > `button[aria-pressed]`; `.btn[data-variant]`; `.caption`; `.num` (tabular).
- KPI tile: `.card.kpi` > `.kpi-label`, `.kpi-value.num#ID`, `.kpi-delta.num#ID-delta`; `.delta-pill[data-tone=good|bad]`.
- Leaderboard: an empty element `#X` (gets `.leaderboard`) in `section.chart-body#X-body` with `.status#X-status`; rows are buttons.
- Chart: `section.chart-body#X-body` > `.chart#X` + `.status#X-status` (loading, updating, empty, error);
  table: `.chart-body.table-body` > `.table-wrap > table#X`.
- Filters: `.filter-sentinel` + `section.filter-bar#id` > controls, `.filter-end` > last control + `.filter-actions` (Reset button).
- Widget tools, on every KPI, chart and table block in a kit look (see SKILL.md's "Widget tools"):
  `.wm[data-query data-block data-title data-measure hidden]` in `.card-tools` (the "…" menu);
  `span.info-term` around a title (info popover, trust badge). Also: `.clear-selection` button; `.hover-tool` (shown only on hover, so never on a control a reader needs).

## JS
Query names are the ones your app declares; `app` is what `Anfra.loadApp()` or `Anfra.createApp(...)` returns.

- `createStates(app)` → `{ message(title, detail?), failure(query, title), renderStatus(query, bodyId, statusId, emptyText, errorTitle), logFirstResult(query) }`
- `renderKpis(query, states, statusId, errorTitle, [{ id, value: row=>v, previous: row=>v, format: v=>text, goodWhen: 'up'|'down'|null, against?, note?: ()=>text }])`
- `delta(current, previous, against = 'last year')` → `{ value: '+12.3%' | '−4.0%', direction: 'up'|'down' }`, or `{ note }` when there's
  nothing to show ("No figure for last year", "No change vs last year"); `arrows` maps a direction to ↑ ↓
- Formatters (en-US, USD), each an `Intl` formatter to call `.format(v)` on: `money` ($1,234), `moneyShort` ($1.2K),
  `count` (1,234), `change` (+12.3%, a ratio in), `monthLabel` (Oct 2026), `dayLabel` (Oct 6, no year); `minus(text)` puts a true minus sign.
  `periodLabel(iso, 'week'|'month'|'quarter')` → "Week of Oct 6" (no year), "Oct 2026", "Q4 2026"; `isPartial(iso, grain, latestIso)`.
  Full dates read "Oct 19, 2026": `new Intl.DateTimeFormat('en-US', { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' })`
  For another currency or locale, make your own formatter under a new name (`const moneyEur = new Intl.NumberFormat('de-DE', { style: 'currency', currency: 'EUR' })`) and use it where the example uses `money`. Don't redeclare `money`.
- Charts: `CHART_FONT` (the page's font, for ECharts' `textStyle.fontFamily`); `chartTheme()` → `{ text, grid, context, cat[8], tooltip }`; `tooltipStyle(theme)`; `tooltipHtml(title, [{ name, color, value }], hint?)`;
  `axisStyle(theme)`; `separateEndLabels(chart, gap?)` after `setOption`; `resizeWithWindow(...charts)`
- `wireSegmented(selector, onPick(button))`: presses the clicked button, then `onPick`.
- `createMultiSelect({ id, plural, loadOptions?: () => Promise<values>, format?, onChange(values) })` → `{ values, clear(), setOptions(values), fail(err) }`
  for the example's markup, a `.multi-select` holding all of `#ID-select`, `#ID-trigger`, `#ID-chips`, `#ID-picks`, `#ID-popover`, `#ID-search` and `#ID-listbox`.
  Keep every one, the search input too, even for a short list: the kit uses each without checking it exists, so a missing one throws and the page runs no query.
- `createDateRange({ trigger, min, max, value: () => ({ start, end }), onApply({ start, end }) })` ('YYYY-MM-DD') → `{ open, close, toggle }`
- `stickyFilterBar(id)`; `resetFiltersButton(app, id, isChanged: () => bool, reset: () => void)`
- `createDataTable({ app, query, table, label, sort?, select?: { fields }, columns: [{ key, label, num?, sortable?, bar?, className?, value: row=>text|Node, sub?, title?, info?, narrow? }] })`
  → `{ render() }` (call in your render); `changeCell(current, previous, { goodWhen?, against?, note? })` for a change pill.
- Widget tools: `createWidgetMenus`, `createInfoPopovers` and `createTrustBadges`. In a kit look, call all three, covering every KPI, chart and table block.
- `createWidgetMenus({ appTitle, queries: { name: query } })` mounts every `.wm` (Download CSV/PNG, View underlying data, Inspect); `appToast(text, isError?)`.
  View underlying data works only in an app from `Anfra.createApp()`. In one from `Anfra.loadApp()`, take the item out, as the example does after the call.
- `menuOnChart(chart, query, measure)`, `menuOnTable(tableId, query, measure)`: a right-click on one figure lists the records behind it. Only for an app from `Anfra.createApp()`, for the same reason.
- `createLeaderboard({ app, query, mount: 'X', label, key, none?, value, format, fullFormat?, change?: row=>Node, select? = true })` → `{ render() }`:
  one bar row per `row[key]`, sized by `row[value]`; with `select`, a click cross-filters the page.
- `createInfoPopovers({ '<data-anfra-block>': { title, body: html | () => html } })`; `attachInfoPopover(el, () => ({ title, body }), { action?, compact? })`.
- `createTrustBadges({ app, dataset, widgets: { block: { query, desc, measures: [{ key, label, additive? }], dim?, noun?, rowLabel? } }, filters: [{ filter, field, label, describe? }], crossFilters: [{ query, label, describe? }], meanings?, formatValue(key, value, { short }) })`
  → `{ meaning(query, key) }`; needs `createInfoPopovers`' card. A measure the query writes itself, such as `revenue * 0.5`,
  stays level 3, and the badge says so: "Verified · 1 custom calculation".

## Reserved names
The kit also declares these for its own use. Don't call them, and don't declare them in your script:
`themeListeners`, `setKpi`, `appToaster`, `WM_MORE_ICON`, `WM_ICONS`, `menuEventAt`, `wmHas`, `wmHasRows`, `createHoverCard`, `infoCard`.
