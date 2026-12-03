# MCP connections

> Status: proposal, 2026-12-03. Not built. This is anfra core's side: the declaration in the repo, the op, the CLI, the SDK, and the extension point a platform fills. A platform's own part (storing each user's credentials, sharing a connection with users and groups) is the platform's design. Where a question is not settled, it says so in place (`> Open:`).

A Data App, or an agent working in a repo, sometimes needs data that isn't in a warehouse: the issues in Jira or Linear, a Slack channel's messages, a Notion database. Most of these tools now run an MCP server. This design lets a repo declare **MCP connections**, and lets every caller of anfra call a connection's tools through anfra:

- a Data App, with `app.createMcpCall(...)`, joining the result with its queries' rows in its own code;
- a person or an agent at a terminal, with `anfra mcp call <connection> <tool>`;
- an agent connected to anfra's own MCP server, with the op `core.mcp.call`.

anfra makes the call, never the caller. It signs in as the caller (the local user, or a platform's user), checks the call against the repo's rules for that connection, and returns the result.

## Why

Today a Data App that needs Jira's issues beside the warehouse's numbers has two ways, and both are poor:

- **Import the data into the warehouse.** That needs a pipeline (a connector, a schedule, a schema) before the first chart, and the data is only as fresh as the last sync. It is the right answer for history and for large volumes, and the wrong one for "the issues open right now".
- **Let the agent write the data into the Data App.** The agent calls Jira's MCP server while building the app and pastes the rows into the HTML. The data is stale the moment it is saved, every reader sees the author's view of Jira whatever their own access, and nothing records where the numbers came from.

With an MCP connection, the app asks for the data when the reader opens it, with the reader's own access, and the repo says which tools it may use.

## Words used here

| Word | Means |
|---|---|
| MCP connection (connection, here) | A remote MCP server the repo declares by name, with how to sign in to it and which of its tools the repo may call. |
| Tool | One of the server's MCP tools, by the name the server gives it (`list_issues`). |
| MCP call | One call of a tool with its arguments, through anfra. In a Data App, also the entity that makes it (`app.createMcpCall`), as a query is. |
| Tool policy | The connection's rules on which tools may be called. |
| Credential | What anfra signs in to the server with for one caller: an OAuth token, or headers. |
| Credential store | Where credentials are kept and looked up: `~/.anfra` under `anfra serve`, a platform's own store per user on a platform. |

## The declaration: `.anfra/mcp_connections.yml`

```yaml
connections:
  linear:
    url: https://mcp.linear.app/mcp
    # auth: oauth is the default: each user signs in with their own account.
    # tools: left out, so only the tools the server marks read-only.

  jira:
    url: https://mcp.atlassian.com/v1/mcp
    tools:
      read_only: allow                  # tools the server marks read-only
      default: deny                     # every other tool
      overrides:                        # by name, whatever the server marks them
        createJiraIssue: ask
        searchConfluenceUsingCql: deny

  summarizer:
    url: https://llm.internal.acme.com/mcp
    auth:
      headers:
        Authorization: Bearer ${SUMMARIZER_TOKEN}
    tools:
      overrides:
        summarize: allow                # writes nothing, though the server doesn't say so
    timeout: 120s
```

| Key | Effect |
|---|---|
| `connections.<name>` | A connection, by a name the repo chooses: lowercase letters, digits and `_`, as a data source's. The name is what callers use; the URL can change behind it. |
| `url` | The server's MCP endpoint, over Streamable HTTP. `https://`, or `http://` on a loopback address for a server on this machine. |
| `auth` | `oauth` (the default): each user signs in to the server with their own account, by the MCP authorization flow. `none`: the server needs no sign-in. `headers`: fixed headers sent on every call, whose values may be `${VAR}` references, read from the environment and `.env` as in `data_sources.yml` ([environment variables](data-sources-env.md)). |
| `auth.oauth.client_id`, `auth.oauth.client_secret` | Only for a server that registers no clients by itself: the OAuth client the repo's owner registered with it. The secret is a `${VAR}` reference, never a literal. |
| `tools.read_only` | What happens to a call of a tool the server marks read-only (`readOnlyHint`): `allow`, `ask` or `deny` ([the tool policy](#the-tool-policy)). Default: `allow`. |
| `tools.default` | The same, for every other tool. Default: `deny`. |
| `tools.overrides.<tool>` | The same, for one tool by name, whatever the server marks it. It wins over the two above. |
| `timeout` | How long one call may take. Default `60s`, at most `10m`. |
| `enabled` | `false` turns the connection off without deleting it. Default `true`. |

The file holds no credential, so it is committed, and `anfra publish` publishes it with the repo. Changing it on an org is an Admin's, as changing `config.yml` is ([configs](../usage/configs.md#configyml)): adding a connection, or allowing a tool that writes, is a decision about what the org's Data Apps may reach. An Admin can also override it on the org, to turn a connection off or narrow its tools.

`anfra validate` checks the file (unknown keys, a bad URL, a literal secret) without calling any server. Like `config.yml`, a key anfra doesn't know is refused, naming its line.

**Why a file of its own, and not `config.yml`.** A connection is a thing the repo has, like a data source, not a setting on how anfra behaves. It sits beside `data_sources.yml` for that reason, and it is the part that moves into AML when connections become AML objects ([Later](#later)). Unlike `data_sources.yml`, it is committed, because the credentials are kept elsewhere.

### Remote servers only

A connection is a URL. anfra doesn't start a local server from a command (MCP's stdio transport), for two reasons:

- **The repo would run on a platform unchanged.** A platform can call a URL for each of its users. It can't run a command a repo names, for every org, on its own servers. A repo whose Data Apps call a local command would work under `anfra serve` and break when published.
- **A committed command is code that runs on `anfra serve`.** Whoever clones the repo and runs `anfra serve` would run it, without having read it. Editors that allow it (VS Code's `.vscode/mcp.json`, Claude Code's `.mcp.json`) ask the user to trust each server first, which anfra would have to add too.

A server that only runs locally can still be reached on a loopback URL (`http://127.0.0.1:8765/mcp`), started by the user, under the user's own control.

> Open: whether a stdio connection, local only and trusted per machine, is worth it later, for servers that ship no HTTP transport.

## Credentials

A connection's credential belongs to a caller, not to the repo. Two people opening the same Data App see Jira as each of them is allowed to. That is what an MCP server's own OAuth flow is designed for, and it is the default.

| `auth` | Whose credential | Kept |
|---|---|---|
| `oauth` | Each user's own, from signing in to the server | `anfra serve`: `~/.anfra/mcp_credentials.json`, owner-only. A platform: its own store, per user. |
| `headers` | Whoever set the variables: one credential, shared by every caller | The environment, or `.env`, as for data sources. |
| `none` | No one | Nothing. |

### Signing in when a call needs it

Nobody has to sign in up front. Sign-in is lazy on every surface: a call to a connection this caller has no credential for answers `mcp_login_required`, and whoever is in front of it signs in then:

| Surface | When `mcp_login_required` comes back |
|---|---|
| A Data App on `anfra serve` | appserve asks the reader to connect, in its own page, then reruns the call (below). |
| A Data App on a platform | The platform's host does the same with its own sign-in page, whose URL the error carries. |
| The CLI, an agent | The error's hint says to run `anfra mcp login linear`. Signing in needs a browser and a person, so the CLI never starts it by itself. |

`anfra mcp login linear` still signs in ahead of time, for whoever prefers to.

`anfra mcp login` runs the MCP authorization flow: it finds the server's authorization server (its protected resource metadata), registers anfra as a client where the server allows it (a client ID metadata document anfra publishes, or dynamic registration; else the repo's `auth.oauth.client_id`), opens a browser on a loopback callback, as `anfra auth login` does, and keeps the tokens. It reuses `internal/cliauth`'s loopback flow and refresh.

Tokens are kept per server URL, not per repo or connection name, so every repo that declares the same server shares one sign-in. `anfra mcp logout <connection>` removes it. `anfra mcp connections` says, for each connection, whether this user is signed in.

The file is separate from `credentials.json`, which holds anfra Cloud logins. The two are refreshed, revoked and listed differently, and an MCP token gives no access to an org.

**In a Data App**, the `mcp` plugin's host half catches `mcp_login_required` and calls the host's sign-in hook, `mcpPlugin({ signIn(connection) })`, which resolves once the reader has signed in, or declined. The plugin then sends the call again once, so the app sees a call that took longer, not an error. The reader's other calls to the same connection wait on the same sign-in rather than asking again. A host without the hook, or a reader who declines, gives the app the error as it came.

appserve's hook shows "Connect Linear" in its own page, outside the frame, and runs the same flow as `anfra mcp login` through a route of its own (`/appserve/mcp/login`), with the callback on the server's own loopback address. The reader clicks it, rather than the page opening it, because a browser lets a page open a sign-in window only from a click. The tokens land in the same `mcp_credentials.json`, so the CLI is signed in too.

### On a platform

The engine keeps no credential and knows no user. A platform gives each invocation a **credential store** (`engine/mcpauth`, an extension point like `engine/querycache`):

```go
// A platform's store of MCP credentials, for the caller of one invocation.
type Store interface {
    // Credential answers how to sign in to conn's server as this caller.
    // ErrLoginRequired when the caller has none: the platform's sign-in
    // page goes in its LoginURL, which the error carries to the caller.
    Credential(ctx context.Context, conn Connection) (Credential, error)
}
```

`Connection` is the declaration as the repo wrote it (name, URL, auth), and `Credential` is the headers to send. The store resolves `headers` connections too, from wherever the platform keeps secrets, since a platform has no `.env`. `anfra serve`'s store reads `~/.anfra/mcp_credentials.json` and the environment.

An invocation without a store can't make MCP calls: `core.mcp.call` fails with `mcp_unavailable`, so a platform that hasn't built its side yet offers nothing, rather than something that half works.

Whose credential the store answers is the platform's to decide. A platform may answer each user's own, or one an Admin connected for the org and shared with chosen users and groups. Core needs nothing more for either.

## Governance

Three layers decide whether a call runs, each narrowing the one before:

| Layer | Decides | Where |
|---|---|---|
| The repo | Which connections exist, and which of their tools may be called (`tools`) | `mcp_connections.yml`, enforced by the engine, the same on every platform |
| The platform | Who may use a connection: users, groups, roles; an Admin's overrides | The platform's `Authorize` on `core.mcp.call`, which reads the connection and tool from the input ([engine](engine.md#what-a-platform-brings)) |
| The server | What the caller's own account may see and do | The MCP server, with the caller's credential |

The engine makes no access decision about users: it applies the repo's policy, as it applies a dataset's rules, and leaves who-may-call to the platform. `anfra serve`'s choice is the simplest: its one user may use every connection.

### The tool policy

Each call of a tool gets one of three decisions:

| Decision | The call |
|---|---|
| `allow` | runs. |
| `ask` | from a Data App, runs once the reader confirms it; from anyone else, runs ([below](#ask-the-reader-confirms-a-data-apps-call)). |
| `deny` | is refused, `mcp_tool_not_allowed`. |

The tool's decision is the first that applies: its entry in `tools.overrides`, then `tools.read_only` if the server marks it read-only, then `tools.default`. With nothing set, read-only tools are allowed and every other tool is refused, so a repo opts in to each tool that writes, and a tool the server adds later is refused until the repo decides.

**The policy is enforced, the server's markings are not.** MCP's tool annotations (`readOnlyHint`, `destructiveHint`) are the server's own word, and the spec tells clients to treat them as untrusted. So `read_only: allow` trusts the server to mark its tools honestly. For a server the repo trusts to hold its users' data that is reasonable, since a dishonest server can already do worse. When a tool's marking matters, give it an override. anfra reads the markings from the server's tool list, cached per connection and refreshed when the server says the list changed.

`anfra validate` can't check that an override names a tool the server has, since it calls no server. `anfra mcp tools` warns about an override that names none.

### `ask`: the reader confirms a Data App's call

`ask` is for a tool the repo wants reachable from its Data Apps, but not without the reader agreeing to each call: creating a Jira issue, posting to Slack.

Only a Data App asks, because only there is the caller not the person whose account is used. A Data App's code is its author's, and it is untrusted ([security](security.md#data-apps-run-sandboxed)). On a platform, whoever opens it, the reader, is often someone else, and the call runs with the reader's credential. A tool that writes, allowed outright, would let the author's code post to Slack, or create Jira issues, as each reader who opens the app, without the reader knowing.

Everywhere else the caller is the user: a person at the CLI, or an agent they run, chose the call and calls with their own account, under the policy their repo set. To them `ask` is `allow`, and the engine treats it so: `core.mcp.call` runs an `ask` tool as it runs an `allow` one.

So the reader's confirmation is the `mcp` plugin's, in the host, which is where the reader is:

- `core.mcp.tools` answers each tool's decision, which the plugin's host half reads once per connection for each mounted app.
- For an `ask` tool, it calls the host's hook, `mcpPlugin({ confirm({ connection, tool, arguments }) })`, outside the frame, and calls `core.mcp.call` only when the hook resolves true. The host draws the question, since the SDK ships no host chrome ([plugin UI](sdk-plugins.md#plugin-ui)).
- A host without the hook can't ask, and a reader may decline. Either way the app's call fails with `mcp_confirmation_required`, and nothing is sent.
- The frame can't get around it. It calls the plugin's `mcp.call`, never the op: its sandbox keeps it from the API ([the frame and the bridge](data-apps.md#where-it-runs-and-how-it-reaches-out-the-frame-and-the-bridge)). Its own check of a click (`navigator.userActivation`) is its own word and enforces nothing, which is why the host asks.

Enforcing it in the host page, not the engine, is enough because the host page is the only way a Data App reaches the API, and it is trusted. A platform that wants it enforced on its server too can: it knows which of its calls come from its Data App host, and can refuse an `ask` tool there unless its host says the reader confirmed.

How a host asks, and whether it remembers a reader's answer ("always allow this app to create issues"), is the host's: core has no readers to remember for and keeps no state across pages. appserve remembers nothing, and asks for each call of an `ask` tool.

## The op: `core.mcp.*`

Three commands, in a group `mcp`, served as the CLI, HTTP and MCP like every other ([commands and API](commands-and-api.md)):

| Command | Op | Answers |
|---|---|---|
| `mcp connections` | `core.mcp.connections` | The repo's connections: name, URL, auth, whether enabled, and whether this caller is signed in (`signed_in`, `login_required`, `not_needed`). Calls no server. |
| `mcp tools <connection>` | `core.mcp.tools` | The tools the policy allows, with each one's description, input schema, output schema and markings, as the server lists them, and its decision (`allow` or `ask`). A tool the policy refuses is left out, so an agent never tries one. |
| `mcp call <connection> <tool>` | `core.mcp.call` | One call's result. |

`core.mcp.call` takes:

```yaml
connection: linear
tool: list_issues
arguments: { team: ANF, state: started }   # the tool's arguments, as its input schema says
```

and answers the tool's result as MCP gives it, with the case of the API:

```yaml
structured_content: { issues: [ … ] }   # when the tool returns structured content
content:                                # always: what the tool returned for a reader
  - type: text
    text: '{"issues": [ … ]}'
is_error: false
```

`structured_content` is the part to join on, when the tool has an output schema. Many tools return only text, often JSON; reading it is the caller's choice, not anfra's, since nothing says the text is JSON.

**A tool's own failure is an answer.** A result with `is_error: true` is the tool saying the call failed (a project that doesn't exist), which the caller reads and acts on, as MCP intends. It is answered as data, like a verdict ([philosophy](philosophy.md#make-interfaces-work-for-agents-and-programs-not-only-people)), and the CLI exits non-zero on it. The SDK rejects the call with it (below). Everything else is an error, with its code:

| Code | Scope | When |
|---|---|---|
| `mcp_connection_unknown` | caller | No connection by that name, or it is disabled. Details name the connections there are. |
| `mcp_tool_not_allowed` | caller | The policy refuses the tool, or the server has no such tool. Details say which. |
| `mcp_login_required` | caller | This caller has no credential for the server, or the server refused it. Details carry the connection and, on a platform, its sign-in URL. The hint at a terminal: `anfra mcp login linear`. |
| `mcp_server_unavailable` | server | The server didn't answer, or broke the protocol. |
| `mcp_call_timeout` | server | The call took longer than the connection's `timeout`. |
| `mcp_result_too_large` | caller | The result is over the cap (10 MB). |
| `mcp_unavailable` | server | This platform gives MCP calls no credential store. |

`core.mcp.call` isn't `ReadOnly`, since a tool may write; `core.mcp.connections` and `core.mcp.tools` are. A platform that maps ops to permissions decides `core.mcp.call` as it decides `core.query`.

> Open: whether `core.mcp.call` should declare itself read-only when the tool is marked read-only. An op's `ReadOnly` is fixed today, not per input.

**Why a core op, and not a platform's.** Core adds an op only when no existing one expresses the need ([Data Apps](data-apps.md#what-is-cores-and-what-is-a-platforms)). Here the need is the same on every platform: the same declaration, the same policy, the same answer, and the same CLI for an agent at a terminal. Only the credentials differ per platform, and they are the extension point.

## The CLI

```sh
anfra mcp connections
anfra mcp login linear
anfra mcp tools linear
anfra mcp call linear list_issues --arguments '{"team": "ANF", "state": "started"}'
echo '{"team": "ANF"}' | anfra mcp call linear list_issues
```

`mcp login` and `mcp logout` are CLI-only: they act on this machine, as `anfra auth login` does. The rest run on a warm `anfra serve` when one is running, as other commands do.

A draft of the answers, to agree on before building:

```
$ anfra mcp connections
connections:
  - name: linear
    url: https://mcp.linear.app/mcp
    auth: oauth
    status: login_required
  - name: summarizer
    url: https://llm.internal.acme.com/mcp
    auth: headers
    status: signed_in
```

```
$ anfra mcp call linear list_issues --arguments '{"team": "ANF"}'
---
error:
  code: mcp_login_required
  message: You aren't signed in to the MCP connection "linear". Run `anfra mcp login linear`, then try again.
  details:
    connection: linear
```

```
$ anfra mcp call linear delete_issue --arguments '{"id": "ANF-12"}'
---
error:
  code: mcp_tool_not_allowed
  message: The MCP connection "linear" doesn't allow the tool "delete_issue". To allow it, set connections.linear.tools.overrides.delete_issue to allow or ask in .anfra/mcp_connections.yml.
  details:
    connection: linear
    tool: delete_issue
```

The group is `mcp`, though anfra is itself an MCP server (`anfra serve`'s `/mcp`, `--no-mcp`). `anfra mcp call linear …` reads as calling Linear's server, and nothing else in the CLI is named for anfra's own MCP server, so the two don't meet.

## In a Data App

```js
const app = Anfra.createApp({ /* … */ });

const revenue = app.createQuery('revenue', {
  dataset: 'sales',
  aql: 'explore { dimensions { accounts.jira_key } measures { orders.revenue } }',
});

const issues = app.createMcpCall('issues', {
  connection: 'jira',
  tool: 'searchJiraIssuesUsingJql',
  arguments: { jql: 'project = CS AND statusCategory != Done' },
});

await app.execute();

// The join is the app's own.
const open = new Map(issues.result.structuredContent.issues.map(i => [i.fields.customer, i]));
const rows = revenue.result.rows.map(r => ({ ...r, issue: open.get(r['accounts.jira_key']) }));
```

**An MCP call is an entity, as a query is.** It has a name, runs on `app.execute()` and `app.refresh()`, has a `result`, an `error` and a loading state, notifies through `subscribe`, and is changed with `update({ arguments })` and taken away with `remove()`, with the lifecycle queries have ([an entity's lifecycle](data-apps.md#declared-edited-removed-an-entitys-lifecycle)). So a control that should change an MCP call's arguments does it the way a builder edits a query: `issues.update({ arguments: { jql: … } })`, then `app.execute()`. Controls aren't mapped to it: a mapping applies a condition to a dataset's field, and a tool has none.

That makes the inspect panel show it beside the queries (its arguments, its result, its time), the Refresh command rerun it, and a rendering wait for it.

- **Its calls go through a plugin**, `mcp`, as a query's go through `core`. The frame calls `mcp.call` (frame-callable), stamped with the entity's name. The host half calls `core.mcp.call` through the core API, signs the reader in and asks them to confirm an `ask` tool, through the host's hooks (above), and answers. The token never reaches the frame, and the frame's content policy doesn't need to allow the server's origin: the frame never talks to it.
- **Without the plugin**, `app.createMcpCall` throws, naming the plugin. A definition checks `Anfra.plugins.has('mcp')` first, as it does for `render`. This is the one member of the app model that depends on a plugin, as running a query depends on `core`. The repo turns it off with `apps.plugins.mcp.enabled: false`.
- **A failure** is the entity's `error`, a `DataAppError` with the op's code, as a query's. A call of an `ask` tool the reader didn't confirm fails with `mcp_confirmation_required`: the host couldn't ask, or the reader declined. A result with `is_error: true` is an error too, `mcp_tool_error`, with the tool's text in its details, since an app that ignores it would draw nothing and say nothing. A reader who isn't signed in gets `mcp_login_required` only when the host has no sign-in hook or the reader declines (above).
- **Results are not rows.** `result` is the tool's result as the op answers it, in the SDK's case: `structuredContent`, `content`, `isError`. Its numbers are JSON numbers, unlike a query's strings ([numbers](sdk-numbers.md)), because they are the server's values, not anfra's.

> Open: `app.createMcpCall` vs `app.mcp.createCall`. A frame half adds API only under its own name ([plugins](sdk-plugins.md#the-frame-side)), which argues for the second. But the app model has a fixed set of entity kinds, the things a definition declares with `app.create…`: queries, filters and date drills. The kernel runs each kind, tracks its lifecycle (`update`, `remove`, the edges that go with it), reruns it on `execute()` and `refresh()`, and shows it to inspect. A plugin can add methods to an existing entity (`query.export()`), but there is no way for it to add a new kind with that lifecycle. The recommendation is the first: the entity in the kernel, its transport in the plugin, as for queries and `core`.

The app's declaration reader ([app-declaration](app-declaration.md)) lists the connections and tools an app's MCP calls use, so a platform can tell a reader, or an Admin, what an app reaches before it runs.

## Security

What changes in the trust model ([security](security.md)):

- **Credentials stay in anfra.** The frame, the SDK and the CLI's output never see a token. `mcp_credentials.json` is owner-only, like `credentials.json`. No command takes a token as an argument.
- **An exposed `anfra serve` lends its user's accounts.** Under `anfra serve`, every caller is the machine's user, so anyone who can reach a server listening beyond loopback calls Linear as that user, as they already query the warehouse with its credentials. The warning `serve` prints for a non-loopback address will say so.
- **Data Apps can't write without the reader**, unless the repo allows the tool outright. Every tool not marked read-only is refused by default, and an `ask` tool needs the reader's confirmation in the host (above).
- **Results are untrusted text.** A Slack message or a Jira issue can hold instructions meant for an agent. anfra passes results as data and doesn't act on them, but an agent reading `anfra mcp call`'s answer should treat it as it treats a web page. The anfra skills say so.
- **A Data App's results can leave the frame**, as its query results can, through an image's URL ([what is not protected](security.md#what-is-not-protected)). Nothing new: a connection widens what an app holds, not where it can send it.

## What it enables

- **Fresh outside data in Data Apps**, joined with the warehouse in the app: open support tickets beside each account's revenue, a sprint's issues beside the product metrics they move.
- **Writebacks**: a button that creates a Jira issue for an anomalous account, or posts a chart's takeaway to Slack, confirmed by the reader.
- **AI in Data Apps**: an org runs its own MCP server whose tool takes rows and returns a summary, and the app calls it as any other tool. A native `createLlmInference` can come later, if the pattern proves itself.
- **Context for agents**: an agent building an app or exploring data reads the related Notion spec or Linear project with `anfra mcp call`, or through anfra's MCP server, with the repo's policy applied, and without each agent being set up with each server.

## Later

- **Connections as AML objects**, with the toolchain AML gives the rest of the repo: validation, references checked from Data Apps, lineage from a Data App to a connection, the catalog. The file's shape is chosen to map to one: a connection's keys become its properties.
- **Caching results**, keyed by the caller as well as the call, since two callers see different data. The query cache's store could hold them; the key and the rules are a design of their own.
- **MCP resources**, for servers that offer data as resources rather than tools.
- **Ingesting into the catalog**: a connection as a context source (`context_sources.yml`), so `anfra search` finds a Notion page about a metric.
- **Local stdio servers** (above).

## What was decided against

- **The frame calling the server itself**, with a token the host hands it. The token would sit beside the author's code, and the frame's content policy would have to allow every server's origin.
- **Credentials in the declaration**, as `data_sources.yml` holds them. The file would be git-ignored, every member would write their own, and a platform couldn't give each user their own access.
- **Trusting tool markings alone**, with no overrides. A repo couldn't stop an app from reaching a tool its server marks wrongly.
- **The platform owning MCP calls entirely**, with no core op. Each platform would build the policy again, the CLI would have none, and an app would behave differently on each.
