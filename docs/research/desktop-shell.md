# Desktop shell: Tauri or Electron

> Status: decided on 2026-12-22, Electron; nothing built. Versions checked: Electron 45.8.2, electron-builder 26.18.0, Tauri 2.13.1, anfra 0.28.0. The Electron test ran on Linux x64 only.
>
> Since 2026-12-24, the first version has [no tabs](../designs/desktop.md#no-tabs-yet), so it shows one Data App at a time. That is one of the cases [below](#when-tauri-would-be-the-better-choice) that favour Tauri. We looked at this again and stay on Electron, because the chat and the Data App still need two web views in one window, and tabs may come back.

Which framework should the anfra desktop app use? The app runs `anfra serve` for a project, shows its Data Apps, and has a chat with the user's own coding agent beside them.

**Decision: Electron.** The app needs several Data Apps open as tabs, and agents that work without the user installing Node. Electron does both with stable parts. Its costs are a larger app, more memory, a port of the internal Tauri prototype, and a signed app before macOS can update itself.

## What the app needs

| Need | Tauri 2 | Electron |
|---|---|---|
| Chat and several Data Apps in one window | `Window::add_child`, which still [needs the `unstable` feature](https://docs.rs/tauri/latest/tauri/window/struct.Window.html) | [`WebContentsView`](https://www.electronjs.org/docs/latest/api/web-contents-view), with no unstable or experimental label |
| Data Apps look as they do in Chrome | Windows: WebView2 (Chromium). macOS and Linux: [WebKit](https://v2.tauri.app/reference/webview-versions/) | Chromium everywhere |
| Run agents without Node installed | Claude Code and Antigravity: yes. Codex and Gemini CLI: Node must be added | Yes, on the Node inside Electron |
| Export a Data App as PDF | The SDK's own export, which draws charts blank in WebKit | `printToPDF`, which drew the canvas correctly |
| Auto-update on macOS before we have a certificate | Reported to work with an ad-hoc signature | [No: the app must be signed](https://www.electronjs.org/docs/latest/api/auto-updater) |
| Download size | anfra (about 125 MB) and a small shell | anfra and [121 to 159 MB](https://github.com/electron/electron/releases/tag/v45.8.2) of Electron |
| Language | Rust and TypeScript | TypeScript |
| Existing work | The internal prototype runs on it, on macOS | A port |

## Several views in one window

The chat needs access to the machine: it starts agents and reads the project. A Data App must not have that access, because anyone, or any agent, may have written it. So they can't share one page. Each gets its own web view, which is a separate page with its own permissions, placed side by side in one window. With tabs, there is one view for the chat and one for each open Data App.

**In Tauri,** this is the unstable feature. Open bugs include [white views on load](https://github.com/tauri-apps/tauri/issues/10011), [only the last view being drawn](https://github.com/tauri-apps/tauri/issues/11376) and [doubled key presses on macOS](https://github.com/tauri-apps/tauri/issues/8705). In 2024 a maintainer said that both the API and its behaviour are unstable. We found no date for making it stable. The prototype uses two views on macOS without reporting these bugs. More views, and Windows, are untested.

**In Electron,** we tested one chat view and up to five Data App views against anfra 0.28.0, in a hidden window:

- The chat view had its bridge to the machine. The Data App views had neither the bridge nor Node.
- A hidden tab kept its state and kept running, slowed to about one timer tick a second.
- The app knows each tab's address, such as `/apps/alpha`, so it can tell the agent which Data App the user means.
- `printToPDF` wrote a Data App's canvas chart. It also printed appserve's own header, so export needs a page without it.
- Memory was 741 MB with one tab, 968 MB with two and 1,678 MB with five: about 230 MB a tab. This adds up each process's memory, so it counts shared memory more than once. Real use is lower, but tabs left in the background should still be unloaded.

An alternative for either framework is one view, with the tabs drawn inside appserve. It uses less memory, and browser users would get tabs too. But the app would then need a way to learn which tab is active from a page it doesn't trust.

## Agents, with nothing else to install

The [ACP registry](https://cdn.agentclientprotocol.com/registry/v1/latest/registry.json) lists where to download each agent, and its latest version. It installs nothing itself, and is [updated hourly](https://github.com/agentclientprotocol/registry), so the app should pin the versions it was tested with.

| Agent | In the registry as | Without Node on the machine |
|---|---|---|
| Claude Code | A program for macOS and Linux, with Claude Code inside, and an npm package. The same [release on GitHub](https://github.com/agentclientprotocol/claude-agent-acp/releases) also has a Windows program (226 to 254 MB on macOS and Windows) | Works |
| Antigravity (`agy acp`) | A program for each OS | Works |
| Codex | An npm package | Needs a Node to run on |
| Gemini CLI | An npm package | Needs a Node to run on |

We ran Codex's adapter on Electron's own Node, with no other Node on the `PATH`. It started, and offered ChatGPT and API key sign-in. We did not sign in or run a turn. Codex took 408 MB on disk, so the app should download an agent when the user picks it, not bundle it.

Tauri could do the same by shipping a Node of its own.

### Signing in

ACP covers sign-in too. An agent lists its sign-in methods when it starts, and each is [one of two types](https://agentclientprotocol.com/protocol/authentication) here:

- **The agent does it:** the app asks, and the agent opens the browser. We take Codex's ChatGPT sign-in to be this type, since it names no other.
- **In a terminal:** the app runs the agent's own sign-in command in a terminal it shows, and reconnects when the command succeeds. Claude Code uses this type, and offers it only to an app that says it can show a terminal.

We ran the registry's Claude Code 0.119.1 on Linux in an empty home folder. It offered a Claude subscription and an Anthropic Console account. Its subscription command (`claude auth login --claudeai`) tried to open the browser, printed the link, and waited, with a prompt to paste a code if the browser can't return. We did not finish a sign-in. So the app needs a small terminal in its sign-in dialog, but the user should rarely type in it.

## Installers and updates

| | Tauri | Electron (electron-builder) |
|---|---|---|
| macOS | `.dmg`; updates from `.app.tar.gz` | `.dmg`; updates from `.zip` |
| Windows | NSIS `.exe` or `.msi`; updates from the same file | NSIS `.exe`; updates from the same file |
| Linux | AppImage, `.deb`, `.rpm` and others; updates AppImage | AppImage, `.deb`, `.rpm`, Pacman; updates all four |
| Update check | A JSON file, and [a signature of Tauri's own that can't be turned off](https://v2.tauri.app/plugin/updater/) | [`latest.yml` files](https://www.electron.build/docs/features/auto-update), on GitHub Releases or any web server |
| Unsigned on macOS | Updates reported to work. The first open needs a manual approval | No auto-update. The first open needs a manual approval |
| Unsigned on Windows | The docs we read name no signing requirement; not tested | The docs we read name no signing requirement; not tested |

That unsigned Tauri updates work on macOS comes from [other projects' reports](https://github.com/alondero/buildmesh/pull/2485), not from Tauri's docs.

## What a port costs

The prototype has about 9,000 lines of Rust for the app itself, without its tests, and 3,700 lines of TypeScript for its pages.

- **Kept:** the pages. Three of their source files call Tauri directly.
- **Kept:** the data import tool (about 4,300 lines of Rust with the library apps). It already builds without Tauri and can run as a program of its own.
- **Rewritten in TypeScript:** starting servers and agents, windows, permissions and project setup. The design carries over, and much of it is written as pure state machines. The ACP client can use the official TypeScript SDK.

Staying on Tauri isn't free either. The prototype's process handling is Unix-only, so Windows needs new work on both frameworks.

## What others did

OpenCode [moved its desktop app from Tauri to Electron](https://dev.to/brendonovich/moving-opencode-desktop-to-electron-4hip). It named slower rendering and style differences in WebKit, and slow or failed starts of its bundled CLI on Windows. Part of its reason doesn't apply to us: its server is TypeScript and could move into Electron, and anfra's is Go. A December 2026 article says OpenCode is now moving to Rust. We couldn't open it, so we don't know why.

## When Tauri would be the better choice

- Download size or memory matters more than tabs.
- macOS auto-update is needed before there is an Apple certificate.
- The app stays at one Data App per window.

## Not tested

- Electron on macOS and Windows, and any real installer or update.
- Tauri with more than two views, or on Windows.
- A real Data App with queries and a chart library in the Electron test. It used two small pages with a canvas.
- Completing a sign-in to any agent, and Claude Code's on macOS and Windows.
