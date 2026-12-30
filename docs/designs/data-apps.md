# Data Apps

A **Data App** is an interactive analysis over a repo's datasets: something a reader opens and an author (often an agent) develops. Its **definition** is one HTML file under the repo's `apps/`, which declares its queries (in AQL, today), with controls and cross-filters, and renders their results with its own HTML, CSS and JavaScript. anfra supplies data and state; the author owns the page, and what anfra draws (an inspect overlay, a plugin's modal) stays in a layer above it. Every feature a Data App reaches beyond its page, running a query included, is a plugin its host installs ([sdk-plugins.md](sdk-plugins.md)).

This doc is the design: how a definition becomes a running page, where each concern lives, and the boundaries that keep author code from reaching more than it should. The trust model behind those boundaries is [security.md](security.md); what belongs in core at all is [philosophy.md](philosophy.md).

## Why one HTML file

- **Any UI an author or agent can write.** No component set, no framework to learn: HTML, CSS and JavaScript, with any charting library from a CDN.
- **Nothing to build or deploy.** A file in the repo is a Data App; `anfra serve` shows it, and versioning, review and sharing are the repo's.
- **The SDK is provisioned, not imported.** A definition never mentions the SDK: its host puts the `Anfra` global in place before the definition's first script runs. So a definition carries no version of the SDK, and the same file runs on any platform.

A definition can come from many authors, people and agents, and an agent busy building an analysis may not think of security. So anfra guards every definition for its author: it runs in a sandbox, and reaches data only through the SDK, which offers everything a Data App needs. The safe way is the only way, and also the easy one. Everything below follows from that.

## The pieces

| Piece | Where | What it is |
|---|---|---|
| Data App definition | the repo's `apps/**/*.html` | The author's part: one HTML file that declares its queries, controls and cross-filters through the `Anfra` global, and renders the results with its own HTML, CSS and JavaScript. It runs in the frame. |
| `@holistics/anfra-sdk/common` | `web/sdk/src/common` | The contract the others share: types (`Backend`, its requests and results, `DatasetDescriptor`, `User`), the error classes, the bridge's messages. No DOM, no network: all of it can end up in a frame. |
| `@holistics/anfra-sdk/app` | `web/sdk/src/app` | What runs in the frame: the **app runtime** (`loadApp`, `createApp`, queries, controls, cross-filters, results, state), given a `Backend` and implementing none, and the **frame bootstrap** (the kernel), which provisions it from the host, runs the plugins' frame setups and installs `Anfra`. |
| `@holistics/anfra-sdk/host` | `web/sdk/src/host` | What hosts a Data App, in the page around it: the **host runtime**, which holds the page's plugins and middleware, provisions each frame's document, mounts it sandboxed, and answers its calls over the bridge ([sdk-plugins.md](sdk-plugins.md)). |
| `@holistics/anfra-sdk/plugins` | `web/sdk/src/plugins` | anfra's own plugins: `core` (queries and suggestions), `export`, `lineage`, `render`, `inspect`, `view-underlying-data`. |
| `@holistics/anfra-sdk/api` | `web/sdk/src/api` | The core API for the code around a Data App (the page hosting it, scripts, tests): a client generated from `api/openapi.yaml`, `coreApiBackend` (a `Backend` as core ops), `loadDatasets` (what a Data App is provisioned with). |
| appserve backend | `internal/appserve` | `anfra serve`'s Data App routes: the pages, the Data App tree, the files under `apps/`, the reader, live reload. Reaches no data. |
| appserve frontend | `web/appserve` | The page `anfra serve` shows: the tree of Data Apps, the running one in its frame, the repo's problems, the server's health, the inspect panel. Built on `@holistics/anfra-sdk/host` and `@holistics/anfra-sdk/api`. |
| page for chat apps | `web/sdk/src/mcpapp` | The page a chat app shows, with a Data App running in its frame. Built on `@holistics/anfra-sdk/host` and `@holistics/anfra-sdk/api` too ([mcp-apps.md](mcp-apps.md)). |

The SDK is one package with four entrypoints because they are four sides of one contract, released together; its root exports nothing. Its own guide is [`web/sdk/README.md`](../../web/sdk/README.md); the workspace is [`web/README.md`](../../web/README.md).

## The runtime

```mermaid
flowchart LR
  subgraph page["App page, at the API's origin"]
    fe["appserve frontend<br/>tree · problems · health · inspect"]
    host["@holistics/anfra-sdk/host"]
    api["@holistics/anfra-sdk/api<br/>coreApiBackend · loadDatasets"]
    subgraph frame["iframe sandbox=allow-scripts, srcdoc: opaque origin (sandboxed)"]
      app["@holistics/anfra-sdk/app<br/>bootstrap + app runtime: Anfra"]
      def["Data App definition"]
    end
  end
  subgraph serve["anfra serve"]
    appserve["appserve backend<br/>/, /apps/…, /appserve/…"]
    core["core API<br/>/api/core.*"]
  end
  sidecars["anfra-node · canal-query"]
  repo[("repo: apps/, *.aml")]

  def -->|"calls"| app
  app <-->|"bridge: postMessage"| host
  fe --> host
  host --> api
  fe --> api
  api -->|"core.show, core.query, core.lineage, core.validate, core.status"| core
  fe -->|"tree, context, files, events"| appserve
  core --> sidecars
  appserve --> repo
  sidecars --> repo
```

Opening a Data App:

1. The frontend reads `/appserve/context` (the repo's name, the reader, whether live reload is on, the origins its Data Apps may load from: `.anfra/config.yml` `apps.allow_origins`) and `/appserve/apps` (the tree, labelled by each definition's `<title>`).
2. It loads the datasets [the Data App lists](#the-datasets-an-app-uses), with `core.show` of the repo on the Data App's behalf (`loadDatasets`), and the definition from `/appserve/files/<path>`.
3. The page's host runtime (`createHost`, `host/runtime.ts`, with `core` and the plugins the repo's settings leave on, `apps.plugins`) mounts the frame and serves the bridge *before* the document loads, so no call is missed. The document (`host/provision.ts`) is the definition with its content policy as the first thing the parser meets (after the doctype and an opening `<html>` and `<head>`; [security](security.md#data-apps-run-sandboxed)), then two things at the top of its `<head>`: the provision data (datasets, the reader, the installed plugins, the host's origin) as JSON, and the frame script: the kernel, then each plugin's frame setup. A definition is one self-contained file: the document has no base URL, and no host serves anything beside it, so its scripts and styles are inline or from a CDN by `https://` URL, and its images inline. `anfra validate` and `anfra publish` warn about a reference to a file beside it, and about a CDN script or stylesheet without an integrity hash (`repoformat.CheckApp`).
4. In the frame, the bootstrap reads the provision data, builds a `Backend` that makes `core`'s calls over the bridge, runs the plugins' setups, installs `Anfra`, and the definition runs.
5. Each query, each filter's suggestions, and each export crosses the bridge as a plugin's call; the plugin's host half answers with `coreApiBackend`, which calls the core API.

**A chat has its own page, beside the frontend.** The page for chat apps (`web/sdk/src/mcpapp`) wraps the same host, so steps 3 to 5 run the same code, and the definition is the same file. Two things differ:

- **What the page starts from.** The chat app gives it the Data App's path, the reader and the allowed origins, as the result of the tool that opened it. The page then reads the definition with `core.apps.get`, and the datasets with `loadDatasets`.
- **How its requests reach the core API.** It gives `coreClient` a `fetch` that calls the MCP tool of the same name through the chat app, instead of sending HTTP. `loadDatasets` and `coreApiBackend` use that client unchanged.

[Data Apps in chat](mcp-apps.md#how-the-page-wraps-the-sdk) has the design.

The next three sections follow these steps: what a Data App starts with (2 and 3), where it runs and how it reaches out (3 to 5), and what each query carries (5). appserve, which carries out steps 1 to 3 on `anfra serve`, comes after them.

## What a Data App starts with

Steps 2 and 3: before the definition's first script runs, the frame is given everything it needs to describe and query the repo, so a definition never fetches its own setup.

- **Datasets: one `core.show` of the repo.** It answers every dataset in full: models, fields, metrics, as AQL can query them (`internal/command/show`, from anfra-node's `aml.show`). `toDescriptor` maps each to the SDK's `DatasetDescriptor`, named by its fqn. A dataset that can't be shown in full comes in outline with a diagnostic saying why; `loadDatasets` leaves it out rather than failing the rest, and reports the diagnostics, so a Data App that doesn't use it still runs. Diagnostics also report the repo's files that don't compile and a data source the repo doesn't configure.
- **The reader** (`User`): the platform's to say. On `anfra serve` it is the local user, with every permission and the machine's time zone (`internal/appserve/reader.go`): `$TZ`, else `/etc/localtime` on Unix, or on Windows the IANA name the ICU Windows ships gives (Windows 10 1903 and later), else `Etc/UTC`. The permissions are rendering hints only; every query is authorised again by whoever answers it.
- **The plugins the host installed**, by name and version: what it can do beyond queries. A definition reads them as `Anfra.plugins`, and finds each one's API under its name (`query.export`, `Anfra.render`, `Anfra.lineage`) only where it is installed ([sdk-plugins.md](sdk-plugins.md)).
- **The base URL and the host's origin**, from step 3.

`core.show`'s shape is an object's interface, not its implementation: what a caller needs to write a query or read its result (names, labels, types, roles, AQL definitions), never SQL, tables or data sources. It is read from the compiler today. Moving it onto the semantic catalog, so one part of the system reads the repo's objects, changes where the answer comes from, not what it means.

## The datasets an app uses

A definition lists the datasets it uses, by fqn, separated by spaces:

```html
<meta name="anfra-datasets" content="sales bigquery_cost">
```

The app can use only those, whoever opens it. The list narrows what an app can use and gives nobody access: a platform also checks that the reader may use the dataset. It does three things:

- It says what access the app needs, so whoever shares the app knows which datasets to share with it.
- It keeps the app from using a dataset by mistake.
- It limits what malicious code in the page can reach, such as a tampered library.

**The list is the only place that gives an app a dataset**, whether its page [writes its declaration out as data](app-declaration.md#written-as-data) or creates it in code. A dataset that an app declaration names and the list lacks is refused like any other, and `anfra validate` says to add it. The same goes for one in a [template params block](app-declaration.md#the-template-params-block), the optional list of names that an app's code uses.

**anfra reads the list from the definition's text**, without running it (`repoformat.AppDatasets`), so `anfra serve` and a platform read the same list, and a script can't add to it. `anfra validate` warns about an app with no list, which can't query anything, and about each name on it that isn't a dataset of the repo. An app that queries nothing has an empty list, so that it isn't warned about.

**An app installed from a template says where it came from**, in a `<script type="application/anfra-template">` in its `<head>`. It holds JSON: the install's ID, the template, its version and commit, the app's file there, the hash of the app as installed, and how the template's names were mapped onto the repo's (`shared/templates`).

- **It's in the app, not in a file for the whole repo.** Whoever can't read the app can't read its mapping. The app is found by its block once it's renamed, moved or edited, so nothing has to follow it.
- **A template installed from a folder is `local:` and the folder's name,** as `local:revenue-overview`, with no version or commit. The block never says where the folder is, since whoever opens the app would see it.
- **It decides no access.** It's a claim by whoever can edit the app.
- **Whoever opens the app gets it,** with the rest of the HTML. When it's written, its mapping has only names and values that the app uses. A later edit can take one out of the app and leave it in the block, so `anfra validate` warns about that. The check looks for the text, so it misses one that the app has for another reason.
- `anfra validate` also warns about a block that can't be read, a second one, and two apps with the same install and file, as a copy has. It says nothing of an app that was moved or edited.

**The server holds each call to it.** The page's host names the Data App in `call_origin.data_app` on every call it makes for the frame: `show`, `query`, `query.export` and `lineage`. App code can't change the name, since it reaches the server only through the host. The ops themselves hold the call to the list (`Def.CheckCallOrigin`, which an op with a `call_origin` can't be defined without), so every platform does. A platform only says how to read a Data App (`Invocation.LoadDataApp`), and one that doesn't gets its Data Apps' calls refused. For a local repo, as in `anfra serve`, the op reads the Data App's file at each call, so an edit applies at once:

| Call | With a dataset the Data App doesn't list |
|---|---|
| `query`, `query.export` | Refused with `dataset_not_listed_in_app`. SQL is refused too, since it names no dataset |
| `lineage` | Refused, for a target that is neither a listed dataset nor a model in one |
| `show` of one dataset | Refused |
| `show` of the repo | Answers only the listed datasets, so `Anfra.datasets` has only those |

A call that names no Data App, such as the CLI's or an agent's over MCP, isn't held to any list.

**An app that the page declares is held to its declaration too:** `query` and `query.export` run only the queries it declares, as its controls can change them ([app-declaration.md](app-declaration.md#checking-a-call)). Both are guardrails, until a platform builds access control on them ([who is responsible for what](app-declaration.md#who-is-responsible-for-what)).

**A listed dataset the reader has no access to doesn't stop the app.** A platform shows it by name only, marked `permissions.read: none`. The SDK then creates the app's queries and filters on it without checking their fields, so the script goes on, and each of those queries fails on its own. A dataset the app doesn't list still throws as the page loads, with where to list it.

## Where it runs, and how it reaches out: the frame and the bridge

Steps 3 to 5: the definition runs sandboxed, and the bridge is its one way out.

The frame is `sandbox="allow-scripts"` with its document as `srcdoc`, so it has an **opaque origin**. Its own requests to the API are cross-origin, which `anfra serve` refuses, and carry no credentials on a platform that has them. Storage, forms, popups and navigation are unavailable to it. A definition reaches data only through the bridge.

The bridge (`common/bridge.ts`, `common/endpoint.ts`; each side runs one endpoint) is a small postMessage protocol, the same both ways, carrying the plugins' calls and events ([sdk-plugins.md](sdk-plugins.md)):

- `anfra:call` with a plugin's call name (`core.submitQuery`) and an id, answered by `anfra:result`, ok or with an error by its SDK class name; `anfra:cancel` aborts one. Either side calls: the frame `core.submitQuery`, the host `render.draw` and `core.execute`.
- `anfra:event`, a plugin's notice nobody answers: the host's `inspect.watch` and `inspect.highlight`, the frame's `inspect.snapshot` and `inspect.picked`.
- `anfra:ready`, from the frame each time its document loads.
- **The frame reaches only the calls a plugin lets it make** (`core.submitQuery`, `core.fieldSuggestions`, `export.query`, `lineage.trace`, `render.save`); every other call is the host's, refused before any middleware or handler runs. Nothing else of the API is reachable from a frame, whatever the host's credentials.
- Messages are accepted only from that frame's window (an opaque origin can't be checked by name), and the frame posts only to the host's origin, from the provision data.

The host never sees the frame's DOM. What it knows of the page is the **structure**: the semantic parts a definition marks on its own elements (`data-anfra-container`, `data-anfra-block`, `data-anfra-query`, `data-anfra-control`, with an optional `data-anfra-label`), read by the app runtime into a tree of nodes and posted in the inspect snapshot beside the apps. A container holds anything; a block holds no container or block; a query or control node is an element drawn by that entity, under whatever marked element encloses it. Problems in the markup (an unknown name, a duplicate id, a block inside a block) are reported on the node, never thrown: the markup is optional, partial, and for inspection only. It is read only while a host inspects, on each snapshot and on a debounced mutation observer limited to elements coming and going and the five attributes, so a frame nobody inspects does no work. Highlighting, locating and picking all run in the frame, which draws one overlay (a tinted box and a label) over the marked element, in the plugin layer; the host needs no geometry. Snapshots, the host's highlight and locate, and pick mode are the `inspect` plugin's; the structure, the overlay and `locate()` are the app runtime's. A definition can locate its own entities too (`query.locate()`), for a button of its own. The attributes are static, so a tool that never runs the definition can read the same structure from the file; an author copies a node's handle, `[River](data-anfra-block="river")`, to hand to an agent, which finds the element by that attribute.

**A page's apps are told apart by name.** An app's name is empty unless its author sets one, with `createApp({ name: 'builder' })` or `"name"` in an app declaration, and no two apps on a page share one. So a page with one app needs none, and a page with several names all but one. Markup names an app by its name, as `builder/trend`, and a bare `trend` is the app's without a name. So do stamps, `call_origin` and the panel. The order the page creates its apps in would change when a script moves.

**The names of apps, queries, filters and date drills follow one rule:** a letter, then letters (a to z), digits, `_` and `-`, at most 100 characters (`common/names.ts`, and `repoformat` for the server's reader). They are ids, which code and markup refer to, not labels. Markup separates names by spaces and an app from a name by `/`. The rule is stricter than that needs because it can be loosened later without breaking an app, but not tightened.

**Markup that names an app by its position (`1/trend`) is the old form.** The frame looks for it once, when the page has loaded, and reports it as an `app.markup` error. `anfra serve` shows that, or an uncaught `declaration_invalid` error, in a banner over the app.

**`@holistics/anfra-sdk/app` imports only `common`.** The frame script carries no API client, so a definition can't find one to misuse. `app/bundle.test.ts` builds the frame script as released and checks it. The frame script is built into `host` (a virtual module, `anfra-sdk:frame-script`, answered by an esbuild plugin in `web/sdk/tsup.config.ts`), and each plugin's frame setup into `plugins` the same way, so a host always carries the app runtime and the plugins it was built with.

## What each query carries: the query and the reader's state

Step 5, in detail: what crosses the bridge and reaches `core.query` for each query.

A query's AQL is the author's: it is set when the query is declared, or by `query.update` ([below](#declared-edited-removed-an-entitys-lifecycle)), never by the reader. What the reader changes (filter values, a cross-filter selection, a sort, a date grain, the page) travels beside it, in the query's `input`, and `core.query` applies it before compiling (`internal/command/query/input.go`; `app/execution/submitQuery.ts` builds it). The SDK's `Backend` request carries the same `input`, in the core API's shape ([a query's input](query-input.md)):

| The reader's state | Becomes |
|---|---|
| A control mapped to a query (`mapControl`) | an entry in `input.filters`, on the mapped field |
| A cross-filter selection | entries in `input.filters`: a filter per field, or one `or` filter of the rows picked when filters per field would admit combinations the reader didn't pick |
| `query.setSort` | `input.sorts` |
| A date drill | `input.dateDrills`, on the field the drilled dimensions are built on |
| Paging, the app's time zone | `input.pagination`, `input.timezone` |
| The run being continued (a next page, an export) | `input.seeds`: the next page and an export send the input the query's run came back with, so they continue that run |

So reader input is never spliced into AQL text, and the executed AQL comes back with the result, which is what the inspect panel shows. anfra-node applies the Query Input to the query's `explore { }`, which is why a Data App's queries are explores: controls, cross-filters, sorts and date drills have nothing to apply to in another shape. The Query Input and result columns keep amql's own field names (camelCase), which the SDK speaks too, rather than being converted in core and back in the SDK. All of a query's `input` is camelCase for the same reason ([a query's input](query-input.md#its-case)). A column's types are the core's own, not amql's, so they are in the API's case: `semantic_type`, `arrow_type`, `db_type` ([result-values.md](result-values.md#the-shape)). A column mixes the two cases, and each key's case says whose it is.

`coreApiBackend` passes the core API's errors through as the SDK's `DataAppError`, in the API's own shape (`api/errors.ts`): code, scope, message, details and the request's id. See [errors/data-apps.md](errors/data-apps.md) for the shape, the generic codes every backend uses, what crosses the bridge and what is logged where.

**Exports** (`query.export()`) carry the same query and Query Input, built by the same code, from the state the result on screen was last run with: a control the reader changed but has not applied is not in it. No page: an export is every row ([exports.md](exports.md)). The `export` plugin's host half calls the Backend's `exportQuery` (`core.query.export`), saves the file from the host's page by following its link with `<a download>`, since the frame has no `allow-downloads`, and answers the frame with the link and its row count. An export changes nothing on its query: a failed one is the author's to show, from `query.export()`'s rejection. A host without the plugin can't export: `query.export` isn't there.

**Field suggestions** (a filter control's values) are one `core.query` too: a distinct-values explore on the field, sorted and capped, narrowed for a text field by what the reader typed, as a Query Input filter, never spliced. The field must be one of the provisioned dataset's, since it is placed into AQL. It's a formal op used as intended, so a platform authorises it as a query.

## Declared, edited, removed: an entity's lifecycle

Most definitions declare their queries, controls and edges once, as data that `Anfra.loadApp()` loads ([app-declaration.md](app-declaration.md#written-as-data)), and nothing changes them. An app made with `Anfra.createApp()` can also change them while it runs, as a chart or dashboard builder does when a reader adds, edits or deletes a widget. This section says why the lifecycle works as it does. The API is in the author reference ([changing the app while it runs](../../skills/plugins/anfra/skills/anfra-build-data-app/references/api.md#changing-the-app-while-it-runs)).

**A name is an entity's identity.** An edge's id, the selection's source, the frame's stamp on a query's calls, and inspect's request log and open sections all name a query or control by its name. The stamp also carries the query's id, so a query removed and created again by its name starts with no requests in inspect. So a name never changes, and there is no rename: a new name is `remove()`, then `create…`. Renaming would have to rewrite every one of those, for nothing a stable name doesn't give. A builder names its entities with stable ids (`widget-7f3a`) and keeps the titles a reader sees in its own markup.

**An edit keeps the entity.** `query.update`, `filter.update` and `dateDrill.update` change the declaration in place. The object, its name, its edges and what plugins added to it stay, so a builder whose reader changes a widget's AQL doesn't have to map its filters and cross-filters again. An edit runs nothing. The declaration is part of the query's signature, so the edited query is dirty, and it reruns at the next `app.execute()`. Several edits then go out as one run. Until that run, the last result stays, so the page doesn't go blank. The edit resets only what it makes wrong:

- An edited query goes back to its first page.
- A run or a page in flight was asked for the old declaration, so it is aborted and its late answer dropped. The result kept on screen has no more pages until the rerun, so `fetchMore` does nothing: a second page of the new AQL must not be appended to the old first page.
- The input its last run came back with (`input.seeds`) belonged to the old declaration, so it is dropped: until the next run, a page or an export builds its input from what the app has applied.
- A new AQL or dataset gives the query new columns. So its sort is cleared, unless the edit passes one, and so is a selection made in its rows (the reader's and the applied one). A new page size or cache duration alone keeps both. A page size is also a reader's to pick, so `query.setPageSize` changes it alone, in either kind of app.
- A filter given a new field, dataset or type goes back to its new default, and drops the suggested options it loaded and any `loadSuggestedOptions` in flight, because the old values filtered something else. A new label, suggested options or default keeps the reader's condition, and `reset()` then goes to the new default.
- No mapping changes. Each mapping names its own field, which decides what the control's condition applies to.

**A removal takes the entity's edges with it.** `remove()` on a query or a control also removes every mapping and cross-filter to or from it, so nothing is left pointing at it. The queries that lose an edge are dirty, and rerun without its condition at the next `app.execute()`. A run, a page or an option list in flight is aborted, and a late answer is dropped. A selection made in a removed query is cleared, and its name is free again. Any method of the removed object throws a `ValidationError`, so a builder's stale reference fails where it is used instead of quietly doing nothing. A menu, modal or popover about a removed query closes ([plugin UI](sdk-plugins.md#plugin-ui)).

**Edges never change.** A mapping has a control, a query and a field, and a cross-filter has two queries. Changing any of them makes a different edge, so an edge is removed with its own `remove()` and mapped again, never edited. Since an edit keeps the entities, an edge survives edits of either end.

**Nothing changes when a call throws.** `update` checks the new declaration as `create…` does, and throws before it applies any of it. A query moved to another dataset must not leave a cross-filter spanning two datasets, so that update throws, naming the edges to remove first. What only the server can check, such as an AQL that names a field its dataset lacks, fails at the next run as the query's error ([errors/data-apps.md](errors/data-apps.md#the-errors-shape)).

## Renderings: a picture of what the reader sees

A **rendering** is a PNG or PDF of the whole app, or of one block or container of its structure, as the reader sees it: what is drawn, not the query's rows (that's an [export](exports.md)). It is made in the frame, in the reader's browser, because only there is the page in the state the reader sees it (control values, the selection, sorts, pages loaded, the author's own scripts). A browser on a server could draw vector PDFs and render with no reader present, but would have to rebuild that state, and anfra would have to ship one.

- **The author** calls `Anfra.render({ block | container?, format: 'png' | 'pdf', filename?, pixelRatio? })`; with no node, the whole app. It draws at once, so the author awaits `app.execute()` first for fresh results.
- **The host** calls `render.draw` on the mounted app (appserve: a download action on each container and block in the Structure tab, and one for the whole page in the toolbar). The frame half answers it: it first waits for running queries to settle (up to 10 s), then draws.

**Drawing.** DOM to canvas: the element is cloned with its computed styles into an SVG `foreignObject`, which the browser draws onto a canvas (html-to-image). The renderer (`src/render`) is the `render` plugin's frame body, sent to the frame on its first rendering, so frames that never render don't carry it. Inside the frame it works around the sandbox: a stylesheet on another origin (a font service) can't be read in place, so its `@font-face` rules are fetched and their files embedded; an image whose server answers no CORS headers can't be drawn at all, so it is left blank, its box kept so nothing moves, and its URL is reported in the result's `omitted`. Never drawn: the plugin layer (the overlay, any plugin's UI), and any element marked `data-anfra-render="skip"` (the author's own download button). The whole app is the body at the document's full scroll size, on the page's background.

**Formats.** PNG, at `pixelRatio` device pixels per CSS pixel: the screen's, at least 2, lowered when the canvas would pass a browser's limit (16384 px a side). A PDF is one page the size of the rendering holding the picture as a JPEG (`src/render/pdf.ts`), so it is the PNG in a document; a vector PDF can replace it behind the same `format`.

**Saving.** The frame can't download, so it posts the file's `Blob` to the host (`render.save`), which saves it with an object URL and `<a download>`, named `<app title> - <node label or id>`, or the app's title. Nothing reaches anfra's server. `render.save` gives a frame back only what a rendering needs, since its script can post it directly, with any blob and name: the host saves a PNG or a PDF, told by its first bytes, as that type, under a name cleaned of control and path characters and ending in that extension (`report.pdf.exe` is saved as `report.pdf.exe.pdf`), one at a time and at most 5 in 10 s per frame. Anything else is refused with a `ValidationError`.

**Errors** are `ValidationError`s naming the node: no element marked with that id, a picture over the canvas limit, a canvas the browser won't read (the author's own, drawn from another origin without CORS). A missing image is not an error: the picture is saved, and `omitted` says what is blank, which appserve shows. **Off unless the host installs the `render` plugin** (appserve does, unless the repo's `apps.plugins.render.enabled` is `false`). Without it, nothing answers `render.save`, and `Anfra.render` isn't there. An author shows a render button only when `Anfra.plugins.has('render')` and `Anfra.user.permissions.canExportData` are both true.

A host should weigh it more than exports, for security. The frame is sandboxed without `allow-downloads` because the app's code is trusted less than the host's page, and rendering gives part of that back: the host saves a file the frame made, from the host's own origin, and the frame's script can ask for it directly, without `Anfra.render()`. The checks under **Saving** narrow that to a PNG or a PDF, but what such a file holds, and when it is saved, is still the app's to choose. An export carries none of this: the frame asks only for a query, and the file, its name and its link are the server's. So a host decides whether it trusts the apps it serves with downloads, rather than getting them by upgrading the SDK.

## appserve: what `anfra serve` adds

appserve is how `anfra serve` presents Data Apps, in two halves: a backend (`internal/appserve`) that serves the page and what it reads (the tree, the context, the files; steps 1 and 2), and a frontend (`web/appserve`), the page itself, which lists the Data Apps and runs the one a reader opens (steps 1 to 3).

appserve is also the layer to replace. A team building its own platform, or bringing Data Apps into its own app, keeps the SDK and the core API, and swaps appserve for its own pages: its own navigation, its own place to keep Data Apps, its own idea of who the reader is, around `@holistics/anfra-sdk/host` and `@holistics/anfra-sdk/api`. anfra-cloud does this: its web app serves Data Apps beside sign-in, organisations and user management, in one richer layer ([what is core's and what is a platform's](#what-is-cores-and-what-is-a-platforms)).

`anfra serve` serves the Data Apps by default (`--no-apps` turns them off), beside the core API on the same listener and origin, so the page needs no CORS (`cmd/anfra/serve.go`). appserve's routes are not ops: they are not in the spec or in discovery, since they are `anfra serve`'s alone. The page captures its Data Apps' console lines (`captureConsole`) and posts each runtime error, console line and mount to `/appserve/log`, unless `ANFRA_NO_APP_LOGS` is set.

| Route | Serves |
|---|---|
| `/`, `/apps/<path>` | The frontend's page, the same for every path: the frontend reads the path. `/apps/sales/overview` names `apps/sales/overview.html`. Refuses to be framed (`frame-ancestors 'none'`). |
| `/appserve/assets/…` | The frontend's built files. |
| `/appserve/apps` | The tree of Data App definitions, with their titles. |
| `/appserve/context` | The repo's name, the reader, whether live reload is on. |
| `/appserve/files/<path>` | Any file under `apps/`, as written: confined to `apps/` (through symlinks too), no dot-files, and on Windows no `\` or `:` (a separator that would get past the dot-file rule, and a file's hidden stream). Served with `Content-Security-Policy: sandbox allow-scripts` and `nosniff`, so opening a definition's URL directly never runs it at the API's origin. |
| `/appserve/events` | Live reload's event stream (SSE), when it is on. |
| `POST /appserve/log` | A Data App's runtime error, console line or mount, written to the repo's `anfra.log` as `"service":"app"`, so an agent reads them without a browser. Same origin and JSON only, capped, rate-limited per Data App; off with `ANFRA_NO_APP_LOGS`. See [errors/data-apps.md](errors/data-apps.md#where-they-go-per-host). |

The frontend is built into `internal/appserve/dist` and embedded in the binary; a binary built without it serves a page saying how to build it ([release.md](release.md)). Under `make dev`, `ANFRA_APPSERVE_DEV_URL` makes the pages redirect to Vite's dev server instead, which serves the frontend from source and proxies `/api` and `/appserve` back.

The frontend shows the repo's problems from two sources: `core.validate` (files that don't compile, the validators' errors) and the datasets' diagnostics (a data source not configured, a dataset not shown in full). It polls `core.status` for the server's health, and catches up when the server comes back.

### Live reload

The backend watches `apps/` and the semantic layer (its `.aml` files; skipping dot-directories and `node_modules`), debounces changes, and publishes events: Data Apps changed, with their paths; or the semantic layer changed. The frontend reloads the open Data App when its file changes; on a semantic layer change it reloads the problems, then remounts the frame with its datasets. Nothing is rebuilt on the server: `core.show` and `core.query` read the compile cache, which follows the files.

The watcher runs only while an event stream is open: the first starts it, the last to close stops it, and closing the server ends them all (`internal/appserve/watch.go`). A server only agents and the CLI use watches nothing. `--no-watch` turns it off entirely, for hosting Data Apps for others, where nothing is edited.

## What is core's and what is a platform's

Core (the engine and its ops) decides nothing about Data Apps, pages or readers. It gained only what is right for every client: `core.query`'s Query Input, `core.show`, `core.apps.list` and `core.apps.get` over the Data Apps that the host supplies, and where a call comes from. Everything that maps between the SDK and the core API is `@holistics/anfra-sdk/api`'s; provisioning and answering the frame is `@holistics/anfra-sdk/host`'s; where Data Apps live and who reads them is the server's (appserve, on `anfra serve`).

That keeps the browser half portable. Another platform, anfra-cloud included, serves Data Apps with its own page around `@holistics/anfra-sdk/host` and `@holistics/anfra-sdk/api`, pointed at its own core API (for example `coreApiBackend('/api/o/{org}', { dataApp })`), and its own server in appserve's place: where the definitions come from, who the reader is, and whether that reader may run each query, see each dataset's schema, or get suggestions. Those are the platform's decisions, made before a core op runs ([engine.md](engine.md)).

**Where a call started.** `core.query`, `core.query.export` and `core.show` take an optional `call_origin`, where the call started. Its one kind so far is `data_app`: the Data App's id (its path in the repo, such as `apps/sales.html`), and for a query or a suggestion, which of its apps (by its name, left out for the app without one) and the query's or the filter control's name. `coreApiBackend` sends `call_origin.data_app` from each call's stamp, and from the filter a suggestion is for. Its host has to say which Data App it serves (`dataApp: { id }`), or that it serves none (`null`), and every call goes through one function that adds the origin (`api/fromApp.ts`) and takes only ops that have one, so none can leave it out. The ops hold the call to [the datasets that Data App lists](#the-datasets-an-app-uses) and to what it declares. It changes nothing else about the run, and isn't part of its cache key. Which app, query or control the call is for is the page's word. anfra logs it on the request's record (`http.request`'s `data_app`, and `data_app_call`, such as `query/byDept`, or `builder/filter/region` for the app `builder`). An [exploratory query](app-declaration.md#exploratory-queries), opened from the Data App but not one of its own, has `parent_call_origin` instead, with the same parts (`core.query` and `core.query.export` only). Its record also has `data_app_exploratory`. A platform adds what is its own, such as the revision the page was opened at, beside it, never inside it.

Anything a Data App needs that core doesn't formally offer starts in the platform, not in core: a stopgap there is visibly a stopgap, while one in core becomes an implicit contract. A core op is added when no existing op expresses the need completely, with the right permission, as a typed answer. The bar is high because an op, once added, is part of the core API's contract, which every platform serves and a breaking change must declare ([the contract](commands-and-api.md#the-contract-apiopenapiyaml)).
