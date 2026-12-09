# Anfra SDK: what the docs don't cover yet

Everything hangs off the global `Anfra`. It is ready before your first `<script>` runs: no
import, no setup, no await.

The SDK's reference is in `anfra docs`. Read the page for what you're writing before you write
any code, and don't invent APIs:

| For | Read |
|---|---|
| `Anfra.datasets`, `Anfra.user`, `Anfra.plugins`, field references, creating an app | `anfra docs read anfra:/sdk/environment` |
| Queries, running them, and changing them while the app runs | `anfra docs read anfra:/sdk/queries` |
| A query's result: its rows, columns and states | `anfra docs read anfra:/sdk/results` |
| Filters and date drills | `anfra docs read anfra:/sdk/controls/filters anfra:/sdk/controls/date-drill` |
| Cross-filtering, and a query's selection | `anfra docs read anfra:/sdk/interactions` |
| The page's structure, and opening the Inspect panel at a query | `anfra docs read anfra:/sdk/structure` |
| Plugins, and errors by class | `anfra docs read anfra:/sdk/plugins anfra:/sdk/errors` |

`anfra docs outline anfra:/sdk/` lists every SDK page. This file keeps what those pages don't
have yet: the theme, the menu on the page, and the error codes.

## Theme

- `Anfra.theme`: the host's theme, `{ scheme, tokens, subscribe(listener) }`. `scheme` is `'light'`
  or `'dark'`, `'light'` until the host says; `tokens` holds the host's colours and fonts by name
  (`color-bg`, `color-fg`, `color-muted`, `color-border`, `color-accent`, `color-danger`, `radius`,
  `font`, `font-mono`). Nothing is applied to the page: to follow the host's light or dark mode,
  set it yourself and again on each change:

  ```js
  const follow = (theme) => { document.documentElement.dataset.theme = theme.scheme; };
  follow(Anfra.theme);
  Anfra.theme.subscribe(follow);
  ```

## The menu on the page

The host and its plugins can offer a menu on the page's content, such as "View underlying data"
on a chart's point. A right-click on a marked block (`data-anfra-block`) opens it with no code. For
a chart's points, report the right-click yourself with the rows under the pointer, as for
`select`:

```js
chart.on('contextmenu', (p) => {
  // The DOM event, the row, and the measure the point shows: each series' id is its measure's
  // column name (`series: [{ id: 'revenue', ... }]`).
  byRegion.menu(p.event.event, byRegion.result.rows[p.dataIndex], { measure: p.seriesId });
});
```

- `query.menu(event, rows, { fields, measure })` returns whether a menu opened; when none would
  (nothing is offered), it does nothing and the browser's own menu shows. Pass `result.rows`
  objects, as for `select`; `fields` narrows the dimensions the same way.
- `measure` names the result column of the measure the point shows, for a chart with more than one
  (a series per measure). Entries about one measure, such as "View underlying data", then show for
  that one alone; without it they show once per measure. It throws when the last result has no
  measure of that name.
- Your own right-click handler wins: one that calls `event.preventDefault()` keeps the host's menu
  away. Shift+right-click always gives the browser's menu.
- `data-anfra-menu="off"` on a block keeps the menu off it, for a block that uses right-click
  itself, such as a canvas the reader draws on.
- The menu, and any modal it opens, draw over the page in the host's theme. Don't style or hide
  them.
- The menu on a chart's point already offers "Inspect" where the host has its panel: it opens the
  panel at the point's query. Don't add your own menu entry for it. A block's menu offers no
  "Inspect": for a block with no chart menu, put a button on it that calls `query.inspect()`.

## Errors

Every error is the API's error document: branch on `err.scope` (who must act) and `err.code`
(what happened), never on `err.name` or the message.

| Field | |
| --- | --- |
| `scope` | `'user'`: the reader's input or rights refused it. `'client'`: the app's own code is wrong. `'server'`: the server or the host failed; nothing in the app fixes it. |
| `code` | What happened: one of the codes below, or the host's own. |
| `message` | Why, for a person. For a refused query it lists each diagnostic with its line. |
| `details` | Facts to act on, by code: `query_invalid`'s `diagnostics` (`message`, `line`, `column`), `validation_failed`'s `violations` (`field`, `message`), `result_too_large`'s and `page_too_large`'s limits. |
| `entity` | The query or control it concerns. |
| `requestId` | The id `anfra serve`'s log names the request by, where the full cause is. |
| `status` | The HTTP status, when the server answered one. |

| Code | Scope | When | What to do |
| --- | --- | --- | --- |
| `declaration_invalid` | client | Thrown synchronously while declaring (a `ValidationError`): unknown dataset, unknown filter field, duplicate name, invalid mapping, disabled capability. | Fix the declaring line it names. It surfaces as an uncaught error in the console. |
| `query_invalid` | user | Stored on `query.error`: anfra refused the query's AQL. | Read `details.diagnostics` (or the message); fix the AQL. |
| `validation_failed` | user | Stored on `query.error`: anfra refused part of the request a control or a cross-filter added (an unknown mapped field, an unsupported operator, a drill on a field no dimension is built on). `details.violations` names each entry (`input.filters[0].field`). | Fix that mapping or control. |
| `query_failed` | user | The query ran and its data source failed it. | Read the message; it is the data source's. |
| `result_too_large`, `page_too_large` | user | Too many rows or bytes: `details` holds the limit. | Aggregate, filter, or page (`pageSize`). |
| `forbidden` / `unauthenticated` | user | This reader may not see it / their session is gone. Not raised by a local `anfra serve`, whose reader sees everything, but a host that serves other people may. | Render "no access" or "sign in again", not a failure. |
| `invalid_request` | client | A call the app made wrong, which a plugin refused (`Anfra.lineage` with an empty list, `Anfra.render` of a missing block). | Fix the call it names. |
| `connection_failed`, `internal_server_error`, `call_failed` | server | The server could not be reached or failed, or the host failed the call (`call_failed`: its cause is in `anfra serve`'s log, as a `host.internal` line). | Show "couldn't load" with a Retry that calls `app.execute()`. |

Other codes are the host's own: treat them by `scope`. A query's error is stored on the query,
never thrown; `fetchMore`, exports and plugin calls reject with one.

One recipe for every block, in its render function:

```js
if (query.state === 'executing') showLoading();
else if (query.state === 'error') {
  const { code, scope, message } = query.error;
  if (code === 'forbidden') showNoAccess();
  else if (code === 'unauthenticated') showSignInAgain();
  else if (scope === 'server') showRetry(() => app.execute()); // reruns only the failed queries
  else showProblem(message);                                    // user or client: the message says what
} else if (query.result.rows.length === 0) showEmpty();
else draw(query.result);
```

Never throw from a `subscribe()` listener, and guard a library that may load late. What you don't
handle is still seen: every failed query (`call.query`), call you leave unhandled
(`call.fetch_more`, `call.export`), uncaught error or unhandled rejection (`app.uncaught`), and
listener exception (`app.listener`), and `inspect()` call the panel couldn't honor as asked
(`call.inspect`) is reported to the host, which on `anfra serve` lists it in the
panel's Problems and writes it to its log (see the skill's "Run and check it"). An error you catch
yourself (a `fetchMore` or export) is not reported: show it.
