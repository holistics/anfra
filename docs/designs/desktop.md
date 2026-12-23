# anfra Desktop

*A prototype runs from source, on Linux: `pnpm start:desktop`. [What it showed](#what-the-prototype-showed) is below.*

A desktop app around `anfra serve`, for people who don't use a terminal. They install one app, open a project, ask their own coding agent for a Data App, and see it running with live data.

This is the high-level design. Each part gets its own detail before it is built. Why Electron, and what we tested, is in [desktop shell](../research/desktop-shell.md).

## Decisions

| Topic | Decision | Why |
|---|---|---|
| Framework | Electron | Several Data Apps open as tabs need several web views in one window, which Tauri still marks unstable. Electron also runs agents that need Node, without the user installing it |
| Server | The bundled `anfra serve`, as a child process | `serve` is a program, not a library, and starts sidecars of its own anyway. A server crash doesn't close the app, and the CLI and the app run the same code |
| Windows | One project per window | A server serves one repo |
| Tabs | One per Data App or UI page | Several Data Apps can be open and worked on at once |
| Where a Data App runs | In a web view of its own, showing `anfra serve`'s page | The page with access to the machine stays separate, and one bad Data App doesn't stop the others ([tested](../research/desktop-data-app-view.md)) |
| Chat | One per Data App tab, only for building Data Apps. UI pages have none | A chat belongs to what it builds |
| Chat components | shadcn-vue's, with Comark for Markdown | appserve already builds on shadcn-vue, and the components take any agent's messages ([compared](../research/desktop-chat-ui.md)). The ones the chat uses are copied to `desktop/src/page/components/ui` |
| The user's Claude Code setup | Shared in full: sign-in, settings, skills, plugins and MCP servers | The agent works as well here as when the user runs it directly ([below](#the-users-own-setup)) |
| Several chats at once | No limits and no warnings about shared files | Users stay in control ([below](#several-chats-at-once)) |
| First agent | Claude Code. Codex and Antigravity (`agy`) follow once it is stable | The prototype already runs it |
| Data without a warehouse | CSV files, through DuckDB | A first run needs no credentials |
| Releases | In anfra's own GitHub releases, at the same version | One tag builds both ([below](#releases-and-updates)) |
| Code | A `desktop/` folder in this repo | The same |
| Deferred | Code signing and usage tracking | The first versions are for internal testing |

## The window

```text
┌─ sidebar ───┬─ [ Sales ] [ Marketing ] [ Data sources ] ──────┐
│ Data Apps   │                            │                    │
│ Data        │  the Data App              │  chat              │
│ Settings    │  (its own web view)        │  (the app's page)  │
│             │                            │                    │
└─────────────┴────────────────────────────┴────────────────────┘
```

The tab bar is the app's own. Electron gives windows and web views, but no tab bar.

- **A Data App tab** shows the Data App, with its chat on the right. The Data App runs in an Electron web view of its own. The user drags the edge between the two to resize the chat.
- **Menus and dialogs:** the app's page can't draw over that web view. The Data App's own menus, such as Download, are drawn by the page inside it. A dialog over the whole window needs a view on top.
- **A UI page tab** (data sources, datasets and metrics, settings) is a page of the app itself, at full width.
- **A new Data App** opens a tab with only a chat. The Data App appears once the agent creates its file.
- **Opening a Data App that is already open** goes to its tab.

**Memory.** Each extra Data App's web view added about 50 MB [in our test](../research/desktop-data-app-view.md#what-we-tested) with a small Data App. Each chat's agent adds about 290 MB from its first message on: 90 MB for the adapter and 200 MB for Claude Code. The app unloads the web views of old background tabs, but never one whose agent is working.

## The server

Each window has one server, shared by its tabs, its agents and the CLI. The app attaches to a compatible server already running for the project. Otherwise it starts one, and stops it when the window closes. It never stops a server it didn't start.

## The chat and the agent

Each chat is a session of its own with the agent, over the [Agent Client Protocol](https://agentclientprotocol.com) (ACP). Each has a process of its own, so a crash ends one chat only. It starts at the first message, and is [linked to its Data App](#linking-a-chat-to-its-data-app), so it can be continued later.

The chat can also create and change the semantic model while it builds a Data App. Without that, a new user would have no way to get a first model. The datasets and metrics page only shows the model.

### The user's own setup

The agent should do as well in the app as when the user runs Claude Code directly. So the app uses the user's own setup and changes none of it: sign-in, settings, permission rules, hooks, skills, plugins, MCP servers, memory and `CLAUDE.md`, and the project's own settings too. The adapter, the program that connects Claude Code to ACP, already loads all of this.

To keep the two the same, the app also needs to:

- **Leave the system prompt and the permission mode alone.** Both then follow Claude Code and the user's settings.
- **Show the agent's questions.** The app tells the adapter that it can show forms, and shows each one in the chat with its choices and a field for the user's own words. Without that, the adapter turns off Claude Code's tool for asking the user.
- **Start the agent with the environment of the user's login shell.** An app opened from the macOS Dock doesn't get it, so the agent could miss programs and API keys that it finds in a terminal.

The app also adds its own `anfra` as the last entry of the agent's `PATH`. Someone who installed only the app has no other, and without it the agent can't look at the model or check a query.

One difference stays. The app runs the version of Claude Code it was tested with, which may not be the one the user has installed.

### Linking a chat to its Data App

A chat opened from an existing Data App is linked from the start. A new chat has no file yet, so the app links it to the first new `.html` file under `apps/` that the chat creates:

1. **From the agent's own report.** When the agent edits a file with its own tools, ACP gives the path and the session. This is exact, even with several chats working.
2. **From the server's file events.** A file written by a shell command has no such report. If only one unlinked chat is working, the new file is that chat's.
3. **By asking the user,** when several unlinked chats are working and the first two don't tell. Each of those chats asks whether it created the file.

Other files the chat creates only appear in the sidebar. If the chat renames its Data App, the link follows. If the file is deleted, the chat stays.

The agent is told which Data App its tab shows, so the user can say "this page". The app adds a mention of the file to the first message, and again when the file changes.

A Data App has one chat. Closing the tab keeps it, and opening the Data App again brings it back. A chat with no Data App has nothing that leads back to it, so the app asks before it closes one, and then deletes its copy.

The app keeps the link and the session's ID in its own data folder, not in the repo, because a session exists only on one machine. Two things follow:

- **The app keeps its own copy of what the chat showed.** Claude Code [deletes sessions after 30 days](https://code.claude.com/docs/en/claude-directory#cleaned-up-automatically) by default. After that the chat can still be read, but continuing it starts a new session.
- **Moving the project's folder loses its links,** because anfra identifies a repo by its path.

### Several chats at once

Each Data App is its own HTML file, so chats that change only their own Data App never collide. They can collide on the model: two agents may edit the same dataset file, and one edit can overwrite the other. A model change also reloads every open Data App. The app neither prevents this nor warns about it.

### Checking its Data App

The agent sees and tries the Data App it builds, in the user's own tab. It needs no browser, Node.js or script of its own, because the user may have none.

The app offers it one tool, `cdp`, which runs a command of the [Chrome DevTools Protocol](https://chromedevtools.github.io/devtools-protocol/) (CDP) and answers its result. CDP is what browser tools are built on, so the agent already knows it. It takes pictures, runs scripts, clicks, and changes the size, theme or time zone.

- **The tool comes over ACP.** The app is an MCP server for its own chats, on the connection it already has with the agent. Nothing is added to the user's setup. An agent that can't take a server this way doesn't get the tool.
- **It reaches only that chat's Data App,** also when its tab is in the background. [Security](#security) says how.
- **The user sees it happen.** The page moves while the agent tries it. When the turn ends, the app undoes the size, theme and time zone. The agent has to put back the filters it changed.
- **The chat shows each step** in plain words, with the script or command inside. It doesn't keep the pictures, which took 2.6 MB in one turn.

We [compared this](../research/desktop-data-app-view.md#letting-an-agent-debug-a-data-app) with opening a debugging port, a second copy of the Data App, and an address for the agent's own scripts.

### Installing the agent

The user installs only the app. When they pick an agent, the app downloads it, checks its checksum and unpacks it.

- **Each app release pins the agent version it was tested with.** The [ACP registry](https://github.com/agentclientprotocol/registry) lists where to download each agent, but it only has the latest version and changes hourly.
- **On Windows,** Claude Code's program comes from the same release on GitHub, because the registry has only an npm package for it.
- **The download is large,** about 230 to 250 MB for Claude Code, so it needs a progress screen and a retry.

### Signing in

Claude Code offers two ways over ACP: a Claude subscription, or an Anthropic Console account, which is paid API use. The user picks one, the app runs Claude Code's own sign-in command, and the browser opens. The app never sees the password or the token.

ACP requires the app to show a terminal for this, so the sign-in dialog holds a small one. Users type in it only to paste a code, when the browser can't return to the app.

> Open: whether an app like this may offer sign-in with a Claude subscription. [Anthropic's terms](https://code.claude.com/docs/en/legal-and-compliance) don't let other apps offer Claude.ai login, but let users sign in to the unmodified Claude Code. Ask Anthropic before any external release. If it may not, Claude Code's ACP program has a switch, `--hide-claude-auth`, that leaves Console accounts, API keys and Enterprise plans.

## Security

- **A Data App gets no access to the machine.** Its web view has no bridge to the app. Only the app's own pages do.
- **The agent's debugging stays inside one Data App.** A web view's own debugging connection can reach the app's page and its bridge, so a separate view isn't enough. The app runs only the commands on a short list, and picks the page or the Data App's frame for each by itself. Commands that could open another page, read a file or paste what the user copied are refused. It never opens Electron's remote debugging port, which exposes every page to every program on the machine.
- **The agent follows the user's own Claude Code rules.** The app shows every permission request that Claude Code makes. It doesn't limit the agent to the project, and an action that the user's settings or mode already allow runs without a request.
- **Opening a project asks whether the user trusts it.** A project's settings can hold hooks, which run commands, and rules that allow actions. Claude Code asks this itself in a terminal, but not through the adapter.
- **Before external users,** two changes in core: `anfra serve` authenticates its callers, and a data source's credentials can live in the system's credential store instead of `data_sources.yml`. On macOS the second also needs signed binaries, because the system ties a saved secret to the program's signature.

What stays true even then: the agent sees the rows its queries return, and authentication doesn't stop other programs running as the same user.

## Releases and updates

The app is part of anfra's release, at anfra's version. `install.sh` and `anfra update` follow the repo's latest release, so a separate desktop release marked as the latest would break them.

| System | To install | To update |
|---|---|---|
| macOS (Apple silicon and Intel) | `.dmg` | `.zip` |
| Windows (x64) | `.exe` installer | The same file |
| Linux (x64), for internal testing | AppImage, `.deb` | The same files |

- **Updates:** `electron-updater` checks the latest release, downloads it in the background, and installs it on restart, after stopping servers and agents. Release candidates stay hidden, as they are from `anfra update`.
- **The bundled anfra updates with the app,** never by itself: replacing it would break a signed app.
- **On macOS, auto-update needs a signed app.** Until then, testers reinstall by hand.
- **The desktop build is a job of its own,** so its failure doesn't block the CLI's release.
- **The cost:** a fix to the app alone needs a full anfra release.

## Changes in core

1. **Support for a host app:** `anfra serve --json` prints one line when it is ready. The server stops when the app that started it dies. A setting turns self-update off.
2. **A Data App page without appserve's sidebar,** for tabs: `?sidebar=none` (done). It keeps the header, whose menus must be drawn inside the web view. PDF export leaves out the header too.
3. **Authentication and the credential store,** as in [Security](#security).

## Order

1. **Foundation:** the host support in core, `desktop/`, opening a project, starting and stopping its server, one tab, and the release job for all three systems.
2. **Chat:** Claude Code's download and sign-in, and one Data App tab with its chat, whose agent [checks what it builds](#checking-its-data-app).
3. **Internal alpha:** many tabs and chats, the UI pages, CSV import, a form to connect a database, and errors shown on screen.
4. **External beta:** signing, auto-update on macOS, authentication and the credential store, export, publish to anfra Cloud, and usage tracking.

## What the prototype showed

We used it as a new user would, with Claude Code and anfra's skills already set up. Claude Code built a Data App from the sample project, changed it after a restart, and built another in a new project that held only a CSV file. Each opened in its chat's tab by itself.

At first the agent couldn't see what it built. A chart named every month one too early, and only a check in a browser found it. The agent now [checks the page itself](#checking-its-data-app): with the same mistake put back, it found it and the line that caused it in 71 seconds. In a new chat, it tried every control of the page it built without being asked.

These gaps are left, the ones that matter most first:

- **The app can't start a project.** It opens only a folder where `anfra init` has run, which takes a terminal.

  > Open: whether the app creates a project from an empty folder or a CSV file, and whether that comes before the internal alpha.
- **The app depends on the skills the user has.** With older ones, the agent ends its answers by asking the user to run `anfra agent setup` in a terminal. We haven't tried it without any.

  > Open: whether the app brings anfra's skills with it, or installs and updates them in the user's setup.
- **An error doesn't reach the chat.** The Data App's header marks it, but the user has to tell the agent about it. The agent can read the errors once it looks.

  > Open: whether the app tells the agent by itself, or offers the user a button to send the error.
- **A Data App's chat can't be started afresh.** Its one chat only gets longer.

  > Open: whether starting afresh deletes the earlier chat or keeps it to read.
- **A file in the project only shows in its folder** when the user follows a link to it, unless it is a Data App. The app doesn't open it, because the agent wrote the link, and opening a file can run it.

  > Open: whether the app shows text files itself, to read only.
- **A crash of the app leaves its server running.** The fix is a change in core.

  > Open: whether to make that change, the first of the [changes in core](#changes-in-core), before the internal alpha.

## Known limits

- **Unsigned apps:** testers must approve the first open on macOS, and may see a warning on Windows.
- **DuckDB locks:** while a project is open, its server can hold its DuckDB file, and other programs can't open it ([why](motherduck-copy.md)).
- **MCP over ACP is new:** the ACP library still marks it unstable. The app pins the versions of the library and of the agent, so a change can only come with an update of ours.
- **Not tested yet:** Electron on macOS and Windows, pictures of a background tab there, a completed sign-in, and any installer or update.
