# Architecture

How anfra is put together: the processes, how a command flows through them, the two ways it runs, and where it keeps its state. Why it is shaped this way is in [philosophy.md](philosophy.md).

## Processes

anfra is a Go program and three sidecar processes. Each sidecar exists because its work is best done in another runtime, not to split anfra into services: locally, anfra starts them and they live and die with it. canal-lake starts only once a query needs the query cache.

| Process | Role | Code |
|---|---|---|
| **anfra** (Go) | The main process: commands, the CLI, `anfra serve` (HTTP API, MCP, Data App pages), config and credentials, orchestration, logs. | `cmd/anfra`, `internal/`, `engine/`, `shared/` |
| **anfra-node** (Node.js) | Supplies anfra with core functions that exist in Node.js. Today these are mainly the semantic layer's (compiling, validating and showing AML; compiling and validating AQL) and the local catalog's (ingest, search, lineage). | holistics-core `apps/anfra-node`; Go client in `internal/sidecar/anfranode` |
| **canal-query** (Go) | Executes SQL against the warehouse, with connection pooling. Writes a cached query's result to canal-lake, and reads it back. | holistics/canal (`app/query`); Go client in `internal/sidecar/canalquery` |
| **canal-lake** (Go) | Stores the query cache's results as Parquet files, in DuckDB. | holistics/canal (`app/lake`); supervisor in `internal/sidecar/canallake`, with no client: anfra never calls it |

canal-query and canal-lake run from one binary, anfra-canal (`anfra-canal query`, `anfra-canal lake`), which anfra embeds ([sidecars.md](sidecars.md)).

anfra talks to anfra-node over JSON-RPC on a Unix socket, and to canal-query over HTTP on another (`internal/sidecar`). Only canal-query talks to canal-lake, over gRPC on a third socket, which anfra gives both of them. The catalog commands also pass anfra-node canal-query's address (`CatalogContextOf` in `internal/sidecar/anfranode/client.go`), `unix:<path>` for the one anfra spawns, for the catalog's database context sources to reach it. Those are off today, and anfra-node's query client cannot dial a socket yet: with them back, it fails on that address (`unknown scheme`) until it can.

Only anfra reads `.anfra/data_sources.yml`. anfra-node receives each data source's name and type, which it needs for the SQL dialect; the connection, credentials included, goes to canal-query alone, with the query to run (`internal/datasource/datasource.go`).

```mermaid
flowchart LR
  subgraph callers[Callers]
    cli[anfra CLI]
    browser[Browser: Data Apps]
    agent[Agents: HTTP / MCP]
    platform[A platform embedding the engine]
  end
  subgraph anfra["anfra (Go)"]
    reg["Command registry<br/>internal/app"]
    serve["anfra serve<br/>/api · /mcp · /apps"]
    engine["engine package"]
  end
  node["anfra-node (Node.js)<br/>semantic layer · query · catalog"]
  canal["canal-query (Go)<br/>SQL execution"]
  lake["canal-lake (Go)<br/>query cache results"]
  wh[(Warehouse)]
  repo[["Repo: semantic layer, apps/, .anfra/"]]

  cli --> reg
  cli -. forwarded while serve runs .-> serve
  browser --> serve
  agent --> serve
  platform --> engine
  serve --> reg
  engine --> reg
  reg -->|JSON-RPC, Unix socket| node
  reg -->|HTTP, Unix socket| canal
  node -->|catalog writes| canal
  canal --> wh
  canal -->|gRPC, Unix socket| lake
  node --> repo
  reg --> repo
```

## How a command runs

Every command, on every surface, goes through the one registry (`internal/app`): the CLI, `anfra serve`'s HTTP ops and MCP tools, and a platform calling `engine.Dispatch`. A query, for example:

1. The input is checked against the command's schema, then its `Check` (rules between arguments), before any sidecar is needed ([commands-and-api.md](commands-and-api.md)).
2. anfra asks anfra-node to compile the query for the dataset (AQL, by default). anfra-node reads the repo's semantic layer (its AML), from its compile cache where it can, and answers SQL, or diagnostics saying what is wrong.
3. anfra sends the SQL and the data source's connection to canal-query, which runs it on the warehouse.
   If the query asks for the query cache, anfra first looks its key up in the cache's store. On a hit, canal-query reads the stored result from canal-lake instead of the warehouse. On a miss, canal-query runs the query and writes its result to canal-lake as it streams it back ([query-cache.md](query-cache.md)).
4. anfra shapes the rows into the command's answer. A failure anywhere becomes a classified error ([errors.md](errors.md)).

## Two ways to run

**One-shot CLI.** `anfra query …` starts only the sidecars that command needs (each command declares them, `Needs` in `internal/command/command.go`), runs it, and stops them. It starts canal-lake only if the command's query uses the cache. Nothing stays behind but logs and caches.

