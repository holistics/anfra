# usage

Guides for running and building on anfra, beyond using it to write models, queries and Data Apps.

| Guide | For |
|---|---|
| [engine](engine.md) | Embedding anfra in another Go application or platform. |
| [docker](docker.md) | Running anfra from its Docker image, and building images on it. |
| [observability and eval](observability-and-eval/README.md) | Seeing what a coding agent did with anfra for one piece of work, and judging it: [command tracing](observability-and-eval/command-tracing.md) records each command, and [agent tracing](observability-and-eval/agent-tracing.md) groups them by the agent's session. Work in progress. |
| [configs](configs.md) | Configuring a setup: a repo's `.anfra/`, `anfra serve`'s flags, environment variables. |
| [publishing and login](publishing.md) | Signing in to an organization, publishing a repo, and managing stored credentials. |
| [Data Apps in chat](mcp-apps.md) | Opening a repo's Data Apps inside a chat app. |
| [SDK plugins](sdk-plugins.md) | Writing a plugin for Data Apps on your host: its host half, frame half, types, tests. |

> TODO: decide how these guides and the user docs at [anfra.ai/docs](https://anfra.ai/docs) relate: for example, moving them there, or the docs site publishing them from here, so they're written next to the code they describe. Either way, streamline what overlaps.
