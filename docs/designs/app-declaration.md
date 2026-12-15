# A Data App's declaration

> Status: built. `engine.AppDeclarationReader`, the `internal/appdeclaration` package that runs a definition with the SDK's declaration bundle, which the host provides, and `internal/sdkscript`, the wasm sandbox it runs in.

A Data App's **declaration** is what it declares when its definition runs: its title and settings, its queries, controls and mappings. It is exactly what `App.toJSON()` returns in a running page, as plain data, with no state and no results. A platform needs it to decide things about an app before anyone opens it. Its first use is permissions: which datasets an app queries, and with what AQL. Nothing in anfra serves it: it is a call a platform makes in Go, not a command, so the CLI, `anfra serve` and the MCP server have none. `anfra serve` reads it for itself when restricted to the Data Apps' datasets (`--restrict-to=using-data-app-datasets`, [security.md](security.md#the-server-has-no-authentication)).

Listing apps doesn't need the declaration. `Catalog` keeps reading a definition's path and `<title>` only, and a caller asks for the declaration when it needs one.

## Why it runs the definition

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
| `document`, `window` | A real DOM | `window` is the global, with its events. `document` has its events, its `readyState`, and `fonts`, which are ready at once. Any other lookup is a value whose every property, call and `new` is another such value, and which reads as `''` or `0`: an element that is never `null`. An unknown global (a missing `echarts`) is one too. |
| `Intl`, `AbortController`, `matchMedia`, `console`, `queueMicrotask` | The browser's | Minimal stand-ins. `console` prints nothing. |
| Timers | Run | Recorded, never fired |
| External `<script src>` | Fetched | Never fetched |

Real descriptors matter because the SDK checks names when a definition declares. `createQuery` resolves its dataset, and a field-backed filter its field. An unknown one throws, as it would in a browser, and a `mapControl` type check behaves as it does live. Go never builds a descriptor itself: it passes `show`'s datasets to the SDK entry, which keeps those shown in full and builds each with the SDK's own `toDescriptor`, as appserve's `loadDatasets` does, so the two can't drift apart.

Not fetching external scripts loses nothing the declaration needs. Definitions declare before they touch a CDN library, and the build-data-app skill teaches them to (basecoat loads with `defer`; `echarts` is guarded with `typeof`). A missing library reads as a stand-in, so code that calls it mostly runs through. What still throws, such as `JSON.parse` of an element's text, which reads as `''`, throws after the declaration is complete, and is reported as a problem.

The reader is `{ id: 0, name: '', email: '', role: '', timezone: 'UTC' }`, with no permissions.

## The run

1. Find the definition's scripts with an HTML tokenizer, as a browser does. Inline classic scripts run first, in document order, then module scripts. A script with `src` is skipped, and so are a data block (`type="application/json"`), a `nomodule` script and a script in a `<template>`.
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

A host that lets a reader run an app's queries without running any query they like needs to know whether a call is one the page's own controls could have made. `DeclaredApp.Check` answers that. A host reads one of `apps` into `engine.DeclaredApp`, and passes each query the page sends: its name, as its stamp says, the dataset, the AQL and the Query Input. The name only finds the declared query to compare against, and what the call runs is what's checked. A stamp's variant isn't taken, since it's the page's word and a page can leave it out. Check returns how the call departs from what the declaration makes the page send, each named for the part of the call and what the call does to it:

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

## Warning the author

A query or control the page creates late works for its author, who may query datasets, and fails for a reader who may not. So `anfra serve` warns the author:

1. When a Data App opens, `anfra serve`'s page asks its server for the declaration (`/appserve/declarations/<path>`), which the server reads with the same reader a platform uses. The Data App doesn't wait for it.
2. The page passes it to the Data App's frame (`mount`'s `declaration`).
3. Once the Data App has loaded, and after each later change to its apps, the SDK (in the frame) compares each app's `toJSON()` with the declaration. It warns in the console of what the declaration doesn't have, once per name:

> Users who don't have permission to query datasets can't use `kpis`, because the page doesn't create it as it loads.

It also warns of a query whose dataset or AQL changed, and of a declaration with problems, which a platform trusts nothing of. The warnings are console lines, so they reach the Inspect panel and `anfra logs` as any other.

The frame compares with the server's reading, and doesn't guess from when things are created, because the two runs differ: in a browser, timers fire, results arrive before or after `load`, and the user is someone.

## Where it lives

```txt
engine/                       AppDeclarationReader, the public entry, and the aliases of its types.
internal/appdeclaration/      The run: Reader, the page, the protocol. It embeds no bundle. App and Check: a call checked against an app.
internal/sdkscript/           The wasm sandbox an SDK script runs in: Compile, Start, an Instance.
internal/sdkscript/sdkscripttest/  Loads the SDK's scripts from web/sdk/dist, for tests.
web/sdk/src/declaration/      The bundle's source: the protocol, the descriptors (toDescriptor), createSdk, the no-op backend, the stubs, the read.
web/sdk/dist/declaration.js   The bundle, built with the SDK and shipped in its package as @holistics/anfra-sdk/declaration.js. Not committed.
internal/appserve/            anfra serve's copy of the bundle: dist/sdk/declaration.js, put there by appserve's build (DeclarationBundle). Not served.
web/sdk/src/app/declarationCheck.ts  The frame's warnings of what isn't declared.
cmd/anfra/appdatasets.go      anfra serve's uses: the datasets the Data Apps use, for --restrict-to=using-data-app-datasets, and a Data App's declaration, for its page.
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

**The protocol.** The bundle and the Go side agree on a contract: what `setup` takes (the `show` op's datasets), what `thrown` and `fire` are given, and the JSON `read` returns. Its version is the bundle's `protocol` (`web/sdk/src/declaration/index.ts`), and the Go constant of the same name in `internal/appdeclaration`. `NewReader` refuses a bundle of another protocol, or one that defines no `__anfraDeclaration`, naming both protocols, so a host that upgrades one side alone fails when it builds the reader rather than reading wrong. Bump both whenever the contract changes.

The `anfra` binary doesn't grow: nothing in it builds a reader, so the Go toolchain leaves the reader, wazero and QuickJS-NG out. A platform's binary that builds one grows by about 5.8 MB (wazero, and QuickJS-NG's 1.5 MB of wasm), and ships them, so their licences are its to credit. The 55 KB bundle is the host's.

## Limits

- **The stack.** QuickJS-NG's wasm build has no stack check (it is compiled out under WASI), and it links a small stack below its static data. Recursion deeper than about 150 calls runs off the stack. Most often the wasm traps, which is a `limit`. Sometimes it first overwrites QuickJS's own data, and the run then fails in a way that is also reported as a `limit`. It stays inside the instance's memory, which nothing else shares. A QuickJS build of our own, linked with `--stack-first` and a larger stack, would fix it, at the cost of a wasi-sdk toolchain in the build.
- **A declaration is what the definition chooses to declare here.** Code can tell the run from a browser, so a declaration is no proof of what the app does in a browser. A permission check on it decides for an honest definition. What the reader may query is still enforced where queries run.
- **Stand-ins are truthy.** An element's `value` reads as `''`, but is an object, so `if (!value)` takes the other branch than in a browser.

## Open

- **Caching.** A declaration depends only on the definition's bytes, the repo's datasets and the bundle. A platform can cache it per revision.
