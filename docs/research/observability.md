# Observability: research and designs set aside

What the [observability spec](../designs/observability.md) was decided from. It is background, not rules: where the two differ, the spec wins.

These notes are pointers to check before building, not decisions. They were gathered in November 2026, and these products change quickly.

## Agent tracing platforms

All the platforms below accept OpenTelemetry. They differ in how they group spans into a session, and in which attribute they read for it.

| Platform | Accepts | Groups a session by | Self-hosted | Notes for anfra |
|---|---|---|---|---|
| **Langfuse** | OTLP over HTTP only, at `/api/public/otel` | `session.id` or `langfuse.session.id`. The docs disagree on whether it must be on the root span or on every span. | Yes, open source. Postgres, ClickHouse, Redis and object storage. | Closest to the proposed stack, since it stores traces in ClickHouse too. It refuses gRPC, which canal-query used to export only. |
| **Arize Phoenix** (OpenInference conventions) | OTLP over HTTP (port 6006) and gRPC (4317) | `session.id`. For spans in OpenTelemetry's GenAI conventions, `gen_ai.conversation.id`. | Yes, open source. | Converts GenAI-convention spans to its own, so either attribute works. |
| **LangSmith** | OpenTelemetry ingestion | Threads. How OTLP spans map to them wasn't confirmed. | Enterprise contract only. | Tied closely to LangChain. |
| **Braintrust, Opik (Comet), MLflow, Laminar** | OpenTelemetry ingestion, by their own accounts | Not checked. | Opik and MLflow are open source. | Mostly evaluation-first. Details came from vendor articles only. |
| **General backends** (Honeycomb, Dash0, SigNoz, Grafana) | OTLP | Any attribute the user queries by. Honeycomb's agent docs follow `gen_ai.conversation.id`. | Varies. | Treat agent spans as ordinary spans. |

What this means for the design:

