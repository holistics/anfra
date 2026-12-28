# anfra Desktop

*A prototype runs from source, on Linux: `pnpm start:desktop`. [What it showed](#what-the-prototype-showed) is below.*

A desktop app around `anfra serve`, for people who don't use a terminal. They install one app, open a project, ask their own coding agent for a Data App, and see it running with live data.

This is the high-level design. Each part gets its own detail before it is built. Why Electron, and what we tested, is in [desktop shell](../research/desktop-shell.md).

## Decisions

| Topic | Decision | Why |
|---|---|---|
| Framework | Electron | A Data App beside the app's own page needs two web views in one window, which Tauri still marks unstable. Electron also runs agents that need Node, without the user installing it |
| Server | The bundled `anfra serve`, as a child process | `serve` is a program, not a library, and starts sidecars of its own anyway. A server crash doesn't close the app, and the CLI and the app run the same code |
| Windows | One project per window | A server serves one repo |
| What a window shows | One Data App or UI page at a time. Another one picked in the sidebar replaces it | It is the simplest to use and to build. [Tabs](#no-tabs-yet) wait until we have more input |
| Where a Data App runs | In a web view of its own, showing `anfra serve`'s page | The page with access to the machine stays separate, and a bad Data App doesn't stop the chat ([tested](../research/desktop-data-app-view.md)) |
| Chat | About one Data App, which can have several. Only for building Data Apps, so UI pages have none | A chat belongs to what it builds, and a long one can be started afresh |
| Chat components | shadcn-vue's, with Comark for Markdown | appserve already builds on shadcn-vue, and the components take any agent's messages ([compared](../research/desktop-chat-ui.md)). The ones the chat uses are copied to `desktop/src/page/components/ui` |
| The user's Claude Code setup | Shared in full: sign-in, settings, skills, plugins and MCP servers | The agent works as well here as when the user runs it directly ([below](#the-users-own-setup)) |
| Agents at work | One per window. Switching to another Data App stops it, and so does closing or quitting. The app asks the user first | The user always sees what the agent does ([below](#switching-while-the-agent-works)) |
| First agent | Claude Code. Codex and Antigravity (`agy`) follow once it is stable | The prototype already runs it |
| Data without a warehouse | CSV files, through DuckDB | A first run needs no credentials |
| Releases | In anfra's own GitHub releases, at the same version | One tag builds both ([below](#releases-and-updates)) |
| Code | A `desktop/` folder in this repo | The same |
| Deferred | Tabs, code signing and usage tracking | The first versions are for internal testing |

## The window

```text
┌─────────────────────────────────────────────────────────────────┐
│ [sidebar]                                                [chat] │
├─ sidebar ───┬────────────────────────────┬──────────────────────┤
│ + New       │                            │ title  [chats] [new] │
│ Data Apps   │  the Data App              │ chat                 │
│ Data        │  (its own web view)        │ (the app's page)     │
│ Settings    │                            │ message      [model] │
└─────────────┴────────────────────────────┴──────────────────────┘
```

The sidebar lists what the project has. A click there replaces what the window shows.

The project's name, at the top of the sidebar, opens a menu of the other recent projects, with **New project…** and **Open project…** for any other. A project picked there opens in a new window, and this window's server and agent carry on. If a window already has that project, it comes to the front instead. **Close project**, at the end of the menu, goes back to the [start window](#the-start-window).

- **A Data App** has its chat on its right. It runs in an Electron web view of its own. The user drags the edge between the two to resize the chat.
- **The row at the top** has a button at each end, which hides and shows the sidebar and the chat. They have a row of their own because the Data App's web view covers whatever the page draws under it. A hidden chat goes on working, and shows again when its agent needs the user's answer.
- **Menus and dialogs:** the app's page can't draw over that web view. The Data App's own menus, such as Download, are drawn by the page inside it. A dialog over the whole window needs a view on top, as the command palette has.
- **The command palette** (Ctrl+K, or ⌘K on macOS) lists the commands of the Data App that shows, the project's Data Apps, and the app's own commands. It is a menu item, so the keys work wherever the focus is, also inside a Data App. It is a page of the app, in a transparent view over the whole window. The app asks the Data App's page for its commands, and takes only text from the answer.
- **A UI page** (data sources, datasets and metrics, settings) is a page of the app itself, at full width.
- **New Data App,** at the top of the sidebar, shows only a new chat. The Data App appears beside it once the agent creates its file.
- **A link in the chat** to another Data App of the project replaces what shows too.

**Memory.** A window has at most one Data App's web view and one agent. The agent adds about 290 MB from its first message on: 90 MB for the adapter and 200 MB for Claude Code.

### No tabs yet

An early prototype had a tab for each Data App, with its chat and its agent. We left them out of the first version until we know from users whether they need several Data Apps open at once. Tabs also cost more than a tab bar: a web view and an agent for each, agents that change the same files at the same time, and a new Data App that several chats could have made.

### The start window

The app starts with the project that was opened last, of those still there. Without one, it starts with a small window of its own, 980 by 640 and of a fixed size, where the user picks a project. The three ways to one are on its left, and the recent projects on its right. Without recent projects, only the three buttons show, in the middle.

| Button | What it does in the folder the user chooses |
|---|---|
| **New project…** | Runs `anfra init`, and opens the project. A folder that is a project already only opens |
| **New sample project…** | Runs `anfra init --example`, which downloads the sample from GitHub, and opens it. Closing the start window stops the download |
| **Open project…** | Opens the project there. If there is none, the start window says so |

- **Opening a project closes the start window,** once the project's window shows. Closing a project brings it back. We chose two windows over one that changes its size, which would jump on the screen. Obsidian does the same.
- **A folder that has files already** is used only after the user agrees. `anfra init` replaces no file, but its files would land among the user's.

### Settings

**Settings** in the project's menu, or `Cmd/Ctrl+,`, takes the place of the project in its window. The sidebar turns into a list of sections, in two groups:

| Group | What it sets |
|---|---|
| **App** | What applies to this computer, in every project: the agent, the theme and the versions |
| **Project** | What applies to the open project alone |

Every section is built the same way. A module in the main process does the work, the page asks it through a typed request in `desktop/src/bridge.ts`, and a component shows the answer. The page never touches a file. A new section is one entry in `desktop/src/page/settings/settingsSections.ts`, and its component.

**Data sources** lists the databases in the project's `.anfra/data_sources.yml`, and adds, changes, tests and deletes them.

- **The file stays the user's.** The app changes only the values the user changed. Comments and references such as `${PG_PASSWORD}` stay as written. A data source whose whole connection is one reference can only be changed in the file.
- **Passwords stay in the file,** which `anfra init` keeps out of Git, until the system's credential store [can hold them](#security). The page is told that a password is saved, never what it is.
- **A test comes after saving,** because `anfra query` reads the file. One that fails doesn't undo the save.
- **A DuckDB file has to exist.** anfra creates one that doesn't, so a wrong path would seem to work.
- **The list of database types** is a copy of anfra Cloud's, plus DuckDB, in `desktop/src/dataSourceTypes.ts`.

**Repo settings** and **Data Apps** show the settings in `.anfra/config.yml`: how queries run, and what Data Apps may reach and do.

- **anfra describes the settings.** `anfra config show --with-schema` gives each one's label, description, type, value, and what set it. A setting that a newer anfra adds shows without a change to the app. One of a new top-level part, beside `query`, `aql` and `apps`, needs a section.
- **anfra checks and writes each change,** with `anfra config set` and `unset`. The page shows a refusal beside the setting, in anfra's words.
- **`config.local.yml` wins,** so a setting it holds is read-only, and the page says where to change it.
- **The server restarts when a change needs it.** The chat, its agent and the Data App stay. The app doesn't restart a server it didn't start, so it asks the user to.

**anfra Cloud** links the project to the organization it publishes to, and signs the user in.

- **The organization is the project's:** `org.url` in `.anfra/config.yml`, so everyone who has the project publishes to the same one. **Unlink** takes it out.
- **The sign-in is the computer's.** The app uses `anfra auth login`, `status` and `logout`, so it shares the sign-in with the CLI and with every project of that organization. Signing out says so first.
- **The browser decides.** The user approves the sign-in there, and can choose another organization than the one they typed. An unlinked project takes the one they chose. A linked one keeps its own, and the page says that they differ.
- **Publishing isn't in the app yet.** `anfra publish` does it, in a terminal or by the agent.

## The server

Each window has one server, shared by its Data App, its agent and the CLI. The app attaches to a compatible server already running for the project. Otherwise it starts one, and stops it when the window closes. It never stops a server it didn't start.

## The chat and the agent

Each chat is a session of its own with the agent, over the [Agent Client Protocol](https://agentclientprotocol.com) (ACP). The agent runs in a process of its own, which starts at the first message and stops when the user leaves the chat. The chat is [linked to its Data App](#linking-a-chat-to-its-data-app), so it can be continued later.

The message box shows the model that Claude Code uses, once the agent has started. The user can't change it there: it follows their own setup.

The chat can also create and change the semantic model while it builds a Data App. Without that, a new user would have no way to get a first model. The datasets and metrics page only shows the model.

### Switching while the agent works

Only the chat that shows has an agent. If the agent hasn't finished when the user opens another chat or Data App, or starts a new one, the app first asks:

- **Stop and switch** stops the agent. The changes it has made stay in the project, and may be incomplete. The chat stays with its Data App, says that it was interrupted, and goes on with the user's next message.
- **Keep working** changes nothing. It is the default.

The app asks the same before the user closes the project or the window, or quits. The chat that showed comes back when the project is opened again, also when it has no Data App yet.

An agent that waits for the user's answer hasn't finished either, so the app asks then too. When the agent has finished, the app switches without asking, and stops the agent's process. The next message starts it again in the same session. A message the user typed but didn't send is there when they come back, as long as the project stays open.

Opening [Settings](#settings) doesn't stop the agent. The chat and the Data App are only hidden, the agent can still check the Data App, and the sidebar says when it waits for the user's answer. The command palette leaves out the hidden Data App's commands, and a Data App picked in it closes Settings.

### The user's own setup

The agent should do as well in the app as when the user runs Claude Code directly. So the app uses the user's own setup and changes none of it: sign-in, settings, permission rules, hooks, skills, plugins, MCP servers, memory and `CLAUDE.md`, and the project's own settings too. The adapter, the program that connects Claude Code to ACP, already loads all of this.

To keep the two the same, the app also needs to:

- **Leave the system prompt and the permission mode alone.** Both then follow Claude Code and the user's settings.
- **Show the agent's questions.** The app tells the adapter that it can show forms, and shows each one in the chat with its choices and a field for the user's own words. Without that, the adapter turns off Claude Code's tool for asking the user.
- **Start the agent with the environment of the user's login shell.** An app opened from the macOS Dock doesn't get it, so the agent could miss programs and API keys that it finds in a terminal.

The app also adds its own `anfra` as the last entry of the agent's `PATH`. Someone who installed only the app has no other, and without it the agent can't look at the model or check a query.

One difference stays. The app runs the version of Claude Code it was tested with, which may not be the one the user has installed.

### Linking a chat to its Data App

A chat opened from an existing Data App is linked from the start. A new chat has no file yet, so the app links it to the first new `.html` file that appears under `apps/` while its agent works. The server's file events tell of the file, however the agent wrote it. Only one agent works in a window, so the file is taken to be that agent's. A file that the user, or an agent in a terminal, adds at that moment would be linked by mistake.

Other files the chat creates only appear in the sidebar. If the chat renames its Data App, the link follows, and so do those of the Data App's other chats. If the file is deleted, the chat stays.

The agent is told which Data App shows beside the chat, so the user can say "this page". The app adds a mention of the file to the first message, and again when the file changes.

### Going back to a chat

A Data App can have several chats, and opening it brings back the one used last. The header of the chat has its title and two buttons:

- **Chats** lists the chats of this Data App only, the last used first. After picking one, the next message goes on in the same session with the agent. In a chat that has no Data App yet, it lists the others that have none, so the user can go back to one from **New Data App**.
- **New chat** starts afresh on the same Data App. The earlier chat stays in the list.

Claude Code gives the chat its title. Until it does, the first message is the title.

The app keeps the link and the session's ID in its own data folder, not in the repo, because a session exists only on one machine. Two things follow:

- **The app keeps its own copy of what the chat showed.** Claude Code [deletes sessions after 30 days](https://code.claude.com/docs/en/claude-directory#cleaned-up-automatically) by default. After that the chat can still be read, but continuing it starts a new session.
- **Moving the project's folder loses its links,** because anfra identifies a repo by its path.

### What the agent did

The chat has a line for each tool call, in words the user knows: the agent's own description of a command, or "Edited orders.model.aml +12 −3". The line opens on the command, the diff and the result. A call that failed opens by itself.

Calls that follow each other become one line. While the agent works, it says what the agent does now. After that, it counts what they did: "Edited 2 files · ran 3 commands · checked the Data App · 1 failed". It opens by itself when a call in it, or in a subagent's, needs the user's permission. A question for permission always shows the whole command, never only its description, because the agent wrote that.

What the agent thinks shows while it thinks, a few lines high, and then closes. The last line says that the agent works, and after 30 seconds for how long. A finished turn says "Worked for 3m 12s". That time leaves out the wait for the user's answers. A chat from before the app kept the time shows none.

### Checking its Data App

The agent sees and tries the Data App it builds, in the same view the user looks at. It needs no browser, Node.js or script of its own, because the user may have none.

The app offers it one tool, `cdp`, which runs a command of the [Chrome DevTools Protocol](https://chromedevtools.github.io/devtools-protocol/) (CDP) and answers its result. CDP is what browser tools are built on, so the agent already knows it. It takes pictures, runs scripts, clicks, and changes the size, theme or time zone.

- **The tool comes over ACP.** The app is an MCP server for its own chats, on the connection it already has with the agent. Nothing is added to the user's setup. An agent that can't take a server this way doesn't get the tool.
- **It reaches only that chat's Data App.** [Security](#security) says how.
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
- **Opening a project doesn't ask whether the user trusts it.** A project's settings can hold hooks, which run commands, and rules that allow actions. Claude Code asks about this itself in a terminal, but not through the adapter. So in the app they apply from the first message to the agent, without a question.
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
2. **A Data App page for the desktop app,** `?platform=desktop` (done). It leaves out what the app has itself: the sidebar and the command palette. `web/appserve/src/lib/platform.ts` lists the differences. The page keeps the header, whose menus must be drawn inside the web view. PDF export leaves out the header too.
3. **Authentication and the credential store,** as in [Security](#security).

## Order

1. **Foundation:** the host support in core, `desktop/`, opening a project, starting and stopping its server, showing a Data App, and the release job for all three systems.
2. **Chat:** Claude Code's download and sign-in, and a Data App with its chat, whose agent [checks what it builds](#checking-its-data-app).
3. **Internal alpha:** the UI pages, CSV import, a form to connect a database, and errors shown on screen.
4. **External beta:** signing, auto-update on macOS, authentication and the credential store, export, publish to anfra Cloud, and usage tracking.

## What the prototype showed

We used it as a new user would, with Claude Code and anfra's skills already set up. Claude Code built a Data App from the sample project, changed it after a restart, and built another in a new project that held only a CSV file. Each opened beside its chat by itself.

At first the agent couldn't see what it built. A chart named every month one too early, and only a check in a browser found it. The agent now [checks the page itself](#checking-its-data-app): with the same mistake put back, it found it and the line that caused it in 71 seconds. In a new chat, it tried every control of the page it built without being asked.

These gaps are left, the ones that matter most first:

- **A new project has no data.** The app makes one from the [start window](#the-start-window), and the user connects a database in [Settings](#settings). For a CSV file, they have to ask the agent.

  > Open: whether the app asks for a CSV file or a database when it makes the project, before the UI pages and the CSV import exist.
- **The app depends on the skills the user has.** With older ones, the agent ends its answers by asking the user to run `anfra agent setup` in a terminal. We haven't tried it without any.

  > Open: whether the app brings anfra's skills with it, or installs and updates them in the user's setup.
- **An error doesn't reach the chat.** The Data App's header marks it, but the user has to tell the agent about it. The agent can read the errors once it looks.

  > Open: whether the app tells the agent by itself, or offers the user a button to send the error.
- **A file in the project only shows in its folder** when the user follows a link to it, unless it is a Data App. The app doesn't open it, because the agent wrote the link, and opening a file can run it.

  > Open: whether the app shows text files itself, to read only.
- **A crash of the app leaves its server running.** The fix is a change in core.

  > Open: whether to make that change, the first of the [changes in core](#changes-in-core), before the internal alpha.

## Known limits

- **Unsigned apps:** testers must approve the first open on macOS, and may see a warning on Windows.
- **DuckDB locks:** while a project is open, its server can hold its DuckDB file, and other programs can't open it ([why](motherduck-copy.md)).
- **MCP over ACP is new:** the ACP library still marks it unstable. The app pins the versions of the library and of the agent, so a change can only come with an update of ours.
- **Not tested yet:** Electron on macOS and Windows, a completed sign-in, and any installer or update.
