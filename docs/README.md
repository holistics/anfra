# docs

How anfra is designed, and how to use it beyond what the user docs cover. The user docs, for people building analytics with anfra, are at [anfra.ai/docs](https://anfra.ai/docs).

## Designs

Why anfra is the way it is: read these before changing the parts they cover.

| Doc | Covers |
|---|---|
| [philosophy](designs/philosophy.md) | What anfra core is and where it stops, and the guidelines that follow from that. Start here. |
| [architecture](designs/architecture.md) | anfra and its sidecars, how a command runs, the CLI and `anfra serve`, where state lives. |
| [CLI and warm server](designs/cli-vs-warm-server.md) | Why the CLI forwards commands to a running `anfra serve`, and which commands it keeps: CLI-only and CLI-local ones. |
| [engine](designs/engine.md) | The `engine` package: what a platform embedding anfra gets, and what core must keep promising it. |
| [commands and API](designs/commands-and-api.md) | One command definition, served as the CLI, the HTTP API and MCP; the OpenAPI contract. |
| [CLI pretty output](designs/cli-pretty.md) | How a command's result is shown to a person at a terminal: the prettifier's conventions, hints and views, and the bar a view must clear. |
| [errors](designs/errors.md) | The error framework: codes, scopes, violations, and how an error reaches each surface. |
| [errors in a Data App](designs/errors/data-apps.md) | A Data App's errors: their shape on any host, what crosses the bridge, and where each runtime error goes (the panel, `anfra.log`, a host's listeners). |
| [logs](designs/logs.md) | What a log record carries for people and for programs, and the events: a soft contract for alerts and dashboards. |
| [JSON](designs/json.md) | How anfra reads and writes JSON: one package, `shared/jsonkit`, and the rule that every package uses it. |
| [exports](designs/exports.md) | A query's whole result as a file, through one op that answers a link, on every door and server. |
| [query cache](designs/query-cache.md) | Proposal: a query's exact result kept on canal-lake and answered again within its `cache.duration`; the structural key, the store and its contract, cleaning, the Data App and CLI interactions, and the extension points a platform builds on. |
| [export stores](designs/export-store.md) | Where an export's file goes and how its link is served: anfra's own store, its cleanup, and how a platform's differs. |
| [result values](designs/result-values.md) | What a query's answer holds: values encoded (every number a string), and each column's semantic, Arrow and database types. |
| [numbers in the SDK](designs/sdk-numbers.md) | What a Data App gets for a number: the API's string and its column's type, which say what it is; helpers come later. |
| [query settings](designs/query-settings.md) | Proposal: a repo's `query` settings in `.anfra/config.yml`: defaults shaped like a query, the defaults a query can't change, the cache's rules, the week start day, strict reading, and what `anfra init` writes. |
| [a query's input](designs/query-input.md) | What a caller chooses about a query, kept together in `input` so a query can be run again (paged, exported, replayed, requeried) by sending it back; seeds (proposal). |
| [Data Apps](designs/data-apps.md) | Data Apps end to end: the SDK, the sandboxed frame, provisioning, Query Input, editing and removing entities while an app runs, appserve. |
| [a Data App's declaration](designs/app-declaration.md) | What a Data App declares as data, read from its text, and how the query ops hold its calls to that. |
| [SDK plugins](designs/sdk-plugins.md) | Everything a Data App reaches is a plugin the host installs: how host, frame and plugins talk, middleware, the plugin layer. |
| [security](designs/security.md) | The trust model: what `anfra serve` protects, what it leaves to the operator. |
| [data source safety](designs/data-source-safety.md) | Proposal: what anfra does so SQL can't easily be turned against the machines it reaches: safe defaults (DuckDB's community extensions off), refusing logins that can run shell commands unless a data source accepts the danger, and the best practices that stay the user's. |
| [background routines](designs/background-routines.md) | Work a server runs beside its requests: its kinds, the rules, panics, and the `shared/routine` helper. |
| [desktop](designs/desktop.md) | Proposal: a desktop app around `anfra serve`: its window, chats with the user's own agent, installers and updates, and what core must change for it. |
| [sidecars](designs/sidecars.md) | The sidecars' lifecycle: embedding, spawning, shutdown, caches, what passes between processes. |
| [restarting a sidecar](designs/sidecar-restarts.md) | `anfra serve` starts a sidecar again when the sidecar exits, and requests that arrive meanwhile wait for the sidecar instead of failing. |
| [anfra-node workers](designs/anfra-node-workers.md) | Proposal: anfra-node runs compiles in a pool of worker processes, so one org's compile doesn't block or crash the others, or its health check. |
| [publish and pull](designs/publish.md) | The CLI's side of publishing: `anfra pull`, publishes that name their base, the sync state, the flows, and what the CLI needs from the org's server (proposal). |
| [treemerge](designs/treemerge.md) | Merging three versions of a repo's files, and of one file's text: what it owns, its flows, conflicts and markers, its architecture (proposal). |
| [environment variables in data sources](designs/data-sources-env.md) | `${VAR}` references in `data_sources.yml`, read from the environment and `.env`; `\|fromjson`; resolving per data source; what `anfra init` and `anfra publish` do. |
| [MotherDuck copy](designs/motherduck-copy.md) | `anfra publish` offering to copy a DuckDB data source to MotherDuck, through MotherDuck's CLI, with a token of the org's own. |
| [release](designs/release.md) | From `manifest.yml` to a release, through a release candidate anfra Cloud runs first: binaries, the Docker image, versions, updates. |
| [CI](designs/ci.md) | Checks run only for the areas a change touches; why that's safe without a merge queue (push CI on `main`, tagging only what passed); hourly full runs; the plan. |
| [init sample](designs/init-sample.md) | `anfra init --example`: the e-commerce sample from its own public repo, asked in a terminal and offered to agents. |
| [anfra console](designs/console.md) | A session at a terminal: AQL typed directly, commands behind a `\`, the output coloured for the person typing, a warm server. |
| [agent setup](designs/agent-setup.md) | Installing the anfra skills into coding agents, keeping them current, and telling agents when they aren't. |
| [observability](designs/observability.md) | The spec for the traces anfra records: what a trace holds, what user data may leave the machine, settings, agent sessions and tasks, security, and the open work. |
| [readable prose](designs/readable-prose.md) | How to write error messages, notices, help and docs that a person or an agent can read and act on. |

## Research

Findings and options for work not yet designed.

| Doc | Covers |
|---|---|
| [desktop chat UI](research/desktop-chat-ui.md) | UI components for the desktop app's chat: shadcn-vue and the other Vue libraries, and a Markdown renderer, with a test of the choice. |
| [desktop Data App view](research/desktop-data-app-view.md) | Where a Data App runs in the desktop app: a web view of its own, or a frame in the app's page, with a test of both. |
| [desktop shell](research/desktop-shell.md) | Tauri or Electron for a desktop app around `anfra serve`: tabs, agents, installers and updates, with a test of Electron. |
| [skills install](research/skills-install.md) | Installing the anfra skills into every coding agent, keeping them current, and what each agent supports. |
| [observability](research/observability.md) | How coding agents and tracing tools name sessions, pass traces on and mark tasks, and the designs set aside for anfra. |

## Implementations

Plans for work being built: the steps, their order, and where each stands.

| Doc | Covers |
|---|---|
| [`--json` on every CLI command](implementations/cli-json.md) | Every command's answer, warnings and error as JSON instead of YAML: the shared rendering first, then the CLI-only commands one at a time. |
| [`anfra console`](implementations/console.md) | The console's steps: one process running many commands, the skeleton, output for a person, modes and AQL, a warm server. |
| [revamp query result data types](implementations/revamp-query-result-data-types.md) | Encoded values (every number a string) and each column's semantic, Arrow and database types, across canal-query, amql, the core and the SDK. |
| [a query's input](implementations/query-input.md) | `input` holding the page, time zone and seeds, across anfra-node, the core API, the CLI, the engine's types and the SDK: what changed shape on each surface, who it affects, and the release order. |
| [anfra on Windows](implementations/windows.md) | Native Windows across anfra, canal and holistics-core: the decisions, where each piece stands, what's left, and the release order. |
| [restarting a sidecar](implementations/sidecar-restarts.md) | The steps to build sidecar restarts: the settings, the shared `ProcessSupervisor`, the three sidecars, the binary's lock, the error, `anfra status` and the docs. |
| [the trace sample](implementations/observability-trace-sample.md) | The data source, model, dataset and AQL questions for reading anfra's traces, until the sample repo ships. |

## Todos

Work known or agreed, not built yet.

| Doc | Covers |
|---|---|
| [backlog](todos/backlog.md) | Work known to be needed, not yet scheduled: what, why, and where to start. |
| [check before push](todos/check-pre-push.md) | Running `make check` from a pre-push hook, to catch what would fail CI. |
| [publish status and check](todos/publish-status-and-check.md) | `anfra publish status`, and the rest of `anfra publish check`: asking about a publish without publishing. |
| [improve prose](todos/improve-proses.md) | Rewriting anfra's user-facing text by the readable prose guide: errors first, then descriptions, notices and help. |
| [experimental ops](todos/experimental-ops.md) | One life cycle for core commands that may change in a minor release: how one is marked, changes, and becomes stable or is removed. |
| [DuckDB files held open](todos/duckdb-open-files.md) | `anfra serve` running out of memory when a DuckDB data source keeps moving to a new file: the cause, and the improvements in order. |
| [sidecar restart fixes](todos/sidecar-restart-fixes.md) | Bugs in how anfra restarts its sidecars, and older ones found beside them: the cause, the fix and the test for each, in order of risk. |

## Usage

How to run and build on anfra: embedding the engine, running the Docker image, configuring a setup. See [usage/](usage/README.md).

## Dev

Conventions for writing anfra's code.

| Doc | Covers |
|---|---|
| [design patterns](dev/design-pattern.md) | The established ideas behind our code's shape, and what each means here: stamp coupling and pass-through variables, values over places, functional core, value objects, ubiquitous language, command–query separation. |
| [naming](dev/naming.md) | A name read where it is read (with its package, receiver and path); types as concepts, not baggage; acting versus answering; hooks; one name, one shape per family. |
| [error mapping](dev/error-mapping.md) | One function per operation boundary deciding which error its caller sees: nil and the unmapped passing through, called at every exit. |

For working on anfra itself, see [DEVELOPMENT.md](../DEVELOPMENT.md).
