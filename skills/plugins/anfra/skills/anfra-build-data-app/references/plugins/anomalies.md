# Plugin: anomalies

`query.anomalies`, from the `anomalies` plugin. It finds unusual values in a query that is one
series over time, marks them on the query's chart, and lists them in a panel. It is there
only where the host installed the plugin: check `Anfra.plugins.has('anomalies')` before offering it
(see [api.md](../api.md#plugins)).

The plugin draws no controls. Your app draws them in the chart's header, as it draws a download
button for `query.export()`, and calls the plugin from them.

## What a query can check

A query can be checked when its result is **one series over time**: one date dimension and at least
one number measure. A line, column, bar, area or combination chart over time draws such a query. A
chart split by a second dimension, or one by category, can't be checked.

- `query.anomalies.available`: whether the query's current result can be checked. Offer Detect
  anomalies only when it is `true`. It is `false` until the query has a result.
- `query.anomalies.measures`: the measures that can be checked, as their column names.

## Check, show, clear

- `await query.anomalies.detect({ measure })` turns detection on for one measure and checks the
  current result. `measure` is a column name from `measures`. Leave it out when the query has only
  one measure. The check runs the detect-anomaly skill's query: the measure over the **whole
  series**, from its first bucket, with the chart's filters but not its date range, so every bucket
  on the chart is judged against all the history before it. It resolves with what it found in the
  chart's dates, and rejects when the check fails. It also rejects with `invalid_request` when the
  query can't be checked, has no result yet, or has several measures and none is named.
- Detection stays on: each new result (a filter, a refresh) is checked again, until `clear()`.
- `query.anomalies.status` is `off`, `checking` (the check's query is running), `ready` or
  `failed`. While a new result is checked, `summary` keeps the last one, so the count doesn't
  flicker.
- `query.anomalies.summary` is what the last check found, or `undefined` while detection is off.
- `query.anomalies.error` is why the last check failed, when `status` is `failed`.
- `query.anomalies.subscribe(listener)` calls `listener` on each change of `status`, `summary` or
  `error`, and returns the function that stops it. Draw the controls again in it: a check that
  finishes after a filter change doesn't go through your own click handler.
- `query.anomalies.clear()` turns detection off. Its marks go, and the Anomalies panel closes if it
  shows them.
- `await query.anomalies.showDetails()` opens the Anomalies panel, on this query: a popover the SDK
  draws over the page beside the block the chart is in (or the element marked `data-anfra-query`),
  following it as the page scrolls. Beside a chart as wide as the page there's no room, so it covers
  the chart's right side, its header controls too: the panel has its own close button, and Escape
  closes it. Call `showDetails()` from the reader's click, such as the count's.
  It resolves with whether the panel opened: it doesn't before the first check has finished.
- `query.anomalies.selected` is the unusual bucket the reader has open in the panel, or `undefined`.
  Draw it highlighted: see [Highlight the open bucket](#highlight-the-open-bucket).
- `await query.anomalies.showDetails({ at })` opens the panel at one unusual bucket's details: its
  value against its expected range, how it was flagged, the check's query and data, and what's behind
  its change from the bucket before: how it splits across the values of fields the reader picks (the dataset's text fields, with
  the query's filters). `at` is
  the bucket's period as the rows carry it. Call it from a click on the bucket's mark, so the reader
  can go from the chart straight to the reason:

  ```js
  // The helper draws the red dots silent, so take the click on the plot and map it to the column
  // under the pointer: a click anywhere in an unusual bucket's column opens it.
  const unusualAt = (x, y) => {
    if (!chart.containPixel('grid', [x, y])) return undefined;
    const index = Math.round(chart.convertFromPixel({ gridIndex: 0 }, [x, y])[0]);
    const at = trend.result?.rows[index] && String(trend.result.rows[index].period);
    return at && trend.anomalies?.summary?.unusual.some((bucket) => bucket.at === at) ? at : undefined;
  };
  chart.getZr().on('click', (e) => {
    const at = unusualAt(e.offsetX, e.offsetY);
    if (at) trend.anomalies.showDetails({ at });
  });
  chart.getZr().on('mousemove', (e) => chart.getZr().setCursorStyle(unusualAt(e.offsetX, e.offsetY) ? 'pointer' : 'default'));
  ```

  Then say so in the point's tooltip, with `drawAnnotations`' `hint` (see
  [annotations](../annotations.md)): `Click to see why ›`, or `Explained in the panel` for the
  bucket the panel has open. The tooltip then reads: the period, the measure, its expected range,
  then **Unusual** (or **Rebound**) with how far it moved, such as `↑ 5.6× usual swing`, and the hint.

  ```js
  drawAnnotations(chart, trend, {
    label: formatPeriod,
    format: (v) => money.format(v),
    hint: (notes, index) => (notes.some((note) => note.plugin === 'anomalies' && note.kind === 'mark')
      ? (String(trend.result.rows[index]?.period) === trend.anomalies?.selected ? 'Explained in the panel' : 'Click to see why ›')
      : undefined),
  });
  ```

The summary:

| Field | Means |
| --- | --- |
| `label` | What was found, in a few words, for the count button: `6 unusual weeks`, `Nothing unusual`, `Not enough history`, `No change to judge` |
| `unusual` | The unusual buckets, earliest first: `{ at, value, direction, swings, rebound }`. `at` and `value` are as the rows carry them. `direction` is `above` or `below` the expected range. `swings` is how many usual swings the value is from its expected value. |
| `counts` | `{ above, below, rebounds }`. A rebound counts only as a rebound. |
| `unjudged` | `history` or `flat` when no bucket could be judged: too little history, or a series that never moved |
| `measure`, `grain` | The measure checked, and the buckets' size (`day`, `week`, `month`, `quarter` or `year`) |

A **rebound** is an unusual bucket right after an unusual one the other way: the series returning
after a spike. The method measures change, so the return looks like a jump too.

## The chart draws the marks

Detection sets two kinds of annotation on the query: a `mark` (severity `critical`) on each unusual
bucket, and a `series` with the expected range as bounds on the rows checked. Draw both with the
chart's own marks, and declare them on the chart's element:

```html
<div id="trend" data-anfra-query="trend" data-anfra-annotations="mark series"></div>
```

The [annotations](../annotations.md) helper draws both. Colour the range grey or a light tint, and
the marks red: both directions are unusual, so don't use red and green for good and bad.

## The controls

Put the controls in the chart's header, right-aligned, in this order:

- Detection off: one quiet button, **Detect anomalies**, with its grid icon (`DETECT_ICON` below) and
  the tooltip `Check this chart for unusual values`.
- Detection on: a quiet count button with a red dot and a chevron, showing `summary.label`, with
  the tooltip `See details`. It calls `showDetails()`. Beside it, a text button **Clear anomalies**
  with the tooltip `Remove the marks and close the panel`, which calls `clear()`.
- Checking with no summary yet: the count button reads `Detecting…`, and can't be pressed.
- Failed: the count button reads `Couldn't detect`, with `error.message` as its tooltip, and the
  detect button becomes **Retry**, which calls `detect()` again.

Show each tooltip in a small dark tip, 300ms after the pointer or the keyboard focus reaches the
button, and hide it on a click (`controlTip` below). Don't use `title`: it shows late, never on
keyboard focus, and can't be styled. Style the tip, and keep the buttons' text on one line, in the page's CSS:

```css
.anomaly-tip { position: fixed; z-index: 1000; max-width: 240px; padding: 6px 8px; border-radius: 6px;
  background: var(--text); color: #fff; font-size: 12px; line-height: 16px; pointer-events: none; }
.anomaly-tip[hidden] { display: none; }
.anomaly-detect svg { width: 14px; height: 14px; flex: none; }
/* The controls keep their text on one line and their size: in a narrow card, let the row of
   controls wrap under the chart's title (flex-wrap on the header) instead of squeezing them. */
.anomaly-tools { display: flex; flex: none; align-items: center; gap: 4px; }
.anomaly-tools button { flex: none; white-space: nowrap; }
```

For a query with several measures, let the reader pick the measure first (a small menu under
Detect anomalies), or check the one the chart is about.

```js
// Detect anomalies' icon: a grid with three cells marked.
const DETECT_ICON = '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="1.75" y="1.75" width="5.5" height="5.5" rx="1" style="fill:currentColor;fill-opacity:.2"/><rect x="9.25" y="1.75" width="5.5" height="5.5" rx="1" style="fill:var(--accent,#6d4ac7);fill-opacity:.6"/><rect x="16.75" y="1.75" width="5.5" height="5.5" rx="1" style="fill:currentColor;fill-opacity:.2"/><rect x="1.75" y="9.25" width="5.5" height="5.5" rx="1" style="fill:currentColor;fill-opacity:.2"/><rect x="9.25" y="9.25" width="5.5" height="5.5" rx="1" style="fill:currentColor;fill-opacity:.2"/><rect x="16.75" y="9.25" width="5.5" height="5.5" rx="1" style="fill:var(--accent,#6d4ac7);fill-opacity:.6"/><rect x="1.75" y="16.75" width="5.5" height="5.5" rx="1" style="fill:var(--accent,#6d4ac7);fill-opacity:.6"/><rect x="9.25" y="16.75" width="5.5" height="5.5" rx="1" style="fill:currentColor;fill-opacity:.2"/><rect x="16.75" y="16.75" width="5.5" height="5.5" rx="1" style="fill:currentColor;fill-opacity:.2"/></svg>';

// A tooltip for the controls: it shows 300ms after the pointer or the keyboard focus reaches the
// button, and goes on a click. A native title shows late, never on focus, and unstyled.
function controlTip (target, text) {
  let tip = document.querySelector('.anomaly-tip');
  if (!tip) {
    tip = Object.assign(document.createElement('div'), { className: 'anomaly-tip', hidden: true });
    tip.setAttribute('role', 'tooltip');
    document.body.append(tip);
  }
  let timer;
  const hide = () => { clearTimeout(timer); tip.hidden = true; };
  const show = () => {
    clearTimeout(timer);
    timer = setTimeout(() => {
      if (!target.isConnected || !target.matches(':hover, :focus-visible')) return;
      tip.textContent = text;
      tip.hidden = false;
      const box = target.getBoundingClientRect();
      tip.style.left = `${Math.max(4, Math.min(innerWidth - tip.offsetWidth - 4, box.left + box.width / 2 - tip.offsetWidth / 2))}px`;
      tip.style.top = `${box.bottom + 6}px`;
    }, 300);
  };
  target.setAttribute('aria-description', text);
  target.addEventListener('pointerenter', show);
  target.addEventListener('focus', show);
  for (const name of ['pointerleave', 'blur', 'click']) target.addEventListener(name, hide);
}

function renderAnomalyControls (query, host, measure) {
  const anomalies = query.anomalies;
  host.replaceChildren();
  if (!Anfra.plugins.has('anomalies') || !anomalies?.available) return;
  document.querySelector('.anomaly-tip')?.setAttribute('hidden', '');
  const button = (label, tip, onClick, className, icon) => {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = className;
    if (icon) b.insertAdjacentHTML('afterbegin', icon);
    b.append(label);
    controlTip(b, tip);
    if (onClick) b.onclick = onClick; else b.disabled = true;
    return b;
  };
  const detect = () => anomalies.detect({ measure }).catch(() => { /* status says it failed */ });
  const { status, summary, error } = anomalies;
  if (status === 'off') {
    host.append(button('Detect anomalies', 'Check this chart for unusual values', detect, 'anomaly-detect', DETECT_ICON));
    return;
  }
  if (status === 'failed') {
    host.append(
      button("Couldn't detect", error?.message ?? 'The check failed', null, 'anomaly-count'),
      button('Retry', 'Check this chart again', detect, 'anomaly-detect'),
    );
    return;
  }
  const count = summary
    ? button(summary.label, 'See details', () => anomalies.showDetails(), 'anomaly-count')
    : button('Detecting…', 'Looking for unusual values on this chart', null, 'anomaly-count');
  count.dataset.unusual = String((summary?.unusual.length ?? 0) > 0);
  host.append(count, button('Clear anomalies', 'Remove the marks and close the panel', () => anomalies.clear(), 'anomaly-clear'));
}

// Once per query: draw the controls again on each change of detection.
trend.anomalies?.subscribe(() => renderAnomalyControls(trend, trendTools, 'revenue'));
```

Call it in the chart's render too, after `drawAnnotations`. Mark the controls
`data-anfra-render="skip"`, so pictures of the page leave them out.

## Highlight the open bucket

While the reader has an unusual bucket open in the Anomalies panel, `query.anomalies.selected` is its
period, as the rows carry it; otherwise it's `undefined`. Draw that bucket highlighted, so the reader
sees which one the panel explains: shade its column, put its period and value above it, and draw its
mark larger. It changes as the reader steps through the buckets, goes back to the list or closes the
panel, and `subscribe()` hears each change.

```js
// The unusual bucket open in the Anomalies panel (query.anomalies.selected), highlighted on the chart:
// its column shaded, its period and value above it, and its mark larger. Call it after
// drawAnnotations, which replaces the chart's annotation series, and again on each change of
// detection (anomalies.subscribe). `measure` is the series the check judges.
function drawSelected (chart, query, { measure, label = String, format = String } = {}) {
  const option = chart.getOption();
  if (!option?.series?.length || !Array.isArray(option.xAxis)) return;
  const at = query.anomalies?.selected;
  const rows = query.result?.rows ?? [];
  const period = query.result?.columns.find((column) => !column.isMeasure)?.name;
  const index = at === undefined || !period ? -1 : rows.findIndex((row) => String(row[period]) === at);
  const value = index < 0 ? null : Number(rows[index][measure]);
  const bar = option.series.find((series) => series.id === measure)?.type === 'bar';
  // One bucket's width on the axis: the shade is a line that wide, since an area from a bucket to
  // itself has none on a line chart's axis.
  const x = (at) => chart.convertToPixel({ xAxisIndex: 0 }, at);
  const width = rows.length > 1 ? Math.max(6, Math.abs(x(rows.length - 1) - x(0)) / (rows.length - 1)) : 24;
  const red = getComputedStyle(document.documentElement).getPropertyValue('--annotation-critical').trim() || '#d92d20';
  chart.setOption({
    series: [{
      id: 'annotation:selected', type: 'line', data: [], silent: true, z: 5,
      markLine: {
        silent: true, symbol: 'none',
        lineStyle: { color: 'rgba(124, 58, 237, 0.12)', width, type: 'solid', cap: 'butt' },
        label: {
          show: true, position: 'end', distance: 4, formatter: () => `${label(at)} · ${format(value)}`,
          color: '#5b21b6', fontSize: 11, fontWeight: 500, backgroundColor: '#ffffff', borderColor: 'rgba(124, 58, 237, 0.4)', borderWidth: 1, borderRadius: 9, padding: [2, 7],
        },
        data: index < 0 ? [] : [{ xAxis: index }],
      },
      markPoint: {
        data: index < 0 || bar ? [] : [{
          coord: [index, value], symbol: 'circle', symbolSize: 15,
          itemStyle: { color: red, borderColor: '#ffffff', borderWidth: 3, shadowBlur: 6, shadowColor: 'rgba(0, 0, 0, 0.25)' },
        }],
      },
    }],
  });
}
```

Call it after `drawAnnotations` in the chart's render, and in the `subscribe()` listener, beside
the controls:

```js
trend.anomalies?.subscribe(() => {
  renderAnomalyControls(trend, trendTools, 'revenue');
  drawSelected(trendChart, trend, { measure: 'revenue', label: formatPeriod, format: (v) => money.format(v) });
});
```
