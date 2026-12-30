# SDK plugins

> Status: built. Streamed calls come next, then the AI agent plugin. How to write one: [usage/sdk-plugins.md](../usage/sdk-plugins.md). Where the code is: [Where it lives](#where-it-lives).

Everything a Data App reaches beyond its own page comes from an SDK plugin: running a query, an export, lineage, a rendering, the inspect panel's tabs. The name says SDK because the engine and appserve may get plugins of their own later.

The host installs plugins, and a definition can't bring its own. A plugin has up to two halves: a host half in the trusted host page, and a frame half in the sandboxed frame beside the definition. The halves talk in calls (a request and an answer) and events (a notice), named `<plugin>.<name>`. Every call to the host goes through one pipeline, where middleware can watch or change it.

```mermaid
flowchart LR
  subgraph frame["Frame: sandboxed, untrusted"]
    def["Definition"]
    fh["Frame halves"]
    kernel["Kernel"]
    layer["Plugin layer"]
  end
  subgraph host["Host page: trusted"]
    app["Host's own code"]
    pipe["Pipeline"]
    hh["Host halves"]
  end
  api["Core API"]

  def --> kernel
  def -->|"query.export(), Anfra.render()"| fh
  fh --> kernel
  fh -->|"draws in"| layer
  kernel <-->|"bridge: calls and events"| pipe
  app -->|"mounted.call"| pipe
  pipe -->|"frame-callable? then middleware"| hh
  hh -->|"a plugin's own calls"| pipe
  hh --> api
```

## Words used here

| Word | Means |
|---|---|
| SDK plugin (plugin, here) | A named feature a host installs on its Data Apps: a host half, a frame half, or both. |
| Host half | The plugin's code in the host page. It answers the plugin's calls. Trusted with everything the page has. |
| Frame half | The plugin's code in the frame: the API it adds for the author, the calls it answers for the host, the UI it draws. Trusted by nothing. |
| Kernel | What every frame runs, plugin or not: the bridge, the app model (`App`, `Query`, controls, structure) and `Anfra`. |
| Host runtime | One per host page (`createHost`): the installed plugins and middleware, and the frames mounted into it. |
| Plugin call | A request a plugin answers, `<plugin>.<name>`. The frame, the host or a plugin makes it. |
| Event | A notice nobody answers, `<plugin>.<name>`, either way across the bridge. |
| Pipeline | The one path every call to a host half takes: the frame-callable check, then middleware, then the handler. |
| Middleware | Code around calls, chosen by name, that can watch, change, answer or refuse them. |
| Origin | Who started a call: the frame or the host, however many plugins it passed through. |
| Plugin layer | Where frame halves draw: a layer above the definition's page, never in it. |
| Contribution | UI a plugin, or the host, adds to the host page as data: a command or a tab. The host draws it. |
| Panel | One per mounted Data App: the host's devtools over it, whose tabs plugins add. |
| Annotation | Something a frame half says about a query's result (a kind, an anchor in the query's columns, a label, a detail, a severity), which the definition draws as its chart's own marks. |
| Slot | What a dimension does in the chart that draws it (`x`, `series`, `rows`), declared by the definition on the query's element, for plugins to read. |


## What a plugin is

| Half | Runs in | Does |
|---|---|---|
| Host half | the host page | Answers the plugin's calls: reaches the core API, saves a file, keeps state across frames. Declares the events it accepts from a frame. |
| Frame half | the frame | Adds API for the author (`query.export()`), answers the calls the host makes into the frame, draws in the plugin layer. |

Either half may be missing: `core` has no frame half, and a theming plugin might have no host half.

The host installs plugins, and a definition can't bring its own. A definition is untrusted ([security.md](security.md)) and carries no SDK version ([data-apps.md](data-apps.md#why-one-html-file)), so letting it pick plugins would mean deciding what a definition may load and negotiating versions.

