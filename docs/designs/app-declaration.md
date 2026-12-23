# A Data App's declaration

> Status: built. `engine.ReadDeclaredApp`, which reads an app that writes its declaration out, in `shared/repoformat` and `internal/appdeclaration`. `engine.AppDeclarationReader`, which runs one that code creates: the `internal/appdeclaration` package that runs a definition with the SDK's declaration bundle, which the host provides, and `internal/sdkscript`, the wasm sandbox it runs in.

A Data App's **declaration** is what it declares when its definition runs: its title and settings, its queries, controls and mappings. It is exactly what `App.toJSON()` returns in a running page, as plain data, with no state and no results. A platform needs it to decide things about an app before anyone opens it. Nothing in anfra serves it: it is a call a platform makes in Go, not a command, so the CLI, `anfra serve` and the MCP server have none. An app writes its declaration in one of two ways, its **mode**, and that decides how it's read:

- **Declarative.** The page has its declaration as data, in one `<script type="application/anfra-app">`, the **app declaration**, and `Anfra.loadApp()` loads it. anfra reads it from the text and runs nothing ([Written as data](#written-as-data)). `anfra validate` checks it.
- **Imperative.** The page's code creates it, with `Anfra.createApp()` and the calls on what it returns. anfra has to [run the definition](#why-it-runs-an-imperative-definition).

 The datasets an app may use don't come from it: the app's HTML lists them ([data-apps.md](data-apps.md#the-datasets-an-app-uses)).

Listing apps doesn't need the declaration. `Catalog` keeps reading a definition's path and `<title>` only, and a caller asks for the declaration when it needs one.

## Written as data

```html
<script type="application/anfra-app">
{
  "title": "Sales",
  "queries": {
    "trend": {
      "dataset": "ecommerce",
      "aql": `
        explore {
          dimensions { period: orders.ordered_at | month() }
          measures { revenue: revenue }
        }
      `
    }
  },
  "filters": {
    "status": { "dataset": "ecommerce", "field": "orders.status", "appliesTo": { "trend": "orders.status" } }
  },
  "dateDrills": { "grain": { "default": "month", "appliesTo": { "trend": "orders.ordered_at" } } },
  "crossFilters": {}
}
</script>
<script>
  const app = Anfra.loadApp();
</script>
```

**It is JSON plus one rule: text between backticks is a string, kept exactly as written.** AQL stays readable over several lines, and each query is whole and in one place. There are no escapes and no `${}`: `${` between backticks is an error, and so is a key in backticks. Nothing else is added to JSON.

- **What a query, filter and date drill take** is what `createQuery`, `createFilter` and `createDateDrill` take, less the deprecated `options`. A filter that names a field names its dataset too, since the text alone doesn't say which datasets there are.
- **`appliesTo`** is a control's mappings: for each query, a field, or `{ "field", "aggregation" }` for a filter. Mappings are written because a server allows a filter on a query only when a mapping makes it. One made in code would work for the author and be refused for a reader who may only run the app.
- **`crossFilters`** is a source, then a target, then `true`, which means every dimension the source shows. A list of columns is an error, and set aside for limiting a cross-filter to some of them, so nobody relies on a limit that isn't enforced.
- **`pageSize` is the size a page starts at,** not a restriction. The reader's page changes it with `query.setPageSize(n)`, and no check counts paging as a departure. An author caps the rows with `limit` in the AQL.

### One app is in one mode

`loadApp()` returns a `DeclaredApp`: an `App` whose type has no `create…`, `map…`, `update` or `remove`, and which throws `declaration_invalid` when one is called. What a reader does (`setCondition`, `setGrain`, `setSort`, `setPageSize`, `select`, `fetchMore`) works as in any app.

This is a current limit, and no security rests on it: a server grants only what the app declaration says, whatever the page's code adds. It's there because an author can query everything, and so never sees the query made in code that fails for a reader who can't. Allowing code to add queries later breaks no app, while forbidding it later would. So the refusal is one guard (`App.assertChangeable`) and the returned type, and the format says nothing of the mode.

A page that needs both creates two apps: `loadApp()` for the shared dashboard, and `createApp()` for the builder beside it. A control can't reach across them.

A chart with variants declares a query for each, and `app.execute()` runs them all, the hidden ones included.

### How it's read

There are two readers, one in Go and one in the SDK (`web/sdk/src/app/loadApp.ts`). Each turns the backtick strings into JSON strings with the same small scan, passes the rest to its platform's JSON parser, and then checks what JSON doesn't: keys, types and names. The Go one is in two parts. `repoformat.ReadAppDeclaration` finds the script with an HTML tokenizer and reads it, with the line of each value. It also builds the document as a browser would, and refuses the script when the two disagree on it, or when it is in an `<svg>` or a `<math>`. It tells at most 20 mistakes at once. `appdeclaration.ReadText` turns that into the `App` that `toJSON()` would give. Both readers refuse:

- a second app declaration. One in a comment or a `<template>` doesn't count;
- an unknown key, or a known one in another case;
- `null`, a broken Unicode escape, and a number too large to hold, which `JSON.parse` takes;
- a name that isn't declared, and a cross-filter between queries on two datasets;
- a name longer than 100 characters.

A key repeated in one object is refused by the Go reader only: `JSON.parse` keeps the last and says nothing, so `anfra validate` is what reports it. The text of a query is the same on both sides to the byte, since `Check` compares it: the Go reader turns CRLF into LF, as a browser does.

`internal/appdeclaration/testdata/text.json` has a case for each rule, and the tests of both readers run it. If they ever disagree, the server's reading decides, and the page's query is refused.

`engine.ReadDeclaredApp(definition)` needs no datasets, repo or anfra-node, and has three answers:

| Answer | What a host does with it |
|---|---|
| No app and no issues: there is no app declaration | The app is imperative, or queries nothing |
| Issues, each with its line, and no app | Fails closed, as if there were none. It never gets part of one |
| The app, as `engine.DeclaredApp` | Checks each call ([Checking a call](#checking-a-call)) |

A page may have an app from `createApp()` beside the one it loads, which this answer doesn't have. Nothing more is needed for it: `Check` compares what a call runs, so that app's calls depart.

**The app declaration never adds a dataset.** The app may use those on its `anfra-datasets` list and no other, in both modes ([data-apps.md](data-apps.md#the-datasets-an-app-uses)), so a declarative app names its datasets twice. The list is what a publish checks. Text that is broken or unknown to today's reader can become a good declaration after an upgrade, with no publish in between, and it must not bring a dataset with it.

### What validate checks

`anfra validate`, and `anfra publish` before it publishes, report what's wrong with an app declaration as `data_app` warnings, each with its line in the file: what the reader refuses, a dataset the list or the repo lacks, a field its dataset lacks, AQL that fails the check `anfra query validate` makes, and a script that calls `Anfra.loadApp()` above it, or with none on the page. They are warnings, as all of an app's are, since a copy may hold only part of the repo. What needs the repo is checked only when it compiles. The app's own JavaScript isn't checked, such as a chart that reads a column its query lacks.

## Why it runs an imperative definition

A definition declares in JavaScript: `Anfra.createApp(...)`, then `app.createQuery('revenue', { dataset: DS, aql: ... })`. The arguments are often constants, template literals with `${}` or the results of helper functions. A static parse, like the template mapper's literal extraction, misses all of these. So anfra runs the definition, against the real SDK, and reads `toJSON()` from the apps it creates.

Definitions are written by users, and a platform runs this on their behalf, so the run must be a real sandbox. These options are not:

- **happy-dom, jsdom and Node's `vm`.** None of them is a security boundary by its own docs, and happy-dom has had sandbox escapes (CVE-2024-51757, CVE-2025-61927).
- **Headless Chromium.** It is a sandbox, but a browser process (hundreds of MB, 100 ms to a second to start a page) is too heavy for a check a platform makes per app.
- **anfra-node.** Inside Node the only sandboxes are `vm`, which isn't one, and `isolated-vm`, a native addon in maintenance mode that its own docs say to run in a separate process. A platform runs anfra-node as a shared service, and untrusted code doesn't belong in it.

Of the JavaScript engines a Go program can embed, these don't fit either:

- **goja** (pure Go) runs scripts on the Go heap and has no memory limit, so a definition that allocates in a loop can exhaust the host process. It also lacks ES modules and some newer language features.
- **v8go** and other V8 bindings need cgo. A platform may build a static binary with `CGO_ENABLED=0`, as anfra-cloud does, and cgo would also break anfra's pure-Go cross builds.

So anfra runs the definition in **QuickJS-NG compiled to WebAssembly, inside the Go binary, through wazero**. QuickJS-NG covers modern JavaScript (ES2023, Proxy, modules) and caps its own allocations. Compiled to WebAssembly, it runs in memory of its own, and reaches only the host functions it is given. wazero is the WebAssembly runtime written in pure Go, so no cgo, unlike wasmtime-go and wasmer-go; it caps the instance's whole memory and stops a run when its context is done. The script reaches only what anfra gives it, so it has no network or filesystem by construction. Memory and run time are capped, and so is the stack, though not cleanly (see [Limits](#limits)). The SDK code it runs is the SDK package's own declaration bundle, which the host passes in, so a declaration is read by the SDK version the host's Data Apps run. The engine embeds no SDK. `anfra serve` is a host too: appserve's build puts the bundle beside the Data App pages it embeds, from the same SDK build, and a release doesn't compile without it.

## What the run sees

| | In a reader's page | In the declaration run |
|---|---|---|
| `Anfra` | The SDK the host provisions, over the bridge | The same model, from `createSdk` and `installSandbox`, with no host, bridge, kernel or plugins |
| Backend | The host runs `core.submitQuery`, and the other calls | A backend that runs nothing: `submitQuery` never settles, `fieldSuggestions` answers `[]` |
| Datasets | The repo's descriptors, built from `show` by the SDK's `toDescriptor` | The same: `show`'s answer, built by the same `toDescriptor` inside the run |
| Reader | The person viewing | A fixed neutral reader: no name, no permissions, no plugins |
| `document`, `window` | A real DOM | `window` is the global, with its events. `document` has its events, its `readyState`, `fonts`, which are ready at once, and the app declarations above the running script, which `querySelectorAll('script')` finds. Any other lookup is a value whose every property, call and `new` is another such value, and which reads as `''` or `0`: an element that is never `null`. An unknown global (a missing `echarts`) is one too. |
| `Intl`, `AbortController`, `matchMedia`, `console`, `queueMicrotask` | The browser's | Minimal stand-ins. `console` prints nothing. |
| Timers | Run | Recorded, never fired |
| External `<script src>` | Fetched | Never fetched |

Real descriptors matter because the SDK checks names when a definition declares. `createQuery` resolves its dataset, and a field-backed filter its field. An unknown one throws, as it would in a browser, and a `mapControl` type check behaves as it does live. Go never builds a descriptor itself: it passes `show`'s datasets to the SDK entry, which keeps those shown in full and builds each with the SDK's own `toDescriptor`, as appserve's `loadDatasets` does, so the two can't drift apart.

Not fetching external scripts loses nothing the declaration needs. Definitions declare before they touch a CDN library, and the build-data-app skill teaches them to (basecoat loads with `defer`; `echarts` is guarded with `typeof`). A missing library reads as a stand-in, so code that calls it mostly runs through. What still throws, such as `JSON.parse` of an element's text, which reads as `''`, throws after the declaration is complete, and is reported as a problem.

The reader is `{ id: 0, name: '', email: '', role: '', timezone: 'UTC' }`, with no permissions.

## The run

1. Find the definition's scripts with an HTML tokenizer, as a browser does. Inline classic scripts run first, in document order, then module scripts. A script with `src` is skipped, and so are a data block (`type="application/json"`; an app declaration is put in the document in its turn, for the scripts after it to load), a `nomodule` script and a script in a `<template>`.
2. Run each one, padded to its line so an error's stack names the line in the definition. A script that throws stops only itself, as in a browser, and becomes a `script_error` with that line. So does a module's rejection, and an event listener or a `queueMicrotask` callback that throws. An unhandled promise rejection is not reported.
3. Drain microtasks after each script. Fire `DOMContentLoaded` on the document and the window, then `load` on the window, once each, draining microtasks after each.
4. Read `toJSON()` from every app the SDK created, in creation order. It is read after every step too, so a run stopped by a limit answers what was declared before the script or event it stopped in, and loses what that one declared. `no_app` is reported only when nothing else went wrong, since a limit or a throw may have taken the app with it.

Timers, query results and clicks never happen. An app that adds or changes queries while a reader uses it declares only what it has at the start; a data explorer, for example, declares none.

The definition's scripts and load events run under one time budget (2s), which QuickJS's compile and the SDK's setup before them don't count against, and under one memory cap (128 MiB for QuickJS's allocations, 256 MiB for the instance). Hitting either is a `limit` problem, and the answer keeps what was declared before it. A run costs about 10ms plus the definition's own scripts: each instance loads the SDK entry as QuickJS bytecode, compiled once per process, rather than parsing it again. The first run in a process also compiles QuickJS and the SDK entry, which takes about 500ms, so a platform that doesn't keep the process alive pays it every time.

## The answer

```ts
interface AppDeclaration {      // engine.AppDeclaration
  apps: AppJson[];          // App.toJSON(), one per app, in creation order
  problems: AppDeclarationProblem[];
}

interface AppDeclarationProblem {
  kind: 'script_error' | 'limit' | 'no_app';
  message: string;
  line?: number;            // 1-based, in the definition
}
```

A problem means the declaration may be partial. A caller deciding a permission on it should fail closed: `Complete()` reports there are none.

An Invocation the engine refuses (no `DataPerms`, a local repo not allowed) and an unavailable anfra-node are errors, not problems.

`AppJson` is what `toJSON()` writes, including the app's `query.default` when it sets one.

## Checking a call

A host that lets a reader run an app's queries without running any query they like needs to know whether a call is one the page's own controls could have made. `DeclaredApp.Check` answers that. A host has the `engine.DeclaredApp` from `ReadDeclaredApp`, or reads one of a run's `apps` into it, and passes each query the page sends: its name, as its stamp says, the dataset, the AQL and the Query Input. The name only finds the declared query to compare against, and what the call runs is what's checked. A stamp's variant isn't taken, since it's the page's word and a page can leave it out. Check returns how the call departs from what the declaration makes the page send, each named for the part of the call and what the call does to it:

| Departure | When |
|---|---|
| `query_not_declared` | The app declares no query of that name. The check stops there |
| `dataset_differs`, `aql_differs` | The dataset or AQL isn't the declared query's, compared exactly |
| `aql_condition_added` | The input adds an AQL condition (`conditions`). No control makes one. A condition on a field, written as a filter, is checked as a filter |
| `filter_not_mapped` | A filter that neither a filter control nor picked rows make. A control makes one on a field it's mapped to in the query, with its aggregation or without one, and takes any operator, values and modifier. Picked rows make the ones [below](#filters-from-picked-rows). Each filter in an `or` filter is checked on its own, as a picked row's |
| `date_drill_not_mapped` | A date drill whose field matches no mapping from a date drill control into the query. Any grain |
| `timezone_differs`, `week_start_day_differs` | One other than the app's (`query.default.input`'s, else its own), or one where the app sets none |
| `seeds_given` | Any seed. A page sends seeds only to continue a result, with what the server answered |

Sorts and pages are never departures: a page sorts by any result column and turns any page.

**The check reports, and the host decides.** The engine knows nothing of who may call, so it doesn't refuse. A host may let some departures through, such as a time zone an app lets the reader pick, or seeds from a recent result.

**It's kept in step with what the SDK sends.** The SDK's test `web/sdk/src/app/execution/conformance.test.ts` records the calls a page with one control of each kind makes, with its declaration, in `internal/appdeclaration/testdata/conformance.json`, and fails when what it sends changes until the file is written again (`UPDATE_CONFORMANCE=1`). The Go test requires every recorded call to conform. Another Go test lists each part of the Query Input, a filter, a date drill and the seeds, and fails when anfra adds one, so the check decides about it before a host lets it through.

### What a call that conforms can still ask

A host that lets a reader run an app's queries without querying the dataset gives them more than the page shows:

- **On a mapped field, any operator and value, and any date grain,** the ones the page doesn't offer included. A filter's `suggestedOptions` limit nothing.
- **Through a cross-filter, any value of the source's dimension,** one the source never showed included, such as a row its `limit` cut off.
- **From a filter's suggestions, every value of its field.** A filter on employees' names lists all of them.
- **A call in SQL isn't the check's to refuse.** A `QueryCall` has no `lang`, so the host refuses SQL itself.
- **AQL can call a database function by name,** which on some warehouses can read past the dataset. A declared query's AQL is fixed, so a reader can't add one, but its author can write one.

### Filters from picked rows

When a query cross-filters another, rows a reader picks in the first filter the second. The app's declaration says which queries are joined so, but not which fields a pick filters on: that depends on the columns of the source query. So a host compiles each source query (`CrossFilterSources`), keeps the columns that can cross-filter (`CrossFilterColumnsOf`), and passes them to Check. Compiling runs nothing in the warehouse. A filter on a column's field is then allowed by what the column shows:

| The source's column shows | Filters allowed |
|---|---|
| The field itself | `is` with any values, and `is_null` |
| The field truncated to a date grain (`transform`) | `is_null`, and one range of whole buckets of that grain, written `start until end` as the SDK writes it |
| Either, with a date drill mapped to the field in the source | Also a range between any two minutes, since the drill can show any grain |
| A measure, an expression of the query's own, or a function of the field the check doesn't know | None |

A source the host has no columns for, such as one that doesn't compile, makes no filter. A week starts on the call's `weekStartDay`, else the app's. When neither sets one, the repo's applies, which the check doesn't know, so it takes whole weeks from any day.

**A filter's suggestions** are checked the same way (`CheckSuggestion`). The page sends them as a
query on the filter's dataset, whose AQL is the field's distinct values (`SuggestionAQL`), with at
most one `contains` filter on that field: what the reader typed. Anything else departs, as a query's
input does. The SDK's conformance test records these calls too, so a change to what the SDK sends
fails the Go test until the check takes it.

**Cutting a dataset down** (`PartialDataset`) is the other use of a declaration a host has. For a reader
who may run an app's queries without querying a dataset, a host shows that dataset as the apps name
it: the fields and metrics their filters and control mappings name, with their labels and types, and
none of how anything is defined. It's marked in the dataset's `permissions` (`read: partial`,
`can_query: false`), so the page's plugins offer nothing the reader can't run. When the filters
name none of its fields, it comes with no models, and the SDK's `loadDatasets` keeps it by its mark:
a dataset without models and without the mark is one shown only in outline, which it leaves out.

## Where it lives

```txt
engine/                       ReadDeclaredApp and AppDeclarationReader, the public entries, and the aliases of their types.
shared/repoformat/            ReadAppDeclaration: an app declaration's text, read and checked, with the line of each value.
internal/appdeclaration/      The run: Reader, the page, the protocol. It embeds no bundle. ReadText: the App a definition writes out. App and Check: a call checked against an app.
internal/sdkscript/           The wasm sandbox an SDK script runs in: Compile, Start, an Instance.
internal/sdkscript/sdkscripttest/  Loads the SDK's scripts from web/sdk/dist, for tests.
web/sdk/src/app/loadApp.ts    The page's reader of an app declaration, behind Anfra.loadApp().
web/sdk/src/declaration/      The bundle's source: the protocol, the descriptors (toDescriptor), createSdk, the no-op backend, the stubs, the read.
web/sdk/dist/declaration.js   The bundle, built with the SDK and shipped in its package as @holistics/anfra-sdk/declaration.js. Not committed.
```

A platform calls the engine:

```go
// NewAppDeclarationReader compiles QuickJS and bundle, the SDK's declaration bundle, once.
func NewAppDeclarationReader(bundle []byte) (*AppDeclarationReader, error)

// Read runs a Data App definition and returns what its apps declare, against datasets: the
// datasets of its repo, as show answers them.
func (r *AppDeclarationReader) Read(ctx context.Context, definition []byte, datasets []ShowDataset) (AppDeclaration, error)
```

It takes bytes because a managed repo has no files in the engine: the platform reads the blob at a revision. It takes the datasets rather than an `Invocation`, so a run needs nothing but its inputs. The platform runs `show` on the revision through `Dispatch`, as for any op, and passes its answer's datasets (`ShowResult`'s `Object.Repo.Datasets`) to every definition of that revision, so it reads them once for all its apps. A run can then take place where there is no repo or sidecar, such as a node that runs nothing else. `AppDeclarationReader` itself is outside `Dispatch` on purpose, because it is not an op and nothing serves it.

## How it is built

**QuickJS.** The wasm is QuickJS-NG's own WASI reactor build (`qjs-wasi-reactor.wasm` from its releases), which `github.com/aperturerobotics/go-quickjs-wasi-reactor` ships as a byte slice and nothing else. `internal/sdkscript` calls its C API through wazero directly: `JS_NewRuntime`, `JS_SetMemoryLimit`, `JS_NewContext`, `JS_Eval`, `JS_ExecutePendingJob`. The context has the language's built-ins and nothing of quickjs-libc, so no `std` or `os`, and no module loader, so every `import` fails. The instance gets a clock and nothing else from WASI: no preopened directory, arguments or environment.

`fastschema/qjs`, the first option, was rejected after a spike. It mounts the working directory into the sandbox and exposes `std` and `os`, and it applied neither its memory limit nor a time limit. goja wasn't needed.

**The bundle.** `web/sdk/scripts/declaration.mjs` builds `web/sdk/src/declaration` as one classic script, `dist/declaration.js`, as part of the SDK's build, and the package exports it as `@holistics/anfra-sdk/declaration.js`. It is not committed, and anfra embeds none: the host passes it to `NewAppDeclarationReader`, which compiles it to QuickJS bytecode once. A host takes the bundle from the SDK version its Data Apps run, so the declaration is read by the same SDK as the page, for example by embedding it at build time from its `node_modules`. The bundle carries its SDK's real version, so `Anfra.version` is right during a run. The Go tests load `web/sdk/dist/declaration.js`, and fail with a hint to build the SDK when it is missing: `make test` and CI's Go job build it first.

**The protocol.** The bundle and the Go side agree on a contract: what `setup` takes (the `show` op's datasets), what `declare` is given (an app declaration's text), what `thrown` and `fire` are given, and the JSON `read` returns. Its version is the bundle's `protocol` (`web/sdk/src/declaration/index.ts`), and the Go constant of the same name in `internal/appdeclaration`. `NewReader` refuses a bundle of another protocol, or one that defines no `__anfraDeclaration`, naming both protocols, so a host that upgrades one side alone fails when it builds the reader rather than reading wrong. Bump both whenever the contract changes.

The `anfra` binary doesn't grow: nothing in it builds a reader, so the Go toolchain leaves the reader, wazero and QuickJS-NG out. A platform's binary that builds one grows by about 5.8 MB (wazero, and QuickJS-NG's 1.5 MB of wasm), and ships them, so their licences are its to credit. The 55 KB bundle is the host's.

## Limits

- **The stack.** QuickJS-NG's wasm build has no stack check (it is compiled out under WASI), and it links a small stack below its static data. Recursion deeper than about 150 calls runs off the stack. Most often the wasm traps, which is a `limit`. Sometimes it first overwrites QuickJS's own data, and the run then fails in a way that is also reported as a `limit`. It stays inside the instance's memory, which nothing else shares. A QuickJS build of our own, linked with `--stack-first` and a larger stack, would fix it, at the cost of a wasi-sdk toolchain in the build.
- **A declaration is what the definition chooses to declare here.** Code can tell the run from a browser, so a declaration is no proof of what the app does in a browser. A permission check on it decides for an honest definition. What the reader may query is still enforced where queries run.
- **Stand-ins are truthy.** An element's `value` reads as `''`, but is an object, so `if (!value)` takes the other branch than in a browser.

## Open

- **Caching.** A declaration depends only on the definition's bytes, the repo's datasets and the bundle. A platform can cache it per revision.
