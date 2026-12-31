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

**Write the query as one `explore { }`.** The check rebuilds the query with its dimension, measures and
filters. It can't carry over `relationships { }`, a pivot, or steps after the `explore { }` such as
`| filter(...)`, and it can't read a query without an `explore { }`. For those, `available` is `false`
and `detect()` rejects with the reason. The date must be a dataset field, by day, week, month,
quarter or year, not by hour and not worked out in the query. `having`, `sorts` and `limit` are fine.

**A declared app has to allow it.** The check is a query the app doesn't declare, so in an app from
`Anfra.loadApp()`, `available` stays `false` until its declaration has:

```json
"guardrails": { "allowPluginExploratoryQueries": true }
```

Add it when the user wants anomaly detection, and tell them what it allows: it also turns on "View
underlying data", and lets code on the page read more
([what to know first](../api.md#view-underlying-data-in-a-declared-app)). An app from
`Anfra.createApp()` needs nothing.

- `query.anomalies.available`: whether the query's current result can be checked. Offer Detect
  anomalies only when it is `true`. It is `false` until the query has a result, and for a reader
  who can't query the dataset. When it's `false` for a query that has a result, `detect()` rejects
  with the reason.
- `query.anomalies.measures`: the measures that can be checked, as their column names.

## Check, show, clear

- `await query.anomalies.detect()` turns detection on and checks the current result. It checks
  every measure of the query, up to 5. To check only some, name them:
  `detect({ measures: ['revenue'] })`, with column names from `measures`. The check runs the
  detect-anomaly skill's query, one query for every measure: each measure over the **whole
  series**, from its first bucket, with the chart's filters but not its date range, so every bucket
  on the chart is judged against all the history before it. Each measure is judged on its own. It resolves with what it
  found in the chart's dates, and rejects when the check fails. It also rejects with
  `invalid_request` when the query can't be checked, has no result yet, names a measure it lacks, or
  has more than 5 measures and none are named.
- Detection stays on: each new result (a filter, a refresh) is checked again, until `clear()`.
- `query.anomalies.status` is `off`, `checking` (the check's query is running), `ready` or
  `failed`. While a new result is checked, `summary` keeps the last one, so the count doesn't
  flicker.
- `query.anomalies.summary` is what the last check found, or `undefined` while detection is off.
- `query.anomalies.error` is why the last check failed, when `status` is `failed`.
- `query.anomalies.subscribe(listener)` calls `listener` on each change of `status`, `summary`,
  `error` or `selected`, and returns the function that stops it. Draw the controls again in it: a check that
  finishes after a filter change doesn't go through your own click handler.
- `query.anomalies.clear()` turns detection off. Its marks go, and the Anomalies panel closes if it
  shows them.
- `await query.anomalies.showDetails()` opens the Anomalies panel, on this query: a popover the SDK
  draws over the page beside the block the chart is in (or the element marked `data-anfra-query`),
  following it as the page scrolls. Beside a chart as wide as the page there's no room, so it covers
  the chart's right side, its header controls too. The reader drags it away by the grip bar along
  its top, which has its close button; Escape closes it too. Call `showDetails()` from the reader's
  click, such as the count's.
  It resolves with whether the panel opened: it doesn't before the first check has finished.
  The panel shows one measure at a time. On a query of several, `showDetails({ measure })` opens it
  on that measure, and `showDetails()` on the one your app or the reader last chose, or else the
  first with an unusual bucket. The panel's title names the measure, and lets the reader switch to another. Still
  offer each measure from your controls, so a reader can reach it before the panel is open: see
  [The controls](#the-controls).
- `query.anomalies.selected` is the unusual bucket the reader has open in the panel, or points at
  in its list, one of `summary.unusual`, or `undefined`.
  Draw it highlighted: see [Highlight the open bucket](#highlight-the-open-bucket).
- `await query.anomalies.showDetails({ at })` opens the panel at one unusual bucket's page: its
  value against its expected range, then three tabs. Breakdown, which it opens on, shows its change
  from the bucket before and how that splits across the values of fields the reader picks (the
  dataset's text fields, with the query's filters). Details shows how it was flagged, and Query &
  data the check's query and rows. `at` is
  the bucket's period as the rows carry it. On a query of several measures, it opens the first
  measure unusual in that bucket, unless you name one with `measure`. Call it from a click on the
  bucket's mark, so the reader can go from the chart straight to the reason:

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
      ? (String(trend.result.rows[index]?.period) === trend.anomalies?.selected?.at ? 'Explained in the panel' : 'Click to see why ›')
      : undefined),
  });
  ```

The summary:

| Field | Means |
| --- | --- |
| `label` | What was found, in a few words, for the count button: `6 unusual weeks`, `Nothing unusual`, `Not enough history`, `No change to judge`. A bucket unusual in several measures counts once. |
| `unusual` | The unusual buckets, earliest first: `{ measure, at, value, direction, swings, rebound }`. A bucket unusual in two measures is listed once for each. `at` and `value` are as the rows carry them. `direction` is `above` or `below` the expected range. `swings` is how many usual swings the value is from its expected value. |
| `counts` | `{ above, below, rebounds }`, over every measure. A rebound counts only as a rebound. |
| `unjudged` | `history` or `flat` when no bucket of any measure could be judged: too little history, or series that never moved |
| `measures`, `grain` | The measures checked, and the buckets' size (`day`, `week`, `month`, `quarter` or `year`) |

A **rebound** is an unusual bucket right after an unusual one the other way: the series returning
after a spike. The method measures change, so the return looks like a jump too.

## The chart draws the marks

Detection sets two kinds of annotation on the query: a `mark` (severity `critical`) on each unusual
bucket of each measure, and a `series` with the expected range as bounds on the rows checked. On a
query of several measures, the range is the one of the measure the panel shows, and each mark's
detail starts with its measure's label. Draw both with the chart's own marks, and declare them on
the chart's element:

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
  the tooltip `See details`. It calls `showDetails()`. On a query of several measures, a count
  button per measure instead. Beside it, a text button **Clear anomalies**
  with the tooltip `Remove the marks and close the panel`, which calls `clear()`.
- Checking with no summary yet: the count button reads `Detecting…`, and can't be pressed.
- Failed: the count button reads `Couldn't detect`, with `error.message` as its tooltip, and the
  detect button becomes **Retry**, which calls `detect()` again.

Show each tooltip in a small dark tip, 300ms after the pointer or the keyboard focus reaches the
button, and hide it on a click (`controlTip` below). Don't use `title`: it shows late, never on
keyboard focus, and can't be styled.

In the default look, the controls are Basecoat's ghost buttons (`class="btn"`,
`data-variant="ghost"`), as `renderAnomalyControls` below draws them. They take the page's 32px
height, radius, hover and focus ring from the example's CSS, so they line up with the header's
other controls. A count button that can't be pressed is marked `aria-disabled="true"` rather than
`disabled`. Basecoat turns off the pointer on a disabled button, so the reader could never see
`Couldn't detect`'s tooltip, which is the only place the error shows. Add only what is the
anomalies' own to the page's CSS:

```css
.anomaly-tip { position: fixed; z-index: 1000; max-width: 240px; padding: 6px 8px; border-radius: 6px;
  background: var(--foreground); color: var(--background); font-size: 12px; line-height: 16px;
  pointer-events: none; }
.anomaly-tip[hidden] { display: none; }
.anomaly-detect svg { width: 14px; height: 14px; }
/* The controls keep their text on one line and their size: in a narrow card, let the row of
   controls wrap under the chart's title (flex-wrap on the header) instead of squeezing them. */
.anomaly-tools { display: flex; flex: none; align-items: center; gap: 4px; }
.anomaly-tools .btn { flex: none; white-space: nowrap; }
/* The count: a dot, grey when the check found nothing and red when it found something, then a chevron. */
.anomaly-count::before { content: ''; width: 7px; height: 7px; border-radius: 50%; background: var(--muted-foreground); }
.anomaly-count[data-unusual="true"]::before { background: var(--annotation-critical); }
.anomaly-count::after { content: '›'; color: var(--muted-foreground); }
.anomaly-count[aria-disabled="true"] { cursor: default; color: var(--muted-foreground); background: none; }
.anomaly-count[aria-disabled="true"]::after { content: none; }
/* Clear is quieter than the count beside it. */
.anomaly-clear { color: var(--muted-foreground); }
```

In a creative or own-design look, which has no Basecoat, take `btn` and `data-variant` out of the
helper, and style the three classes (`anomaly-detect`, `anomaly-count` and `anomaly-clear`) like
the page's other header controls, at the same height. Keep the dot, the chevron and the muted
Clear above.

For a query with several measures, `detect()` checks them all, and the panel shows one at a time.
Draw a count per measure instead of the one count, such as `Vietnam · 2`, each opening
`showDetails({ measure })`, so the reader can reach every measure's findings. `renderAnomalyControls`
below does this when you pass the measures' labels. To check only the one the chart is about, pass
`detect({ measures: [measure] })`.

```js
// Detect anomalies' icon: a grid with three cells marked.
const DETECT_ICON = '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="1.75" y="1.75" width="5.5" height="5.5" rx="1" style="fill:currentColor;fill-opacity:.2"/><rect x="9.25" y="1.75" width="5.5" height="5.5" rx="1" style="fill:var(--primary,#6d4ac7);fill-opacity:.6"/><rect x="16.75" y="1.75" width="5.5" height="5.5" rx="1" style="fill:currentColor;fill-opacity:.2"/><rect x="1.75" y="9.25" width="5.5" height="5.5" rx="1" style="fill:currentColor;fill-opacity:.2"/><rect x="9.25" y="9.25" width="5.5" height="5.5" rx="1" style="fill:currentColor;fill-opacity:.2"/><rect x="16.75" y="9.25" width="5.5" height="5.5" rx="1" style="fill:var(--primary,#6d4ac7);fill-opacity:.6"/><rect x="1.75" y="16.75" width="5.5" height="5.5" rx="1" style="fill:var(--primary,#6d4ac7);fill-opacity:.6"/><rect x="9.25" y="16.75" width="5.5" height="5.5" rx="1" style="fill:currentColor;fill-opacity:.2"/><rect x="16.75" y="16.75" width="5.5" height="5.5" rx="1" style="fill:currentColor;fill-opacity:.2"/></svg>';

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

// `labels`: the measures' names as the chart's legend writes them, for a count per measure.
function renderAnomalyControls (query, host, labels = {}) {
  const anomalies = query.anomalies;
  host.replaceChildren();
  if (!Anfra.plugins.has('anomalies') || !anomalies?.available) return;
  document.querySelector('.anomaly-tip')?.setAttribute('hidden', '');
  const button = (label, tip, onClick, className, icon) => {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = `btn ${className}`;
    b.dataset.variant = 'ghost';
    if (icon) b.insertAdjacentHTML('afterbegin', icon);
    b.append(label);
    controlTip(b, tip);
    // Not `disabled`: Basecoat turns off the pointer on a disabled button, which hides its tooltip.
    if (onClick) b.onclick = onClick; else b.setAttribute('aria-disabled', 'true');
    return b;
  };
  const detect = () => anomalies.detect().catch(() => { /* status says it failed */ });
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
  const count = (label, tip, open, unusual) => {
    const b = button(label, tip, open, 'anomaly-count');
    b.dataset.unusual = String(unusual > 0);
    return b;
  };
  const counts = !summary ? [count('Detecting…', 'Looking for unusual values on this chart', null, 0)]
    : summary.measures.length === 1 ? [count(summary.label, 'See details', () => anomalies.showDetails(), summary.unusual.length)]
    // Several measures: a count each, as the panel shows one at a time.
      : summary.measures.map((measure) => {
        const unusual = summary.unusual.filter((bucket) => bucket.measure === measure).length;
        const label = labels[measure] ?? measure;
        return count(`${label} · ${unusual}`, `See details for ${label}`, () => anomalies.showDetails({ measure }), unusual);
      });
  host.append(...counts, button('Clear anomalies', 'Remove the marks and close the panel', () => anomalies.clear(), 'anomaly-clear'));
}

// Once per query: draw the controls again on each change of detection.
trend.anomalies?.subscribe(() => renderAnomalyControls(trend, trendTools));
```

Call it in the chart's render too, after `drawAnnotations`. Mark the controls
`data-anfra-render="skip"`, so pictures of the page leave them out.

## Highlight the open bucket

While the reader has an unusual bucket open in the Anomalies panel, or points at one in its list
(hover or keyboard focus), `query.anomalies.selected` is that bucket: its `measure`, and its period
`at`, as the rows carry it. Otherwise it's `undefined`. Draw that bucket highlighted, so the reader
sees which one the panel explains: shade its column, put its period and the measure's value above
it, and draw its mark on the measure's series larger. It changes as the reader points at rows,
steps through the buckets, goes back to the list or closes the panel, and `subscribe()` hears each
change.

```js
// The unusual bucket open in the Anomalies panel (query.anomalies.selected), highlighted on the chart:
// its column shaded, its period and value above it, and its mark larger, with no animation, so the
// shade appears in place rather than growing up from the axis. Call it after
// drawAnnotations, which replaces the chart's annotation series, and again on each change of
// detection (anomalies.subscribe). Each measure's series has the measure's column as its id;
// `format` is given the measure too.
function drawSelected (chart, query, { label = String, format = String } = {}) {
  const option = chart.getOption();
  if (!option?.series?.length || !Array.isArray(option.xAxis)) return;
  const { measure, at } = query.anomalies?.selected ?? {};
  const rows = query.result?.rows ?? [];
  const period = query.result?.columns.find((column) => !column.isMeasure)?.name;
  const index = at === undefined || !period ? -1 : rows.findIndex((row) => String(row[period]) === at);
  const value = index < 0 ? null : Number(rows[index][measure]);
  const own = option.series.find((series) => series.id === measure);
  const bar = own?.type === 'bar';
  // One bucket's width on the axis: the shade is a line that wide, since an area from a bucket to
  // itself has none on a line chart's axis.
  const x = (at) => chart.convertToPixel({ xAxisIndex: 0 }, at);
  const width = rows.length > 1 ? Math.max(6, Math.abs(x(rows.length - 1) - x(0)) / (rows.length - 1)) : 24;
  const red = getComputedStyle(document.documentElement).getPropertyValue('--annotation-critical').trim() || '#d92d20';
  chart.setOption({
    series: [{
      id: 'annotation:selected', type: 'line', data: [], silent: true, animation: false, z: 5, yAxisIndex: own?.yAxisIndex ?? 0,
      markLine: {
        silent: true, symbol: 'none',
        lineStyle: { color: 'rgba(124, 58, 237, 0.12)', width, type: 'solid', cap: 'butt' },
        label: {
          show: true, position: 'end', distance: 4, formatter: () => `${label(at)} · ${format(value, measure)}`,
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
  renderAnomalyControls(trend, trendTools);
  drawSelected(trendChart, trend, { label: formatPeriod, format: (v) => money.format(v) });
});
```