**`anfra serve`.** A long-running server for one repo, with anfra-node and canal-query kept warm: anfra-node keeps the compiled program in memory, and canal-query pools warehouse connections. canal-lake starts when the first cached query needs it, and runs until the server stops. It serves the HTTP API, MCP and the Data App pages (`cmd/anfra/serve.go`). It records itself in the repo's runtime file (`serve.json`, under the repo's state folder), and while it runs, CLI commands in that repo find it there and are forwarded to it rather than starting sidecars of their own (`cmd/anfra/runtime.go`, `runCommand` in `cmd/anfra/commands.go`; which are not, and why: [cli-vs-warm-server.md](cli-vs-warm-server.md)). A server keeps the version it started with, so a CLI of another version warns that the command runs on that one ([release.md](release.md#updates)). A second `anfra serve` for the same repo refuses to start.

**Embedded.** A platform imports the `engine` package and calls `Dispatch` in its own process. It runs the sidecars itself, with their own lifecycle and scaling, canal-lake beside canal-query if it uses the query cache, and connects to anfra-node and canal-query by URL (`engine.Connect`): the engine never spawns processes in a platform's server. See [engine.md](engine.md).

## State and config

Two places, with different owners.

**The repo** holds what its author writes, and is shared through Git:

```
<repo>/
├── .anfra/                    the repo's config: always this name (internal/repo/repo.go)
│   ├── data_sources.yml       warehouse connections, with credentials: git-ignored
│   └── context_sources.yml    what `anfra ingest` indexes for `anfra search`
├── models/, datasets/         the semantic layer (AML by default)
└── apps/                      Data App definitions
```

**anfra's own folder** holds everything anfra keeps on a machine: `~/.anfra`, or `ANFRA_HOME` (`internal/home/home.go`).

```
<ANFRA_HOME>/
├── bin/anfra                  the installer's binary (install.sh; bin\anfra.exe from install.ps1 on Windows)
├── sidecars/<name>-<hash>     embedded sidecars, unpacked to run (internal/sidecar/binary.go)
├── update-check.json          the last update check (internal/update)
└── repos/<repo id>/           one per repo: <folder name>-<hash of its path>
    ├── logs/anfra.log         anfra's and the sidecars' log
    ├── cache/
    │   ├── compile-cache/     anfra-node's compile cache
    │   └── query/             the query cache: its store (store.sqlite) and canal-lake's files (lake/)
    ├── runtime/serve.json     the running server, while there is one
    ├── catalog/               the local search catalog
    └── observability/compose.yaml its observability stack: an OpenTelemetry collector and ClickHouse; written by `anfra experimental observability init` (internal/experimental/observability/stack); decision.json, whether the user allows the endpoint its settings files set (internal/experimental/observability)
```

Keeping state out of the repo means a repo never fills with generated files, and the same repo checked out twice gets separate state. A unix socket path has a short length limit, so the sidecars' sockets go in the system temp folder instead, each in a private directory with a random name ([sidecars.md](sidecars.md#sockets-and-ports)).

## Logs and observability

**Logs.** anfra writes structured JSON records to the repo's `anfra.log`, with each sidecar's stderr folded in (`internal/logging`). What a record carries, and the events that alerts and dashboards rely on: [logs](logs.md).

**Traces.** When observability is turned on and an OTLP endpoint is set, by environment variables or `experimental.observability` in the repo's `.anfra/config.local.yml` or `.anfra/config.yml`, anfra exports its traces (`internal/telemetry`). A CLI command is the root of its trace; the op, each call to a sidecar and, under `serve`, the HTTP request are spans under it. The op's span says what it did: each op's name, a query's row count from the query observer, and its steps as span events. The invocation's `Attribution`, which identifies the repo, is on every span and log record (`shared/telemetry`). The user's data, names included, goes on a span only as its [category's setting](observability.md#user-data) allows. See the [observability design](observability.md) and the [command tracing guide](../usage/observability-and-eval/command-tracing.md). anfra passes its trace to anfra-node with each call (W3C `traceparent`), and points anfra-node's exporter at the same collector, so one trace runs from the CLI through anfra-node's compile (`cmd/anfra/telemetry.go`). A CLI call forwarded to `serve` carries its trace along, which the server continues when it listens on loopback.

## Further reading

- [philosophy.md](philosophy.md): what core is and where it stops.
- [engine.md](engine.md): embedding anfra in another platform.
- [commands-and-api.md](commands-and-api.md): one definition, every surface.
- [errors.md](errors.md): how errors are classified and shown.
- [data-apps.md](data-apps.md): Data Apps, the SDK and appserve.
- [security.md](security.md): the trust model.
- [sidecars.md](sidecars.md): the sidecars' lifecycle, caches and configuration.
- [query-cache.md](query-cache.md): the query cache, and canal-lake's part in it.
- [release.md](release.md): releases, the Docker image and versions.
