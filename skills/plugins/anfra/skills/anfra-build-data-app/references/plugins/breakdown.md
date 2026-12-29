# Plugin: breakdown

From the `breakdown` plugin: the reader swaps the field a chart groups by for any other field of
the dataset, such as Country for City or for Order Date. It works on every query that groups by a
field in `explore { dimensions { } }`. The popover lists what the reader changed and has the reset, and
a reload undoes it too. Nothing on the chart says it changed, so its
[title must follow the swap](#write-charts-that-stay-right-after-a-swap). On a chart written for it, the reader can also
[split the chart or add columns](#let-readers-split-a-chart-or-add-columns).

**It works only in an app made with `Anfra.createApp()`.** An app from `Anfra.loadApp()` can run only
the AQL it declares, and a swap changes it. There, no menu offers **Break down**, and
`query.breakdown.open()` throws. So when the agreed design has breakdown, make the app
[imperative](../api.md#imperative-anfracreateapp). When it doesn't, don't switch modes for it:
declare a query for each variant the reader needs.

A right-click on the chart's block offers **Break down** without any code. Readers rarely find it
there, so give the charts it is for a button.

## The button

Put a **Break down** button in the chart's header, before its download control, styled as the app's
other buttons. The plugin is there only where the host installed it, so the button starts hidden:

```html
<button type="button" data-breakdown="byCountry" data-anfra-render="skip" aria-haspopup="dialog" hidden>Break down</button>
```

```js
const queries = { byCountry, byCategory };
document.querySelectorAll('[data-breakdown]').forEach((button) => {
  const query = queries[button.dataset.breakdown];
  button.hidden = !Anfra.plugins.has('breakdown');
  button.addEventListener('click', () => query.breakdown.open(button));
});
```

`open(button)` opens the popover under the button, and pressing it again closes it. Leave the button
off a chart that can't take a swap: a KPI, which groups by nothing, or a chart whose only field has a
date drill mapped to it.

## Write charts that stay right after a swap

Declare the chart's [slots](../api.md#slots), and read its columns with `query.column(alias)`. After
the swap the column is another one: `country` is now `city`, with its own `label`. Asked for the
alias you wrote, `column` gives you the one that is there:

```html
<section data-anfra-query="byCountry" data-anfra-slots="x: country">…</section>
```

```js
// In the render function, once there is a result:
const x = byCountry.column('country');
const names = byCountry.result.rows.map((row) => row[x.name]);
title.textContent = `Revenue by ${x.label.toLowerCase()}`;
```

Call it each time you draw or handle a click: don't keep a column from an earlier result. Code that
reads `row.country` still gets the value, and the console warns once. But a row it copies
(`{ ...row }`) has only the new name, and so has `query.result.columns`. In a chart with no slots, the
column keeps the alias you gave it, now holding cities, and only its `label` changes.

**Any kind of field can arrive**: a date where you had text, text or a number where you had dates. So
order and format the values by the column's `semantic_type`, never by what the query groups by today:

```js
const isDate = (column) => ['date', 'datetime', 'timestamp'].includes(column.semantic_type);
const nameOf = (column, value) => (value == null ? '(none)'
  : isDate(column) ? new Date(value).toLocaleDateString('en-US', { month: 'short', year: 'numeric', timeZone: 'UTC' })
    : String(value));
```

A date that takes the place of another kind is grouped by month. Put dates in time order, and other
values by the measure. If the chart can draw only some kinds, such as a time axis, list them in its
slot, and the reader is offered only those: `data-anfra-slots="x(date): month"`.

Read an axis title, a table header and a tooltip from the label too. Don't decide anything from the alias or
from particular values (a map that expects countries, a color per status) without a fallback for
values you don't know. Where a chart can't have one, give it no button, and take Break down off its
right-click menu:

```html
<div id="map" data-anfra-query="byCountry" data-anfra-breakdown="off"></div>
```

A date that a date drill is mapped to (`mapControl(drill, query, { field })`) can't be swapped,
because the drill needs that field.

## Let readers split a chart, or add columns

Do this when the agreed design asks for it, or for a main chart where a second dimension helps. The
chart declares it in its [slots](../api.md#slots), and its code handles what they promise.

**`series?`: the reader can split each group by a second field.** The query is written without that
column, and the slot gives it any name the query doesn't use (`split`). When the reader adds one,
`query.column('split')` is its column, and the result has more rows: one for each group and part.

```html
<div id="by-category" data-anfra-query="byCategory" data-anfra-slots="x: category; series?: split"></div>
```

```js
const x = byCategory.column('category');
const split = byCategory.column('split'); // undefined until the reader adds it
const { rows } = byCategory.result;
const groups = [...new Set(rows.map((r) => r[x.name]))];
const parts = split ? [...new Set(rows.map((r) => r[split.name]))] : [null];
const valueOf = (group, part) => Number(rows.find((r) => r[x.name] === group && (!split || r[split.name] === part))?.revenue ?? 0);
chart.setOption({
  legend: { show: Boolean(split) },
  xAxis: { type: 'category', data: groups.map((g) => nameOf(x, g)) },
  yAxis: { type: 'value' },
  series: parts.map((part) => ({
    type: 'bar', stack: 'revenue', name: split ? nameOf(split, part) : 'Revenue',
    data: groups.map((group) => valueOf(group, part)),
  })),
}, { notMerge: true });
```

- **Give the query no `pageSize` and no `limit`.** They count rows, so they would cut off some of a
  group's parts and make its total wrong. Draw only the largest groups instead, by the sum of their
  rows. With a `pageSize`, the reader isn't offered the split.
- Draw at most about eight parts, and sum the rest as "Other".
- A point is now several rows. On a click, find the rows by the group's value, not by the point's
  index: `byCategory.select(rows.filter((r) => r[x.name] === group), { fields: ['category'] })`.
- Only split measures that add up when stacked (a sum or a count). For an average or a rate, draw
  the parts side by side or as lines.

**`rows+`: the reader can add and remove a table's columns.** Draw the header and the cells from
`query.result.columns`, dimensions first, and format each by its `semantic_type`:

```html
<table data-anfra-query="detail" data-anfra-slots="rows+">…</table>
```

## `query.breakdown`

It is `undefined` on a host without the plugin, so use `query.breakdown?.`.

| Member | What it does |
| --- | --- |
| `open(at?)` | Opens the breakdown popover under `at`: your button, which closes it when pressed again, or a point `{ x, y }`. Without `at`, at the query's element. |
| `reset()` | Takes the query back to the AQL you wrote, and reruns it. |
| `changes` | What the reader changed, oldest first: `{ kind, name, expression, label, description }`, where `kind` is `change`, `add` or `remove`, and `name` the column as your AQL or its slot named it. |

Calling `query.update()` with other AQL or another dataset drops the reader's swaps.
