# Data Apps in chat (MCP Apps)

Someone asks Claude for the sales dashboard, and the repo's own Data App opens in the chat, live, with its filters working. How to use it is in [the usage guide](../usage/mcp-apps.md).

It builds on [MCP Apps](https://modelcontextprotocol.io/extensions/apps/overview), MCP's extension for showing a server's page in a chat. This doc covers only what anfra does with it.

## What it promises

- **One version of a Data App.** The same HTML file opens in a browser and in a chat.
- **A Data App gets no more access in a chat.** It runs in the same sandboxed frame, behind the same bridge, and the server holds its queries to the same limits.
- **No silent cut in a query's rows.** A query whose rows don't all fit fails with an error, instead of returning the first ones.
- **A chat app that shows no page still gets an answer.** The model has a text result, with a link to the Data App where anfra has one to give.

## Architecture

**A Data App isn't converted into an MCP App.** anfra has one MCP App: a page that opens any Data App and runs its HTML unchanged.

```mermaid
flowchart LR
  subgraph page["App page (sdk/mcpapp), in the chat app's iframe"]
    fe["web/sdk/src/mcpapp/page.ts<br/>loading · errors · full screen"]
    host["@holistics/anfra-sdk/host"]
    api["@holistics/anfra-sdk/api<br/>coreApiBackend · loadDatasets"]
    adapter["web/sdk/src/mcpapp/adapter<br/>tool calls · context updates"]
    subgraph frame["iframe sandbox=allow-scripts, srcdoc: opaque origin (sandboxed)"]
      app["@holistics/anfra-sdk/app<br/>bootstrap + app runtime: Anfra"]
      def["Data App definition"]
    end
  end
  subgraph chat["chat app"]
    model["model"]
    client["MCP client"]
  end
  subgraph serve["anfra's MCP server: /mcp"]
    open["open_data_app"]
    core["core commands<br/>core.*"]
  end
  sidecars["anfra-node · canal-query"]
  repo[("repo: apps/, *.aml")]

  def -->|"calls"| app
  app <-->|"bridge: postMessage"| host
  fe --> host
  host --> api
  fe --> api
  api -->|"adapter's fetch"| adapter
  host -->|"state on screen"| adapter
  adapter -->|"core.apps.get, core.show, core.query"| client
  adapter -->|"state on screen"| model
  model -->|"core.apps.list, open_data_app, core.query"| client
  client --> open
  client --> core
  core --> sidecars
  core -->|"core.apps.*"| repo
  open --> repo
  sidecars --> repo
```

This is the same flow as [in a browser](data-apps.md#the-runtime). The page for chat apps (`web/sdk/src/mcpapp`) is a page of its own, and does here what the appserve frontend does there: it mounts the Data App with the SDK's host, and calls anfra through the SDK's API client. Requests then go through the adapter and the chat app to `/mcp`, instead of over HTTP to `/api/core.*`.

The page joins two SDKs:

- **The Anfra SDK's host** runs the Data App in its frame and answers its queries, as in a browser.
- **The MCP Apps SDK** (`@modelcontextprotocol/ext-apps`) talks to the chat app, which passes tool calls on to anfra.

**The adapter** (`web/sdk/src/mcpapp/adapter`) connects them, by translating the messages between them. It has two parts:

| Part | When it runs | What it does | Where |
|---|---|---|---|
| [Tool calls](#the-adapter-tool-calls) | The Anfra SDK calls the core API, such as for a query | Calls the tool of the same name, and gives its result back as the API's response | `toolCalls.ts` |
| [Context updates](#the-adapter-context-updates) | The Data App loads, or its filters, selection or queries change | Sends the model the new state, if the chat app accepts it | `contextUpdates.ts` |

The adapter is part of the page, so it runs only in a chat. The page connects both parts when `open_data_app`'s result arrives. Another kind of message between the two SDKs would be another part.

### How the page wraps the SDK

`anfra serve`'s own page shows Data Apps in a browser ([the runtime](data-apps.md#the-runtime)), and this page shows them in a chat. Both wrap the same `@holistics/anfra-sdk/host` and use the same `@holistics/anfra-sdk/api`.

In a browser:

```text
browser
  web/appserve
    sdk/host
      iframe: sdk/app
```

In a chat:

```text
browser
  agent chat app
    iframe 1: sdk/mcpapp
      sdk/host
        iframe 2: sdk/app
```

What each part does:

| Part | In a browser | In a chat |
|---|---|---|
| The page around the host | appserve frontend (`web/appserve`) | anfra's page for chat apps (`web/sdk/src/mcpapp`) |
| `@holistics/anfra-sdk/host` | Mounts the sandboxed frame and answers its calls | The same |
| `@holistics/anfra-sdk/api` | Sends requests with the browser's `fetch` | Sends them with the adapter's `fetch` |
| The way to anfra | HTTP, to `/api/core.*` | Tool calls through the chat app, to `/mcp` |

The page (`page.ts`) puts them together in this order:

1. **The client gets the adapter's `fetch`:** `coreClient(url, adapter.fetch)`. This is the only change below `@holistics/anfra-sdk/api`.
2. **The page loads the Data App and its datasets** with that client, through `core.apps.get` and `loadDatasets`.
3. **The host gets a `Backend` over the same client:** `coreApiBackend`, in the `core` plugin. When the Data App runs a query, the frame calls the host over the bridge, the host calls the `Backend`, and the `Backend`'s request goes out as a tool call.
4. **The host mounts the Data App's HTML** in its frame with `host.mount()`, with the same content policy and bridge as in a browser.
5. **The adapter listens to the mounted Data App** with `adapter.followView()`, to tell the model what is on screen.

## What a chat app sees

A chat app is an MCP client. It knows only what `/mcp` offers, which is some tools and one page. It never reads the repo's files.

1. **The model** calls `core.apps.list` if it doesn't know the path, then `open_data_app` with one.
2. **The chat app** loads the page that `open_data_app` names, and shows it.
3. **The page** calls `core.apps.get` for the Data App's HTML, then `core.show` and `core.query` for its data. These calls go through the chat app.

These steps are the same on every server. `anfra serve` reads Data Apps from the repo's `apps/`, as saved now, and anyone who reaches it can open them. A platform, such as anfra Cloud, decides where its Data Apps are kept and who may open each.

A path such as `apps/sales.html` starts at the repo's root on the server, not on the chat app's machine.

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

**What the page needs is in the result's `structuredContent`,** because some chat apps drop `_meta`. A chat app may show it to the model, including the reader's name and email, so the Data App's HTML isn't in it.

### What `open_data_app` says

Its text is what the model repeats to the user. anfra can't know whether the chat app showed the page. If the text said that the Data App was open, the model would tell the user so even when nothing appeared. The text says only that it's ready:

> The Data App "Sales" (apps/sales.html) is ready. If the user can't see it in the chat, give them this link: http://127.0.0.1:7878/apps/sales
> You can't see what it shows, but it may give you its filters and queries as context. If the user asks about what's on screen and you have no such context, ask which filters they set. To answer questions about its numbers, query its datasets: sales.

- The link starts where the caller reached the server, as an export's does ([export stores](export-store.md)).
- For a path that isn't a Data App, the tool fails with `not_found`, and the message lists the Data Apps there are. The model can then correct itself without another call to `core.apps.list`.

## The page

There is one page for every Data App, `ui://anfra/data-app.html`: a single HTML file with its script inline.

**The page is anfra's own code, and never the Data App itself.** Whatever runs as the page can call the server's tools, so a Data App there could run raw SQL or skip the limits on what it may query. The page mounts the Data App in the SDK's sandboxed frame, exactly as `anfra serve`'s page does ([security](security.md#data-apps-run-sandboxed)).

### Opening a Data App

```mermaid
sequenceDiagram
  participant M as Model
  participant C as Chat app
  participant P as anfra's page
  participant S as anfra
  Note over M,S: The chat app passes on every call from the model and the page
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

Every call the page makes to `core.show` and `core.query` names the Data App in `call_origin.data_app`, as `anfra serve`'s page does. So the Data App can query only [the datasets it lists](data-apps.md#the-datasets-an-app-uses), and if it declares its queries, [run only those](app-declaration.md#checking-a-call). It can't change or leave out the name, because it reaches the server only through the page.

This limits the Data App's code, not the caller. A model or another MCP client that calls `core.query` itself can leave `call_origin` out, and then gets whatever the server lets that caller query.

### The adapter: tool calls

The page gives the Anfra SDK the adapter's `fetch` to use in place of the browser's, so the SDK itself needs no change. For each call:

1. **The SDK makes its usual request,** such as `POST /core.query` with a JSON body. Nothing is sent to that address.
2. **The adapter turns it into a tool call.** The end of the path is the tool's name, and the body is its arguments. It calls the tool with the MCP Apps SDK's `app.callServerTool()`.
   A call may take 10 minutes, since the MCP SDK's own limit is one. A server or a chat app may stop it sooner.
3. **It reads the tool's result** from `structuredContent`, or from the text when the chat app passes on only that.
4. **It returns the result as the API's JSON response,** or a failure as the API's error body. This is the same for every tool but `core.query`, the only op that streams. The SDK reads its answer as events, so the adapter splits the one result into them: `compiled`, `header`, `rows`, `summary` and `end`.

### The adapter: context updates

The server doesn't know what the user has filtered, because that happens in the page. So the adapter tells the chat app, with [`ui/update-model-context`](https://github.com/modelcontextprotocol/ext-apps/blob/main/specification/2026-01-26/apps.mdx), when the Data App has loaded and after each change.

1. **The Data App's state changes** in its frame: a filter, a selection, or a query that starts or finishes.
2. **The Anfra SDK in the frame sends the page a snapshot** of the whole state (`Snapshot` in `web/sdk/src/host/snapshot.ts`), at most once every 50 ms. The inspect panel reads the same snapshots.
3. **The adapter gets each snapshot** through `mounted.onSnapshot()`. It keeps what the model needs, and stops if there is nothing new to tell.
4. **It sends that as text,** with the MCP Apps SDK's `app.updateModelContext()`.

After the user sets a country filter to Brazil, the text ends with:

```json
{
  "app": "apps/sales.html",
  "title": "Sales",
  "controls": [
    { "name": "country", "label": "Country", "condition": { "operator": "is", "values": ["Brazil"] } }
  ],
  "selections": [],
  "queries": [
    {
      "name": "revenue",
      "state": "success",
      "row_count": 1,
      "call": {
        "query": "explore { measures { revenue: revenue } }",
        "dataset": "sales",
        "input": { "filters": [{ "field": "orders.country", "operator": "is", "values": ["Brazil"] }] },
        "call_origin": { "data_app": { "id": "apps/sales.html", "query": "revenue" } }
      }
    }
  ]
}
```

The text has no rows. `call` is the `core.query` call that the result on screen came from, as the adapter made it: the query's AQL, its filters, its time zone and its Data App. The model gets the same numbers by making the same call, and the server checks it as it did the page's. So it works for someone who may run only [the queries the Data App declares](app-declaration.md#checking-a-call).

To ask something else, the model changes the query and leaves `call_origin` out. That needs access to the dataset.

- **Each text says everything,** because a chat app keeps only the last one.
- **A new filter or selection is sent at once,** and the queries it reruns when they have all finished, not one by one.
- **It covers only controls and queries made with the SDK.** A filter that a Data App writes itself isn't there.
- **The page can't tell whether the model got it.** A chat app may accept the text and never pass it on. `open_data_app`'s text therefore has the model ask the user when it has no context.

### Queries with many rows

Over HTTP, a Data App's query streams every row. Over MCP, a query returns at most 10,000 (`MaxPageSize`), with `has_more: true` when there are others. A Data App that adds the rows up itself would show a wrong total.

So when `has_more` is true and the Data App didn't ask for a page, the query fails with `result_too_large`. The rest of the Data App keeps working.

A result is also limited to 16 MiB (`DefaultMaxPageBytes`), and fails with `page_too_large` past that. The server's message says to stream the result, so the adapter gives one that fits a chat.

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
- **A model reads text that the repo's authors wrote.** `open_data_app` gives it a Data App's title, path and datasets, and `core.apps.get` gives it the whole HTML. What the page tells the model about the screen adds what the Data App's own code sets, such as labels, filter values and AQL. Only that text says that these are data, not instructions. Someone who can edit the repo can write to the model this way, as they already can through a dataset's description.

## Alternatives considered

- **A host of its own for chat,** in place of `@holistics/anfra-sdk/host`. The page could be smaller. But anfra would have a second sandbox, bridge and plugin runtime to keep safe, and a mistake there could give a Data App's code the page's access to the tools.
- **A `Backend` of its own for MCP,** in place of `coreApiBackend`. The host accepts any `Backend`, and this one wouldn't have to turn a query's result into stream events. But it would repeat how requests, filter suggestions and errors are handled, and `loadDatasets` would still need a client. It's worth another look if more ops stream.
- **A page for each Data App,** with the definition inside. It saves a call. But a chat app may read pages ahead of time and keep them, so an edited Data App could show its old version, and every Data App would have to be listed as a tool or a resource.
- **Showing any query's result as a chart,** without a Data App. It's useful in a chat, but anfra would have to own a chart UI, which it leaves to authors today. It can come later, on the same page and tools.
- **Streaming rows through more calls,** page by page, so that a query could return more than 10,000. Nothing holds the result between calls, so each page would run the query again, and the pages might not match.

## Open questions

1. **Do chat apps refuse large results from the page?** anfra adds no limit for it until we see a Data App fail.
2. **How should anfra accept a public address behind a proxy on the same machine?** A proxy that forwards to `127.0.0.1` and keeps the public host name is refused, to protect local servers. Two checks do this:
   - `anfra serve`'s own (`guard` in `cmd/anfra/serve.go`), when it listens on a loopback address. It covers every path, with `400 invalid_request`.
   - The MCP library's, on `/mcp`, with `403 invalid Host header`. It applies to anfra Cloud, and to `anfra serve` when it listens on every interface.

   For now, the proxy has to send a loopback address as `Host`. anfra Cloud checks a credential on every request, so it could turn the library's check off (`DisableLocalhostProtection`). `anfra serve` has no sign-in, so it needs both.

## Later

- Let the model change a filter on screen, with a tool that the page offers (an app tool).
- Let a click in a Data App ask the chat about it (`ui/message`).
