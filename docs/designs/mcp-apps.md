# Data Apps in chat (MCP Apps)

> Status: built, not released.

Someone asks Claude for the sales dashboard, and the repo's own Data App opens in the chat, live, with its filters working. How to use it is in [the usage guide](../usage/mcp-apps.md).

It builds on [MCP Apps](https://modelcontextprotocol.io/extensions/apps/overview), MCP's extension for showing a server's page in a chat. This doc covers only what anfra does with it.

```mermaid
flowchart LR
  subgraph Chat["Chat app"]
    Model["Model"]
    subgraph Page["anfra's page (trusted)"]
      Host["The SDK's host"]
      subgraph Frame["Sandboxed frame"]
        App["Data App (untrusted)"]
      end
    end
  end
  MCP["anfra's MCP server<br/>/mcp"]
  Model -- "core.apps.list<br/>open_data_app" --> MCP
  App <-- "the SDK's bridge" --> Host
  Host -- "core.apps.get<br/>core.show<br/>core.query" --> MCP
```

## What it promises

- **One version of a Data App.** The same HTML file opens in a browser and in a chat. A few features may not work in a chat: [some images and libraries](#what-the-page-may-load), and [exporting and the author's tools](#what-a-data-app-has-there).
- **A Data App gets no more access in a chat.** It runs in the same sandboxed frame, behind the same bridge, and can query only the datasets it lists.
- **No silent cut in a query's rows.** A query whose rows don't all fit fails with an error, instead of returning the first ones.
- **A chat app that shows no page still gets an answer.** The model has a text result, with a link to the Data App where anfra has one to give.

## What a chat app sees

A chat app is an MCP client. It knows only what `/mcp` offers, which is some tools and one page. It never reads the repo's files.

1. **The model** calls `core.apps.list` if it doesn't know the path, then `open_data_app` with one.
2. **The chat app** loads the page that `open_data_app` names, and shows it.
3. **The page** calls `core.apps.get` for the Data App's HTML, then `core.show` and `core.query` for its data. These calls go through the chat app.

These steps are the same with `anfra serve`, on the author's computer or deployed on a server, and with anfra Cloud. Only what the server does inside differs:

| | `anfra serve` | anfra Cloud |
|---|---|---|
| `core.apps.list` lists | The files in the repo's `apps/`, as saved now | The published Data Apps that the caller may open |
| A Data App is read from | Its file, as saved now | Its last published version |
| Who may open one | Anyone who reaches the server | Whoever has access to that Data App |
| Sign-in | None | OAuth |

A path such as `apps/sales.html` starts at the repo's root on the server, not on the chat app's machine. `anfra serve` reads it from disk, so the repo has to be on the machine that runs it. The chat app can be on another, if it can reach the server.

## The pieces

| Piece | Where | What it is |
|---|---|---|
| The page | `web/sdk/src/mcpapp` | anfra's own page, which runs a Data App inside a chat. `web/sdk/scripts/mcpapp.mjs` builds it into one HTML file, exported as `@holistics/anfra-sdk/mcp-app.html`. |
| The commands | `internal/command/apps` | `core.apps.list` and `core.apps.get`, over the Data Apps that the host supplies. |
| The tool | `shared/mcpapp` | `open_data_app` and the page's registration. A platform imports it and supplies a `Source`. |
| The MCP layer | `shared/apikit/mcp.go` | Says who may call each tool (`PageOps`), and lets a host add tools that aren't ops (`AddTools`). |
| appserve backend | `internal/appserve` | Reads Data Apps from the repo, and embeds the page. |
| `anfra serve` | `cmd/anfra/serve.go` | Offers the tool and the page on `/mcp`. |

## The tools

| Tool | Who may call it | What it does |
|---|---|---|
| `core.apps.list` | The model | Returns the path and title of each Data App the caller may open. |
| `core.apps.get` | The model and the page | Returns a Data App's HTML: for the page to run, or for a model that wants to see how it is built. |
| `open_data_app` | The model | Takes a Data App's path, such as `apps/sales.html`. Returns a short text for the model, and for the page, the path, the title, the reader and the origins the Data App may load from. Names the page to show. |
| `core.show`, `core.query` | The model and the page | What they do today. |
| Every other tool | The model | What it does today. |

"Who may call it" is the tool's `_meta.ui.visibility`. anfra sets it on every tool, because a page may call any tool that doesn't have it. It asks the chat app to keep the page from calling the others, such as `core.cache.clean` or `core.ingest`.

The chat app enforces visibility, so it isn't an access control. A chat app that ignores it only lets the page call tools that the caller may call anyway.

### Listing and reading are commands, showing isn't

anfra defines each capability once, as a command, and serves it on every door ([philosophy](philosophy.md#define-once-serve-everywhere)). So listing Data Apps and reading one are commands: `anfra apps list` and `anfra apps get` in the CLI, `core.apps.list` and `core.apps.get` over HTTP and MCP. The host supplies the Data Apps (`CommandContext.DataApps`), since only it knows where they are kept and who may open each.

`open_data_app` exists only over MCP. It names the page that the chat app shows, which means nothing in a terminal or over HTTP.

**What the page needs is in the result's `structuredContent`,** not its `_meta`. Chat apps don't all pass `_meta` on. A chat app may show the model what's in `structuredContent`: the Data App's path and title, the reader's name, email, role, time zone and permissions, and the allowed origins. On `anfra serve`, the name is the user account that runs the server, and there is no email. The Data App's HTML isn't there. The page gets it with `core.apps.get`.

### What `open_data_app` says

Its text is what the model repeats to the user. anfra can't know whether the chat app showed the page. If the text said that the Data App was open, the model would tell the user so even when nothing appeared. The text says only that it's ready:

> The Data App "Sales" (apps/sales.html) is ready. If the user can't see it in the chat, give them this link: http://127.0.0.1:7878/apps/sales
> You can't see what it shows. To answer questions about its numbers, query its datasets: sales.

- The link starts where the caller reached the server, as an export's does ([export stores](export-store.md)).
- For a path that isn't a Data App, the tool fails with `not_found`, and the message lists the Data Apps there are. The model can then correct itself without another call to `core.apps.list`.

## The page

There is one page for every Data App, `ui://anfra/data-app.html`: a single HTML file with its script inline.

**The page is anfra's own code, and never the Data App itself.** Whatever runs as the page can call the server's tools, so a Data App there could run raw SQL or skip its list of datasets. The page mounts the Data App in the SDK's sandboxed frame, exactly as `anfra serve`'s page does ([security](security.md#data-apps-run-sandboxed)).

### Opening a Data App

```mermaid
sequenceDiagram
  participant M as Model
  participant C as Chat app
  participant P as anfra's page
  participant S as anfra
  M->>S: open_data_app(app)
  S-->>C: text, and what the page starts from
  C->>S: read ui://anfra/data-app.html
  C->>P: show it, with the tool's result
  P->>S: core.apps.get(app)
  P->>S: core.show
  P->>P: mount the Data App in its frame
  loop each query, and each filter change
    P->>S: core.query
  end
```

Every call the page makes to `core.show` and `core.query` names the Data App in `call_origin.data_app`, as `anfra serve`'s page does. So the Data App can query only [the datasets it lists](data-apps.md#the-datasets-an-app-uses). It can't change or leave out the name, because it reaches the server only through the page.

This limits the Data App's code, not the caller. A model or another MCP client that calls `core.query` itself can leave `call_origin` out, and then gets whatever the server lets that caller query.

### Reaching anfra from the page

The SDK's API client takes the `fetch` it should use (`coreClient` in `web/sdk/src/api/client.ts`). The page gives it one that turns `POST /core.query` into a call to the tool `core.query`, so the SDK's client, backend and dataset loading are used as they are.

The client expects a query's result as a stream of events, and a tool call returns one JSON result. The page's `fetch` turns that result into the events.

### Queries with many rows

Over HTTP, a Data App's query streams every row. Over MCP, a query returns at most 10,000 (`MaxPageSize`), with `has_more: true` when there are others. A Data App that adds the rows up itself would show a wrong total.

So when `has_more` is true and the Data App didn't ask for a page, the query fails with `result_too_large`. The rest of the Data App keeps working.

### What the page may load

The page declares the SDK's CDNs and font hosts, and the repo's `apps.allow_origins`, in `_meta.ui.csp`. The frame's own policy still applies inside, so a Data App is held to both.

Two things that work under `anfra serve` may not work in a chat:

- **Libraries that use `eval`.** anfra allows it, but a chat app may not.
- **Images from other sites.** anfra allows any `https` image, but a chat app allows only the declared origins.

### What a Data App has there

Only the `core` plugin: queries and filter suggestions. A Data App that offers more should check that the plugin is there, as on any host ([SDK plugins](sdk-plugins.md)).

- **`export` and `render` are left out.** They end in a download, which a chat app's frame blocks or does in its own way.
- **`inspect` and `lineage` are left out.** They are for the author, who has `anfra serve`.
- **There is no live reload.** After an edit, ask for the Data App again.
- **Errors in its own code aren't logged.** The page can't reach the route that `anfra serve`'s page sends them to.

The page follows the chat app's light or dark theme. Where the chat app offers full screen, a bar above the Data App has a button for it.

## What a platform supplies

Core has the tool, the page and the commands. A platform has the Data Apps, and decides who may open them. anfra Cloud needs both parts. `anfra serve` is in core, and needs nothing from anfra Cloud.

`shared/mcpapp` knows nothing of repos on disk or of users. Whoever serves it passes in the page's HTML, and a `Source`: the Data Apps that the caller of this request may open.

- **`Read`** returns a Data App's definition, its reader and its link, if it has one. A platform checks here that the caller may open it. For one they may not, it fails with `not_found`, as if the app didn't exist.
- **`Paths`** lists the Data Apps the caller may open, for when a path is wrong.
- **`AllowedOrigins`** are the origins Data Apps may load from.

A Data App's title and datasets are read from its definition, so a platform doesn't supply them.

`anfra serve` supplies the repo's files and `apps.allow_origins`. It has no sign-in, so its reader is the same for everyone: the user that runs the server (`LocalReader`). anfra Cloud invokes its own ops as the caller, so that its permission checks and rate limits apply.

**The page has to be passed in because it is a build output.** `anfra serve` embeds its own build, which `pnpm build:web` puts beside its browser pages. But anfra Cloud imports anfra as a Go module, which holds only committed files, so the page wouldn't be there. The page is therefore also published in the SDK's npm package, and a platform takes it from the same release as its anfra module.

### When the tool is there

It is on by default, with no setting of its own. `anfra serve` registers it when it serves both MCP and Data Apps, so `--no-mcp` or `--no-apps` turns it off. `--no-apps` also turns off `core.apps.list` and `core.apps.get`. An anfra built without the page leaves it out too, and logs a warning that says how to build it. The page calls the ops the server serves, so `--restrict-to` applies to its queries too. At either level, callers can still list, read and open every Data App.

## Security

Data Apps in chat add these to [the trust model](security.md):

- **Query results pass through the chat app.** It may keep them. The same results already reach a chat app through `core.query`, so whoever may turn MCP off can turn this off with it.
- **The page is trusted, and the Data App isn't.** A Data App can send messages to any window around it. The page accepts the Data App's messages only through the SDK's bridge. The chat app must take calls to anfra's tools only from the page, not from a frame inside it. anfra can't enforce that.
- **The text a model reads holds names from the repo**: a Data App's title, path and datasets. Someone who can edit the repo can write to the model this way, as they already can through a dataset's description.

## Alternatives considered

- **A page for each Data App,** with the definition inside. It saves a call. But a chat app may read pages ahead of time and keep them, so an edited Data App could show its old version, and every Data App would have to be listed as a tool or a resource.
- **Showing any query's result as a chart,** without a Data App. It's useful in a chat, but anfra would have to own a chart UI, which it leaves to authors today. It can come later, on the same page and tools.
- **Streaming rows through more calls,** page by page, so that a query could return more than 10,000. Nothing holds the result between calls, so each page would run the query again, and the pages might not match.

## Open questions

1. **Do chat apps refuse large results from the page?** anfra adds no limit for it until we see a Data App fail.
2. **How should `/mcp` accept a public address behind a proxy on the same machine?** The MCP library refuses a request that arrives on a loopback address with another host name (`403 invalid Host header`), to protect local servers. A proxy that forwards to `127.0.0.1` and keeps the public host name is refused too. For now, the proxy has to send a loopback address as `Host`, for `anfra serve` and for a self-hosted anfra Cloud. anfra Cloud checks a credential on every request, so it could turn the check off (`DisableLocalhostProtection`). `anfra serve` has no sign-in, so it needs the check.

## Later

- Tell the model which Data App is open and how it is filtered (`ui/update-model-context`), so that a question can refer to what's on screen.
- Let a click in a Data App ask the chat about it (`ui/message`).
