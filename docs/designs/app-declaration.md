# A Data App's declaration

> Status: proposed, not built. The `app.declaration` command, the `shared/declaration` package that runs a definition in a wasm sandbox, and the SDK entry it runs.

A Data App's **declaration** is what it declares when its definition runs: its title and settings, its queries, controls and mappings. It is exactly what `App.toJSON()` returns in a running page, as plain data, with no state and no results. A platform needs it to decide things about an app before anyone opens it. Its first use is permissions: which datasets an app queries, and with what AQL.

Listing apps doesn't need the declaration. `Catalog` keeps reading a definition's path and `<title>` only, and a caller asks for the declaration when it needs one.

## Why it runs the definition

A definition declares in JavaScript: `Anfra.createApp(...)`, then `app.createQuery('revenue', { dataset: DS, aql: ... })`. The arguments are often constants, template literals with `${}` or the results of helper functions. A static parse, like the template mapper's literal extraction, misses all of these. So anfra runs the definition, against the real SDK, and reads `toJSON()` from the apps it creates.

Definitions are written by users, and a platform runs this on their behalf, so the run must be a real sandbox. These options are not:

- **happy-dom, jsdom and Node's `vm`.** None of them is a security boundary by its own docs, and happy-dom has had sandbox escapes (CVE-2024-51757, CVE-2025-61927).
- **Headless Chromium.** It is a sandbox, but too heavy to start for one CLI call, or for a platform's permission check.
- **anfra-node.** It could host the run, but the SDK ships from this repo. Every SDK change would then need an anfra-node release, and then an embed bump, before the declaration matched it.

anfra runs the definition in **QuickJS-ng compiled to WebAssembly, inside the Go binary, through wazero** (pure Go, no cgo). The script reaches only the host functions anfra gives it, so it has no network or filesystem by construction. Memory, run time and stack are capped. The SDK code it runs is built from `web/sdk` in the same build, so a declaration always matches the SDK of the anfra that read it.

## What the run sees

| | In a reader's page | In the declaration run |
|---|---|---|
| `Anfra` | The SDK the host provisions, over the bridge | The same model, from `createSdk` and `installSandbox`, with no host, bridge, kernel or plugins |
| Backend | The host runs `core.submitQuery`, and the other calls | A backend that runs nothing: `submitQuery` never settles, `fieldSuggestions` answers `[]` |
| Datasets | The repo's descriptors | The same: the repo's real descriptors, from `show` |
| Reader | The person viewing | A fixed neutral reader: no name, no permissions, no plugins |
| `document`, `window` | A real DOM | Stubs whose lookups never return `null`: recursive Proxies, which unknown globals (a missing `echarts`) get too |
| `Intl`, `AbortController`, `matchMedia`, `console`, `queueMicrotask` | The browser's | Minimal stand-ins |
| Timers | Run | Recorded, never fired |
| External `<script src>` | Fetched | Never fetched |

Real descriptors matter because the SDK checks names when a definition declares. `createQuery` resolves its dataset, and a field-backed filter its field. An unknown one throws, as it would in a browser, and a `mapControl` type check behaves as it does live.

Not fetching external scripts loses nothing the declaration needs. Definitions declare before they touch a CDN library, and the build-data-app skill teaches them to (basecoat loads with `defer`; `echarts` is guarded with `typeof`). A library that is missing throws only after the declaration is complete, and that throw is reported as a problem.

## The run

1. Find the definition's scripts with an HTML parser, as a browser does. Inline classic scripts run first, in document order, then module scripts. A script with `src` is skipped.
2. Run each one. A script that throws stops only itself, as in a browser, and becomes a `script_error` with its line in the definition.
3. Drain microtasks. Fire `DOMContentLoaded` on the document and `load` on the window, once each. Drain microtasks again.
4. Read `toJSON()` from every app the SDK created, in creation order.

Timers, query results and clicks never happen. An app that adds or changes queries while a reader uses it declares only what it has at the start; a data explorer, for example, declares none.

The whole run is under one time budget (about 2 s) and one memory cap. Hitting either is a `limit` problem, and the answer keeps what was declared before it.

## The answer

```ts
interface DeclarationResult {
  apps: AppJson[];          // App.toJSON(), one per app, in creation order
  problems: Problem[];
}

interface Problem {
  kind: 'script_error' | 'limit' | 'no_app';
  message: string;
  line?: number;            // 1-based, in the definition
}
```

A problem means the declaration may be partial. A caller deciding a permission on it should fail closed. The command's verdict is false when there are problems, so the CLI exits non-zero, and it still prints what it got.

A missing file, a path outside `apps/` and an unavailable anfra-node are command errors, not problems.

`AppJson` drops what `toJSON()` drops: the app's `query.default` (cache and input defaults) isn't in it.

## Where it lives

```txt
shared/declaration/                The run: Read, the wasm runtime, the embedded SDK entry. No repo I/O.
internal/command/appdeclaration/   The app.declaration command: path → bytes, descriptors from show → Read.
web/sdk/src/declaration/           The SDK entry the run evaluates: createSdk, the no-op backend, the stubs, the read.
```

`shared/declaration` sits outside `internal/` so that a platform embedding anfra can call it directly on a revision's file, without the file on disk:

```go
// Read runs a definition and returns what its apps declare.
func Read(ctx context.Context, definition []byte, datasets map[string]DatasetDescriptor) (Result, error)
```

The command is `app.declaration`: `anfra app declaration <path>`, with the path relative to `apps/` and including its `.html` (`sales/dashboard.html`). It is confined the way appserve confines a path it serves, so no dot-entries and nothing outside `apps/`. It is read-only and idempotent, and like every core command it is served on the CLI, over HTTP and as an MCP tool. It needs anfra-node only for the descriptors, as `show` does.

## Open

- **The QuickJS binding.** `fastschema/qjs` (QuickJS-ng on wazero, pre-1.0) or a thin wrapper of our own around a QuickJS-ng wasm build. The first spike measures startup per call, run time on the sample apps and the binary's size increase. goja is the fallback if the wasm is too costly. It has no ES modules, so the SDK entry must then stay a single classic script.
- **How the SDK entry is built and embedded.** Either it is built by `make` like appserve's `dist`, or it is committed as a generated file so that `go build` alone works.
- **Caching.** A declaration depends only on the definition's bytes, the descriptors and the anfra version. A platform can cache it per revision. The CLI doesn't cache.
