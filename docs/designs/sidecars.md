# Sidecars

anfra is a Go program with three helper processes, its sidecars. anfra owns the CLI, the server, the repo's config and credentials; the sidecars do what is best done in another runtime.

| Sidecar | What it is | Talks over |
|---|---|---|
| anfra-node | anfra's core Node.js functions: today, compiling and validating AML and AQL, showing a repo's objects, and ingesting, searching and tracing lineage through the catalog. Built from `holistics-core/apps/anfra-node`. | A Unix socket (JSON-RPC over HTTP) |
| canal-query | The query engine: runs SQL against the warehouse, with a connector per database type. Built from `holistics/canal` (`app/query`), and run from anfra-canal. | A Unix socket (HTTP) |
| canal-lake | The query cache's storage: keeps results as Parquet files, which canal-query writes and reads. Built from `holistics/canal` (`app/lake`), and run from anfra-canal. Only when the query cache is on, and only once a query needs it ([query-cache.md](query-cache.md#canal-lake-as-a-sidecar)). | A Unix socket (gRPC), which only canal-query calls |

anfra-canal is canal's services in one binary, from `holistics/canal` (`app/anfra-canal`): `anfra-canal query` is canal-query, `anfra-canal lake` canal-lake. One binary, rather than one per service, keeps a release's download small, since the services share most of their code (canal's [design](https://github.com/holistics/canal/blob/master/docs/design/merged_binary.md)). anfra embeds and unpacks it once (`internal/sidecar/anfracanal`), and each service's package runs it.

Each has its own package under `internal/sidecar/` (its supervisor, client and wire types), on the shared framework in `internal/sidecar/` itself: the `Config` they are given, the lifecycle of a spawned one (`process.go`), how its binary is found (`binary.go`), and how one that does not answer is classified (`unreachable.go`). See [architecture.md](architecture.md) for where they sit in a command's path.

## Where the binaries come from

- **Releases embed them.** A build with the `embed_sidecar` tag embeds the binaries dropped in `internal/sidecar/<sidecar>/assets/` (`embed_release.go`); the release workflow puts the pinned ones there for each target ([release.md](release.md)). At startup, anfra writes each one to `<ANFRA_HOME>/sidecars/<name>-<hash>` (`internal/sidecar/unpack_other.go`, `internal/home`; Windows lays it out differently, see [Lifecycle](#lifecycle)), keyed by content hash: written only when missing, so concurrent runs converge on one file, and older versions of the same sidecar are pruned.
- **Builds from source embed nothing** (`embed_dev.go`), and take paths from `ANFRA_NODE_BIN` and `ANFRA_CANAL_BIN`, or `ANFRA_CANAL_QUERY_BIN` and `ANFRA_CANAL_LAKE_BIN` for a canal-query or canal-lake built alone. `make build` is the exception: it embeds them as a release does, so `bin/anfra` runs on its own. `make dev` and `make build` default them to the pinned releases, downloaded into `.sidecars/` (`scripts/sidecars.sh`): anfra-node's unminified build, which each anfra-node release publishes beside the minified one releases embed, so a trace names the source's functions.
- **Or none is spawned:** `ANFRA_NODE_URL` and `ANFRA_CANAL_QUERY_URL` point anfra at sidecars something else runs (a compose or Kubernetes deployment, or a long-lived one while developing). anfra then only dials them, and never stops them.

Which sidecar releases a release embeds is pinned in `manifest.yml`, alongside anfra's own version. The sidecars' wire contracts are therefore versioned with anfra: a change to one is a pin bump here.

## Lifecycle

**Spawn** (`internal/sidecar/process.go`). Each sidecar runs in its own process group, so anfra can signal it with everything it started. On Linux the kernel also sends it SIGTERM if anfra dies, even by SIGKILL (`proc_linux.go`, Pdeathsig). Its stderr goes into anfra's log stream and its stdout is discarded, unless configured otherwise (see Logs below).

**Ready.** anfra polls each sidecar's health endpoint until it answers or a deadline passes (each client's `WaitReady`), and fails the command or the server's start with the sidecar's name if it does not. canal-lake has no client in anfra, so anfra counts it ready once its socket accepts a connection (`internal/sidecar/canallake`).

**Shutdown.** `Close` sends SIGTERM, waits a few seconds (`process.go`), then SIGKILLs the process group. anfra-node uses the time to write out its compile cache.

**Orphans.** A sidecar must not outlive anfra: it would hold its socket and memory for nobody. Besides the process group and Pdeathsig, anfra keeps a pipe open to anfra-node's stdin; when anfra dies however it dies, the pipe closes and anfra-node shuts down (its watchdog, `apps/anfra-node/src/rpc/watchdog.ts`). The watchdog also treats a *change* of its parent PID as anfra having died (it was reparented). It used to treat a parent PID of 1 as that too, which fails wherever anfra is itself PID 1, as in a container: anfra-node shut down seconds after start. anfra-node's source now compares only against the parent PID it started with; an anfra-node release from before that fix still has the old check, which is one reason anfra's Docker image runs tini as PID 1 ([release.md](release.md)). canal-query and canal-lake rely on the process group and Pdeathsig, and have no stdin watchdog.

**On Windows,** the same lifecycle runs on different mechanisms, since Windows has no process groups to signal, no SIGTERM and no Pdeathsig ([research](../implementations/windows.md#stopping-a-sidecar-with-ctrl-break)):

- **Process group and console** (`proc_windows.go`). Each sidecar starts in a new process group, so Ctrl-C at the terminal reaches anfra, not the sidecar. Ctrl-Break, anfra's stop signal there, reaches only processes on the sender's console. So when anfra has a console, the sidecar shares it. When it has none (started by an agent, or detached), the sidecar gets a hidden one (`CREATE_NO_WINDOW`), or Windows would open a window for it.
- **Stop** (`stop_windows.go`). Every sidecar is stopped with Ctrl-Break, which Go delivers to canal as `os.Interrupt`, and Bun to anfra-node as `SIGBREAK` (anfra-node handles it from holistics-core's `fix(apps.anfra-node): shut down on sigbreak`; one without the handler is ended at once, its compile cache unwritten). When anfra has no console, it attaches to the sidecar's hidden console for a moment to send it. After the same few seconds, the process is killed. anfra-node's stdin pipe closes only after it has exited: its watchdog reads stdin closing as anfra dying, and would log `watchdog.parent_death`.
- **Orphans** (`proc_windows.go`, `tieToHost`). Each sidecar joins a Job Object anfra holds, set to kill its processes when it closes. Windows closes it when anfra ends, however it ends, even by `taskkill /F`. anfra itself isn't in it, so what anfra detaches (the console's server, the update check) isn't ended with it.
- **Binaries** (`unpack_windows.go`). Windows runs only files named `.exe`, and can't replace or delete one while it runs. So each version unpacks to a folder of its own, `<ANFRA_HOME>\sidecars\<name>-<hash>\<name>.exe`. Pruning leaves a folder whose binary still runs, for a later prune. canal's folder also holds DuckDB's own `duckdb.dll`, which a Windows release embeds beside anfra-canal (`anfracanal/embed_release_windows.go`), and the hash covers it: canal on Windows is built against that DLL, the build the MotherDuck extension exists for ([research](../implementations/windows.md#motherduck-and-the-dll-build)).
- **The console's server** (`proc.NewGroup`, `proc.Interrupt` in `internal/proc`) starts on the console's own console, in its own process group, and is stopped with Ctrl-Break when the session ends. Closing the terminal ends it too.

How Windows differs across anfra, and what to keep in mind when changing it: [anfra on Windows](../implementations/windows.md#keeping-it-working).

**Known gap:** a sidecar that exits is not restarted. Every later call that needs it fails with `sidecar_unavailable` until anfra restarts. canal-lake is the exception: the query cache starts it again the next time a query needs it.

## Environment

A spawned sidecar runs with anfra's environment, less the names anfra owns, plus what its supervisor sets (`internal/sidecar/env.go`). The variables a sidecar reads fall into four kinds:

| Kind | Examples | How it gets them |
|---|---|---|
| **What it needs to run** on the machine | `HOME`, `PATH`, `TMPDIR`, the dynamic loader's (`LD_LIBRARY_PATH`, `NIX_LD`) | Inherited. |
| **Its own settings,** which a runner sets for one process | `PPROF_ADDR`, `OTEL_SERVICE_NAME`, `OTEL_RESOURCE_ATTRIBUTES`, `GOMEMLIMIT`, `GOMAXPROCS`, `GOGC`, `NODE_OPTIONS` | Not inherited: from the sidecar's prefix, `ANFRA_CANAL_QUERY_ENV_<NAME>`, `ANFRA_CANAL_LAKE_ENV_<NAME>` or `ANFRA_NODE_ENV_<NAME>`, as `<NAME>`. |
| **Shared with anfra** | `OTEL_EXPORTER_OTLP_*`, `LOG_LEVEL`, `TZ`, `LANG`, proxies, `SSL_CERT_FILE` | Inherited. |
| **A driver's conveniences,** not anfra's to support | `AWS_*`, `GOOGLE_APPLICATION_CREDENTIALS`, `KRB5_CONFIG`, `DATABRICKS_*` | Inherited, until a data source's settings or a setting of the second kind replaces them. |

Inheriting by default is deliberate. The first kind cannot be listed reliably: it is read by the sidecars' libraries and the C code they load, differs by host, and changes with each sidecar release, so a list that misses one breaks the sidecar on the hosts that need it, and no test on anfra's CI hosts would show it. The names anfra owns, it can list: its own (`ANFRA_*`, which also keeps its secrets out of the sidecars) and the second kind, which are the ones that collide. Set for anfra, they would also land on a sidecar: two pprof servers on one address, three processes' traces under one service name, anfra's memory limit on each process. A sidecar's supervisor sets the variables it must control (canal-query's `SOCKET`, `ANFRA_REPO_ID`) over both, and its defaults (anfra-node's `ANFRA_PROGRAM_MEMORY_SIZE`) under the prefix's.

A sidecar setting that is a generic name, read by the sidecar's own code, belongs to the second kind: a new one, in a sidecar release, is added to `stripped` with the pin bump.

A sidecar anfra does not spawn (`ANFRA_NODE_URL`, `ANFRA_CANAL_QUERY_URL`) gets its environment from its own deployment.

> Open: canal-query loads a `.env` from its working directory, which is anfra's, usually the repo's. canal-lake does too, so anfra runs it in its own storage folder instead. Values already set win, but a repo's `.env` can add others. Running it from a folder of its own needs anfra to resolve the paths in a `connection` (a DuckDB file's) first, which are relative to that directory today.

## Sockets and ports

A spawned sidecar listens on a Unix socket, `<name>.sock`, in a directory of its own that its supervisor makes in the temp dir and removes when it stops (`sidecar.SocketPath`, `internal/sidecar/socket.go`). In the temp dir, because a Unix socket path is limited to about a hundred bytes, which a deep home folder can exceed. A directory of its own, with a random name and open to this user only, because the temp dir is shared with every user on the host: a path another user could guess, they could take first, and the sidecar would fail to start, or anfra would send its requests, and the credentials in them, to that user's process. On Windows, where Go ignores Unix modes, the directory is made with an access list of its own instead: this user only, inheriting nothing from the temp dir, which `TMP` may point at a shared folder (`socket_windows.go`). A new directory per sidecar also keeps several anfra processes' sidecars apart. No sidecar listens on a port, so none is reachable from another machine. canal-lake's socket is chosen before canal-query starts, and given to it (`CANAL_LAKE_SOCKET`), so canal-query can reach a canal-lake started later.

## One-shot and warm

A CLI command spawns only the sidecars it declares it needs (`Needs`), and stops them when it is done. `anfra serve` starts anfra-node and canal-query and keeps them for its lifetime, and canal-lake once a cached query needs it; CLI commands in that repo are forwarded to it rather than spawning their own ([architecture.md](architecture.md)). A warm canal-query gets connection pooling (`canalquery.Config.EnablePooling`, set by `serve` and by the engine's `Connect`): database connections are reused across requests, which matters most for a remote warehouse, where opening a connection can cost more than the query. A pool holds at most 10 connections, and keeps at most 5 of them idle. A query that finds its pool full doesn't wait: canal-query opens a connection for it alone. canal-query closes a connection left idle for an hour, which it checks for every 15 minutes, or as often as the idle timeout when that is shorter. All of these can be set (`canalquery.PoolSettings`), each on its own: `serve`'s `ANFRA_CONNECTION_POOL_OVERRIDE_*` win, then the data source's `settings`, then `serve`'s `ANFRA_CONNECTION_POOL_DEFAULT_*` ([configs](../usage/configs.md#connection-pools-for-every-data-source)). A platform sets them in the `Settings` it returns. Each has a range, to catch a mistake such as a duration in the wrong unit rather than to ration anything: a platform whose tenants share a canal-query sets its own, tighter limits. An in-memory DuckDB (no `path`, or `:memory:`) is never pooled (`poolFor` in `internal/sidecar/canalquery/client.go`): each of its connections is a database of its own, so a pooled one would carry one query's tables into the next, and canal-query refuses it. A DuckDB file is pooled only if `pool_enabled` is set to `true` for it (`pooledByDefault`): an idle connection would keep the file locked against other processes' writes, and its data in memory, and could go on reading a file since replaced ([configs](../usage/configs.md#duckdb-files)). Nor is a data source pooled whose `settings` have `pool_enabled: false`, nor one the host marks `Unpooled` (`datasource.DataSource`): one used once, such as a connection being checked, which a pool would outlive by hours, holding connections open to its host.

## anfra-node's compile cache

Compiling a repo's AML is anfra-node's largest fixed cost, so it caches the compiled program, by the repo id each request carries (a process may serve many repos):

- **On disk:** the serialized program, under `ANFRA_COMPILE_CACHE_PATH`, which anfra sets to the repo's own cache folder (`<ANFRA_HOME>/repos/<id>/cache/compile-cache`, `cmd/anfra/host.go`). A request starts from it and re-interprets only the files that changed (`apps/anfra-node/src/amql-shell/aml/program.ts`).
- **In memory,** between requests: off unless `ANFRA_PROGRAM_MEMORY_SIZE` says how many repos' programs to keep, because what is safe depends on how many repos one process serves, which only its platform knows. anfra sets it to 1 for the anfra-node it spawns, which serves one repo, unless `ANFRA_NODE_ENV_ANFRA_PROGRAM_MEMORY_SIZE` says otherwise (`ProcSpec.DefaultEnv`). With it on, the disk cache is written 1 s after a program's last use, and at most 10 s after its first, rather than on every request, and flushed on shutdown (`program-cache.ts`).

Clearing the cache (`aml.clear_cache`) clears both.

## What canal-query is given

anfra reads `.anfra/data_sources.yml` itself (`internal/datasource`). For each query it sends canal-query the data source's `type` as `dbtype`, its `connection` map, unchanged, as `dbconfig`, and its `settings` map as `dbsetting` (`internal/sidecar/canalquery/client.go`). Credentials never reach anfra-node, which only gets each source's name and type, to pick the SQL dialect.

`dbsetting` holds the options canal-query keeps apart from the connection: timeouts (`connect_timeout_ms`, `statement_timeout_ms`), requiring and verifying SSL (`require_ssl`, `verify_ssl`), and each type's own (BigQuery's `maximum_bytes_billed`, Snowflake's `oauth_passthrough`, Presto's `use_trino_driver`, MySQL's `sql_modes`, ...). A data source without `settings` sends it empty, which leaves each at canal-query's default. Five settings are anfra's to read, `pool_enabled`, `pool_max_total`, `pool_max_idle`, `pool_idle_timeout_s` and `pool_eviction_interval_s`: it checks them, and sends them in the query's `pool_options` instead (`internal/sidecar/canalquery/pool_settings.go`). It refuses any other setting that starts with `pool_`, which could only be a misspelling. It checks none of the others: canal-query ignores a key it does not know, and refuses a value of the wrong type when the query runs.

## Observability and logs

**Traces.** When anfra exports traces ([configs](../usage/configs.md#observability)), it also points anfra-node at the same collector, through the `H_OTEL_*` variables its tracing library reads, unless `H_OTEL_ENABLED` is set already. The endpoint can come from the environment, or from the repo's `.anfra/config.local.yml` or `.anfra/config.yml`. anfra gives each sidecar its tracing variables when it spawns it (`sidecar.Config.TraceEnv`), and doesn't set them in its own environment. It turns canal-query's and canal-lake's export off, unless the user set an endpoint for one with its `ANFRA_*_ENV_` prefix, because their release exports over gRPC only ([open work](observability.md#open-work)). Calls to the sidecars carry the trace (`traceparent`) through `sidecar.Config.WrapTransport`, which the CLI and `serve` set to an otelhttp transport (`cmd/anfra/telemetry.go`); the engine's `WithTransport` lets an embedding platform do the same ([engine.md](engine.md)). So one trace runs from the command or request into anfra-node's and canal-query's own spans, and canal-query carries it on into canal-lake. anfra passes each sidecar it spawns the result of the [data switch](observability.md#user-data) as `H_OTEL_DATA`, so their spans hold the user's data only as anfra's do.

**Logs.** Every sidecar's stderr goes into the repo's `anfra.log`, with anfra's own records (`internal/logging`). `anfra serve` also copies that stream to its stderr, as `ANFRA_LOG_STDERR` does for any command; `ANFRA_SIDECAR_STDOUT` passes the sidecars' stdout through instead of discarding it.

**Failures.** A sidecar logs and traces its own failures, with their stacks. canal-query answers anfra their causes when `EXPOSE_ERROR_CAUSES=1`, which anfra sets on the one it spawns; anfra-node always does. anfra then decides which of its clients see them. See [errors.md](errors.md#sidecar-failures).
