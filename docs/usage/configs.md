# Configuring anfra

How to configure an anfra setup: the repo, your own settings for it, where a setting goes, `anfra serve`, observability, and the environment.

## The repo: `.anfra/`

A repo's config is its `.anfra/` folder, committed with it (`anfra init` creates it). The name is fixed: it is part of the repo's format, so every clone finds it.

| File | What it is |
|---|---|
| `data_sources.yml` | The data sources the repo's models query, by name: a `type`, a `connection` passed to the database driver unchanged, and optional `settings` for the query engine (timeouts such as `statement_timeout_ms`, `require_ssl` and the like; see [sidecars](../designs/sidecars.md#what-canal-query-is-given)), for [its connection pool](#a-data-sources-connection-pool), and for [which BigQuery datasets are ingested](#which-bigquery-datasets-anfra-ingest-reads). It holds credentials, so it is git-ignored; `anfra init` also creates `data_sources.yml.example`, the same without them, to commit. Any value can instead be a reference to an environment variable, such as `password: ${PG_PASSWORD}`, read from anfra's environment or from `.env` at the repo's root ([design](../designs/data-sources-env.md)). Each type's connection keys, and how to write references, are in the anfra skills' [data source reference](https://github.com/holistics/anfra-skills/blob/main/plugins/anfra/skills/setup-repo/references/data-sources.md). |
| `../.env` | Not in `.anfra/`, but at the repo's root: values for the references in `data_sources.yml`, one `NAME=value` per line. A variable set in anfra's environment wins. Read on every command, and only for those references. `anfra init` adds it to `.gitignore`. |
| `context_sources.yml` | What `anfra ingest` reads into the local catalog that `anfra search` searches and `anfra lineage` traces through; by default, the repo's own semantic layer. |
| `config.yml` | The repo's settings, written by hand and committed ([below](#configyml)). `anfra init` creates it with every setting at its default. `anfra publish` publishes it with the repo. |
| `config.local.yml` | Your own settings on this machine, laid over `config.yml` ([below](#configlocalyml)). Never committed or published: `anfra init` adds it to `.gitignore`. |

anfra reads them on every command, so an edit needs no restart, except `config.yml`'s `query` settings, which `anfra serve` reads when it starts.

### A data source's connection pool

`anfra serve` keeps warehouse connections open between queries, because opening one can take longer than the query. If idle connections use up the warehouse's connection limit, keep fewer of them, or close them sooner, in the data source's `settings`:

```yaml
data_sources:
  warehouse:
    type: postgresql
    connection:
      # ...
    settings:
      pool_max_idle: 2
      pool_idle_timeout_s: 600       # 10 minutes
      pool_eviction_interval_s: 120  # 2 minutes
```

| Setting | Effect | Allowed | Default |
|---|---|---|---|
| `pool_enabled` | Whether to keep connections open between queries. `false` opens a connection for each query and closes it afterwards ([below](#turning-the-pool-off)). | `true` or `false` | `true`, or `false` for `type: duckdb` ([why](#duckdb-files)) |
| `pool_max_total` | The most connections the pool holds, in use and idle. This doesn't limit how many queries run at once: when all of them are in use, a query opens a connection of its own and closes it afterwards. | `1` to `100` | `10` |
| `pool_max_idle` | The most unused connections to keep open. The pool never keeps more than `pool_max_total`, so raise that too if you go above it. | `1` to `50` | `5` |
| `pool_idle_timeout_s` | How long a connection may stay unused before it's closed. | `60` (1 minute) to `86400` (1 day) | `3600` (1 hour) |
| `pool_eviction_interval_s` | How often to look for connections past that timeout, so a connection may stay open for up to this much longer. Each time, the idle connections that are kept are also tested, which runs a query on some warehouses, such as Athena and Presto. | `60` (1 minute) to `3600` (1 hour) | `900` (15 minutes), or the idle timeout if that's shorter |

Numbers must be whole. anfra refuses a query on a data source whose pool settings are out of range or misspelled. Restart `anfra serve` after changing a size or a duration, because a pool keeps the sizes and durations it was created with. If you run canal-query yourself (`ANFRA_CANAL_QUERY_URL`), restart that instead.

To set any of these for every data source, from the environment, see [`anfra serve`](#connection-pools-for-every-data-source).

#### Turning the pool off

If the warehouse shouldn't have any idle connections, set `pool_enabled: false`:

```yaml
    settings:
      pool_enabled: false
```

Each query then waits for a new connection, and the other pool settings have no effect. The setting applies from the next query. Connections that are already in the pool stay open until they pass their idle timeout, so restart `anfra serve` to close them now.

#### DuckDB files

A `type: duckdb` data source has its pool off by default, because an idle connection keeps the DuckDB file open. While it's open:

- Other programs, such as a dbt run, can't write to the file, even if anfra opens it with `access_mode=read_only`.
- If the file is replaced by a new one, queries can keep reading the old one.
- The data that queries have read stays in memory, up to DuckDB's own memory limit.

The pool doesn't save memory for queries that run at the same time. DuckDB itself shares the data it has read between all the connections one canal-query has open to a file, with the pool on or off. Each query's own work, such as grouping or sorting, takes memory of its own either way.

With the pool off, a query that starts while no other is using the file opens it again, and reads what it needs from disk again. If nothing else writes to the file or replaces it while `anfra serve` runs, turn the pool on for faster queries:

```yaml
data_sources:
  shop:
    type: duckdb
    connection:
      path: /data/shop.duckdb
    settings:
      pool_enabled: true
```

An in-memory DuckDB (no `path`, or `:memory:`) is never pooled, whatever the settings say. MotherDuck (`type: motherduck`) has its pool on by default, like other warehouses.

### What `anfra ingest` reads from a data source

`anfra ingest` reads the tables that a data source's `connection` covers, with their columns:

| `type` | Tables it reads | Primary and foreign keys |
|---|---|---|
| `postgresql`, `redshift`, `snowflake` | Those of the database that `dbname` names, in every schema | Yes, as declared |
| `mysql` | Those of the database that `dbname` names | Yes, as declared |
| `clickhouse` | Those of the database that `dbname` names | No, because a ClickHouse primary key can repeat |
| `databricks` | Those of the catalog that `catalog` names, in every schema. It must be a Unity Catalog one | Yes, as declared |
| `aws_athena` | Those of the database that `database` names, or of `default` without it | No, because Athena doesn't list any |
| `bigquery` | Those of the datasets [its `settings` choose](#which-bigquery-datasets-anfra-ingest-reads) in the project that `project_id` names | Yes, as declared |

To read another database or catalog, add a data source with its name.

`anfra ingest` reads no views, materialized or not, so `anfra sl add` can't find them. To use a view, write its model yourself, with the view's name as `table_name`.

`anfra sl update` keeps the `type`, `primary_key` and `description` you set on a dimension. It fills in a `type` that is missing or `unknown`, and an empty `description`. It marks the table's primary key only if no dimension in the model is marked yet. The update warns you if a `type` differs from the column's, or if the table's primary key isn't the dimension you marked.

### Which BigQuery datasets `anfra ingest` reads

For a `bigquery` data source, `anfra ingest` reads the datasets you list in its `settings`:

```yaml
data_sources:
  warehouse:
    type: bigquery
    connection:
      # ...
    settings:
      datasets: [sales, marketing]
```

| Setting | Effect |
|---|---|
| `datasets` | The datasets to read, by name, without their project. They must be in the connection's own project, and can be in different regions. |
| `region` | The region whose datasets are all read when `datasets` isn't set, such as `eu` or `asia-southeast1`. Default: `us`. |

List the datasets when the service account has access to only some of them, because BigQuery refuses to read a whole region without permissions on the project. Listing the ones you need also keeps other datasets out of the catalog. These settings don't limit what a query can read.

### What `anfra ingest` can't read from Redshift

`anfra ingest` doesn't read a Redshift data source's **external tables**, such as those of Redshift Spectrum or a federated query, or its **datashares**.

A table can be in the catalog even when the login has no permission to query it. Redshift then refuses the query.

### `config.yml`

The repo's settings, written by hand and committed. It never holds a credential. anfra refuses a key it doesn't know, naming its line and the key meant, rather than ignoring it, and a setting with no value (`enabled:` or `enabled: ~`), since a setting is unset by leaving it out.

`anfra publish` publishes `config.yml` with the repo's other files, so the org runs with the same settings, and `anfra pull` merges it as any other file. `org.url` only says where this folder publishes, so the org ignores it. On the org:

- **Changing a setting is an Admin's.** A publish that changes one, as anything but an Admin, is refused with `settings_change_forbidden`, and nothing is published. Comments and formatting aren't settings. Changing them takes access to edit the repo's files, as for any other file, or it's refused with `publish_changes_forbidden`.
- **An Admin can override a setting on the org,** in its settings, without publishing. The override stays across publishes, and `anfra publish` warns when it changes a setting the org overrides, since the change takes no effect there. Overrides don't apply on your machine.

| Setting | Effect |
|---|---|
| `org.url` | The org `anfra publish` publishes the repo to, by its address on its server (`https://bi.example.com/o/acme`), so everyone publishes to the same org. `anfra publish --set-org` sets it, changing nothing else in the file. |
| `apps.allow_origins` | Origins the repo's Data Apps may load scripts, styles and fonts from, and send requests to, beyond the SDK's own CDNs, as `anfra serve` runs them, each `https://<host>[:<port>]`. It's never published, since an org keeps its own list, and `anfra publish` says which of them the org doesn't allow. |
| `apps.plugins.<name>.enabled` | Whether the repo's Data Apps get the SDK plugin `<name>`: `inspect` (the panel's tabs for what an app runs), `lineage` (`Anfra.lineage` and the Lineage tab), `view-underlying-data` (the rows behind a chart's point), `render` (a PNG or PDF of the app, `Anfra.render`) and `export` (a query's result as a file, `query.export`). `false` leaves the plugin out, so an app that checks `Anfra.plugins.has(name)` hides what it would offer. `core`, which runs the queries, is always installed and has no setting; a name anfra doesn't have is refused. `anfra serve` reads them on every page load. Default: `true` for each. |
| `query.default.input.timezone` | The IANA time zone an AQL query uses for relative dates and date truncation, when it sets no `input.timezone` of its own, such as `Asia/Ho_Chi_Minh`. Default: `Etc/UTC`. |
| `query.default.input.weekStartDay` | The day weeks start on, for an AQL query that sets no `input.weekStartDay` (keys under `query.default.input` are camelCase, as a query's `input` names them): for grouping by week, relative dates such as `this week`, and the day of the week's number. One of `monday` to `sunday`, in lowercase. Default: `monday`, on every database. |
| `query.locked_defaults` | The defaults above that a query can't change, by their path under `query.default`: `input.timezone`, `input.weekStartDay` or `cache.duration`. A query may leave a locked input out, or send the same value; any other value is refused. Each must be set under `query.default`. Default: none. |
| `query.default.cache.duration` | How old a cached result a query accepts, and how long a result it caches is kept, for every query that sets no `cache.duration` of its own: a duration such as `5m` or `1h`, at most `168h` (7 days). It applies to every caller, `anfra query` and MCP included, so an agent asking a question again gets the cached answer. To cache only a Data App's queries, set the app's own default instead, in its `createApp` (`query: { default: { cache: { duration: '5m' } } }`), which takes precedence for its queries. Default: unset, so a query uses the cache only when it, or its Data App, asks. |
| `query.cache.enabled` | `false` turns the query cache off for the repo: anfra keeps no store and starts no canal-lake. A query that asks for the cache runs on the warehouse, and its answer says why (`cache.warning`, `cache_disabled`); `anfra cache clean` fails. Default: `true`. `ANFRA_QUERY_CACHE_ENABLED` overrides it for one process ([below](#query-cache)). |
| `query.cache.max_duration` | The longest a query's result may be cached, from `1s` to `168h` (7 days). A query that asks for longer, by its own `cache.duration`, is refused with the cap to use, rather than cached for less than it asked. A `query.default.cache.duration` over it is an error in the file. Default: `168h`. |
| `aql.compiler.version` | The AQL compiler that queries and `anfra validate` use: `v1` (default) or `v2` (experimental). anfra reads it on every command. |

`anfra serve` reads the `query` and `experimental.observability` settings when it starts: restart it after changing them. The same goes for `config.local.yml`.

If `config.yml` holds a key or a value anfra doesn't take, every query fails with `repo_settings_invalid` and the file's error, rather than run with defaults the repo may not mean.

For example:

```yaml
org:
  url: https://bi.example.com/o/acme
apps:
  allow_origins:
    - https://cdn.acme.com
  plugins:
    render:
      enabled: false
query:
  default:
    input:
      timezone: Asia/Ho_Chi_Minh
      weekStartDay: sunday
    cache:
      duration: 5m
  locked_defaults:
    - input.weekStartDay
  cache:
    max_duration: 24h
```

### `config.local.yml`

Your own settings, on this machine only, with the same keys as `config.yml`, read as strictly. Each setting it sets replaces `config.yml`'s, and a list replaces the whole list. Use it to try a setting before the team takes it, such as the v2 compiler or a longer cache, or to publish one folder to another org (`org.url`).

It's never committed or published, so it never changes what others run with:

- `anfra status` lists what it sets.
- `anfra publish` warns about each setting it gives a value the org doesn't use. The org validates with its own settings, so a repo that passes here with your settings can still be refused there.

```yaml
aql:
  compiler:
    version: v2
```

## Where a setting goes

A setting goes where the person who decides it can set it:

| Where | What goes there | Who sets it |
|---|---|---|
| The repo's `.anfra/` | What describes the repo, and is the same for everyone who clones it | The repo's authors, through Git |
| The repo's `.anfra/config.local.yml` | Your own values for the repo's settings, on this machine, such as where your traces go. They reach your agents' commands too | You, or your agent, by editing the file |
| The environment | Choices for one process or deployment: a container, a service, CI, or `anfra serve` run for others | Whoever starts the process |

When a setting can come from more than one place, the first one set wins: the environment, then `.anfra/config.local.yml`, then `.anfra/config.yml`. `anfra status` shows where the observability endpoint came from.

A repo is often someone else's work, and anfra doesn't ask whether you trust it. A repo's `config.yml` can ask for your traces, but anfra sends none to another machine until you [allow it](observability-and-eval/command-tracing.md#allow-the-endpoint).

## `anfra serve`

`anfra serve` serves everything unless turned off (`anfra serve --help`, `cmd/anfra/serve.go`):

| Flag | Effect |
|---|---|
| `--addr host:port` | Where to listen. Default: a loopback address, or a free port when another repo's server holds it; `anfra status` says where. Anything but loopback is reachable by others, and `serve` has no authentication. |
| `--no-mcp` | Without the MCP endpoint (`/mcp`). |
| `--no-apps` | Without the Data Apps (`/`, `/apps/…`). |
| `--no-watch` | The Data Apps without live reload. |
| `--restrict-to <level>` | Limit what callers can do, for a server other people reach: `using-datasets` or `using-data-app-datasets` ([below](#restricting-callers)). Default: no restriction. |

### Restricting callers

`--restrict-to` takes one of two levels, which differ in the datasets callers can use:

| Level | Datasets callers can use |
|---|---|
| `using-datasets` | Any dataset. |
| `using-data-app-datasets` | Only the datasets the repo's Data Apps list in their `<meta name="anfra-datasets">`. The lists are read at startup, so a change to them takes a restart. Can't be used with `--no-apps`. |

At either level:

- Callers can only look at and query datasets, in AQL. SQL queries are refused, and so are SQL passthrough functions (`sql_text`, `agg_number`, …) written in a query.
- Nothing callers do deletes or overwrites anything on the server.
- Callers have no user attributes, since `serve` knows nothing of them. A query is refused when a data rule that reads a user attribute applies to it.
- The CLI in the repo runs its commands itself rather than on the server, so its own SQL still runs.

`ANFRA_RESTRICT_TO` sets the level too. The flag wins over it, and `--restrict-to=` (empty) turns the restriction off.

See [security](../designs/security.md#the-server-has-no-authentication) for the design.

## Observability

anfra can record each command's trace and send it, over OTLP/HTTP, to an OpenTelemetry endpoint you choose ([command tracing](observability-and-eval/command-tracing.md)). It is off until you turn it on, and nothing is sent to the internet unless you set an endpoint there. This is not usage tracking by the developers of anfra or Holistics. Observability is experimental, as the `EXPERIMENTAL` in its settings says, so they may change in a minor release.

**By default, set it in the environment** anfra runs in: `ANFRA_EXPERIMENTAL_OBSERVABILITY=1` to turn it on, `OTEL_EXPORTER_OTLP_ENDPOINT` for where traces go, and [the other variables](#observabilitys-variables).

**To trace your team,** set it in the repo's `.anfra/config.yml`, under `experimental.observability`. To reach every command in the repo on your machine only, including those of an agent that doesn't get your variables, set the same keys in `.anfra/config.local.yml`:

```yaml
experimental:
  observability:
    enabled: true
    endpoint: http://localhost:4318
```

| Setting | Effect | Its variable |
|---|---|---|
| `enabled` | `true` or `false`: whether observability is on. It also needs an `endpoint` | `ANFRA_EXPERIMENTAL_OBSERVABILITY` |
| `endpoint` | Where traces go. Alone, it turns nothing on | `OTEL_EXPORTER_OTLP_ENDPOINT` |
| `headers` | Headers sent with each export, one `name: value` per line, such as a hosted backend's API key. Sent only to the file's own `endpoint` | `OTEL_EXPORTER_OTLP_HEADERS` |
| `data` | `true` or `false`: whether traces record your data | `ANFRA_EXPERIMENTAL_TRACE_DATA` |
| `payload_limit` | The bytes kept of each input, answer and query | `ANFRA_EXPERIMENTAL_TRACE_PAYLOAD_LIMIT` |
| `agent_tracing` | `true` or `false`: whether traces name the coding agent's session and task ([agent tracing](observability-and-eval/agent-tracing.md)) | `ANFRA_EXPERIMENTAL_AGENT_TRACING` |
| `baggage_include` | A list of the baggage keys anfra records. `[]` lets none in | `ANFRA_EXPERIMENTAL_TRACE_BAGGAGE_INCLUDE` |

- **The first one set wins,** setting by setting: the environment, then `config.local.yml`, then `config.yml`.
- **Headers go only to the endpoint in the same file,** and are never merged with the other file's. To add your own key for the team's endpoint, set `endpoint` and every header it needs in `config.local.yml`. Never commit a key in `config.yml`.
- **An endpoint on another machine needs your approval once** ([allow the endpoint](observability-and-eval/command-tracing.md#allow-the-endpoint)).
- **A wrong value stops the command,** naming the line.
- **An edit applies to the next command.** `anfra serve` reads the section when it starts, so restart it.

### Observability's variables

| Variable | Effect |
|---|---|
| `ANFRA_EXPERIMENTAL_OBSERVABILITY` | `1` turns observability on. anfra then sends traces to the endpoint, and warns when none is set. `0` turns it off, whatever the settings files say. Default: `0`. |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | OTLP/HTTP: the collector's base URL, e.g. `http://localhost:4318`. anfra points anfra-node and canal-query at it too. Default: none. |
| `OTEL_EXPORTER_OTLP_PROTOCOL`, `OTEL_EXPORTER_OTLP_TRACES_PROTOCOL` | anfra sends over HTTP only, and warns when this is `grpc`. Point the endpoint at an HTTP receiver (usually port 4318). |
| `ANFRA_CANAL_QUERY_ENV_OTEL_EXPORTER_OTLP_ENDPOINT` | Another endpoint for canal-query's traces, instead of anfra's. It exports over gRPC then, unless `ANFRA_CANAL_QUERY_ENV_OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf`. Default: anfra's endpoint, over HTTP. |
| `OTEL_EXPORTER_OTLP_TIMEOUT`, `OTEL_EXPORTER_OTLP_TRACES_TIMEOUT`, `OTEL_BSP_EXPORT_TIMEOUT` | How long one export may take, in milliseconds. Default: 1500, so a collector that is down delays a command by no more than that. |
| `ANFRA_EXPERIMENTAL_TRACE_DATA` | Whether traces record your data: what a command asked for, the SQL it ran, what came back (never a query's rows), and an error's message and stack. These can hold your filter values ([what a trace holds](observability-and-eval/command-tracing.md#what-a-trace-holds)). `0` leaves it out. Default: `1`, with a warning on every command when `OTEL_EXPORTER_OTLP_ENDPOINT` sends traces to another machine. |
| `ANFRA_EXPERIMENTAL_TRACE_PAYLOAD_LIMIT` | The bytes kept of each input, answer and query; a longer one is cut and marked. A whole number. Default: `16384`. |
| `ANFRA_EXPERIMENTAL_AGENT_TRACING` | `1` labels each command's trace and log records with the session of the coding agent that ran it, and the task it ran it for ([agent tracing](observability-and-eval/agent-tracing.md)). `0` leaves both out, and `task start` and `task note` record nothing. It needs `ANFRA_EXPERIMENTAL_OBSERVABILITY` on. Default: `0`. |
| `ANFRA_SESSION_ID` | With agent tracing on, the session of the agent that runs anfra's commands, for an agent anfra doesn't detect. Set it where the agent starts, and every command the agent runs inherits it. A detected agent's own id wins over it ([agent tracing](observability-and-eval/agent-tracing.md)). Default: none. |
| `ANFRA_EXPERIMENTAL_TRACE_BAGGAGE_INCLUDE` | The keys of a caller's W3C baggage that anfra records, on every span of the call: from `BAGGAGE` for the CLI, or the `baggage` header or MCP's `_meta.baggage` for `anfra serve`. A comma-separated list of keys, where `*` and `?` are wildcards, such as `gen_ai.conversation.id,run.id`. `none` lets no baggage in. A key starting with `anfra.` is never let in, except a task's id, `anfra.task.id`, which always is while agent tracing is on, in a task id's format only. Default: `gen_ai.conversation.id` with agent tracing on, otherwise none. |
| `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` | The traces endpoint alone, a full URL ending in `/v1/traces`, instead of the base URL. |
| `OTEL_EXPORTER_OTLP_HEADERS`, `OTEL_EXPORTER_OTLP_TRACES_HEADERS` | Headers sent with each export, such as a hosted backend's API key, as `key=value,key=value`. See [a backend that needs a key](observability-and-eval/command-tracing.md#a-backend-that-needs-a-key). Default: none, which is what the observability stack needs. |
| `OTEL_SERVICE_NAME`, `OTEL_RESOURCE_ATTRIBUTES` | Label anfra's traces, in OpenTelemetry's format (`key=value,key=value` for the attributes). Default service name: `anfra`. The sidecars don't inherit them; set theirs with `ANFRA_CANAL_QUERY_ENV_` or `ANFRA_NODE_ENV_` (above). |
| `OTEL_SDK_DISABLED` | `true` exports nothing, whatever else is set. |

## Environment

Set these in the environment anfra runs in: the shell, a container's environment, a service's unit file. With `anfra serve` running, CLI commands in that repo run on the server, so it's the server's environment that counts for them.

Observability's variables are listed in [Observability](#observability).

anfra's on/off switches take `1` (on) or `0` (off); unset means off. Any other value is refused when anfra starts, naming the variable, so a mistyped switch never silently does the opposite. Standard variables (`CI`, the `OTEL_*` ones) keep their own conventions.

### Paths

| Variable | Effect |
|---|---|
| `ANFRA_HOME` | anfra's own folder: the installed binary, the unpacked sidecars, each repo's logs and caches (`internal/home`). A repo's query cache is in `repos/<repo id>/cache/query/`: its store, `store.sqlite`, and the results of the canal-lake anfra starts, `lake/`. In a container, put it on a lasting volume to keep the cache across restarts. A path. Default: `~/.anfra`. The installer honours it too. |

### Query cache

See [designs/query-cache.md](../designs/query-cache.md).

| Variable | Effect |
|---|---|
| `ANFRA_QUERY_CACHE_ENABLED` | `0` turns the query cache off for this process, whatever the repo's `query.cache.enabled`; `1` turns it on over a repo's `false`. For a run that must see live data, such as CI, or to rule the cache out while debugging. Default: unset, so the repo's setting applies. |
| `ANFRA_CACHE_QUERY_NAMESPACE` | The folder in canal-lake's storage that anfra writes its results to, for several anfras sharing one storage ([below](#running-canal-query-and-canal-lake-yourself)). Default: none. |

### Sidecars

See [designs/sidecars.md](../designs/sidecars.md). How `anfra serve` restarts them is set [below](#anfra-serve-1).

| Variable | Effect |
|---|---|
| `ANFRA_NODE_URL`, `ANFRA_CANAL_QUERY_URL` | Use sidecars something else runs (a compose or Kubernetes deployment) instead of spawning them: their base URLs, e.g. `http://anfra-node:8080`. Default: unset, and anfra spawns its own. |
| `ANFRA_NODE_BIN`, `ANFRA_CANAL_BIN` | The sidecar binaries, as absolute paths, for a build that embeds none (`go build`, `make dev`): anfra-node, and anfra-canal, which runs canal-query and canal-lake. `ANFRA_CANAL_QUERY_BIN` and `ANFRA_CANAL_LAKE_BIN` name a canal-query or canal-lake built alone, run in place of anfra-canal's. Releases and `make build` embed them, and ignore these. |
| `ANFRA_CANAL_QUERY_ENV_<NAME>`, `ANFRA_CANAL_LAKE_ENV_<NAME>`, `ANFRA_NODE_ENV_<NAME>` | Set `<NAME>` in the canal-query, canal-lake or anfra-node that anfra spawns, and in no other process: `ANFRA_CANAL_QUERY_ENV_PPROF_ADDR=localhost:6061` serves canal-query's pprof there. The sidecars inherit anfra's environment otherwise, except anfra's own `ANFRA_*` and the settings each process has its own of, which they get only this way: `PPROF_ADDR`, `OTEL_SERVICE_NAME`, `OTEL_RESOURCE_ATTRIBUTES`, `GOMEMLIMIT`, `GOMAXPROCS`, `GOGC`, `NODE_OPTIONS` ([designs/sidecars.md](../designs/sidecars.md#environment)). Values anfra sets for a sidecar, such as canal-query's `SOCKET`, cannot be changed, except anfra-node's `ANFRA_PROGRAM_MEMORY_SIZE` (below). |

#### Running anfra-node (the sidecar, not anfra) yourself

A platform that runs **anfra-node** as a service, rather than letting anfra spawn it, configures it with these. They are the sidecar's own settings, read by anfra-node, not by anfra:

| Setting | Effect |
|---|---|
| `--port`, or `ANFRA_PORT` | The port to listen on. One of this or a socket (`--socket`, `ANFRA_SOCKET`) is required. |
| `ANFRA_HOST` | The address to listen on, with `--port` or `ANFRA_PORT`. Default: `0.0.0.0`. |
| `ANFRA_COMPILE_CACHE_PATH` | Where compiled programs are cached on disk. Default: `~/.anfra/compile-cache`. anfra sets it per repo for the anfra-node it spawns. |
| `ANFRA_PROGRAM_MEMORY_SIZE` | How many repos' compiled programs to keep in memory between requests: a whole number. Default: `0`, none. Size it to the repos one process serves and the memory it has. anfra sets `1` for the anfra-node it spawns, which serves one repo. |
| `ANFRA_WORKERS` | The most worker processes that run requests at once: a whole number. Each keeps its own memory. Default: half the CPU cores, at least 1. `0` runs every request in the main process, one at a time. Needs anfra-node 0.23.0 or later. |
| `ANFRA_WORKER_TIMEOUT` | How long a request may run before it is stopped, such as `5m`. Default: `2m`. A request from anfra brings its own limit, so this applies only to requests that bring none. Needs anfra-node 0.23.0 or later. |
| `ANFRA_SHUTDOWN_TIMEOUT` | How long stopping lets running requests finish, such as `30s`. Default: `2500ms`. Give the process longer than this to stop before killing it. anfra kills the anfra-node it spawns after 3 seconds, so a longer value has no effect there. Needs anfra-node 0.23.0 or later. |
| `ANFRA_AML_ENGINE` | Which engine compiles the repo's AML: `ts` or `rust`. The Rust engine is opt-in, and is faster and uses less memory. It unpacks a native library into the temp folder, so where `/tmp` is read-only or mounted `noexec`, set `TMPDIR` to a folder that is writable and allows executing files. Default: `ts`. `ANFRA_NODE_ENV_TMPDIR` moves only the temp folder of the anfra-node that anfra spawns. Needs anfra-node 0.21.0 or later. Earlier versions ignore it. |
| `LOG_LEVEL` | As below. |

#### Running canal-query and canal-lake yourself

A platform that runs **canal-query** as a service (`ANFRA_CANAL_QUERY_URL`) also runs its **canal-lake**, which keeps the query cache's results. anfra then starts no canal-lake, and never calls one. canal-query writes results to canal-lake, and reads and drops them, at the address its settings give. Run both from anfra-canal (`anfra-canal query`, `anfra-canal lake`), or from canal's own images at the releases `manifest.yml` records in `anfra_canal_services`. Configure them with the settings below. canal-query and canal-lake read these, not anfra, and anfra sets the same ones for the canal-query and canal-lake it spawns.

| Setting | On | Effect |
|---|---|---|
| `SOCKET`, or `PORT` | both | Where it listens: a Unix socket's path, or a port. Default: port 1323 for canal-query, 1324 for canal-lake. |
| `SKIP_HOLISTICS_DB=1` | canal-query | Runs canal-query without the Holistics app's database, which anfra doesn't have. |
| `ENABLE_DUCKDB_CONNECTOR=1` | canal-query | Lets it query DuckDB data sources. |
| `EXPOSE_ERROR_CAUSES=1` | canal-query | Sends anfra the cause of each failure, apart from its message, so anfra can log it ([errors](../designs/errors.md#sidecar-failures)). |
| `CANAL_LAKE_SOCKET`, or `CANAL_LAKE_HOST` and `CANAL_LAKE_PORT` | canal-query | Where its canal-lake listens. Default: `localhost:1324`. |
| `STORAGE_ROOT` | canal-lake | The folder canal-lake keeps its result files in, such as `/data/canal-lake/`. End the path with `/`, because canal-lake appends `duckdb.tmp/` to it for DuckDB's temporary files. Default: `/tmp/canal_lake/`. |
| `LAKE_READ_TIMEOUT_SECONDS` | canal-lake | The longest a read of a cached result may take, from its start to its last row sent: a `query export` from the cache must finish writing its file within it. Default: 60. anfra leaves the default for the canal-lake it spawns; raise it there with `ANFRA_CANAL_LAKE_ENV_LAKE_READ_TIMEOUT_SECONDS`. |
| `LAKE_STREAMING_READS=1` | canal-lake | Sends a cached result as DuckDB reads it, rather than reading all of it into memory first. With it, the read limit also stops a read mid-fetch. Default: off. anfra sets it for the canal-lake it spawns, so set it on yours too. |
| `DUCKDB_MAX_CONNECTIONS` | canal-lake | The most reads canal-lake serves at once, since each read holds one DuckDB connection until it ends. Default: 64. |
| `DUCKDB_MEMORY_LIMIT` | canal-lake | DuckDB's memory limit, such as `4GB`. Set it below the container's memory, so that a read too big fails on its own, rather than the kernel stopping canal-lake and every read with it. A read's result is outside this limit: without streaming reads, leave room above it for the whole results of `DUCKDB_MAX_CONNECTIONS` reads. Default: a share of the memory DuckDB detects. |
| `SHUTDOWN_GRACE_SECONDS` | canal-lake | How long canal-lake waits for its calls to finish when stopped. Default: 1200 (20 minutes). anfra sets 2 for the canal-lake it spawns. |

If several anfras write to one canal-lake storage, replicas included, give each its own namespace with `ANFRA_CACHE_QUERY_NAMESPACE`, such as `prod` or `prod/eu`. A namespace is letters, digits and `_`, with `/` between names. anfra then writes its files in that subfolder of the storage. Without a namespace, anfra writes them at the storage's top level, named by the entry numbers in its own store (`1234.parquet`), so two anfras writing there overwrite each other's results. anfra keeps the store, which lists the results, in its own folder, at `<ANFRA_HOME>/repos/<repo id>/cache/query/store.sqlite`, wherever canal-lake keeps the results. Keep the storage for as long as the store, by putting both on lasting volumes, or by deleting them together. If anfra creates a new store while the storage still holds files, it warns with their size, and leaves deleting them to you ([query-cache.md](../designs/query-cache.md#file-names)).

### `anfra serve`

| Variable | Effect |
|---|---|
| `ANFRA_SITE_URL` | The URL callers reach the server at, when it is not the one their requests name: behind a proxy that terminates TLS or serves it under a path, say `https://data.example.com/anfra`. Links the server makes (an export's) start with it. Default: unset, and a link starts with the scheme and host the caller used. |
| `TMPDIR` | Where exports' files go until their links expire (`anfra-exports-<uid>/` in it). Default: the system's temp directory, `/tmp` on Linux. Where `/tmp` is held in memory (`tmpfs`), point it at a disk for large exports. |
| `ANFRA_CONNECTION_POOL_DEFAULT_*`, `ANFRA_CONNECTION_POOL_OVERRIDE_*` | Connection pool settings for every data source ([below](#connection-pools-for-every-data-source)). |
| `ANFRA_SIDECAR_RESTART_ENABLED` | Whether `anfra serve` restarts a sidecar that exits. With `0`, the sidecar stays down until you restart `anfra serve`, and requests that need it fail at once. Default: `1`. |
| `ANFRA_SIDECAR_RESTART_MAX_ATTEMPTS` | How many attempts in a row may fail before anfra gives up on the sidecar, which then stays down until you restart `anfra serve`. An attempt has failed if the sidecar doesn't start, or exits within 30 seconds of starting. Default: `10`. |
| `ANFRA_SIDECAR_RESTART_MAX_DELAY` | The longest delay between two attempts. The delay starts at 100ms and doubles after each failed attempt, up to this. A duration of at least `100ms`, such as `10s` or `1m30s`. Default: `30s`. |
| `ANFRA_SIDECAR_RESTART_MAX_WAIT` | How long after a sidecar exits requests wait for it to come back, before they fail with `sidecar_unavailable`. `0s` makes them fail at once. A query waits at most 1 second for canal-lake, then runs uncached. A duration, such as `500ms` or `1m`. Default: `10s`. |

#### Connection pools for every data source

These variables set the [connection pool settings](#a-data-sources-connection-pool) of every data source at once:

- `ANFRA_CONNECTION_POOL_OVERRIDE_<setting>` replaces what a data source sets.
- `ANFRA_CONNECTION_POOL_DEFAULT_<setting>` applies to the data sources that don't set it themselves.

| `<setting>` | In `data_sources.yml` |
|---|---|
| `ENABLED` | `pool_enabled` |
| `MAX_TOTAL` | `pool_max_total` |
| `MAX_IDLE` | `pool_max_idle` |
| `IDLE_TIMEOUT_S` | `pool_idle_timeout_s` |
| `EVICTION_INTERVAL_S` | `pool_eviction_interval_s` |

They take the same values as in `data_sources.yml`. For example, this keeps at most 2 unused connections for each data source, whatever `data_sources.yml` says, and closes them after 10 minutes unless a data source sets its own timeout:

```sh
ANFRA_CONNECTION_POOL_OVERRIDE_MAX_IDLE=2
ANFRA_CONNECTION_POOL_DEFAULT_IDLE_TIMEOUT_S=600
```

Each setting is looked up separately: first the override, then the data source, then the default, and last anfra's own default. `anfra serve` reads the variables when it starts, and doesn't start if one has a value that isn't allowed.

They replace `ANFRA_CONNECTION_POOL_IDLE_TIMEOUT` and `ANFRA_CONNECTION_POOL_EVICTION_INTERVAL`, which only anfra 0.30.0 reads.

### Logs

`anfra logs` shows the repo's log, and `anfra logs --help` how to narrow it.

| Variable | Effect |
|---|---|
| `LOG_LEVEL` | `debug`, `info`, `warn` or `error`, case-insensitive. Default: `info`, also for any other value. anfra-node inherits it. |
| `ANFRA_LOG_STDERR` | `1`: also copy the log stream (anfra's records and the sidecars' stderr) to stderr; `0`: don't. Default: on for `anfra serve`; for any other command, only to `<ANFRA_HOME>/repos/<repo id>/logs/anfra.log`, which `anfra status` prints. On a command, it is for debugging: a program that reads a command's stderr as YAML leaves it off. |
| `ANFRA_SIDECAR_STDOUT` | `1`: pass the sidecars' stdout through. Default: discarded. |

### Serving others

| Variable | Effect |
|---|---|
| `ANFRA_RESTRICT_TO` | `using-datasets` or `using-data-app-datasets`: what `anfra serve` limits its callers to, as `--restrict-to` does ([above](#restricting-callers)). The flag, when given, wins over it. Default: unset, no restriction. |

### Errors

| Variable | Effect |
|---|---|
| `ANFRA_HIDE_ERROR_CAUSES` | `1`: hide errors' causes from clients, showing only their message. Default: causes shown, since anfra's user is usually its operator. Set it when `anfra serve` serves other people: a cause can carry SQL, database errors and paths. It hides them at the terminal too; every cause is still in `anfra.log`. |

### Profiling

| Variable | Effect |
|---|---|
| `ANFRA_PPROF_ADDR` | Under `anfra serve`, serve Go's profiling endpoints for anfra (`/debug/pprof/`, for `go tool pprof`) at this address, e.g. `localhost:6060`, apart from the server. An address it cannot listen on fails the start. Keep it on loopback: they show anfra's memory, with no authentication. Default: unset, not served. canal-query has its own: `ANFRA_CANAL_QUERY_ENV_PPROF_ADDR`, at another address. |

### Updates

See [designs/release.md](../designs/release.md#updates).

| Variable | Effect |
|---|---|
| `ANFRA_NO_UPDATE_NOTIFIER` | `1`: no update checks or notices. |
| `ANFRA_NO_APP_LOGS` | `1`: `anfra serve` writes nothing its Data Apps report from the browser (their runtime errors, console lines, which can hold their data, and mounts) to `anfra.log`. The inspect panel still lists them. |
| `ANFRA_AUTO_UPDATE` | `1`: install a newer release in the background, instead of only noticing it. |
| `CI` | When set, anfra never starts a background update check. CI systems set it. |

### Publishing and login

See [Publishing and login](publishing.md) for signing in, publishing a repo, and managing
stored credentials. The repo's publish destination is `org.url` in `.anfra/config.yml` (above).

| Variable | Effect |
|---|---|
| `BROWSER` | The program `anfra auth login` opens its sign-in link with, instead of the system's default browser. It gets the link as its only argument. |
| `ANFRA_CLOUD_URL` | Overrides the cloud servers the build offers for `anfra auth login`. An explicitly empty value disables them. One server's URL, or a `;`-separated list of `Label=URL` entries, such as `United States=https://us.example.com;Europe`, where a label alone is a server that isn't available yet. Each URL is an HTTPS origin, or HTTP on literal `127.0.0.1` or `[::1]` for local testing. See [DEVELOPMENT.md](../../DEVELOPMENT.md#cloud-login-url) for build-time configuration and URL requirements. |

### Data Apps

| Variable | Effect |
|---|---|
| `TZ` | The time zone a Data App's reader has, as an IANA name such as `Asia/Singapore` (`internal/appserve/reader.go`). Default: the machine's. |

## Development

For working on anfra itself; see [DEVELOPMENT.md](../../DEVELOPMENT.md). `make` reads these from `.env.local` (from `.env.local.example`, which `make setup` copies) and passes them to everything it runs.

**`ANFRA_DEV_REPO`:** the repo `make dev` runs `anfra serve` in, as a path, relative to the anfra checkout or absolute. Required by `make dev`; no default.

**`ANFRA_NODE_BIN`, `ANFRA_CANAL_BIN`:** the sidecars for a build from source, as above. Absolute paths, since `anfra serve` runs from inside `ANFRA_DEV_REPO`. Or set `ANFRA_NODE_URL` and `ANFRA_CANAL_QUERY_URL` to dial sidecars already running, so a rebuild doesn't respawn them.

**`ANFRA_APPSERVE_DEV_URL`:** where `make dev`'s Vite dev server serves the Data App frontend from source; `anfra serve`'s pages redirect there. A base URL. Default under `make dev`: `http://127.0.0.1:5173` (the `Makefile`); without it, `anfra serve` serves its built frontend and redirects nothing.

**`ANFRA_SERVE_URL`:** the `anfra serve` that Vite's dev server proxies `/api` and `/appserve` to. A base URL. Default: `http://127.0.0.1:7878` (`web/appserve/vite.config.ts`).

**`ANFRA_BASE_VERSION`:** the release a build from source reports itself after, as `<this>+<commit>`. Read from `manifest.yml` by the `Makefile`, which takes precedence over the environment; not set by hand.
