# Command tracing

> **Experimental.** The `anfra experimental observability` command, its `ANFRA_EXPERIMENTAL_TRACE_*` settings, the `observability` section of `anfra status`, and what a trace records may change in a minor release. The changelog says when they do.

anfra can record what each command does, so you or your agent can look back at it: each command's steps and how long each took, what it asked for and got back, and each query's SQL and row count ([what a trace holds](#what-a-trace-holds)). The records are yours, not usage tracking by the developers of anfra or Holistics. They go to the endpoint you choose, and nothing is sent to the internet unless you set an endpoint there.

Today anfra records traces. Metrics and logs are planned, sent to the same place. anfra has no dashboards or alerts of its own: the records are OpenTelemetry traces, so any tool that reads OpenTelemetry can show them. If you don't have one, anfra gives you a local observability stack to run with Docker.

## The local observability stack

The local observability stack is two containers that receive a repo's traces and keep them. Each repo has its own, so the stacks of several repos run side by side, and one repo's traces never mix with another's.

| Container | What it does |
|---|---|
| An OpenTelemetry collector | Receives traces from anfra and the processes it starts, over OTLP/HTTP (usually port 4318) or OTLP/gRPC (usually 4317), and writes them to ClickHouse. |
| ClickHouse | A database that keeps the traces, in the table `otel_traces` of the database `anfra_traces`. |

**What it keeps.** Each command's trace is a tree of spans: the command, the op it ran, each call to anfra's sidecars, and the steps of a query. Each span has:

- its name, when it started and how long it took;
- whether it failed, and the error's code;
- what anfra knows about it: the op's name, and for a query its warehouse type and row count;
- your data, unless you [turn it off](#what-a-trace-holds): what the command asked for, the SQL it ran, what came back, and an error's message.

Query rows are never kept.

**For how long.** Three days. Then ClickHouse deletes them.

**Where.** In a Docker volume of the repo's stack, `anfra-observability-<repo id>_clickhouse-data`, not in `~/.anfra`. Deleting `~/.anfra` leaves it behind; the compose file's comments say how to remove it.

## Turn observability on

Three steps, in the repo's folder: write the repo's local observability stack's compose file, start the stack, and point the repo at it.

```sh
anfra experimental observability init
```

This writes the stack's compose file to the repo's folder in anfra's own, `~/.anfra/repos/<repo id>/observability/compose.yaml`, for this anfra version. Nothing is written in the repo. It starts nothing and changes no setting. Its hints give the file's path and what to do next.

```sh
docker compose -f ~/.anfra/repos/<repo id>/observability/compose.yaml up -d
```

This starts the stack. The first time, Docker downloads its images, which takes a minute. Docker starts the stack again whenever Docker itself starts, for example after a restart.

Then turn observability on, and set the endpoint from init's hints, in the environment you run anfra or your agent from:

```sh
export ANFRA_EXPERIMENTAL_OBSERVABILITY=1
export OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318
```

Every anfra command started from there is recorded, including the commands an agent runs. For `anfra serve`, set both before you start the server.

Both are needed. An endpoint alone turns nothing on, since `OTEL_EXPORTER_OTLP_ENDPOINT` may be set for another tool. With observability on and no endpoint, anfra warns that nothing is recorded.

The variables don't reach an agent started elsewhere, such as from an IDE, and they apply to every repo you use from that shell. To record every command in one repo, whatever starts it, set both in the repo's `.anfra/config.local.yml` instead (create it if it isn't there):

```yaml
# .anfra/config.local.yml
experimental:
  observability:
    enabled: true
    endpoint: http://localhost:4318
```

The file is yours: `anfra init` git-ignores it. A running `anfra serve` reads it when it starts, so restart it.

To check where anfra records, run `anfra status`. Its `observability` section shows the state (`off`, `on`, or `failing` when the endpoint doesn't accept connections), the endpoint, and what set it, and [what a trace holds](#what-a-trace-holds), each setting with what set it.

### Ports

The stack listens on this machine only. The first time init runs in a repo, it picks the usual ports, 4318 and 4317 for the collector and 8123 and 9000 for ClickHouse, or the next free ones when another program or another repo's stack holds them. They are written in the compose file, and init keeps them when it runs again, so the endpoint stays the same after an upgrade. Init's hint gives the endpoint with the collector's port.

## What a trace holds

A trace holds what anfra knows, such as each step's name and timing, whether it failed and its error code, and counts such as the rows read. By default it also holds your data, so you or your agent can see what each command did:

- what each command asked for: its arguments (`anfra.command.input`) and its op's input (`anfra.op.input`), and the names of the dataset, data source and files it ran on;
- the SQL anfra sends to the warehouse (`db.query.text`);
- what came back: an op's answer (`anfra.op.output`) and a result's columns;
- an error's message and stack.

To leave your data out, set `ANFRA_EXPERIMENTAL_TRACE_DATA=0` in the environment, or `data` beside the endpoint in a settings file:

```yaml
experimental:
  observability:
    enabled: true
    endpoint: http://localhost:4318
    data: false
```

- **A query's rows are never recorded,** whatever you set.
- **Your data can include personal data,** such as an email in a filter, a SQL literal or an error message. anfra doesn't mask it.
- **With data off, a failed step keeps its error code,** not its message. The full message is always in `anfra.log`.
- **Each input, answer and query is cut at 16 KiB,** or at `payload_limit` bytes, and marked when cut (`anfra.payload.truncated`).
- **`anfra.observability.dropped_keys` lists attributes anfra left out of a span,** because it doesn't know whether they hold your data. Their values never leave your machine. A span with it is a bug in anfra, so please report the names it lists.

**When traces go to another machine,** you choose first. For an endpoint in a settings file, [`allow`](#allow-the-endpoint) says whether traces hold your data before you answer. For one in the environment, anfra warns on every command while data is on by default or by the repo's `config.yml`, until you set `ANFRA_EXPERIMENTAL_TRACE_DATA` to `0` or `1`. It also warns when traces go over plain `http://` to a machine outside your own network. This machine, a private address, and a name without a dot, such as the stack's collector on its Docker network, count as your own network. `anfra status` says so too, if a settings file set the endpoint, or if data is on.

For finer rules, such as masking emails or keeping only the attributes you list, use your collector's `redaction` processor. The local observability stack's compose file has a commented-out example, in its collector's configuration.

With `anfra serve` running, commands run on the server, so its settings apply: restart it after you change the file. [Configs](../configs.md#observability) lists every setting.

## Trace an agent's work

To see every command a coding agent ran for one piece of work, grouped by the agent's session, see [agent tracing](agent-tracing.md). It works on top of the command tracing set up here, and is off until you [turn it on](agent-tracing.md#turn-it-on).

## Record to a tool you already use

Skip the local observability stack, turn observability on, and set the endpoint to an OpenTelemetry collector or tool you already have (Jaeger, Langfuse, Honeycomb):

```sh
export ANFRA_EXPERIMENTAL_OBSERVABILITY=1
export OTEL_EXPORTER_OTLP_ENDPOINT=https://otel.example.com:4318
```

Give the base URL of its OTLP/HTTP endpoint. anfra adds `/v1/traces` itself.

To set it for one repo, use a settings file, as [above](#turn-observability-on). The environment wins over the file ([configs](../configs.md#observability)).

anfra sends traces over HTTP only. To reach a backend that takes only gRPC, run a collector between the two: it receives HTTP from anfra and exports gRPC.

### Allow the endpoint

When a settings file sets an endpoint on another machine, allow it once, in a terminal, naming the endpoint's host as anfra's warning does:

```sh
anfra experimental observability allow otel.example.com:4318
```

It asks you to confirm. Until you do, commands run as usual, with a warning, and send nothing. So neither a repo you clone nor an agent that edits your settings chooses where your traces go. anfra asks again if the endpoint changes, or if traces would start to hold your data. To change your answer, run it again.

- **An endpoint on this machine, or in the environment, needs no approval.** In a container, a service or CI, where nobody can answer, set `OTEL_EXPORTER_OTLP_ENDPOINT` in the environment.
- **It can't stop an agent set on getting around it,** since an agent that runs commands as you can do what you can. For that, run your agent in a sandbox that limits the hosts it reaches.

### Share one endpoint with your team

To trace your team members' commands, turn it on and commit the endpoint in `.anfra/config.yml`:

```yaml
# .anfra/config.yml
experimental:
  observability:
    enabled: true
    endpoint: http://10.0.0.5:4318
```

Each member then [allows it](#allow-the-endpoint) once.

- **Keep the collector inside your network,** reachable over a VPN only. An OpenTelemetry collector accepts traces from anyone who reaches it unless you set up authentication, so don't expose it to the internet.
- **Traces hold each member's data,** unless you also set `data: false`.
- **To opt out,** a member refuses the endpoint, or sets `enabled: false` in their own `config.local.yml`. To send traces elsewhere, they set another endpoint there.
- **Everyone needs an anfra that has observability,** because an older one refuses a `config.yml` with a section it doesn't know.

### A backend that needs a key

Most hosted backends need an API key or token. Set it in the environment, beside the endpoint:

```sh
export OTEL_EXPORTER_OTLP_HEADERS=x-honeycomb-team=YOUR_KEY
```

Or under `headers`, beside the endpoint in `.anfra/config.local.yml`:

```yaml
experimental:
  observability:
    enabled: true
    endpoint: https://otel.example.com:4318
    headers:
      x-honeycomb-team: YOUR_KEY
```

anfra sends these headers with every export, and passes them to the processes it starts. Your backend's docs give the header's name.

`config.local.yml` is git-ignored, as `.anfra/data_sources.yml` is, which holds your warehouse's credentials. It is plain text that your agents can read. Never put a key in `config.yml`, which is committed. For `anfra serve`, restart the server after you set either.

## In a container

anfra's Docker image can't run Docker, so start the repo's stack on the host. With anfra installed there, run `anfra experimental observability init` in the repo, and start the file its hint names. The compose file's `name:` is the stack's network, `anfra-observability-<repo id>`.

Then join anfra's container to that network, and point it at the collector there. Inside a container, `localhost` is the container itself. Set both variables in the container's environment, which wins over your settings file and its `localhost` endpoint.

```sh
docker run --network anfra-observability-<repo id> \
  -e ANFRA_EXPERIMENTAL_OBSERVABILITY=1 -e OTEL_EXPORTER_OTLP_ENDPOINT=http://otel-collector:4318 \
  -p 7878:7878 -v "$PWD:/repo" ghcr.io/holistics/anfra
```
