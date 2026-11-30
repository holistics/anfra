The anfra UI kit: the default look and widgets that [example.html](example.html) loads from jsDelivr. Read it at step 4 in the default look, instead of reading the kit's files.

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

Copy both tags, with their hashes, from the example page. The kit holds more than one app uses: load it whole. The JS declares plain globals (no namespace).
Components act on markup with the ids, classes and `data-anfra-*` attributes below: copy that markup
from the example page.

## Theme
Light is the default (`<html data-theme="light">`). Dark only when `data-theme="dark"` is on `<html>`
(set from the host's `Anfra.theme`; never from `prefers-color-scheme`). Tokens are CSS variables:
Basecoat's (`--background --foreground --card --primary --muted(-foreground) --border --ring --radius`…)
plus `--weak --sunken --success-text/-container --error-text/-container --warn-text --shadow-e1/e2`
and chart hexes `--chart-text --chart-grid --chart-context --chart-cat-1…8 --chart-tooltip-*`. Override
one in your `<style>`. `onThemeChange(fn)`: call `fn` (re-render charts) when the theme changes.

## CSS classes
- Layout: `.page` > `.page-header` (`.title-block` h1 + `p.caption`, `.page-controls`); `.row` > `.span-3|4|6|8|9|12`
  (12 columns; `.row.kpis`, `.row.charts`, `.row.tables`); `.card` > `header` (`h2`, `.card-tools`).
- `.control` > `.control-label` + control; `.segmented` > `button[aria-pressed]`; `.btn[data-variant]`; `.caption`; `.num` (tabular).
- KPI tile: `.card.kpi` > `.kpi-label`, `.kpi-value.num#ID`, `.kpi-delta.num#ID-delta`; `.delta-pill[data-tone=good|bad]`.
- Leaderboard: an empty element `#X` (gets `.leaderboard`) in `section.chart-body#X-body` with `.status#X-status`; rows are buttons.
- Chart: `section.chart-body#X-body` > `.chart#X` + `.status#X-status` (loading, updating, empty, error);
  table: `.chart-body.table-body` > `.table-wrap > table#X`.
- Filters: `.filter-sentinel` + `section.filter-bar#id` > controls, `.filter-end` > last control + `.filter-actions` (Reset button).
- Widget tools: `.wm[data-query data-block data-title data-measure hidden]` in `.card-tools` (the "…" menu);
  `.clear-selection` button; `.hover-tool`; `span.info-term` around a title (info popover, trust badge).

## JS
Query names are your `app.createQuery` names; `app` is `Anfra.createApp(...)`.

- `createStates(app)` → `{ message(title, detail?), failure(query, title), renderStatus(query, bodyId, statusId, emptyText, errorTitle), logFirstResult(query) }`
- `renderKpis(query, states, statusId, errorTitle, [{ id, value: row=>v, previous: row=>v, format: v=>text, goodWhen: 'up'|'down'|null, against?, note?: ()=>text }])`
- `delta(current, previous, against?)` → `{ value, direction }` or `{ note }`; `arrows`
- Formatters (en-US, USD; edit for another locale): `money`, `moneyShort`, `count`, `change` (Intl.NumberFormat), `minus(text)`,
  `periodLabel(iso, 'week'|'month'|'quarter')`, `isPartial(iso, grain, latestIso)`
- Charts: `chartTheme()` → `{ text, grid, context, cat[8], tooltip }`; `tooltipStyle(theme)`; `tooltipHtml(title, [{ name, color, value }], hint?)`;
  `axisStyle(theme)`; `separateEndLabels(chart, gap?)` after `setOption`; `resizeWithWindow(...charts)`
- `wireSegmented(selector, onPick(button))`: presses the clicked button, then `onPick`.
- `createMultiSelect({ id, plural, loadOptions?: () => Promise<values>, format?, onChange(values) })` → `{ values, clear(), setOptions(values), fail(err) }`
  for markup `.control` with `#ID-select`, `#ID-chips`…
- `createDateRange({ trigger, min, max, value: () => ({ start, end }), onApply({ start, end }) })` ('YYYY-MM-DD') → `{ open, close, toggle }`
- `stickyFilterBar(id)`; `resetFiltersButton(app, id, isChanged: () => bool, reset: () => void)`
- `createDataTable({ app, query, table, label, sort?, select?: { fields }, columns: [{ key, label, num?, sortable?, bar?, className?, value: row=>text|Node, sub?, title?, info?, narrow? }] })`
  → `{ render() }` (call in your render); `changeCell(current, previous, { goodWhen?, against?, note? })` for a change pill.
- `createWidgetMenus({ appTitle, queries: { name: query } })` mounts every `.wm` (Download CSV/PNG, View underlying data, Inspect);
  `menuOnChart(chart, query, measure)`, `menuOnTable(tableId, query, measure)` for a right-click on one figure; `appToast(text, isError?)`.
- `createLeaderboard({ app, query, mount: 'X', label, key, none?, value, format, fullFormat?, change?: row=>Node, select? = true })` → `{ render() }`:
  one bar row per `row[key]`, sized by `row[value]`; with `select`, a click cross-filters the page.
- `createInfoPopovers({ '<data-anfra-block>': { title, body: html | () => html } })`; `attachInfoPopover(el, () => ({ title, body }), { action?, compact? })`.
- `createTrustBadges({ app, dataset, widgets: { block: { query, desc, measures: [{ key, label, additive? }], dim?, noun?, rowLabel? } }, filters: [{ filter, field, label, describe? }], crossFilters: [{ query, label, describe? }], meanings?, formatValue(key, value, { short }) })`
  → `{ meaning(query, key) }`; needs `createInfoPopovers`' card.
