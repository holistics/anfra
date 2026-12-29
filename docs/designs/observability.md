# Observability

The spec for the traces anfra records. The code must follow the rules in this doc. To change what the code does, change the rule first. [Open work](#open-work) lists where the code doesn't meet the spec yet.

Observability here means the traces, metrics and logs anfra sends to a collector the user runs. **anfra sends no trace, metric or log to Holistics.** This doc doesn't cover anonymous usage stats.

| Read | For |
|---|---|
| [Command tracing](../usage/observability-and-eval/command-tracing.md), [agent tracing](../usage/observability-and-eval/agent-tracing.md) | How to use observability |
| [Configs](../usage/configs.md#observability) | Every setting, with the setting's values and default |
| [Research](../research/observability.md) | What other tools do, and the designs set aside |

## Trace flow

```mermaid
flowchart LR
  callers["Callers<br/>person · coding agent · Data App"]
  settings["Settings<br/>environment, config.local.yml, config.yml"]
  subgraph machine["Where anfra runs"]
    subgraph anfra["anfra: CLI or serve"]
      spans["Record spans<br/>command, op, query"]
      redactor["Span data redactor<br/>drops undeclared keys,<br/>and user data when<br/>the data switch is off"]
    end
    sidecars["Sidecars<br/>anfra-node · canal-query · canal-lake"]
  end
  subgraph own["The user's own endpoint"]
    collector["OpenTelemetry collector"]
    store[("Trace store<br/>such as ClickHouse")]
  end

  callers -- "command, session, task" --> spans
  settings -- "on or off, endpoint,<br/>data on or off" --> anfra
  spans --> redactor
  redactor -- "OTLP/HTTP" --> collector
  spans -. "trace id, data on or off" .-> sidecars
  sidecars -- "the sidecars' spans" --> collector
  collector --> store
```

One command makes one trace. anfra and each sidecar send spans to the same endpoint, where the trace id joins the spans into one trace.

Observability is for:

- **Agent authors, and agents:** find every call an agent made for one question, with what each call did and how each call ended.
- **App authors:** see where a slow query's time went, or where a failed query failed.
- **Self-hosters and platforms:** see anfra's work inside the platform's own traces, by the platform's tenants and users.

## Core rules

1. **anfra sends no trace to Holistics.** Observability is off until the user turns observability on. Traces then go only to the endpoint in the [settings](#settings-order).
2. **With the data switch off, no attribute declared as data leaves the machine.** Query result rows never leave, whatever the data switch says.
3. **anfra drops every attribute that isn't declared.**
4. **Observability never changes a command's answer.** If tracing can't start, anfra warns and the command still runs. Only a wrong setting stops a command.
5. **anfra's core only records traces.** Storing, showing and analysing traces is left to the user's tools.

## What anfra records

### Spans and attributes

#### Span names

| What runs | The span |
|---|---|
| A CLI command, a refused one included | `anfra <command path>`, the root of its trace. Records `process.exit.code`, and `error.type` with an error status when the exit code isn't 0. |
| An op | `anfra.op.<op>`, such as `anfra.op.core.query`, started by `apikit` so that no op can skip the span |
| An HTTP request to `serve` | The request's method and route, such as `POST /api/core.query` |
| An MCP request | `tools/call core.query`, `tools/list` and so on, under the span of the HTTP request that carries the MCP request |
| A call to a sidecar, or to an org's server | One span per call |

- **`serve`, `console` and shell completion have no root span.** Each request, and each command a console runs, is a separate trace.
- **Name a span for a step or a route, never for a value,** such as a dataset, a file or a path. The redactor doesn't change span names.
- **An op's span has an error status only when the failure is anfra's.** Every failing span has `error.type`. A command's span has an error status whenever the command fails, whoever caused the failure.
- **A span's status text is kept only when the text is a public error code or `panic`.** Any other status text is an error message, and an error message is data.

#### Attribute names

| Op | Attribute | Value |
|---|---|---|
| Every op | `anfra.op` | The op's name, such as `core.query` |
| | `error.type` | The error code, on failure |
| `query.*` | `anfra.query.id` | The query run's id, a UUIDv7 |
| | `anfra.query.kind` | `aql` or `sql` |
| | `anfra.dataset` (data) | The AQL dataset, unset for SQL |
| | `anfra.data_source` (data) | The data source's name |
| | `db.query.text` (data) | The SQL sent to the warehouse |
| | `db.system.name` | The warehouse's type, such as `postgresql` |
| | `anfra.warehouse.query_id` | The warehouse's own query id, if any |
| | `db.response.returned_rows` | Rows read from the warehouse |
| | `anfra.query.bytes_scanned` | Bytes the warehouse scanned, if the warehouse reports the number |
| `show`, `validate` | `anfra.target` (data) | The dataset, or files, asked about |
| | `anfra.problem_count` | For `validate`, the problems found |

"(data)" marks what the [data switch](#user-data) covers.

- **Name a new attribute** by OpenTelemetry's name, or W3C's, where a standard name fits. Where none fits, use `anfra.`, then the thing, then the field, in lowercase with `_` inside a word: `anfra.query.bytes_scanned`.
- **`apikit` sets the attributes every op has. The op's own code adds the op's other attributes** with `apptracing.SetAttributes`, which skips empty values. The query observer sets the query's attributes, and records each step's timing as a span event.
- **An attribute is short,** and comes from a fixed set of values where possible.
- **No units and no times.** Counts are integers. Times are span durations and the gaps between events.

#### Caller attributes

The host puts the caller in the command's context once, as `Attribution`. A span processor and a log handler (`shared/telemetry`) copy `Attribution` onto every span and log record, so no other code has to copy `Attribution`.

| `Attribution` key | Set by | On a span | On a log record |
|---|---|---|---|
| `anfra.repo.id` | The CLI and `serve` | The same key | `anfra_repo_id` |
| `gen_ai.conversation.id` | [Sessions](#sessions) | The same key, and `session.id` | `gen_ai_conversation_id` |
| `gen_ai.agent.name` | [Sessions](#sessions) | The same key | `gen_ai_agent_name` |
| A platform's own, such as `tenant.id` | The platform | The same key | In snake_case |

- **The repo's path is never recorded,** since the path often holds the user's name. anfra records the [repo id](architecture.md#state-and-config) instead.
- **The session id is the only field written under two names,** `gen_ai.conversation.id` and `session.id`, because Langfuse and Claude Code's own traces group by `session.id` alone.
- **`Attribution` never changes what a command does.** A depguard rule keeps the engine from reading `Attribution`.
- **A sidecar's spans don't carry the caller.** The trace id joins a sidecar's spans to the command.

#### Baggage

A caller can add ids to a command's spans, such as an eval's `run.id`, in W3C baggage: `BAGGAGE` for the CLI, the `baggage` header for `serve`, `_meta.baggage` for an MCP tool call.

- **An allowlist decides which baggage keys anfra records:** `ANFRA_EXPERIMENTAL_TRACE_BAGGAGE_INCLUDE`. The default allowlist holds `gen_ai.conversation.id` with agent tracing on, and is empty with agent tracing off.
- **anfra keeps a caller's key only on the spans of the caller that sent the key,** never on another caller's spans.
- **A caller can't set anfra's own keys,** except a well-formed `anfra.task.id` with agent tracing on.
- **A value is at most 128 bytes,** with no control characters.
- **`Attribution` wins over baggage** on the same key.
- **anfra records an allowed baggage key even with the data switch off,** because the caller chose to send the key. anfra also passes allowed baggage on to the sidecars.

#### User data

Every key is declared once in `shared/telemetry/keys.go`, as **data** or **metadata**. `ANFRA_EXPERIMENTAL_TRACE_DATA` decides whether spans record data: `1`, the default, or `0`.

| | Data | Metadata |
|---|---|---|
| **What** | Text from the user, or from the user's repo, warehouse, org or files: a command's arguments, dataset and file names, SQL, an op's answer, an error's message and stack | Numbers, anfra's own fixed values, and opaque ids: span names, timings, row counts, error codes, the repo id |
| **Recorded** | Only with the switch on | Always |

- **When unsure, declare a key data.** Declare a key metadata only when the key can never hold a value from the user. No later check catches a data key declared as metadata, so a reviewer checks every new `meta(...)`.
- **`telemetry.NewSpanDataRedactor` drops an undeclared key,** and lists the dropped key's name in `anfra.observability.dropped_keys`.
- **Set an attribute only through `shared/apptracing`.** The `forbidigo` lint rule refuses code that sets an attribute on a span directly.
- **One switch covers all data.** Each use of traces needs all of the data or none of the data, and a partly masked value can still leak. A user who wants finer rules sets the rules in the collector, whose `redaction` processor drops every key the user didn't list.
- **The data switch is on by default,** because replaying an agent's work and explaining a failed query need the data. The [warnings](#security-risks) tell the user when data goes to another machine.
- **A host that passes no settings gets data off,** such as a platform embedding the engine.
- **The process that runs an op decides, by that process's settings, whether the op's data is recorded.** When `serve` runs the op, `serve`'s settings apply to the op, not the CLI's settings.
- **The full error message always stays in `anfra.log`,** whose record carries the trace id.

**By default, every trace records these machine details,** even with the data switch off: the computer's name, the system user's name, the process id, the program's name and path, and the Go runtime. OpenTelemetry's resource holds these details, and the redactor doesn't check the resource. No setting removes a machine detail, but `OTEL_RESOURCE_ATTRIBUTES` can replace the value, such as `process.owner=hidden`.

#### Command input and output

A trace can hold the full input and output of a command, not only short attributes. The code and the settings call each one a **payload**.

| Input or output | Span event or attribute | On |
|---|---|---|
| A command's arguments, as given | `anfra.command.input` | The command's span |
| An op's input | `anfra.op.input` | The op's span |
| An op's answer | `anfra.op.output` | The op's span |

- **Command input and output are data,** so the data switch covers both. Each is cut at `ANFRA_EXPERIMENTAL_TRACE_PAYLOAD_LIMIT` bytes, with the cut marked.
- **Never recorded:** rows, stdin, prompt answers, a streamed answer, and a CLI-only command's answer.
- **An answer that holds rows or SQL implements `apptracing.Payloader`,** which leaves the rows and SQL out of the recorded answer.
- **No input may hold a credential** ([security](security.md)).

#### Sidecar spans

A sidecar exports straight to the collector, so anfra's redactor never sees a sidecar's spans.

- **anfra passes each sidecar the data switch's value** as `H_OTEL_DATA`, `1` or `0`, and each sidecar leaves out data when `H_OTEL_DATA` is `0`. A deployment that starts the sidecars without anfra sets `H_OTEL_DATA` on each sidecar.
- **No sidecar records SQL.** A trace holds the SQL once, on anfra's query span.
- **Classify a sidecar's keys again** whenever `manifest.yml` pins a new release.
- **Run `make test-sidecars`** after changing what anfra records, and before pinning a sidecar release. The `TestNoDataLeavesInTraces` test sends a canary value through anfra and the real sidecars, and fails if the canary value reaches an exported span with data off.

### Agent tracing

Agent tracing names the agent's session and task on what anfra records. Agent tracing nests anfra's spans in the agent's own trace when the agent passes a trace to anfra.

- **anfra never guesses a session or a task.** The caller names both. anfra creates no session id, and keeps no session or task between commands.

#### On/off switch

- **Agent tracing is off by default,** and has a switch of its own: `ANFRA_EXPERIMENTAL_AGENT_TRACING` or `experimental.observability.agent_tracing`. Agent tracing also stays off while observability is off. A user who wants to see what commands do hasn't asked anfra to track an agent's work.
- **With agent tracing off, anfra records no session or task** from the environment, `--task`, `_meta` or the default baggage. anfra still uses what the user or the host sets explicitly: the baggage keys on the user's allowlist, a platform's `Attribution`, and `TRACEPARENT`.
- **With agent tracing off, anfra doesn't tell the agent about tasks,** so the agent makes no extra call.
- **anfra refuses a malformed `--task` with agent tracing on or off,** so turning agent tracing on never makes a working command fail.

#### Sessions

A **session** is the calls made for one piece of work, usually one agent session. The session id comes from the agent, or from whoever launched the agent. anfra looks in the places below, in order, and uses the first session id anfra finds:

| | The CLI | `serve` and MCP, on each call |
|---|---|---|
| 1 | A known agent's variable | A known agent's `_meta` key |
| 2 | `ANFRA_SESSION_ID` | |
| 3 | `gen_ai.conversation.id` in `BAGGAGE` | `gen_ai.conversation.id` in the call's baggage |

| Known agent | Variable | `_meta` key |
|---|---|---|
| Claude Code | `CLAUDE_CODE_SESSION_ID` | |
| Codex CLI | `CODEX_SESSION_ID` | `sessionId` |
| OpenCode | `OPENCODE_SESSION_ID` | |
| Goose | `AGENT_SESSION_ID` | `agent-session-id` |

- **Add an agent as one entry in `internal/agentsession`,** after checking that a command run by the agent receives the agent's session id.
- **`serve` never reads a session id from `serve`'s own environment.** `serve` answers many callers, and one agent's session may have started `serve`.
- **anfra doesn't interpret a session id.** A session id over 128 bytes, or with control characters, counts as missing.
- **A session is many traces, one per command.** anfra doesn't record when a session starts or ends.
- **A command passes the session id on in baggage,** so `serve` and the sidecars record the session id too.

#### Tasks

A **task** is the agent's work on one user message that asks for data, or on a part of the message. The agent marks a task with these commands:

```sh
anfra experimental observability task start "<the user's message>"          # prints t_7f3a91c0d2e4
anfra experimental observability task start "<the subagent's part>" --parent <id>   # a subagent's task
anfra query --task <id> …
anfra experimental observability task note --task <id> --kind summary "<the answer>"
```

- **A command belongs to a task only when the command carries the task's id.** Time never decides a command's task, since subagents' commands overlap.
- **A task has no end and no outcome.** An agent forgets to end tasks, and an agent that reports an outcome grades the agent's own work.
- **anfra creates the task id:** `t_` and 12 lowercase hex digits. anfra refuses a task id in any other form.
- **`--task` is a flag on every command, and `task` an argument on every MCP tool.** A variable before the command would stop an agent's permission rules from matching.
- **A goal and a note's text are data.** A task id and a note's kind are metadata.
- **`anfra version --skills` tells the agent about tasks,** in `instructions`, only while observability and agent tracing are on. `AGENTS.md` doesn't mention tasks, because everyone on the repo shares `AGENTS.md`, while each user sets the agent tracing switch separately.

## How traces are delivered

### Turning observability on

- **One switch turns observability on:** `ANFRA_EXPERIMENTAL_OBSERVABILITY=1` or `experimental.observability.enabled: true`. The switch is off by default.
- **An endpoint alone turns nothing on.** The user may have set `OTEL_EXPORTER_OTLP_ENDPOINT` for another tool.
- **With the switch on and no endpoint, every command warns that nothing is recorded.** anfra has no default endpoint, since each repo's local stack has ports of its own.
- **With the switch off, anfra and the sidecars anfra starts export nothing,** except a sidecar the user gave an endpoint with the sidecar's own prefix. Each span still gets an id, which log records carry.

### Sending spans

- **The user sets the endpoint once,** and anfra passes the endpoint to every sidecar anfra starts. If the user sets an endpoint for one sidecar, with the sidecar's `ANFRA_*_ENV_` prefix, that sidecar uses the prefixed endpoint.
- **Export over OTLP/HTTP only.** Most backends take OTLP/HTTP. A backend that takes only gRPC is reached through a collector. With `OTEL_EXPORTER_OTLP_PROTOCOL=grpc`, anfra warns and uses HTTP.
- **On exit, a command waits at most 2 seconds to send the last spans.** The timeout of one export stays under 2 seconds.

#### One trace across processes

- **The `traceparent` header carries the trace** on each call to a sidecar, from canal-query to canal-lake, and from the CLI to `serve`. A call to an org's server carries no `traceparent`, since the trace belongs to the user.
- **Never pass the trace by changing anfra's environment,** because every goroutine shares the environment. A process that outlives the call, such as a sidecar, starts with no `TRACEPARENT`, `TRACESTATE` or `BAGGAGE`.
- **Whose trace is continued:** the CLI continues the trace in the `TRACEPARENT` environment variable. `serve` continues a caller's trace only when `serve` listens on loopback. When `serve` listens on any other address, `serve` links to the caller's trace instead.
- **Sampling follows a continued trace.** A command with no caller's trace is always recorded.

### Settings order

For each setting, the first layer that sets a value wins:

| | Layer | For |
|---|---|---|
| 1 | Environment variables | The default: a person's own tracing, or a deployment (a container, a service, CI) |
| 2 | `experimental.observability` in `.anfra/config.local.yml` | One person's override for one repo, which also reaches agents that don't get the person's variables |
| 3 | `experimental.observability` in `.anfra/config.yml` | Tracing a team's members |

- **`config.local.yml` and `config.yml` take the same keys.** Each key stands for one environment variable, and applies when the environment doesn't set the variable.
- **Reading a settings file never changes anfra's own environment.** The whole process shares the environment, and every program anfra starts inherits the environment, a key in `headers` included. anfra passes the settings to the exporter, and gives each sidecar only the variables the sidecar needs (`SidecarTraceEnv`).
- **Settings are per repo.** A sample repo can record data while a repo on a production warehouse leaves data out.
- **anfra sends `headers` only to the endpoint set in the same file as the `headers`,** since `headers` can hold a backend's key. anfra warns when anfra doesn't send the `headers` in `config.local.yml`.
- **A team's collector stays inside the team's network,** such as behind a VPN. anfra has no sign-in to a collector beyond `headers`, and a key in a committed `config.yml` isn't secret.
- **anfra refuses a wrong value or an unknown key,** and the error names the file and line.
- **The `experimental.observability` section sets up the running anfra process, not the repo.** anfra never compares the section with an org's settings, and a platform ignores the section.
- **`serve` reads the settings and the approval when `serve` starts,** so a changed setting or approval applies after `serve` restarts.
- **`.env` can't set observability.** `.env` holds only the values `data_sources.yml` refers to.
- **`anfra status` shows each setting's value and what set the value.** The `state` field is `off`, `on`, or `failing` when the endpoint refuses connections.

#### Approving an endpoint

```
The user or an agent runs any anfra command
        │
        ▼
Is observability turned on? ── no ──► tracing is off
        │ yes
        ▼
Is the endpoint set in the environment variables? ── yes ──► send traces
        │ no
        ▼
Does config.local.yml or config.yml set one? ── no ──► warn that nothing is recorded
        │ yes (config.local.yml wins)
        ▼
Is it on this machine (localhost)? ── yes ──► send traces
        │ no
        ▼
Did the user already allow this endpoint? ── yes ──► send traces
        │ no
        ▼
The command still runs, sends nothing, and warns the user to run `allow <addr>`
(no warning if the user refused)
```

- **anfra sends nothing to an endpoint that a settings file sets on another machine, until the user allows the endpoint.** Other people write `config.yml`, and an agent can write `config.yml` or `config.local.yml`, so the endpoint may not be the user's choice.
- **No approval is needed** for an endpoint from the environment, or on this machine (loopback).
- **The user answers `anfra experimental observability allow <addr>` in a terminal.** `<addr>` must name the endpoint the settings files set, so the user approves the endpoint the user typed. The command still asks yes or no, has no flag that answers, and fails without a terminal, because the answer is the user's and not an agent's.
- **An endpoint's host holds only letters, digits, `.`, `-`, `_` and a port, or an IP address.** The warning puts the host in a command the user copies, so a repo must not be able to put shell syntax in the host.
- **An approval covers one endpoint, and whether the traces hold user data.** anfra asks again when the endpoint changes, or when the data switch turns on after the user allowed traces without data.
- **anfra keeps the answer in `<ANFRA_HOME>/repos/<repo id>/observability/decision.json`,** outside the repo, so a repo can't approve the repo's own endpoint.
- **Until the user answers, every command runs, and warns.** After a refusal, only `anfra status` mentions the endpoint.

### Local ClickHouse stack

An OpenTelemetry collector and ClickHouse, for a user who has no tracing tool.

- **anfra writes the compose file, and the user runs it.** `anfra experimental observability init` starts nothing and doesn't set the endpoint: an endpoint with no running stack slows every command.
- **One stack per repo,** in `<ANFRA_HOME>/repos/<repo id>/observability/`. anfra writes no stack file in the repo.
- **The compose file is embedded in the anfra binary,** so the compose file matches the anfra version that wrote the file. anfra never overwrites a `compose.yaml` that anfra didn't write.
- **Ports are picked once and kept,** and listen on `127.0.0.1` only.
- **Traces are kept for 72 hours.**
- **CI starts the stack and checks that a span reaches ClickHouse** (`TestTheStackRecordsASpan`).

#### Querying traces through anfra

anfra has no trace viewer. ClickHouse is a data source like any other, `anfra_traces`, read with a model and AQL. The model and the AQL ship in a sample repo, `holistics/anfra-sample-traces`, and need no change to anfra's core. The sample repo's [first content](../implementations/observability-trace-sample.md) is written.

## Security risks

| Risk | What anfra does |
|---|---|
| **A repo or an agent sends a user's traces to an endpoint the user didn't choose,** through `config.yml` or `config.local.yml`. | anfra sends nothing to the endpoint until the user [allows the endpoint](#approving-an-endpoint). |
| **An agent gets past the approval,** by faking a terminal, editing `decision.json`, or setting the environment variable. | **Not handled by anfra.** An agent that runs commands as the user can do whatever the user can, with or without anfra. The agent's sandbox must limit which hosts the agent reaches. `anfra status` shows the endpoint, and what set the endpoint. |
| **Data goes to another machine without the user knowing.** | `allow` says whether the traces hold user data. For an endpoint from the environment, every command warns when the data switch is on by default or from `config.yml` and the endpoint isn't loopback. Every command also warns when the endpoint is plain `http://` outside the user's network. `anfra status` shows what set the data switch and the endpoint. |
| **A new attribute leaks data.** | Undeclared keys are [dropped](#user-data), and reviewers check each `meta(...)`. |
| **A secret is passed as a flag.** | anfra doesn't detect the secret, and records arguments as given. So no anfra flag may take a secret. |
| **A backend's key reaches another endpoint.** | anfra sends `headers` only to the endpoint set in the same file. |
| **A remote caller fakes a session or trace.** | `serve` links to a remote caller's trace, and doesn't continue the trace. A session id is a label, never proof of who the caller is. A platform names the caller in `Attribution`, from the platform's own sign-in. |
| **A trace names the user's computer and system user.** | **Accepted.** The [machine details](#user-data) are recorded even with the data switch off, so that a shared backend can tell machines apart. A user can override each with `OTEL_RESOURCE_ATTRIBUTES`. |

## Experimental status

- **Observability is experimental.** The command, settings, span names and attributes may change in a minor release, noted in the changelog. The names say so: `anfra experimental observability`, `experimental.observability`, `ANFRA_EXPERIMENTAL_*`. When observability becomes stable, the experimental names keep working for one more release.
- **Users read "observability"** in commands, settings, warnings and docs, since in a CLI "telemetry" reads as data sent to the CLI's maker. The Go packages that record are named `telemetry`.

## Open work

### Where the code doesn't meet the spec

- [ ] **canal-query and canal-lake don't export to the user's endpoint.** The release anfra pins exports over gRPC only, so anfra turns off export in canal-query and canal-lake unless the user sets an endpoint for the sidecar. To meet the spec, canal-query and canal-lake must export over OTLP/HTTP and send the last spans when stopping, and anfra must then pass the user's endpoint to both sidecars.
- [ ] **The sidecars don't fully apply `H_OTEL_DATA`.** With data off:
  - anfra-node still records a failed call's message and stack, and `h.fqn`.
  - canal-query, once canal-query exports, would record raw errors, a result's column names and types, and MySQL's SQL. canal-lake would record raw errors.
- [ ] **anfra-node 0.15.0's keys aren't classified,** `h.git_repo` and `h.git_sha` among them, nor are canal-lake's.
- [ ] **`TestNoDataLeavesInTraces` doesn't check canal-query's spans,** and the registry test doesn't record a query or a `serve` request.

### To build

- [ ] **P1: requiring a session.** With `ANFRA_EXPERIMENTAL_REQUIRE_SESSION=1`, a command without a session id fails before the command runs, with `session_required` (scope `client`), so an eval doesn't lose calls. The host checks for the session id, never the engine. Data App pages, `--help` and `anfra version` are exempt.
- [ ] **P1: the trace sample:** the sample's repo, Data App, wiki and CI, `anfra init --example traces`, and how an agent learns to read traces.
- [ ] **P1: metrics.** A meter provider, exported only with an endpoint, with counts and latency per op, never labelled by session. **Decide** names and temporality.
- [ ] **P1: logs.** The collector reads `anfra.log` with `filelog`. **Decide** whether `filelog` is the only way logs reach the collector.
- [ ] **P1: platforms.** A test that a platform's `Attribution` reaches spans and logs. **Decide** whether the query observer takes more than one listener.
- [ ] **P2: Data Apps.** The SDK sends a session id per page load, and a `traceparent`.
- [ ] **P2: Codex's subagents.** Record `CODEX_THREAD_ID` and `_meta.threadId` as `agent.thread.id`.
- [ ] **P2: the console** creates one session id for the commands it runs. **Decide** first, because anfra otherwise [creates no session id](#agent-tracing).
- [ ] **P3: gRPC export,** if users ask.
- [ ] **Docs:** `gen_ai_conversation_id` and `gen_ai_agent_name` in [logs](logs.md), and `credentials.json` and `agents-check.json` in [architecture](architecture.md)'s `<ANFRA_HOME>` tree.

### TODO (AI-generated not yet checked)

Findings of an AI review of the code. Nobody has confirmed the findings, so check a finding against the code before working on the finding.

**Cleanup.** No user sees a difference.

- [ ] **One table for every trace setting,** with each setting's variable, default and parser. `Resolve`, `Validate` and `anfra status` loop over the table. The code now spells out each setting separately in `shared/telemetry/settings.go`, `internal/command/context.go` and `cmd/anfra/telemetry.go`. Build the table before adding a setting. The table changes `anfra status`'s answer.
- [ ] **Move the `observability` section of `anfra status`** (`observabilityInfo`, `dataInfo`, `baggageInfo`) out of `cmd/anfra/telemetry.go`, next to `status`.
- [ ] **One import name for `shared/telemetry`.** Some files import `shared/telemetry` as `caller`, the rest as `telemetry`.
- [ ] **One check for "is this a repo":** `cmd/anfra/observability.go` and `cmd/anfra/agent.go` each look for `.anfra` with separate code. Use `repo.Local.IsRepo()`.

**Only when needed.** Each item starts with the event that makes the item worth doing.

- [ ] **Someone wants SQL recorded but not inputs:** give each key a data class, after the table of settings above.
- [ ] **Someone needs gRPC, metrics or logs** ([to build](#to-build)): consider building the exporters with OpenTelemetry's `autoexport`, which reads the standard variables.
- [ ] **anfra gains a sampling ratio:** the task ops take a span that isn't recording to mean observability is off. Make the task ops check whether an endpoint is set instead.
- [ ] **Another module needs to declare a key:** export `Declare` from `shared/telemetry`.
- [ ] **Someone turns agent tracing off and doesn't restart `anfra serve`:** the CLI forwards `task start` and `task note` to the server, which keeps the agent tracing setting from when the server started, so the server still records the task and the note. Add `task start` and `task note` to `cliLocal` (`cmd/anfra/commands.go`), so the CLI runs both commands by the current setting.
- [ ] **The local stack gains a service:** key the stack's ports by service, not in a fixed struct.