The repo picks instead: its settings turn each plugin but `core` on or off (`apps.plugins.<name>.enabled` in `.anfra/config.yml`, every one on by default; [configs](../usage/configs.md#configyml)). A host installs `core` and the ones left on, as far as it can serve them. `anfra serve` reads them with `config.local.yml` laid over the file, and a platform with its own overrides laid over the published file. The setting is per plugin, not an open list, so a name anfra doesn't have is refused like any unknown key.

anfra's own features are plugins too, built with the same API a host uses. That holds the API to what anfra itself needs.

## What isn't a plugin: the kernel

The kernel is the plumbing (the bridge, ids and cancelling, the sandbox, provisioning, the plugin runtime) and the app model (`App`, `Query`, controls, cross-filters, structure, `locate()`). No Data App exists without the app model, so it stays out of the plugins.

Every call that crosses the bridge is a plugin's, including running a query. anfra ships seven plugins:

| Plugin | Calls | Events from the frame | Adds for the author |
|---|---|---|---|
| `core` | `core.submitQuery`, `core.fieldSuggestions` (frame may call); `core.execute` (answered in the frame, for the host): `refresh()` on every app; `core.refresh` (host only): `core.execute`, one at a time | | nothing: the app model is its frame side, and `app.refresh()` is the definition's own. Command: Refresh (`primary`, no shortcut, since a key forwarded from the frame can't run a host-only call), disabled while it runs. Required. |
| `export` | `export.query` (frame may call): makes the file, saves it from the host page | | `query.export()` |
| `lineage` | `lineage.trace` (frame may call); the panel's Lineage tab, a canvas of where the page's numbers come from, which pins the card a selection holds | | `Anfra.lineage()` |
| `render` | `render.save` (frame may call): checks the bytes, rate-limited; `render.draw` (answered in the frame, for the host); `render.download` (host only): `render.draw`, one at a time, its commands disabled meanwhile | | `Anfra.render()`. The renderer is its body. Commands: Download as PNG, as PDF (`overflow`). |
| `inspect` | none: the panel's Overview, Data, Queries, Structure and Declaration tabs, and the Inspect command (`Alt+Shift+I`); a middleware logs each mount's frame calls for them | | nothing |
| `breakdown` | none of its own (frame-only, requires `core`): from the definition's own "Break down" button (`query.breakdown.open`), a popover where the reader swaps the field the query groups by for another (and adds or removes one where the chart's [slots](#slots) allow it), each change the query's own `update` and run ([breakdown.md](breakdown.md)). The popover is its body. | | `query.breakdown` |
| `view-underlying-data` | none of its own (frame-only, requires `core`): "View underlying data" on a point's menu, a modal of the rows behind it, run as `core.submitQuery` and downloaded as `export.query` when `export` is installed. The modal is its body. | | nothing |

`core` is required, and the host always names it: `corePlugin(coreApiBackend(api, { datasets, dataApp }))`. The app model runs its queries by calling `core.submitQuery` through the pipeline like any other caller, so a host swaps or wraps queries the way it would any plugin's calls, with another `core` or with middleware. The SDK has no default `core` because it can't know where a host's core API is.

## How the pieces talk

### Mounting a Data App

```mermaid
sequenceDiagram
  participant App as Host's code
  participant RT as Host runtime
  participant HH as Host halves
  participant F as Frame
  App->>RT: createHost({ plugins, middleware })
  RT->>RT: check names and requires, index calls and events
  App->>RT: host.mount({ container, definition, datasets, user })
  RT->>HH: plugin.host.mount(mountContext)
  RT->>F: srcdoc = definition + provision data + kernel + every frame setup
  F->>F: kernel boots, then each setup runs (adds Anfra.x, query.x)
  F->>F: Anfra installed, then the definition's scripts run
  F-->>RT: anfra:ready
  RT->>HH: onReady listeners (e.g. inspect resends watch)
```

The bridge is served before the document loads, so no call is missed. The kernel and the setups run inside one function, so none of them is left on the frame's window. A setup that throws is logged and skipped; the rest run.

### The frame makes a call

```mermaid
sequenceDiagram
  participant D as Definition
  participant FH as export frame half
  participant P as Host pipeline
  participant M as Middleware
  participant HH as export host half
  participant A as Core API
  D->>FH: query.export()
  FH->>P: call export.query (built from the query's applied state)
  P->>P: may the frame call it? No: refused here, nothing runs
  P->>M: each matching middleware, outermost first
  M->>HH: handler(request, { caller: frame, origin: frame, signal })
  HH->>A: core.query.export
  A-->>HH: link
  HH->>HH: save the file from the host page
  HH-->>FH: result (or an error, see below)
  FH-->>D: { url, rowCount, … }
```

Cancelling: the frame aborts its signal, the bridge sends `anfra:cancel`, and the handler's `signal` aborts. Nothing answers a cancelled call.

### The host makes a call into the frame

A call whose name no host half answers goes to the frame, where a frame half answers it. `render.draw` from appserve's toolbar:

```mermaid
sequenceDiagram
  participant App as Host's code
  participant RT as Host runtime
  participant FH as render frame half
  participant HH as render host half
  App->>RT: mounted.call('render.draw', { format: 'png' })
  RT->>FH: no host half answers it: send it to the frame
  FH->>FH: wait for running queries to settle
  FH->>RT: anfra.body (first time only: the renderer)
  RT-->>FH: the renderer's code, through the pipeline like any call
  FH->>FH: draw the page (never the plugin layer)
  FH->>HH: render.save(blob, filename)
  HH->>HH: check it is a PNG or PDF, rate limit, save
  HH-->>FH: saved
  FH-->>App: { filename, width, height, omitted }
```

The host treats what the frame answers as untrusted: the definition shares the frame half's realm.

### A plugin makes a call for the frame

A host half calls other plugins through the same pipeline, so middleware sees those calls too. The call keeps who started it:

```mermaid
sequenceDiagram
  participant FH as agent frame half
  participant P as Host pipeline
  participant AG as agent host half
  participant Q as Quota middleware
  participant C as core host half
  FH->>P: agent.prompt
  P->>AG: caller: frame
  AG->>P: context.call('core.submitQuery', …)
  P->>Q: caller: agent · chain: [frame, agent] · origin: frame
  Q->>Q: count it against the frame, by origin
  Q->>C: next()
  C-->>AG: rows
```

### The frame sends an event

```mermaid
sequenceDiagram
  participant FH as inspect frame half
  participant RT as Host runtime
  participant HH as inspect host half
  participant App as Host's code
  FH->>RT: event inspect.snapshot
  RT->>RT: declared by a plugin? No: dropped
  RT->>HH: events.snapshot(payload): watched, and of a snapshot's shape?
  HH-->>RT: the checked snapshot, or undefined to drop it
  RT->>App: mounted.on('inspect.snapshot') listeners
```

## The rules

### Who may call what

A call is host-only unless its plugin lets the frame make it (`frame: true`). The pipeline refuses a frame call to a host-only call before any middleware or handler runs. Whatever the frame can call, the definition can call too, since frame halves share its realm, so a call meant for the host (one that spends the host's credentials, say) only becomes reachable when its plugin opens it on purpose.

Every call carries who made it (`caller`) and who started it (`origin`, with every hop between in `chain`). A query an agent plugin runs for the reader's prompt has the agent as its caller and the frame as its origin. A quota that counts calls made by the frame would miss that query; one that counts by origin catches it.

A call the frame makes for one of its queries also carries a **stamp**, `{ app, query, id?, variant? }`: the app's name (empty for the app without one), the query's name, and the query's id. The app numbers its queries as it creates them, so a query removed and created again by its name gets a new id. Inspect files a call whose id isn't the current query's under the removed query of that name, so the new query starts with no requests. A stamp with no id, from an older frame, is matched by the name alone. The app sets it on a query's run and its pages, the `export` plugin on its export, and a frame half passes it to `kernel.call` for a call of its own about a query. A plugin passes `{ app, query, variant? }` and never handles the id: `kernel.call` adds the id of the query that has the name in that app when it sends the call. Such a call can be a variant of the query rather than the query itself: `view-underlying-data` sends the rows behind a point, and their download, with `variant: 'underlying'`. Inspect lists a variant's calls under the query, labelled with the variant, and never shows one as the query's rows or times it as the query's last run. The stamp is the frame's word, so the runtime checks only its shape, and drops one that isn't an app's name and a name, or whose id isn't an index, or whose variant isn't a short string. A host shows a call under its stamp, as inspect's request log does, and never decides anything by it. Matching a call to its query by dataset and AQL would lose a query's requests when its AQL is edited. The stamp keeps them together, and keeps a removed query's requests under its name ([an entity's lifecycle](data-apps.md#declared-edited-removed-an-entitys-lifecycle)).

A plugin that forwards a call name or request the frame chose makes the call with `{ asOrigin: true }`. The pipeline then refuses it if the frame couldn't make it itself, so the plugin can't be used as the frame's deputy for a host-only call. This is opt-in because a plugin's own calls, such as the one that spends the host's model key, are its to make whoever asked.

### What crosses back

When a call fails, the frame gets the error only if it is one of the SDK's (`DataAppError`, `ValidationError`), and only the fields its shape names; any other arrives as `call_failed`, and the host reports the original as a `host.internal` runtime error. A plugin refuses a malformed call with `invalid_request`. See [errors/data-apps.md](errors/data-apps.md#crossing-the-bridge).

A frame's event reaches the host only if a plugin declared it in `host.events`, and only in the form that plugin's check returns. The definition makes up an event's payload just as it makes up a call's request, and the plugin that owns the event checks its shape once, so each host's listeners don't have to.

The kernel's own events are checked by the runtime. Two are for every host: `anfra.error`, each runtime error of the app, and `anfra.console`, its `console.error` and `console.warn` lines when the host captures them (`createHost({ captureConsole })`). A host reads them per mount with `mounted.on`; the SDK writes neither to the host's page. See [errors/data-apps.md](errors/data-apps.md#runtime-errors).

### Middleware

Middleware wraps calls chosen by name (`*`, `core.*`, `core.submitQuery`). Each layer gets the request, the call's context and `next`, and may change the request, answer instead of the plugin, refuse the call, or change the answer.

Its order comes from `stage`, then name. Registration order would be simpler, but every system surveyed for this design (Rollup, Vite, Tapable, Fastify) ended up adding explicit ordering once array position stopped being enough. Each call keeps a trace of the layers it passed through, for debugging.

Middleware serves the page: logging, a request id, a cache, masking, a platform checking quota before a call leaves the page. Enforcement belongs on the platform's server.

A plugin's middleware sees every call on the page, and its host half has everything the page has, so installing a plugin trusts it with the whole page. Its frame half runs beside the definition and is trusted by nothing.

### State

The SDK persists nothing, and a host runtime lives as long as its page. A plugin whose state must outlive the page takes a store from the host, through an interface the plugin defines, because who the reader is and where their data lives is the platform's business ([data-apps.md](data-apps.md#what-is-cores-and-what-is-a-platforms)).

## Plugin UI

A plugin's UI about the host goes in the host's own chrome, as **contributions**: data the host draws its own way, in Vue, React or anything else. The SDK ships no chrome. UI about the page's content (a highlight, a modal, a menu on a block) is drawn in the frame's plugin layer instead, since the gesture, the anchor and the app's state are all there.

| Contribution | What it is | The host |
|---|---|---|
| Command | `{ id, title, icon?, placement?, shortcut?, run, state? }`: runs a call, opens the panel at a tab, or runs one of the panel's verbs (`run: { panel: 'pick' }`, or `'reveal'` on a rows target). | Lists `host.commands` in its action bar or palette (`placement: 'panel'` ones in the panel's strip, before the tabs), shows `mounted.commandState(id)` (pressed, disabled with a reason, or with a count of errors for the reader, as Inspect has for those since its panel last showed), and calls `mounted.run(id)`. |
| Tab | `{ id, title, icon?, order?, selection?, mount(root, context) }`: a view in the panel; `selection` says it shows the node selected, `'pick'` that a pick lands there. | Lists `host.tabs` in its panel's tab strip and calls `mounted.panel.mountTab(id, element)` for the open one. |

A plugin's contributions are named under it (`inspect.toggle`); the host's own (`createHost({ commands, tabs })`) keep the id they are given. The SDK adds one of its own, first: `panel.pick` (`placement: 'panel'`, pressed while picking), while some tab kept shows the selection, since with none a pick selects what nothing shows. `panel` is reserved for it, so it is named after the method it runs; `anfra.*` stays the frame events'. `createHost({ contributions })` is a filter: what it refuses is left out everywhere, while the plugin's calls stay, so a host can build its own UI on them instead.

**The panel** belongs to the runtime, one per mount (`mounted.panel`): whether it is open, the tab it shows, the node selected (one, shared by every tab), the frame's snapshot while open, and pick mode. Pick mode turned on opens the panel at a tab that shows the selection: the one open if it does, else the first marked `selection: 'pick'` (Structure), else the first that shows it at all. The frame's side of it (the snapshot, pick, highlight and locate) is the kernel's, under `anfra.*`, so a tab from any plugin has it without `inspect`. A tab draws into a shadow root in the host page, with any framework or none, and makes calls through its `context` as its plugin, so middleware sees them. Its `context.mount` is the mount's `MountContext`, with the reader and datasets the frame is provisioned with, which a plugin keys what it keeps about the frame by (`inspect` keeps the frame's request log there, filled by its middleware). It is loaded when first shown.

**A reveal** is the panel's one-shot request to bring a query or a control into view on a tab: `panel.show(tab, { entity, app, name })`, kept as `panel.revealed` with a nonce until the panel closes. Any plugin's tab may honor it once per nonce (Data expands and flashes the query's card, Queries opens the entity's row), and a tab that can't show the entity ignores it. A marked entity's node becomes the selected node, once a snapshot has it. Shown again, it reveals again with a new nonce; it never closes the panel. The definition asks for one with `query.inspect({ tab? })` or `control.inspect({ tab? })`, the kernel's `anfra.reveal` call, so middleware may rewrite its `tab`, refuse it or log it. The frame makes it only on a reader's click (`navigator.userActivation.isActive`): without one it resolves false and reports a problem. That guards against calling it on load by mistake and enforces nothing. The host's `revealTabs` setting names the tab each kind falls back to when the call names no tab the host shows (`{ query: 'inspect.data', control: 'inspect.queries' }` unless set); a tab named but not shown is reported as a problem, and with no usable tab nothing opens and the call answers false. A command for a rows target may run the reveal (`run: { panel: 'reveal' }`): it reveals the rows' query on the same fallback tab. `inspect`'s Inspect item is one. A block (a node target) is never revealed, so no command offers it there.

**The theme** is a scheme and seventeen tokens: colours (`--anfra-color-bg`, `-bg-sunken`, `-fg`, `-fg-weak`, `-muted`, `-border`, `-border-strong`, `-accent`, `-danger`, `-warning`, `-success`, `-hover`, `-active`, `-selected`), `--anfra-radius`, `--anfra-font` and `--anfra-font-mono`. `--anfra-radius` is a control's radius (anfra-design's `lg`); a surface (a menu, a popover, a modal) rounds at it plus 4px, as `xl` is. A host sets them once (`createHost({ theme })`, `host.setTheme`), mapped from its own design tokens; a host that wears `@holistics/anfra-design` (`web/design`) passes `designTheme(scheme, getComputedStyle(document.documentElement))`, which reads each from its Tier 2 property (`DESIGN_TOKENS`). A token the host leaves out takes anfra's own value (`DEFAULT_TOKENS`, held to `web/design/tokens.css` by a test). The tokens added after the first nine (sunken, weak, strong border, hover, active, selected) are the exception: when the host sets their sources (`color-fg`, `color-bg`, `color-border`, `color-accent`) and not them, they are mixed from those, so a host that maps only the first nine keeps its own ink and accent. The runtime sets them on each tab's element and sends them to each frame (`anfra.theme`), where they go on the plugin layer and on `Anfra.theme`, which a definition may read. They are never applied to the definition's page.

**The menu on the page's content.** A right-click on a marked block opens a menu of what plugins and the host offer for it; so does `query.menu(event, rows, { fields, measure })`, which the definition calls from its chart's own right-click handler with the rows under the pointer, as it would `query.select`, and the measure column the point shows (a chart's series). The SDK derives the rows' dimension conditions as a cross-filter's, and the target carries the measure, the block the rows are in, whose entries follow the rows', and `at`, the point in the frame's viewport where the menu was opened (the right-click's, when the event has one), so a popover about the rows opens there rather than beside the whole block. A frame half adds entries with `kernel.menuItem({ id, label, target: 'node' | 'rows', when?, run })`, or with `entries(target)` in place of `label` and `run`, for an item whose entries depend on the target: several (one per measure of a point), one that can't run and says why (`disabled`), or none; a host's command with a `target` joins them: the frame asks the host for its entries for each target (`anfra.menu`) and runs the one picked (`anfra.run`), as a call the frame started. A frame `when` is presentation only; a host's `when` and `state` decide on a target it checked only for its shape.

The runtime leaves right-click alone until something offers an entry, and always when the page handled the event itself (it prevented the default), with Shift (the browser's menu), and on a block marked `data-anfra-menu="off"`. One menu, modal or popover is open at a time; frame halves open the other two with `kernel.modal` and `kernel.popover`, drawn by the runtime (backdrop, focus, Escape, scroll lock, placement) with the plugin's content in its own shadow root. A modal or popover opened with `about` (`{ app, query }`, the query it shows something of) closes when the app removes that query, as the menu on that query's rows does, because what it shows is gone. An edit of the query leaves it open as it was drawn. What draws all three is the kernel's UI body, sent on first use like a plugin's.

**Shortcuts**: a command's `shortcut` runs it from the host's page (`mounted.handleKeydown(event)`, from the host's own key handler) and from inside the frame, which forwards the combinations the host registered (`anfra.shortcuts`, `anfra.shortcut`). A key the page handled itself (`preventDefault`) is left to it.

### Annotations

A plugin that has something to say about a query's data (an anomalous month, a goal line, a forecast) sets it as **annotations** on the query, and the definition draws them with whatever draws the query: ECharts, another library, SVG or a table. A plugin never draws on the chart. The runtime shows only a badge for what the chart doesn't draw. Every platform surveyed does the same: Power BI hands a visual its highlights, Grafana and Superset hand each panel its annotation records, and none lets outside code paint on a visual it doesn't render. Canvas charts (ECharts, Chart.js, Vega) have no DOM node per point to find anyway.

**An annotation** has a kind, an anchor in the query's own column aliases, and optionally a `label`, a `detail` and a `severity` (`info`, `warning`, `critical`, which map to the theme's tokens). The kernel adds `plugin`. Plugins choose no colours or shapes, and can't add kinds: a new kind is an SDK change.

| Kind | Anchor | Covers |
|---|---|---|
| `mark` | rows: `{ rows: [{ month: '2026-03-01' }], measure? }` | anomalies, outliers, breaches, data-quality flags |
| `focus` | rows, as for `mark` | "look here", with the rest dimmed |
| `line` | `{ column, value }`, on a dimension or a measure | an event on x, a target or an average on y |
| `band` | `{ column, from, to }` | an incident window, an incomplete period, a target zone |
| `series` | `{ measure, points: [{ at, value?, lower?, upper? }] }` | a forecast, an expected band (bounds only), a trend line |

Rows are named by their dimension values, with the key `query.selectedRows` matches by, never by a row's index or object, so they survive a re-sort and a pivot needs no special case. Values are strings, as rows carry them ([sdk-numbers.md](sdk-numbers.md)). A `series` point may be at dimension values the result lacks, such as a future month, and needs a `value`, both bounds, or both.

**Setting them.** Only frame halves set annotations, with `kernel.annotate(query, annotations, { result })`, which replaces the plugin's whole set on that query (`[]` clears it). `result` is the `query.result` they were computed from. When it is no longer the query's current result, the call is ignored and returns `false`, so a slow plugin's flags for one region never land on the result for the next. A malformed annotation throws: an unknown kind, a column the result lacks, a `measure` that isn't a measure column, a bad anchor. A rows anchor's row that the result lacks is dropped quietly. A host half that computes annotations answers its own frame half's call, and the definition sets none.

**Lifetime.** The kernel clears every plugin's set on a query when a new result replaces the old one (changed inputs, a refresh, a re-sort), and when the query is removed. A definition's `update` clears them at once, before the rerun: the result still on screen belongs to the old definition, so it stops counting as current and `annotate` with it returns `false`. Until a rerun for changed inputs, a refresh or a re-sort lands, the old result is the one shown, so its annotations stay and a plugin can still set them on it. `fetchMore` extends the result without replacing it, so the set stays, and a result read before the page loaded still counts as current. Plugins watch `query.subscribe` and annotate each new result.

**Reading and drawing them.** `query.annotations` is a read-only list of every plugin's annotations, merged. A rows anchor there carries `index`, the rows' positions in `query.result.rows`, and drops rows it can't find. Each annotation has a stable `key` (the plugin and its `id`, or its position), and a change notifies through `query.subscribe`. The element marked for the query (`data-anfra-query`) declares the kinds its definition draws, `data-anfra-annotations="mark line band"`, or `off` to opt out of the badge. What the definition draws is its chart's own, so renderings keep it. The skill teaches one helper per chart library, written once per app (`drawAnnotations(chart, query)` for ECharts).

**The badge.** The runtime pins one badge inside the top-right corner of each element marked for an annotated query, counting the kinds the element doesn't list (all of them when it has no attribute, none with `off`), and shows nothing at a count of 0. It shows the count and a dot in the highest severity's colour, with an accessible label ("3 annotations, highest: warning"). It follows the element on scroll and resize, as a popover does, and lives in the plugin layer, so renderings leave it out. A click opens a popover listing each annotation (severity, label, detail, plugin) with the annotating plugin's rows menu items for its rows. Their target's `at` is the badge's bottom left, so what an item opens sits by the badge. Once a host installs an annotating plugin, apps with marked queries show badges with no edits, which is intended. The kernel decides which elements get a badge. The badge, its popover's list and their styles are in the kernel's UI body, fetched once a badge is first needed.

**Detail and actions.** The definition's tooltip shows `label` and `detail`. A rows menu target (`query.menu`) carries `annotations`, those anchored on its rows, and the menu lists them first, read only, above its items. Actions on annotations ("Explain this anomaly", "Dismiss") are ordinary `kernel.menuItem({ target: 'rows', when })` items: there is no action API, and clicks on the chart stay the definition's.

**The host** sees no annotations: they aren't in the snapshot, send no event, and are taken off a rows target before the host is asked for its entries. A plugin's host half reaches its frame half's annotations through its own calls.

### Slots

A plugin often has to know what a chart does with a query's columns: which one is its axis, and which one splits it by colour. The definition's own code decides that, so the definition says it, as **slots** on the query's element:

```html
<div data-anfra-query="trend" data-anfra-slots="x: month; series?"></div>
```

It is the same kind of contract as annotations: a small vocabulary the SDK owns, declared on the element in the query's own column aliases. The definition's code draws by it, and plugins only read.

| Slot | Holds | Marks |
|---|---|---|
| `x` | The dimension whose groups are set side by side: an axis's categories or dates (down the side, on horizontal bars), a pie's slices. | |
| `series` | The dimension that splits each group, by colour. | `series?`: the chart also draws without it. It names no column when the query has none for it yet. |
| `rows` | The dimensions a table lists. | `rows+`: it draws any number, so every dimension no other slot names is in it, and it needs no names itself. |

Measures have no slot: a result's columns say which are measures (`isMeasure`). There was a `y` slot, but nothing read it, and it made authors repeat every measure's name. It can come back when a plugin has to know which measures a chart draws.

A slot takes any kind of field. One that the chart can draw only some kinds in lists them, `x(date): month`: `category` (text and true/false), `date` and `number`. The chart's code should order and format its values by the column's `semantic_type`. Nothing can check that it does.

**Reading them.** `kernel.slots(query)` gives each slot with the columns it holds in the current result, and none for an empty one. It reads the page as it is now, so a plugin calls it when it needs it.

**The chart's own code reads them too**, with `query.slots`:

```js
const { x, series } = trend.slots;   // series is undefined while it is empty; `rows` is a list
rows.map((row) => row[x.name]);      // x.label for the axis title
```

So a column's part in the chart is said once, in the markup, and the code never repeats its name. One function can draw any query whose chart declares slots, and it follows a reader who swaps or adds a column. A column has three parts to tell apart: its `name` is the key to read rows by, its `label` is what to show, and its field (`modelId`, `fieldName`) says what it holds. A plugin that swaps a column keeps its name ([breakdown.md](breakdown.md#how-it-maps-onto-anfra)), so a chart that reads `row.month` draws too.

The cost is that the drawing now depends on the markup. Read on a result when no element declares usable slots, `query.slots` is empty and says so once in the console. That includes an element the code hasn't put on the page yet.

Two other shapes came first. Slots on `createQuery` also gave the chart its columns, but put how a chart draws into what declares its data, and gave every chart of a query the same slots. `query.column('month')` found a column a plugin had renamed, which only a renaming plugin made necessary.

A plugin that changes a query for a reader hands `query.update` a `readerChange`: the definition's AQL, what changed in words, and the columns it added, each with the slot it fills. `query.slots` and `kernel.slots` then put each added column in its slot. They go by the result on screen, which stays there until the rerun lands. Inspect shows what the reader changed, and the definition's AQL as the declared one. New AQL without a `readerChange` is the definition's own, and ends all of this.

**One query, one answer.** Every element marked for a query shares its result, so a column added for one reaches them all. The slots count only when every element marked for the query declares the same ones, in any order. `kernel.slots` is otherwise `undefined`, as for an app that declares none, and a plugin does without.

**Mistakes** are never thrown. They are reported on the element's node in the structure, and once in the console when the query's result lands: markup that can't be read, an unknown slot or kind, a column the result lacks, a measure where a dimension goes, a dimension in no slot beside a `series?` that names none, elements that disagree. A mistake costs only what it is in: a slot that can't be read is left out, a wrong mark or kind is ignored, and the chart's other slots still count.

**The vocabulary stays small.** A slot is a data role, never a drawing setting such as a colour, a position or a scale. Past that line it becomes the viz settings document that Data Apps do without. A new slot is an SDK change, and waits for a plugin that needs it.

`breakdown` is the first to use them ([breakdown.md](breakdown.md#adding-and-removing-slots)). The host doesn't see them: the snapshot has only the problems.

## The frame side

A frame half goes into an opaque-origin frame, so it is script source, in two parts:

- The setup is inlined into the frame's document and runs before the definition, in install order. It adds the plugin's API and answers the host's calls. Running first is what puts `Anfra.lineage` in place before the definition's first script.
- The body is optional and is fetched on first use with the kernel's call `anfra.body`, so frames that never use the plugin never carry it. The renderer is a body.

A setup gets the kernel (`FrameKernel`): the SDK and its apps, the error classes, the overlay and the page's structure, its calls and events, its place in the plugin layer, and its body. It hears of each app the definition creates through `onApp`, and of each change through the app's own `subscribe`. Plugins can't define hooks of their own in the frame, since the definition loads after them and can patch anything in that realm.

Frame halves don't depend on each other; what they share comes from the kernel. That keeps install order safe and the frame free of a dependency graph.

A frame half adds API only under its own name: `Anfra.<plugin>`, `query.<plugin>`, `control.<plugin>`. Two plugins can't collide, and someone reading a definition can tell which plugin a call needs.

A plugin that isn't installed adds nothing. Its members are missing, where a stub would reject, because the kernel knows no plugin by name and couldn't stub one written after it. A definition checks with `Anfra.plugins.has(name)`, or checks the member itself.

Plugins draw only in the plugin layer, which sits above the definition's page, with each plugin in its own shadow root. They never touch the definition's markup, since the author owns the page. The shadow roots keep styles from crossing in either direction, and a rendering leaves the whole layer out, which is how a picture never shows inspect's overlay. UI that doesn't need the page's layout, such as a chat panel, belongs in the host's own page.

### Types

One registry, `AnfraPlugins`, maps each plugin's name to what it adds (`anfra`, `query`, `control`). `Sdk`, `Query` and `Control` take their plugin members from it, each optional, as at runtime. A plugin outside the SDK adds its entry by module augmentation ([usage](../usage/sdk-plugins.md#5-types)).

Checking the member narrows it: `if (Anfra.render)` and `query.export?.()` type-check. `Anfra.plugins.has` completes plugin names but narrows nothing, since a check on one object can't make another object's member present.

Two things could come later. A host could declare the plugins it always installs, so their members become required. And someone has to decide where TypeScript gets compiled, since a definition is plain scripts; that touches "nothing to build" ([data-apps.md](data-apps.md#why-one-html-file)) and needs its own decision.

## Packaging

anfra's plugins are `@holistics/anfra-sdk/plugins`, released with the kernel. A host carries the frame halves it was built with, as it carries the kernel, so the frame and the host always match.

A plugin outside the SDK is the same object, `{ name, version, requires, host, frame }`, made with `definePlugin` and built with `buildFrameHalf` (`@holistics/anfra-sdk/build`), which refuses a frame half that bundles the API client or the host's code. It is tested with `@holistics/anfra-sdk/testing`. All of it is in the [usage guide](../usage/sdk-plugins.md).

## Where it lives

| What | Where (`web/sdk/src/`) |
|---|---|
| Host runtime: install, pipeline, middleware, mounting | `host/runtime.ts`, `host/plugin.ts` |
| The bridge, both sides | `common/bridge.ts`, `common/endpoint.ts` |
| The frame's kernel: bootstrap, the kernel plugins get, the layer | `app/bootstrap.ts`, `app/kernel.ts`, `app/layer.ts`, `app/extensions.ts` |
| Types registry | `app/pluginTypes.ts` |
| anfra's plugins | `plugins/<name>/index.ts` (host half), `frame.ts` (setup), `body.ts`; `inspect`'s tabs in `plugins/inspect/tabs/`, what they derive in `plugins/inspect/model/` |
| Contributions, the panel, the theme | `host/contributions.ts`, `host/panel.ts`, `common/theme.ts`, `common/shortcut.ts`; the frame's side in `app/inspection.ts` and `app/bootstrap.ts` |
| How a frame half is built: the SDK's own, and anyone's | `tsup.config.ts`, `build/index.ts` |
| Testing helpers | `testing/` |
| Annotations: the checks and the merge, the badge, its drawing | `app/annotations.ts`, `app/annotationBadges.ts`, `app/ui/body.ts` |
| Slots: reading and checking them | `app/slots.ts` |
| Worked examples | `web/sdk/examples/notes/`; `web/sdk/examples/annotations/` sets every kind of annotation |

## What was decided against

- Services (cordis, Koishi, Fastify's decorators), where plugins hand each other objects. Every use of another plugin would bypass middleware, and a platform's quota would miss the queries an agent runs.
- Plugin-defined hooks (Tapable, Rollup). Middleware covers the host, and in the frame a hook enforces nothing. Fan-out, such as many plugins adding tools to an agent, will get an extension point the agent plugin owns, decided with that plugin.
- Hot reload. Plugins are installed when a page loads.
- Scoping a plugin's middleware to its own calls. A plugin's host half could make any call itself, so a scope would look like a boundary without being one. A host that trusts a plugin less shouldn't install it.
- Plugins adding to the definition's markup, such as a "view data" button on every block. The page is the author's; if that's wanted, an attribute the author writes can opt a block in.
- The host drawing UI about the page's content (a menu on a chart's point, a "view data" modal), as Power BI, Tableau and Looker do for their sandboxed visuals. Each of them is one host; anfra's plugins must work in hosts nobody here writes, with no work from them. Drawing in the frame needs no positioning across its edge and keeps the app's state where it is. The cost: such UI stays inside the frame's box.
- The SDK shipping host chrome (a panel drawer, an action bar, a palette). Each is simple for a host to build from `host.commands`, `host.tabs` and `mounted.panel`, and every host would want its own look.
- Definitions declaring the plugins they need, refused at mount when one is missing. It can be added if hosts want it.
- The runtime drawing annotations over a chart at positions from a geometry function the definition registers (ECharts' `convertToPixel` and the like). Renderings leave the plugin layer out, so a picture would lose them; an overlay covers the chart's own tooltip; dimming the other points can only be faked over a canvas; and it would give agents writing apps a second way to draw annotations. The model leaves room for it if a need shows up.

What these choices cost: anything that can't cross a call, such as a live object or a hook into each render, can't be shared between plugins.
