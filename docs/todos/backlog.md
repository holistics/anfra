# Backlog

Work known to be needed, not yet scheduled. One section per item: what, why, and where to start.

## anfra-node: reach canal-query over its Unix socket

anfra spawns canal-query on a Unix socket (`internal/sidecar/canalquery`), and passes anfra-node its address with each catalog call as `canalQueryBaseUrl`: `unix:<path>` for the one it spawns, an HTTP URL for an external one (`ANFRA_CANAL_QUERY_URL`).

anfra-node reads none of it today. Database context sources (type `postgres`, in `.anfra/context_sources.yml`) are the only ones that query through canal-query, and they are off twice over in holistics-core's `apps/anfra-node`:

- `loadContextSources` takes only `dbt` and `lookml` (`PATH_SOURCE_TYPES`, `src/catalog/sources.ts`); a `postgres` source is skipped with an "unsupported type" warning.
- `prepareCatalog` registers no `PostgresPlugin` and passes no runtime context (`src/catalog/service.ts`), so `buildRuntimeContext(canalQueryBaseUrl)` is never called.

Turning them back on without this fails the first query: the Postgres plugin's `QueryClient` (`packages/semantic-catalog/src/query-client`) calls the global `fetch`, which rejects `unix:` with `TypeError: fetch failed` (cause: `unknown scheme`).

To do, with database context sources:

- `QueryClient` dials a `unix:<path>` base URL itself, through an undici `Agent({ connect: { socketPath } })` as `fetch`'s `dispatcher`, and keeps plain `fetch` for HTTP. undici is not a dependency yet. The browser build (`apps/lineage-demo`) does not import `query-client`, so it can live there.
- `QueryClient` tries again when it can't connect: anfra may be [restarting canal-query](../designs/sidecar-restarts.md).
- Test it against a canal-query on a socket, and through `anfra ingest` with a `postgres` context source.

## `anfra console --no-colors`

The console colors YAML and JSON at a terminal ([console.md](../designs/console.md), [cli-pretty.md](../designs/cli-pretty.md#color)). `--no-colors` would start a session without color, for a person who finds it noisy, or a terminal that shows it badly, without a setting an agent started from the same shell inherits. `NO_COLOR` does it today, for every command.

Where to start: `runOptions.inConsole` (`cmd/anfra/main.go`) colors and indents a console's output; `--no-colors` keeps the indentation and drops the color, so the option splits in two.

Held off: `--colors` with `--yaml` or `--json` at a shell, one command's answer colored as the console would. Color stays the console's: a run outside one is read by a program or an agent as often as by a person.

## Color `help` and `--help` in the console

In `anfra console`, `\?` lists the commands in color, by [cli-pretty.md's rules](../designs/cli-pretty.md#color) (names violet, a command being what a person types), while `help` and `<command> --help` stay plain: they're cobra's templates. Coloring them as `\?` is, section titles (`Usage:`, `Flags:`) plain, command and flag names violet, `` `code` `` as a code span, needs template functions (`cobra.AddTemplateFunc`) and the root's usage and help templates written out.

In the console only, as YAML and JSON: an agent running anfra in a terminal of its own reads `--help` too. Where to start: `output.color`, which a console's run sets (`cmd/anfra/output.go`), decides it, as it does for YAML.

## Descriptions written for a person, and for an agent

A command's long description (`Long`, and an op's `Doc`) is written for an agent as much as a person: `query`'s opens with three paragraphs on pages, `has_more`, exporting and NDJSON streaming, which an agent reading `--help` needs and a person at `anfra console`'s `\?` skims past. So `\?` shows a command's one-line `Short` and its flags, not its `Long` ([console.md](../designs/console.md#lines)).

To decide: whether one description can serve both, rewritten (the outcome first, the details after, as cli-pretty.md's message-then-hints), or a command needs one for each, a person's beside the agent's (a `Person` field on `command.Def`, say). Start by rewriting `query`'s and seeing whether both readers are served.

## File names Windows can't hold

Found while making login, publish and pull work on Windows. On Windows, pull refuses device names (`CON`, `aux.aml`…), `:` `<>"|?*`, control characters and a trailing dot or space (`internal/publish/workdir`). A repo published from Linux or macOS can still hold them, and then can't be pulled on Windows. Publish could warn about them, on every OS, so a repo stays usable by a teammate on Windows.

## A flaky test: `TestLiveReloadWatchesOnlyWhileAStreamIsOpen`

`internal/appserve`'s test gives the file watcher 2 seconds to stop after the last stream closes. Under `-race` in CI it can take longer: it failed once on holistics/anfra#172 ("Close ended the streams, and the repo is still watched", `appserve_test.go:486`) with no change to `appserve`, and passed when run again. Wait for the watcher to stop, rather than for a fixed time, or give it longer under `-race`.

## Windows: end anfra-node's leftover workers after a crash

anfra-node compiles in worker processes of its own. If anfra-node crashes, an idle worker exits by itself, but a worker in the middle of a compile may keep running for a while, and hold memory that the restarted anfra-node needs (up to about 1 GB for a large repo). So before anfra [restarts a sidecar](../designs/sidecar-restarts.md), anfra ends the processes that the old sidecar left behind. On Linux and macOS, killing the sidecar's process group does that. Windows has no such call, and `kill` (`internal/sidecar/stop_windows.go`) ends only the sidecar itself.

This comes from reading the code, not from a test: first kill a busy anfra-node on Windows, and see whether its workers stay.

Where to start: give each sidecar a Job Object of its own (a group of processes that Windows can end together), beside the one all sidecars share (`tieToHost`, `internal/sidecar/proc_windows.go`), which ends the sidecars when anfra ends. `TerminateJobObject` on the sidecar's own job then ends the sidecar and its workers.