- **The session is both `gen_ai.conversation.id` and `session.id`.** Phoenix and Honeycomb read the first, the GenAI conventions' name. Langfuse and Claude Code's own telemetry read the second, so writing both joins anfra's spans with theirs without a collector rule. Put it on every span, not only the root, because the platforms disagree on which they read.
- **Export over HTTP everywhere.** At least one major platform refuses gRPC. That is one reason canal-query gains OTLP/HTTP ([one trace across processes](../designs/observability.md#one-trace-across-processes)).
- **ClickHouse is a common choice.** Langfuse, ClickStack and the collector's exporter all store traces in ClickHouse. The proposed compose stack doesn't lock anyone in, because every platform above reads the same OTLP.

## Coding agents that trace themselves

Claude Code exports traces, behind `CLAUDE_CODE_ENABLE_TELEMETRY=1` and `CLAUDE_CODE_ENHANCED_TELEMETRY_BETA=1`. Its spans form this tree:

```text
claude_code.interaction        one per user prompt
├── claude_code.llm_request
└── claude_code.tool           one per tool call
    ├── claude_code.tool.blocked_on_user
    └── claude_code.tool.execution
```

- Every span carries `session.id`.
- **Bash commands inherit `TRACEPARENT`,** the W3C trace context of the tool call's span. A program that reads it can put its spans under the tool call. This is what [joining the agent's own trace](../designs/observability.md#sessions) relies on. Claude Code sends it only when it talks to Anthropic's API directly, unless `CLAUDE_CODE_PROPAGATE_TRACEPARENT=1` is set.
- **Prompts, tool inputs and tool output are redacted by default.** `OTEL_LOG_USER_PROMPTS`, `OTEL_LOG_TOOL_DETAILS` and `OTEL_LOG_TOOL_CONTENT` turn them on. That is the same shape as anfra's [data settings](../designs/observability.md#user-data): what the user typed is off by default, one switch per kind of content.
- **Claude Code passes its session id to the commands it runs:** `CLAUDE_CODE_SESSION_ID`, in Bash and PowerShell commands, hooks and stdio MCP servers. It matches the `session_id` its hooks receive, and changes on `/clear`. `CLAUDECODE=1` marks any process Claude Code started. Exports don't persist between Bash calls ([env vars](https://code.claude.com/docs/en/env-vars), [tools reference](https://code.claude.com/docs/en/tools-reference)).

## What coding agents expose

Checked in November 2026: in the source of the open-source agents (their main branches), and in the official docs of the others. **Unverified** marks what came only from forums, third-party pages or tests. These change with every release, so the table in [the interface](../designs/observability.md#sessions) needs re-checking from time to time.

| Agent | Session id in a command's environment | Agent marker | On an MCP call | Hooks get the session id | OpenTelemetry session attribute | `export` persists |
|---|---|---|---|---|---|---|
| Claude Code | `CLAUDE_CODE_SESSION_ID` | `CLAUDECODE=1`, `AI_AGENT` | Same variable, for stdio servers. `traceparent` on HTTP MCP requests | `session_id` | `session.id` | No |
| Codex CLI | `CODEX_SESSION_ID` (root session), `CODEX_THREAD_ID`, `CODEX_TOOL_CALL_ID` | `CODEX_VERSION` | `_meta.sessionId`, `threadId`, `callId`, `traceparent` | `session_id` | `conversation.id` | Probably not |
| Gemini CLI | None | `GEMINI_CLI=1` | None | `session_id`, `GEMINI_SESSION_ID` | `session.id`, `gen_ai.conversation.id` | No |
| Copilot CLI (1.0.63) | `COPILOT_AGENT_SESSION_ID`, found in code, not in docs | `COPILOT_CLI=1` | Unknown | `sessionId` | `gen_ai.conversation.id` | Probably yes |
| VS Code agent mode | None | `AI_AGENT=github_copilot_vscode_agent`, `COPILOT_AGENT=1` | Not documented | Not documented | `gen_ai.conversation.id` | Probably yes |
| Cursor | Unverified: `CURSOR_AGENT=1`. A `CURSOR_CONVERSATION_ID` is claimed by one third party and denied in a forum thread | Unverified | Not documented | `conversation_id` | No trace export | Unknown |
| OpenCode | `OPENCODE_SESSION_ID` | `OPENCODE=1`, `AGENT=1`, `AI_AGENT=opencode` | None | Plugins can set a command's env | `session.id` | Not checked |
| Goose | `AGENT_SESSION_ID` | `AGENT=goose`, on some commands only | `_meta["agent-session-id"]`, and `AGENT_SESSION_ID` for stdio servers | `session_id` | `session.id` | Not checked |
| Kiro | Unverified: `KIRO_SESSION_ID` | Unverified: `TERM_PROGRAM=kiro` | Not documented | `session_id` | None found | Not checked |
| Cline | None | `CLINE_ACTIVE=true` | None | `taskId` | A `ulid` property | Not checked |
| Windsurf | None documented | None documented | Not documented | `trajectory_id`, `execution_id` | None found | Not checked |
| Continue | None | None | None | `session_id` | Metrics only | Not checked |
| Amp | None documented. Commits get an `Amp-Thread-ID` trailer | None documented | Not documented | `thread.id`, in plugin events | None documented | Not checked |
| Zed | None | `ZED_TERM=true`, set in every Zed terminal | None | No hooks | None | Not checked |
| Aider | None | None | No MCP | No hooks | None | Not checked |

What this shows:

- **No standard name exists for an agent's session id.** Each agent uses its own variable, so anfra needs a table. Goose's `AGENT_SESSION_ID` sounds generic, but no other agent sets it.
- **`AI_AGENT` is the one marker that is spreading.** VS Code calls it the cross-vendor standard, and Claude Code, OpenCode, glab, GitLab Duo, the Slack CLI and Vercel's `detect-agent` set or read it.
- **Only Claude Code lets a hook set a variable for later commands.** Its `SessionStart` hook can write exports to `CLAUDE_ENV_FILE`, a script Claude Code runs before each Bash command ([env vars](https://code.claude.com/docs/en/env-vars)). Claude Code already exposes its session id, so anfra doesn't need it. Cursor's `sessionStart` hook can return `env`, but that reaches only later hooks. So a hook can't fill the gap for the agents that expose nothing.
- **MCP standardised trace context, not sessions.** SEP-414 puts `traceparent`, `tracestate` and `baggage` in `_meta`. No proposal covers a session or conversation id, and SEP-2567 removed `Mcp-Session-Id`. Codex's `_meta.sessionId` and Goose's `_meta["agent-session-id"]` are each their own.
- **Few agents pass trace context to their children.** OpenTelemetry's spec for `TRACEPARENT` in the environment is a release candidate, and only Claude Code is known to set it on its commands. Codex reads it from its own environment, as a child would.

Sources: [Codex](https://github.com/openai/codex) (`codex-rs/protocol/src/shell_environment.rs`, `core/src/exec_env.rs`, `core/src/mcp_tool_call.rs`), [Gemini CLI](https://github.com/google-gemini/gemini-cli) (`packages/core/src/services/shellExecutionService.ts`, `hooks/hookRunner.ts`), [Copilot CLI hooks](https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-hooks-reference), [Copilot OpenTelemetry](https://docs.github.com/en/copilot/reference/enterprise-administrators/opentelemetry-reference), [VS Code `aiAgentEnv.ts`](https://github.com/microsoft/vscode/blob/main/src/vs/platform/chat/common/aiAgentEnv.ts), [VS Code issue 311734](https://github.com/microsoft/vscode/issues/311734), [Cursor hooks](https://cursor.com/docs/agent/hooks), [Cursor forum: conversation id](https://forum.cursor.com/t/cursor-conversation-id-through-environment-variables/160346), [OpenCode](https://github.com/sst/opencode), [Goose](https://github.com/block/goose) (`crates/goose/src/agents/platform_extensions/developer/shell.rs`, `mcp_client.rs`), [Kiro hooks](https://kiro.dev/docs/cli/hooks/), [Cline](https://github.com/cline/cline), [Windsurf hooks](https://docs.devin.ai/desktop/cascade/hooks), [Continue](https://github.com/continuedev/continue), [Amp plugin API](https://ampcode.com/manual/plugin-api), [Zed](https://github.com/zed-industries/zed), [Aider](https://github.com/Aider-AI/aider), [MCP SEP-414](https://modelcontextprotocol.io/seps/414-request-meta.md), [MCP SEP-2567](https://modelcontextprotocol.io/seps/2567), [OpenTelemetry environment carriers](https://opentelemetry.io/docs/specs/otel/context/env-carriers/).

## Agents that pass their trace on

Checked in November 2026, in the docs and the source of each agent. Only Claude Code was run.

| Agent | Reads `TRACEPARENT` when started | Sets `TRACEPARENT` on the commands it runs | Sends `traceparent` to MCP servers |
|---|---|---|---|
| Claude Code, its CLI and its VS Code and JetBrains extensions | Headless and SDK sessions only | Yes, the tool execution span's, when its tracing is on | HTTP MCP only |
| Codex, its CLI and its extension | Yes (`codex-rs/otel/src/trace_context.rs`) | Not found in its source | Yes, in `_meta` (`codex-rs/rmcp-client/src/trace_context.rs`) |
| VS Code Copilot agent mode | Not documented | Not documented. Copilot CLI sessions in its terminal are separate traces. | Not documented |
| Gemini CLI | Not found | Not found | Not found |
| Goose, OpenCode | — | No | No, with open requests for SEP-414 |
| Cursor, Windsurf, Cline, Roo Code, Continue, JetBrains AI Assistant and Junie | No built-in tracing found. Cursor and Windsurf are traced through third-party hooks. | No | No |

- **Claude Code, checked live.** `claude -p` with `CLAUDE_CODE_ENABLE_TELEMETRY=1`, `CLAUDE_CODE_ENHANCED_TELEMETRY_BETA=1` and an OTLP exporter gave its Bash command `TRACEPARENT=00-<trace>-<span>-01`, where the span was `claude_code.tool.execution`, under `claude_code.tool`. No `claude_code.interaction` root was exported for that run.
- **VS Code Copilot traces itself** when `github.copilot.chat.otel.enabled` is on or `OTEL_EXPORTER_OTLP_ENDPOINT` is set, by default to `localhost:4318`: `invoke_agent`, then `chat <model>`, `execute_tool <name>` and `execute_hook`, with `gen_ai.conversation.id`. Its default port is the local stack's.
- **Hooks fill the gap for some.** loongsuite-pilot's PreToolUse hook puts `TRACEPARENT=…` before each Bash command, off by default, for Claude Code, Codex, Cursor and others.
- **The standards aren't settled.** OpenTelemetry's CLI conventions leave propagation as a TODO (semantic-conventions issue 1612, open since 2024), pointing to the environment carriers spec. That spec says the child reads the variables at startup, the parent injects into a copy of the environment for each child, and the values aren't for secrets. It says nothing on nested processes.

Sources: [Claude Code monitoring](https://code.claude.com/docs/en/monitoring-usage), [Codex](https://github.com/openai/codex), [VS Code: monitor agents](https://code.visualstudio.com/docs/agents/guides/monitoring-agents), [Copilot SDK OpenTelemetry](https://docs.github.com/en/copilot/how-tos/copilot-sdk/observability/opentelemetry), [Gemini CLI telemetry](https://geminicli.com/docs/cli/telemetry/), [Goose issue 12598](https://github.com/aaif-goose/goose/issues/12598), [OpenCode issue 46856](https://github.com/anomalyco/opencode/issues/46856), [loongsuite-pilot](https://github.com/alibaba/loongsuite-pilot), [opentelemetry-hooks](https://github.com/o11y-dev/opentelemetry-hooks), [CLI conventions](https://opentelemetry.io/docs/specs/semconv/cli/cli-spans/), [issue 1612](https://github.com/open-telemetry/semantic-conventions/issues/1612), [environment carriers](https://opentelemetry.io/docs/specs/otel/context/env-carriers/).

## Subagents

Checked in November 2026.

- **A Claude Code subagent's commands get the main agent's environment.** In Claude Code 2.1.330, a subagent's Bash command had the same variables as the main agent's, the same `CLAUDE_CODE_SESSION_ID` included, and none that named the subagent.
- **Claude Code's own trace names the subagent.** Its `claude_code.tool` and `claude_code.llm_request` spans carry `agent_id` and `parent_agent_id`, both absent for the main agent, and a subagent's spans nest under its caller's `claude_code.tool` span for the Agent tool. Bash commands get `TRACEPARENT` for the `claude_code.tool.execution` span, which sits under `claude_code.tool`. The docs don't say outright that a subagent's Bash commands get it too. All of it is under "Traces (beta)", and the docs give v2.1.310 as the first version with `agent_id` on events.
- **Claude Code's hooks name the subagent too.** `PreToolUse` input carries `agent_id` and `agent_type` for a subagent's tool call. A hook can rewrite the command (`updatedInput`), but Claude Code checks permission rules against the rewritten command, and an allow rule doesn't match past an assignment of a variable it doesn't know. `SubagentStart` and `SubagentStop` give each subagent's `agent_id` and `agent_type`.
- **Claude Code's transcripts keep each subagent apart.** Each subagent's transcript is its own file under the session's `subagents/` folder, with `agentId` on each entry, and a `.meta.json` beside it with the subagent's type and the tool call that started it.
- **In a real session, the main agent loaded no skill before delegating.** Asked for two queries through subagents, Claude Code started two `aql-writer` subagents at once, without loading a skill.
- **No tool found records which of its caller's subagents called it.** OpenTelemetry's GenAI conventions nest a subagent as an `invoke_agent` span, with no attribute for its parent agent. agent-eval-mcp scores coding agents' sessions from their transcripts, subagents' included. A hook-based tracer that kept shared state put concurrent subagents' spans in the wrong traces (claude-pace-maker issue 158).

Sources: [Claude Code monitoring](https://code.claude.com/docs/en/monitoring-usage), [Claude Code hooks](https://code.claude.com/docs/en/hooks), [Claude Code permissions](https://code.claude.com/docs/en/permissions), [GenAI agent spans](https://opentelemetry.io/docs/specs/semconv/gen-ai/gen-ai-agent-spans/), [agent-eval-mcp](https://github.com/mrd5591/agent-eval-mcp), [claude-pace-maker issue 158](https://github.com/LightspeedDMS/claude-pace-maker/issues/158).

## Tasks and evals elsewhere

No tool found asks the agent calling it to declare its task, and puts the tool's own steps under it. Each piece has precedent:

- **A reason on each call.** PostHog's MCP analytics adds a `context` argument to every tool and records it as `$mcp_intent`. AWS adds a user-goal parameter to its MCP tools. Both cost tokens on every call.
- **A task as a span.** An OpenLLMetry RFC (traceloop/openllmetry issue 3460, November 2025) proposes `gen_ai.task.*`: create, execute and delegate, with a status. Its author called it a draft with no timeline in March 2026. Its tasks are set by the developer's code, and OpenLLMetry's `@task` decorator marks a function, not a goal.
- **An outcome at the end.** AgentOps' `end_session` takes `Success`, `Fail` or `Indeterminate`, and a reason, set by the developer's code.
- **The agent reporting on itself.** Copilot CLI has a `report_intent` tool, undocumented. Microsoft's control plane for MCP proposes that agents declare their intended actions for policy checks, on its roadmap.
- **Grouping without a why.** Claude Code's `prompt.id` and `claude_code.interaction` cover one prompt, and OpenTelemetry's `invoke_agent` one agent run. None records what the agent meant to do or whether it got there.

Sources: [OpenLLMetry RFC](https://github.com/traceloop/openllmetry/issues/3460), [AgentOps sessions](https://docs.agentops.ai/v1/concepts/sessions), [MCP servers telling agents what to do next](https://thenewstack.io/aws-mcp-agent-observability/), [Microsoft: securing MCP](https://developer.microsoft.com/blog/securing-mcp-a-control-plane-for-agent-tool-execution/), [Copilot CLI issue 556](https://github.com/github/copilot-cli/issues/556), [Sentry MCP monitoring](https://docs.sentry.io/ai/monitoring/mcp).

## Prior art

No tool found does the whole of [sessions](../designs/observability.md#sessions): a tool that agents call, putting the agent's session id on its own spans. Each piece has precedent.

- **Detecting the calling agent from its environment.** Vercel's [`@vercel/detect-agent`](https://cdn.jsdelivr.net/npm/@vercel/detect-agent@1.2.3/README.md) checks `AI_AGENT` first, then each agent's own marker (`CLAUDECODE`, `CURSOR_AGENT`…). Hugging Face Hub has the same in `_detect_agent.py`. CI detection, as in `ci-info`, did this earlier for `CI` and `GITHUB_ACTIONS`.
- **Reading the agent's session id and trace context.** The Rust crate [`is-ai-agent`](https://docs.rs/crate/is-ai-agent/latest/source/README.md) is closest to this design. It reads `AI_AGENT`, then a table of markers, and returns each agent's session id (`CLAUDE_CODE_SESSION_ID`, `CODEX_THREAD_ID`, `QWEN_CODE_SESSION_ID`, `CLINE_TASK_ID`…) and its `TRACEPARENT`, for a tool to attach to its own requests. It covers more agents than anfra's table, so it is worth checking when the table is updated. It picks Codex's thread id, while this design picks `CODEX_SESSION_ID`, so that a Codex session and its subagents stay one session. Codex sets both (`codex-rs/protocol/src/shell_environment.rs`).
- **`TRACEPARENT` in the environment.** The Jenkins OpenTelemetry plugin sets it in shell steps, and otel-cli, Thoth and Run with Telemetry set or read it ([OpenTelemetry blog](https://opentelemetry.io/blog/2026/environment-variable-context-propagation/)).
- **Grouping traces by a caller's id.** Langfuse groups traces by a `sessionId` the application chooses, and builds replay, scores and evals per session on it ([sessions](https://langfuse.com/docs/observability/features/sessions)). Its Flowise integration maps Flowise's own `chatId` to the session id, the same idea as reading an agent's id.
- **A platform that creates the id.** [PostHog](https://posthog.com/docs/data/sessions) and [Amplitude](https://amplitude.com/docs/data/sources/instrument-track-sessions) create session ids in their browser and mobile SDKs, ended by 30 minutes without activity. PostHog lets every tab of one browser share a session, and tells them apart with a second id, `$window_id`. Their server SDKs and HTTP APIs leave the id to the caller, because a server can't tell its callers' sessions apart. anfra, called by many agents, is in the same position as their servers. That is why it reads the caller's id first, and creates one only where it owns the session.
- **SDKs used like libraries take the caller's id and keep nothing.** The OpenAI Agents SDK links traces through a `group_id` the application passes, such as a chat thread id, and generates only the trace id ([tracing](https://openai.github.io/openai-agents-python/tracing/)). The Vercel AI SDK has no session at all: its ids cover one call, and an application passes its own conversation id through `runtimeContext` ([telemetry](https://ai-sdk.dev/docs/ai-sdk-core/telemetry)). Langfuse's SDK takes the `session_id` it is given, and OpenTelemetry itself has no session, only the `session.id` attribute.
- **Server SDKs make a session one request.** In server mode, Sentry starts a session when a request arrives and ends it when the response is sent, because a backend has no single user to group by. In app mode it keeps one per app launch or page load, like PostHog ([release health](https://docs.sentry.io/product/releases/health/)).
- **Command-line tools give each run an id, and leave grouping to whoever launches them.** dbt generates an `invocation_id` for each command ([docs](https://docs.getdbt.com/reference/dbt-jinja-functions/invocation_id)) and keeps nothing across commands. dbt Cloud, which runs the commands, adds its own run and job ids as `DBT_CLOUD_*` variables. anfra splits it the same way: a trace id per command, and `ANFRA_SESSION_ID` from the launcher.

## Conventions

- **OpenTelemetry's GenAI conventions** define `gen_ai.conversation.id`, and span names such as `invoke_agent {agent.name}` and `execute_tool {tool.name}`, with `gen_ai.tool.name` and `gen_ai.tool.call.id`. The agent and tool parts are still marked Development, and changed in 2026. They moved into a repository of their own, `semantic-conventions-genai`. anfra's ops are tools from an agent's side, but anfra shouldn't name its own spans `execute_tool`, because the agent's span already is one. anfra adds only the conversation id and the agent's name, `gen_ai.agent.name` ("Human-readable name of the GenAI agent… MUST have low cardinality").

## Sources

- Langfuse: [OpenTelemetry integration](https://langfuse.com/integrations/native/opentelemetry), [migration to v4](https://langfuse.com/integrations/native/opentelemetry/migration-to-v4)
- Arize Phoenix: [sessions](https://docs.arize.com/phoenix/tracing/how-to-tracing/setup-tracing/setup-sessions), [Claude Managed Agents tracing](https://arize.com/docs/phoenix/integrations/platforms/claude-managed-agents/claude-managed-agents-tracing)
- Claude Code: [monitoring](https://code.claude.com/docs/en/monitoring-usage), [Agent SDK observability](https://code.claude.com/docs/en/agent-sdk/observability)
- GenAI conventions: [Honeycomb, agents](https://docs.honeycomb.io/send-data/agents), [Dash0](https://www.dash0.com/knowledge/opentelemetry-genai-semantic-conventions-explained)
- Comparisons, mostly written by vendors: [Laminar](https://laminar.sh/article/2026-04-23-top-6-agent-observability-platforms), [Comet](https://www.comet.com/site/blog/ai-observability-tools/), [MLflow](https://www.mlflow.org/top-5-agent-observability-tools/)

## From the first draft

- The idea "force every op to take `--agenttrace=<id>` in debug mode" became `ANFRA_SESSION_ID`, so no command's input changes.

## Designs set aside

**anfra keeps no session between commands, for now.** anfra could keep the current session itself, so that agents exposing nothing would still have their calls grouped. These ways were considered:

| Way | How it works | Why not, for now |
|---|---|---|
| A state file with an idle timeout | The first command writes an id to a file under `~/.anfra`. Later commands reuse it until, say, 30 minutes pass with no command. This is how web analytics define a session ([prior art](#prior-art)). | Two agents running at once share the file, so their sessions merge. A person typing between an agent's calls joins its session, and a long pause splits one session in two. |
| A state file per project | The same, with one file per repo | The same problems, within one project |
| A state file per agent process | Walk up the parent processes to the agent's, and keep one id per agent PID | Process trees differ between Linux, macOS, Windows and containers. Claude Code's `/clear` starts a new session in the same process. |
| `anfra session start` writes the id, and later commands read it | The agent starts a session explicitly | The agent must remember to start and end it, which is the same problem as [the model passing an id](../designs/observability.md#sessions). Ending it is easy to forget, so the next unrelated work joins it. |

All of these have the same three costs:

- **The boundaries are guesses.** anfra sees one command at a time, so it can't know where an agent's session starts or ends. The agent knows both.
- **The id matches nothing outside anfra.** An id anfra keeps doesn't join the agent's own traces, its transcript, or what Langfuse or Phoenix record for it.
- **State the user has to know about.** A file that changes what every later command records is hidden behaviour, and has to be reset, cleaned up and explained.

So anfra reads the caller's id on each command and stores nothing. For agents that expose nothing, whoever launches them sets `ANFRA_SESSION_ID`.

**anfra creates no id of its own,** not for `anfra console`, nor for a Data App page. A person's console work and a page's queries are found by time and trace, and an id anfra made up would match nothing outside it. A command doesn't get one either: it would cover exactly one trace, which the trace id already does.

**No session header, flag or `_meta` key of anfra's own.** A caller names its session as `gen_ai.conversation.id` in W3C baggage, which every entry point already takes, so `Anfra-Session-Id`, `--session` and `_meta["anfra/session"]` would each duplicate it, and each slip past the allowlist that decides what of a caller's ids gets in.

**Agent tasks were considered, and removed.** In that design, a coding agent recorded each task it did for the user with three commands: `task start --intent … --acceptance …`, `task note --kind pivot|finding`, and `task end --outcome met|partial|failed`. The task's id was its trace's id, its start the trace's root, and the host kept the session's open task, so every command the agent ran until the end carried the task's id. It was built as a proof of concept, and removed:

- **The lifecycle was the agent's.** Agents forgot to end tasks, so tasks stayed open, and every later command fell in them. Fixes without a hook (timeouts, hints, closing on idle) only limit it. A hook works in one agent only.
- **A task had no set size.** One agent opened a task per question, another one per session, so tasks couldn't be compared across agents or runs.
- **The outcome was self-graded.** `met` is the agent's claim, and checking it takes the answer against a reference anyway.
- **A command found its task by session.** Without a session id, no task; subagents of one session shared one open task.

**Call context was considered, and removed.** In that design, each call took an optional context, the why of it: `intent`, what the agent wanted from the call, and `goal`, the user's request that led to it. MCP tools took it as a `context` argument, the HTTP API as the `Anfra-Call-Intent` and `Anfra-Call-Goal` headers, and the CLI as `--intent` and `--goal`. The op's span recorded both as data, and the calls that shared a goal were one piece of work. A setting in `.env`, `ANFRA_EXPERIMENTAL_TRACE_CALL_CONTEXT`, offered it, off by default. It was built as a proof of concept, and removed:

- **It cost every call.** The agent wrote two sentences on each call, and the goal repeated across one request's calls.
- **Agents left it out.** A local agent that read `--help` through `head -30` never saw the flags, so the help had to open by asking for them. Optional fields are skipped by an agent that doesn't read why they matter.
- **The why was the agent's own words.** It says why the agent made a call, not whether the answer was right, which takes the answer checked against a reference.

An eval runner that defines its cases in its own code names each run in the caller's baggage ([the caller's baggage](../designs/observability.md#baggage)).

**Marking the user's messages: notes were tried, and tasks chosen** ([tasks](../designs/observability.md#tasks)). Both were built as proofs of concept:

- **Notes, found by time.** `note --kind goal|progress|summary` recorded the user's question, what the agent found, and its answer. A question's commands were those between its goal note and the next. That breaks when work overlaps: a subagent's goal note ends its caller's question, parallel subagents' notes interleave, and a subagent still running when the user asks the next question has its later commands counted in that one.
- **Tasks, passed on every command.** The proof of concept kept a main agent's and a subagent's commands apart, even when they started in the same millisecond.

Tasks fix what removed the earlier agent tasks: anfra keeps no open task, so none is left open; a root task's size is the user's message; there is no outcome to self-grade; and a command finds its task by id, not by session. Unlike call context, a call costs only an id, not two sentences.

**A root task is a user message, not a question.** If the agent chose a task's size, the same seven commands could be one task of seven, two of three and four, or seven of one, and effort would score how the agent split its work. A question has no fixed edge either: "and by region?" may be one or two. The user's message is the one edge that is the same for every agent given the same input, so eval runs and setups compared on the same work compare fairly. A message with two questions scores about twice the effort, which the goal shows.

**Lanes from outside anfra were considered, and rejected** ([eval rules](#eval-rules-for-later)):

- **A Claude Code hook.** `PreToolUse` sees a subagent's `agent_id`, but can give it to the command only by rewriting the command, and Claude Code then checks the user's permission rules against the rewritten command, which an allow rule such as `Bash(anfra query:*)` no longer matches. Recording `agent_id` beside the command instead means matching the two by text and time, in one agent only.
- **The agent's transcript.** Claude Code keeps each subagent's transcript apart, but reading it means anfra reads another tool's files, in a format that tool doesn't promise.
- **Ordering by time, or by content.** Read by time, overlapping commands look like one agent's sequence. Pairing a failed query with the later command that looks like its fix is a guess.

Counts need no lane, so none of these is needed.

**Eval needs no task.** Tasks need the agent to follow an instruction, and a missing one is never noticed by the agent. In a real Claude Code session, the main agent started its subagents without loading any skill ([research](#subagents)), so a step in a skill would never have reached it. So every rule works over the session, and tasks only refine effort.

## Eval rules, for later

Rules drafted for scoring an agent's work from its traces. The spec doesn't include them yet.

Eval counts what anfra records without the agent's help, such as failed queries or raw SQL commands.

- **No eval rule depends on the order of commands,** since parallel calls and subagents overlap.
- **Tasks only refine a score.** A session is scored per root task only when every command in the session belongs to a root task. If any command has no root task, the session is scored as a whole.
- **Eval never reads notes.**
