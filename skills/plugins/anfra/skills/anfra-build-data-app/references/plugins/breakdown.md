# Plugin: breakdown

Where the host installed the `breakdown` plugin, a chart under the pointer gets a **Break down**
button at its top right edge (its right-click menu has the item too). There a reader can swap the
field its query groups by for another of the same kind: Country for City, or Order Date for Ship
Date. You write nothing for it. It works on every query that groups by a field
in `explore { dimensions { } }`, and a tag on the chart says what changed ("By City instead of
Country"). A reload undoes it.

## Write charts that stay right after a swap

The column keeps the alias you gave it, so `row.country` still works, now holding cities. Only its
`label` in `query.result.columns` changes. So read the names a reader sees from the label:

```js
const labelOf = (query, alias) => query.result?.columns.find((c) => c.name === alias)?.label ?? '';

// Until the first result there is no label: keep the title you would have written.
title.textContent = `Revenue by ${labelOf(byCountry, 'country').toLowerCase() || 'country'}`;
```

Do the same for an axis title, a table header and a tooltip. Don't decide anything from the alias or
from particular values (a map that expects countries, a color per status) without a fallback for
values you don't know. Where a chart can't have one, turn the swap off:

```html
<div id="map" data-anfra-query="byCountry" data-anfra-breakdown="off"></div>
```

A date that a date drill is mapped to (`mapControl(drill, query, { field })`) can't be swapped,
because the drill needs that field.

The button goes on the element marked `data-anfra-query`, so mark the chart's whole panel, or at
least its drawing area. An element smaller than 160 by 80 pixels gets no button.

## `query.breakdown`

It is `undefined` on a host without the plugin, so use `query.breakdown?.`.

| Member | What it does |
| --- | --- |
| `open(at?)` | Opens the breakdown popover at the query's element, or at a point `{ x, y }`: for a button of your own. |
| `reset()` | Takes the query back to the AQL you wrote, and reruns it. |
| `changes` | What the reader changed, oldest first: `{ kind, name, expression, label, description }`. |

Calling `query.update()` with other AQL or another dataset drops the reader's swaps.
