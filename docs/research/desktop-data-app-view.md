# Where a Data App runs in the desktop app

> Status: decided on 2026-12-23, a separate web view; nothing built. Tested with Electron 45.8.2 and anfra 0.28.0, on Linux x64 only.

In the [desktop app](../designs/desktop.md), the chat's page can reach the machine: it starts agents and reads the project. A Data App must not have that access, because anyone, or any agent, may have written it. Which page should hold the Data App?

- **A separate web view.** An Electron `WebContentsView` shows `anfra serve`'s own page for the Data App, beside the app's page.
- **A frame in the app's page.** The app's page runs the SDK's host code and mounts the Data App itself. The UI prototype does this.

**Decision: a separate web view.** Both keep the Data App away from the machine and keep the chat responsive. The separate view also lets the app's page have a strict content policy, keeps one Data App's failure from stopping the others, and reuses the page `anfra serve` already has. It costs about 40 MB more for each extra tab, and menus from the app's page can't be drawn over it.

## Both use the same sandbox

The SDK always runs a Data App in a sandboxed frame ([security](../designs/security.md#data-apps-run-sandboxed)). A separate view doesn't replace that frame. It changes the page around it:

```text
Separate web view                       Frame in the app's page

app's page   (access to the machine)    app's page   (access to the machine)
web view     (no access)                └─ Data App's frame   (sandboxed)
└─ Data App's frame   (sandboxed)
```

## What we tested

We opened five copies of the sample project's Data App, with live queries and four charts each, in a hidden window. We ran each option three times.

| | Separate web view | Frame in the app's page |
|---|---|---|
| The Data App can reach the app's bridge to the machine | No | No |
| The page around the Data App can reach it | No | Yes |
| Processes for five Data Apps | Ten: a page and a frame for each | One, shared by all five |
| One Data App is busy for 4 seconds: the chat | Not affected | Not affected |
| One Data App is busy for 4 seconds: another Data App | Not affected | Stuck until it ends |
| One Data App's process is killed | The other Data Apps and the chat keep running | All five Data Apps are lost. The chat keeps running |
| A strict content policy on the app's page (`script-src 'self'`) | Doesn't reach the Data App | Breaks the Data App: its scripts are blocked |
| Timers in a hidden tab | Slowed to about one a second | Run at full speed |
| `printToPDF` | Prints `anfra serve`'s page, with its header and sidebar | Prints the app's page, with the chat |
| Memory with one Data App | 283 MB | 262 MB |
| Memory with five | 484 MB, about 50 MB for each extra one | 292 MB, about 8 MB for each extra one |

Memory is Electron's total, without `anfra serve` or agents. Memory shared between processes is counted once, unlike in the [earlier test](desktop-shell.md#several-views-in-one-window), which gave 230 MB a tab. The five copies were the same small Data App, so different or larger ones will use more.

## Why a separate web view

1. **The app's page can have a strict content policy.** Electron [recommends one](https://github.com/electron/electron/blob/v45.8.2/docs/tutorial/security.md#7-define-a-content-security-policy), and it matters most on the page that can reach the machine. The Data App's frame inherits the policy of the page that holds it, so in the app's page we would have to leave the policy open.
2. **Less code runs beside the bridge.** The SDK's host code, its plugins and the Inspect panel all handle what a Data App sends. In a separate view, a bug in them doesn't give access to the machine.
3. **One bad Data App doesn't stop the others.** An agent may well write a loop that never ends while the user works in another tab.
4. **An agent can debug a Data App without reaching the machine.** See [below](#letting-an-agent-debug-a-data-app).
5. **There is no second copy of appserve.** The view loads the page from the project's own server, so the page and the server are always the same version. A frame in the app's page needs its own copy of that UI. It also needs a proxy, because `anfra serve` refuses requests from other origins.

## Letting an agent debug a Data App

Later, the agent should be able to check the Data App it builds: read its errors, take a screenshot and try its controls. Chromium offers this through the Chrome DevTools Protocol (CDP). We attached to a Data App with Electron's [`webContents.debugger`](https://github.com/electron/electron/blob/v45.8.2/docs/api/debugger.md) in both options, once each:

| | Separate web view | Frame in the app's page |
|---|---|---|
| Run JavaScript in the Data App | Yes | Yes |
| Read its console, errors and network requests | Yes | Yes |
| Read its accessibility tree | Yes | Yes |
| Take a screenshot | Yes, of that view only | Timed out, perhaps because the window was hidden. It would show the app's page, with the chat |
| The page the connection starts at | `anfra serve`'s page, with no access to the machine | The app's page, with access to the machine |

The last row decides it. With a frame in the app's page, one CDP command called the app's bridge to the machine. An agent could use that to get around the permission prompts, unless the app filtered every command.

How to build it:

- **Don't use `--remote-debugging-port`.** It exposes every page of the app to any program on the machine. We reached the bridge through it even with separate views.
- **Pass commands through the app.** The app attaches to the Data App's view, and gives the agent access to nothing else.
- **Start with a few tools,** such as reading errors, taking a screenshot, clicking and running JavaScript. Programs such as Playwright expect a WebSocket address instead, so supporting them needs a filtered one.
- **Attach to the frame inside the view.** The Data App is a child target, reached with `Target.setAutoAttach`. Screenshots work only on the view's own page, so they include appserve's header unless cropped.
- **Reconnect after DevTools.** Opening DevTools on a view ends the app's debugging session.

## What it costs

- **Nothing in the app's page can be drawn over the view.** A `WebContentsView` is [not part of the page](https://github.com/electron/electron/blob/v45.8.2/docs/tutorial/web-embeds.md#webcontentsview), and is layered as a whole.
  - The Data App's own menus and panels, such as Download and Inspect, belong in the view's page.
  - A dialog over the whole window, such as Publish, needs a view of its own on top, or the Data App's view hidden while it is open.
- **The app must place the view.** The main process sets its position and size when the window, the sidebar or the chat is resized.
- **More memory for each open Data App.** The first version has [only one open](../designs/desktop.md#no-tabs-yet).
- **Some features in the UI prototype need a channel between the two pages.** Examples are the line that lists a Data App's sources, and pointing at a block to ask about it. The prototype reads both from the SDK's host code in its own page. The view's page can send this to the app through a small set of messages, and the app must treat them as untrusted input.

## When a frame would be the better choice

- Many Data Apps must show at once, such as thumbnails or a grid. Memory then matters more.
- The app's page no longer needs access to the machine.

## Not tested

- macOS and Windows.
- Drawing over a view, resizing it and keyboard focus. The test window was hidden, so the first cost above comes from Electron's docs.
- Electron's operating system sandbox. This machine doesn't allow it, so the test ran with `--no-sandbox`. That turns off a layer of protection, but we don't expect it to change how pages are split into processes.
- The message channel between the view's page and the app.
- Clicking and typing in a Data App over CDP.
