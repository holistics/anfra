# Data Apps in chat

You can open your repo's Data Apps inside a chat app that supports [MCP Apps](https://modelcontextprotocol.io/extensions/apps/overview). Ask for a dashboard, and it opens in the conversation with live data and working filters. How it works is in [the design doc](../designs/mcp-apps.md).

## Connect a chat app

`anfra serve` has an MCP server at `/mcp`, which chat apps connect to. It can run on your own computer, or on a server that other people use too. The repo has to be on the same machine as `anfra serve`, because that's where it reads Data Apps from.

| `anfra serve` runs on | The address to connect to |
|---|---|
| Your computer | `http://127.0.0.1:7878/mcp`, unless `anfra serve` says it's using another port |
| A server | That server's address, such as `https://data.example.com/mcp` |

**If the chat app takes a server's address,** give it that one.

**If the chat app only starts a command,** [connect it through `mcp-remote`](#connect-claude-desktop), as for Claude Desktop.

### Share it from a server

[Running anfra with Docker](docker.md) says how to deploy a repo, and what to set when other people use it. Two things to know before you connect a chat app:

- **It has no sign-in.** Everyone who reaches the server can open every Data App, so keep it on a private network. A chat app on the web can't reach it there.
- **By default, callers can run SQL on your data sources.** [Limit what they can do](configs.md#restricting-callers) with `--restrict-to`. They can still open every Data App and read its HTML.

**If a proxy on the same machine forwards to `127.0.0.1`,** have it send `127.0.0.1` as the `Host` header, and set [`ANFRA_SITE_URL`](docker.md#run-it-on-a-repo) to the public address. With the public host name, `/mcp` refuses the request.

### Connect Claude Desktop

Claude Desktop connects to a server's address from Anthropic's servers, so it can't reach your computer or a private network, with `http` or `https`, even in its Developer Mode. [`mcp-remote`](https://github.com/punkpeye/mcp-remote), a third-party program, runs on your computer and connects it to `anfra serve`. It needs [Node](https://nodejs.org).

1. If `anfra serve` runs on your computer, start it in your repo and keep it running.
2. In Claude Desktop's settings, open **Developer** and choose **Edit Config**. Add anfra to `claude_desktop_config.json`, with [the address to connect to](#connect-a-chat-app):

   ```json
   {
     "mcpServers": {
       "anfra": {
         "command": "npx",
         "args": ["-y", "mcp-remote@0.19.1", "http://127.0.0.1:7878/mcp"]
       }
     }
   }
   ```

   For a server on a private network whose address starts with `http://`, also add `"--allow-http"` to the end of `args`.

3. Quit Claude Desktop and open it again.

`anfra serve` has to be running before you open Claude Desktop, because `mcp-remote` stops if it can't reach it. Every message passes through `mcp-remote`, so keep the exact version in the config, and choose when to update it.

To use several repos on your computer, give each its own port, such as `anfra serve --addr 127.0.0.1:7879`. Then add an entry for each, with its own name and address.

## Open a Data App

Ask for it by name or by path:

> Open the sales dashboard.

> Open the Data App apps/sales.html.

Use the Data App as you would in a browser. Each filter you change runs a new query.

The Data App tells the chat app which filters you set, so you can ask about what's on screen. Not every chat app passes that on to the assistant. If an answer doesn't match your screen, say which filters you mean.

After you edit a Data App, ask for it again to see the change.

## What works differently in a chat

| In a chat | What to do |
|---|---|
| Images load only from the sites Data Apps may load from | Add the site to [`apps.allow_origins`](configs.md#configyml), or put the image in the HTML file |
| A library that uses `eval` may not run | Try the Data App in your chat app, and use another library if it fails |
| Exporting, saving as a picture, lineage and the inspect panel aren't there | Open the Data App in a browser |

## Where your data goes

In a browser, a query's results come straight from `anfra serve`. In a chat, they pass through the chat app, which may keep them under its own terms. Don't open a Data App there if its data mustn't reach that company.

The chat app also gets the Data App's HTML, the names and fields of the datasets it lists, the filters you set, and the queries behind the numbers. It gets the reader's name, which is the user account that runs `anfra serve`, and any error messages. An error's cause can hold SQL, database errors, file paths and connection details. To leave causes out, set [`ANFRA_HIDE_ERROR_CAUSES=1`](configs.md#errors).

anfra uses your data source credentials only to run queries, and doesn't send them to the chat app.

## Turn it off

Start `anfra serve` with one of these:

- `--no-mcp` turns off its whole MCP server.
- `--no-apps` turns off Data Apps, in the browser too.
