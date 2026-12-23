# UI components for the desktop app's chat

> Status: decided on 2026-12-23, shadcn-vue and Comark; nothing built. Tested with Electron 45.8.2 on Linux x64 only, with scripted agent updates instead of a real agent.

The [desktop app](../designs/desktop.md) has a chat beside each Data App. It shows a coding agent's work: streamed Markdown, thinking, tool calls, file changes, a plan, and requests for permission. We won't reuse the UI prototype's own chat components. Which library should we build on?

**Decision: [shadcn-vue](https://www.shadcn-vue.com/docs/ai-elements)'s chat components, with [Comark](https://comark.dev/rendering/vue) for Markdown.** appserve's components already come from shadcn-vue, so the chat gets the same base (Reka UI and Tailwind) and the same design tokens. The components know nothing about where messages come from, so the agent's updates can feed them directly.

## What the chat needs

- **Vue 3 and anfra-design.** The app shares its look with appserve.
- **Messages from the [Agent Client Protocol](https://agentclientprotocol.com) (ACP).** Most chat libraries expect the message format of the Vercel AI SDK, which calls a model from a web server. We have no such server.
- **A strict content policy.** The chat's page can reach the machine, so it runs no inline script and loads nothing from the internet by itself.
- **Safe Markdown.** The agent's text can repeat anything it read, including a hostile file.

## What we compared

| Library | Fit | Why, or why not |
|---|---|---|
| [shadcn-vue](https://github.com/unovue/shadcn-vue) | **Chosen** | Copied into our code, like appserve's components. Has every part below except a menu for commands and files. MIT |
| [AI Elements Vue](https://github.com/vuepont/ai-elements-vue) | No | The best known set, but shadcn-vue now has [its own version](https://www.shadcn-vue.com/docs/ai-elements#migrating-from-ai-elements-vue) and a guide for moving to it. The React original it follows [is moving to shadcn/ui](https://elements.ai-sdk.dev/docs) and was due to be deprecated in November 2026. 11 of its component folders use AI SDK types |
| [Nuxt UI](https://github.com/nuxt/ui) | No | Good chat components, but a second design system beside anfra-design, with its own theme and icons. Its message components take AI SDK types |
| [assistant-ui for Vue](https://github.com/assistant-ui/assistant-ui) | Not yet | Unstyled parts, and it accepts our own message store. The Vue package is at 0.0.9, and it would own the chat's state |
| [Element Plus X](https://github.com/element-plus-x/Element-Plus-X), [TDesign](https://github.com/Tencent/tdesign-vue-next), [MateChat](https://github.com/DevCloudFE/MateChat) | No | Each brings another design system. We didn't look further |
| [acp-components](https://github.com/zvzuola/acp-components) | No | Made for ACP, with permissions, plans and diffs, but its UI is React. Useful to read |

## Which component shows what

| In the chat | shadcn-vue component |
|---|---|
| The list of messages, and following the newest one | Message Scroller |
| The user's message | Message, Bubble |
| The agent's text | Message, with Comark and shadcn-vue's Typeset styles |
| Thinking, tool calls, the plan | Trace |
| Command output and code | Code Block, which highlights with Shiki |
| A file change | Code Block, showing a diff made with [`diff`](https://github.com/kpdecker/jsdiff) |
| A request for permission | Item, with buttons |
| A question from the agent with choices | Questionnaire |
| The message field and attached files | Input Group, Attachment |

Three parts come from elsewhere:

- **A menu for commands and files,** opened by typing `/` or `@`. We build it from appserve's Command and Popover.
- **The small terminal for sign-in:** [xterm.js](https://github.com/xtermjs/xterm.js).
- **Highlighting for AML.** Code Block has no AML grammar, so AML shows as plain text until we add one.

## What we tested

We built a small chat with these components, appserve's theme and anfra-design. We fed it updates typed with ACP's own TypeScript library, on a page with a strict policy (`script-src 'self'` and `style-src 'self'`).

| | Result |
|---|---|
| Turning ACP updates into what the chat shows | About 30 lines, with no AI SDK in our code |
| The strict policy | Nothing blocked in the normal chat |
| Following the reply as it streams | Stayed at the bottom throughout |
| Scrolling up during a reply | The view stayed in place, and a button to return appeared |
| Streaming 4,350 characters in 1.2 seconds | The page was never busy for more than about 80 ms |
| Streaming after 100 earlier turns | No slower |
| Light and dark | Both follow anfra-design's tokens, except the colours inside code, which are Shiki's GitHub themes |

We didn't test the Questionnaire, attachments, the `/` and `@` menu, or the terminal.

## Markdown

We gave each renderer text with raw HTML, a script, a frame, a `javascript:` link and a remote image. No script ran in any of them, but the content policy did part of that work.

| Renderer | Raw HTML from the agent | Text such as `:name` or `[x]{.red}` |
|---|---|---|
| Comark, plain Markdown only | Shown as text | Kept |
| Comark, defaults | Added to the page, including the frame and the script | Changed or lost |
| [vue-stream-markdown](https://github.com/jinghaihan/vue-stream-markdown), defaults | Added to the page, including the frame and the script | Changed or lost |
| [markstream-vue](https://github.com/Simon-He95/markstream-vue), with `html-policy="escape"` | Shown as text | Kept, but straight quotes become curly |

**Use Comark with `registerDefaultPlugins: false`,** then add only task lists, links and its `security` plugin, with images blocked. Its defaults turn on HTML and a component syntax of its own, which also changes ordinary text. That matters here, because the agent writes about AML and AQL, which use colons and braces.

Comark is what shadcn-vue's own examples use, and vue-stream-markdown is built on it. It is young: its repo dates from January 2026, and it is at version 0.11. Keep it behind one component of ours, so that we can swap it. markstream-vue is the fallback.

## Adding the components

1. **Copy them with `shadcn-vue add`, then check the theme file.** With appserve's settings, the command added a Google Fonts import to `theme.css`, and a second block of base styles. Remove both.
2. **Rename the text sizes.** appserve turns off Tailwind's own sizes, such as `text-sm`, and 32 of the copied files use them. Without this step, the text has no size of its own.
3. **Import `cn` from `@/lib/utils`.** The copied files take it from a package that doesn't know anfra's text sizes.
4. **Import `typeset.css` inside the theme file,** after Tailwind. In a file of its own, it loaded too early and lists and tables lost their styles.

shadcn-vue's updates don't reach copied code by themselves. That is already how appserve works.

## Not tested

- A real agent's session. The updates were written by hand.
- A visible window. The test drew the page off screen, without Electron's operating system sandbox.
- macOS and Windows.
- Screen readers and keyboard use.
- A chat with very long command output or large diffs.
