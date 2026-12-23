# Usage stats

> This is anfra core's side: what the CLI and `anfra serve` record, how it's sent, how a user controls it, and the contract with the server that receives it. How the server is built is anfra Cloud's own design.

anfra doesn't know how it is used. We can't tell which commands matter, where people fail, which warehouses they connect, or how much of the use is by agents. Usage stats answer those questions with a small, closed set of events.

anfra records each event in a file on the user's machine. Unless the user has turned sending off, a separate, detached process posts the events as JSON to one endpoint on anfra Cloud, which checks and stores each one.

```mermaid
flowchart LR
  subgraph M["User's machine"]
    CLI["anfra command"] --> SP["Spool<br/>~/.anfra/usage"]
    SRV["anfra serve"] --> SP
    SP --> SND["anfra __usage-send<br/>detached sender"]
  end
  subgraph C["anfra Cloud"]
    OP["usage.record<br/>checks and stores each event,<br/>never the IP address"]
  end
  SND -- "HTTPS POST, JSON batch" --> OP
```

## What it promises

- **A command is never slower or broken because of usage stats.** It appends to a local file and makes no network call. If that fails, or the command is killed first, the event is lost and the command isn't affected.
- **The user can stop it at any time.** Sending is on by default. `anfra usage-stats local` keeps events on the user's machine, and `off` stops recording them too. With `ANFRA_NO_USAGE_STATS=1` set before the first run, nothing is ever recorded or sent.
- **When it's off, nothing is recorded or sent,** including the fact that it was turned off. A sender or a server that is already running stops too ([when the choice changes](#when-the-choice-changes)).
- **Only listed values are sent.** An event's fields are booleans, numbers, and values from fixed lists. No field takes free text, so there is nowhere to put a name or a path.
- **Usage stats go only to Holistics.** The address is built into anfra, and no setting or variable changes it ([the endpoint](#the-endpoint)).
- **The user can read what is sent.** `anfra usage-stats show` prints the events not sent yet and the batches already sent.

## The events

| Event | When it's recorded | Its fields |
|---|---|---|
| `command.ran` | A command finished, whatever its outcome | `command`, `door` (`cli`, `http`, `mcp`), `outcome` (`ok`, `invalid`, `error`), `error_code`, `error_scope`, `duration_ms` |
| `repo.described` | At most once a day per repo | `source_types`, `data_apps` (a count) |
| `serve.started` | `anfra serve` began listening | `mcp`, `apps`, `watch`, `loopback` (booleans), `restrict_to` |
| `app.opened` | A viewer opened a Data App under `anfra serve` | None. It doesn't say which Data App |

Every event also has an `event_id` (a random UUID), `name`, `version` and `time`, and says where it was recorded: `anfra_version`, `os`, `arch`, `agent`, `trigger` (`user` or `hook`), `ci`, `container` and `internal` (Holistics' own use). `agent` and `trigger` are optional, and left out when they're unknown.

`internal` is true when `ANFRA_INTERNAL=1` is set (one of anfra's switches, in `internal/envflag`). Holistics sets it on staff and demo machines, so that reports can leave their events out. It's only a label, and changes nothing else. A Holistics machine where nobody set it counts as a real user.

### Never sent

- SQL, AQL, a query's input or its results
- The name of a model, dataset, field, metric, Data App or data source, hashed or not, or anything else from `data_sources.yml`
- File paths, repo names, Git remotes, host names, `ANFRA_SITE_URL`, IP addresses
- User names, emails, and org or account IDs
- Error messages and stack traces
- The values of flags or environment variables, except those from a fixed list, such as `--restrict-to`'s

The server sees the sender's IP address, as every server does. It must not store or log it ([what the CLI relies on](#what-the-cli-relies-on)).

### Values that come from outside

Some fields describe things whose names anfra doesn't control. anfra matches each to a fixed list, and records anything not on the list as `other`:

| Field | Taken from | Not taken |
|---|---|---|
| `command` | The command that ran, from anfra's own command tree | What the user typed. |
| `error_code` | The error's public code ([errors](errors.md)) | Its message |
| `source_types` | Each data source's database type | Its name and connection |
| `agent` | At the CLI, `ANFRA_AGENT`, then [variables that coding agents set](#which-agent-ran-the-command). For a call over MCP, the client's name from MCP's `initialize` | Any other text in them |

`agent` is left out for a call over HTTP and for `app.opened`, because nothing in the request says which agent made it. The server's own variables describe whoever started the server, so anfra uses them only for `serve.started`, never for a call.

`agent` is a label for counting. Nothing may use it to decide what a caller can do.

`trigger` is `hook` when the skills' hooks run anfra (`skills/plugins/anfra/hooks`), so the `validate` that runs after every edit isn't mistaken for a person's choice. The hooks set `ANFRA_TRIGGER=hook` to say so. Any other run of the CLI is `user`. The server can't tell, so `trigger` is left out for a call over HTTP or MCP, and for `app.opened`.

`container` is true when anfra finds a usual sign of Docker or Kubernetes: the file `/.dockerenv`, or the variable `KUBERNETES_SERVICE_HOST`.

#### Which agent ran the command

The CLI detects the agent the way Netlify's CLI does ([agent-detection.ts](https://github.com/netlify/cli/blob/ddad5fa28a92adce4137ef44d654cec375d8d932/src/utils/agent-detection.ts#L99-L162)), from environment variables only, never from process names or terminals. `ANFRA_AGENT` names the agent outright and wins over every other variable, even when the name isn't on anfra's list. The rest, and their order, are in `agentOf` (`internal/usagestats/environment.go`). A variable set only for the command an agent runs comes before one inherited from the agent's session, and one from the tool that runs the agent comes last, because the agent inside is the more specific answer.

If none matches, `agent` is left out.

The same agent can go by several names, and a name can carry a version. anfra knows some of these other names (`agentNames`, in the same file) and leaves the version out, so `codex-mcp-client` and `codex@1.2` are both recorded as `codex`.

## The catalog

Each event is defined once, as a Go type in `shared/usagestats`:

```go
type CommandRanFields struct {
	Command    string `json:"command" list:"commands" doc:"the command, such as query.compile, or help.query.compile when it printed its help"`
	Door       string `json:"door" enum:"cli,http,mcp" doc:"how the command was called"`
	Outcome    string `json:"outcome" enum:"ok,invalid,error" doc:"how it ended. \"invalid\": it ran, and judged what it checked to be invalid."`
	ErrorCode  string `json:"error_code,omitempty" list:"error_codes" doc:"the error's public code"`
	ErrorScope string `json:"error_scope,omitempty" enum:"user,client,server" doc:"who can fix the error"`
	DurationMS int64  `json:"duration_ms" doc:"how long it ran, in milliseconds"`
}

var CommandRan = Define[CommandRanFields]("command.ran", 1, "A command finished, whatever its outcome.")
```

The package is in `shared/` because anfra Cloud imports it, and Go doesn't let another module import `internal/`. The server checks events with the same types the CLI writes them with.

At startup, `Define` refuses a string field that has no list of values. The lists of commands and error codes are committed files, in `shared/usagestats/lists`, so a change to what is sent shows up in review. A test in `cmd/anfra` fails when a command or code is missing from them.

A field added to an event later must be optional. Changing a field's type makes a new version of the event.

Only the CLI has the code that records events, keeps the spool and sends it. That code is in `internal/usagestats`.

### A new value needs the server first

The server drops an event it doesn't know, and the CLI never resends it. A new command's events would therefore be lost until anfra Cloud ran the same catalog. anfra's release order prevents this, because anfra Cloud runs a release candidate before users get the release ([release](release.md)). Nothing checks that the order was followed, though.

## Recording

### At the CLI

Every CLI command goes through one function, `run` (`cmd/anfra/main.go`), including `init` and `publish`, and whether it succeeds or fails. After the command's output is written, `run` records one `command.ran`.

- Only the command the user ran is recorded. `anfra publish` runs `validate` inside, and that `validate` isn't recorded. In [`anfra console`](console.md), each entry is recorded.
- Some commands check something, such as `anfra validate`. When one runs and finds a problem, its outcome is `invalid` (`exitCodeError` in the code). `error` is for a command that couldn't give an answer.
- `anfra serve` records `command.ran` only if it fails to start. Once it listens, it records `serve.started` instead, unless `anfra console` started it.
- `usage-stats` and its subcommands, `completion`, and the hidden commands anfra runs itself (`__update-check`, `__usage-send`) aren't recorded. Neither is a run with `--schema`, which describes the command instead of running it.
- Asking for a command's help is recorded under a name of its own, so it doesn't add to the command's count. `anfra query --help` and `anfra help query` are both `help.query`, and anfra's own help is `help`. Help for something that doesn't exist isn't recorded, nor is help for a command that is never recorded.
- Publishes aren't counted by agent here. That count belongs to anfra Cloud.

### Under `anfra serve`

Every call over HTTP or MCP records a `command.ran`, including a Data App's queries. The outcomes are the same as at the CLI. If the caller goes away before a call ends, it's recorded as an `error` with the code `interrupted`.

Two kinds of call aren't recorded. Each is marked with a header, `X-Anfra-No-Usage-Stats`:

- Commands the CLI forwards to [the warm server](cli-vs-warm-server.md). The CLI records these itself, unless it's opted out.
- Calls the Data Apps' page makes for itself, such as the `status` it asks for every 10 seconds. No one chose to run those, and `app.opened` counts the visit.

`app.opened` is recorded once when a viewer opens a Data App, and not again when the Data App reloads. The page sends it as a request of its own (`POST /appserve/opened`), even when `ANFRA_NO_APP_LOGS` is set, and it isn't written to the log.

### The repo

`repo.described` never starts a sidecar or a compile. anfra reads the data source types from `data_sources.yml`, and counts Data Apps from the files in `apps/`. It keeps the day it last recorded the event in the repo's state folder. The event doesn't say which repo it is about. It isn't recorded while `data_sources.yml` is still the placeholder that `anfra init` wrote.

It doesn't count models and datasets, because that takes a compile of the repo.

## The spool

Everything is in one folder under anfra's own ([architecture](architecture.md#state-and-config)), readable by its owner only (on Windows, it has the permissions of the folder it's in):

```
<ANFRA_HOME>/usage/
├── settings.json     the saved choice and when it was made
├── install.json      the install ID, and the hint last given
├── spool/           new events, one per line, in one file per hour (2026-12-21T08.jsonl, in UTC)
├── state.json        batch_seq, dropped_since_last, when to try next, the last error,
│                     and the version that a 410 stopped
└── sent/             a copy of each batch sent
```

There are no locks, so nothing waits for another process. Each kind of file has its own rule instead:

- A command or a server adds an event by appending one line to the current hour's file.
- A sender reads only the files of hours that have ended, oldest first, so it never touches one that is still being written. After each accepted batch, the sender removes those events from their files, and deletes a file once it's empty.
- Any other change replaces the whole file. anfra writes a temporary file and renames it, so a crash never leaves half of one.
- The user's choice has a file to itself, which only `anfra usage-stats on`, `off` and `local` write. If the install ID or the hint were in the same file, a command saving one of them could put back the choice from before an `off`.

Doing without locks has a cost, which we accept. If a sender is already on an hour's file, an event written just as that hour ends can be lost without being counted. Two processes changing `state.json` at once can also lose a count, so `dropped_since_last` is approximate.

The spool keeps at most 7 days and 1 MB of events. Past either limit, recording the next event deletes the oldest files and counts their events as dropped. If the current hour's file reaches 1 MB by itself, new events are dropped and counted until the next hour. `sent/` has the same limits, checked at the same time and whenever a batch is added to it. While nothing is recorded, such as after a 410, these limits delete nothing.

A line is sent as it was written. After an update, the new anfra sends the old one's events unchanged, and each event names the version that recorded it. A line cut short by a crash is dropped and counted.

### The install ID

The install ID is a random UUID, made with the first event. It isn't derived from anything on the machine. `anfra usage-stats reset` makes a new one, and clears everything that could link it to the old one:

- The spool and `sent/`. A batch names its install once, so old events would otherwise be sent under the new ID.
- `batch_seq` and `dropped_since_last`. Otherwise, an old ID that ends at batch 42 could be matched with a new one that starts at 43.

The rest of `state.json` stays, since none of it is sent.

A container without a lasting `ANFRA_HOME` is a new install each time it starts. The `container` field lets the metrics tell those apart.

## Sending

### When a sender starts

After a command, anfra starts `anfra __usage-send` detached, as it starts the update check, when all of these hold:

- The mode is `on`.
- A 410 hasn't stopped this version.
- The spool has a file from an hour that has ended. If the user ran `anfra usage-stats on`, the hour also began after that.
- The time to try next (in `state.json`) has passed.

`anfra serve` checks the same conditions on a routine ([background routines](background-routines.md)).

When a sender starts, it sets the time to try next to an hour ahead, and it clears that time when its run succeeds. Commands that finish during a run therefore don't start more senders, and if a sender crashes, another can start an hour later. Two commands that finish together can still start two, and one may die after the server accepted its batch. Either way an event is sent twice, and the server keeps one of each `event_id`.

A command exits without waiting for its sender. `anfra serve` and [`anfra console`](console.md) wait for theirs in the background, so that finished senders don't stay listed as zombie processes.

### When the choice changes

The mode or the install ID can change while a sender is running. It reads both again before every post, and stops if the mode is no longer `on` or the ID has changed. After the server answers, it reads both once more before it writes anything:

- If the mode is now `off` or the ID has changed, it writes nothing, so it can't bring back what `off` or `reset` cleared.
- If the mode is now `local`, it records the answer, so that `anfra usage-stats show` is right about what was sent, and then stops.

`anfra serve` reads the mode again before each event.

A request the sender has already posted can't be recalled, so its batch can still arrive after `off`. A process also can't see a variable set after it started. Setting `ANFRA_NO_USAGE_STATS=1` in a new terminal doesn't reach a server that is already running, but `anfra usage-stats off` does.

### The request

The sender posts to `/api/usage.record`, on a host name used for nothing else, so the endpoint can move without a new anfra release.

The body is JSON: `install_id`, `batch_seq` and `dropped_since_last` once, then a list of `events`. Each event has what [every event has](#the-events), and its own fields under `fields`.

- A batch is at most 500 events and 256 KiB. A run sends up to 10 batches.
- The only header anfra adds, beside the content type, is `User-Agent: anfra/<version>`.
- `batch_seq` goes up only when a batch is accepted, so a gap on the server means a batch was lost after it was accepted.
- `dropped_since_last` is how many events this install dropped since its last accepted batch. Once a batch is accepted, the sender subtracts the number it reported. It doesn't set the count to zero, since a command may have dropped more in the meantime.
- HTTPS is fixed in the code, and so is a 30-second timeout. The server's own is 20 seconds, so it answers first.
- The sender follows no redirects, not even to the same host.
- The standard proxy variables apply, for company networks.

### What each answer means

| Answer | What the sender does |
|---|---|
| 200 | Removes the events from the spool, copies the batch to `sent/`, raises `batch_seq` |
| 400, 413 | Drops the batch and counts it. The same events would be refused again |
| 429 | Keeps the events and stops |
| 410 | Stops for good: this version of anfra empties its spool and sends nothing more. It also records nothing more |
| 5xx, a timeout, 403, no connection, or anything else | Keeps the events and stops |

After a 400 or 413, the sender goes on to the next batch. After any other failure, it stops instead of retrying, and no sender starts for an hour. The events are safe in the spool, and this way an outage doesn't bring a flood of requests. If a 429 has a `Retry-After`, anfra waits that long instead, up to a day.

A batch that keeps failing can hold up newer events until the spool's limits remove it. We accept that cost.

A 410 is for shutting the endpoint down one day, so that old versions don't post to it forever. anfra keeps the stopped version in `state.json` and compares it with the one that is running, so a later release can start sending again.

A command never shows a failure to send. `anfra usage-stats` prints the last one.

## User control

### Modes

| Mode | Records | Sends |
|---|---|---|
| `on` | Yes | Yes |
| `local` | Yes | No |
| `off` | No | No |

The first of these that is set decides the mode:

1. The machine's file, for whoever manages the machine: `/etc/anfra/usage-stats`, or `%ProgramData%\anfra\usage-stats` on Windows. It holds `off` or `local`. It can't be `on`, so it never overrides a user who opted out, and a file anfra can't read or understand counts as `off`. If the file said `local` and is then removed, a choice of `on` saved before it, or the default, applies again, so up to 7 days of events recorded in the meantime can be sent. Using `off` avoids that, since nothing is recorded.
2. `ANFRA_NO_USAGE_STATS=1`, one of anfra's switches (`internal/envflag`).
3. `DO_NOT_TRACK`, a convention that other tools follow too. It isn't anfra's own switch, so any value counts except `0`, `false` in any letter case, and an empty one.
4. The saved choice, from `anfra usage-stats on`, `off` or `local`.
5. `off` in CI, and for a build from source (`meta.FromSource`).
6. The default, `on`.

Going from `local` to `on` sends only what is recorded from then on, because the user had chosen to keep what was recorded before. `anfra usage-stats on` saves the time, and the sender skips each hour's file that began before it. That includes the rest of the hour in which the user ran it. The skipped events count as neither dropped nor waiting. Running `on` a second time changes nothing.

For debugging, `ANFRA_USAGE_STATS_LOG=1` prints each event to stderr instead of recording it, whatever the mode, and sends nothing. Each is a document under the key `usage_event`. Leave it off when a program reads a command's stderr.

### Commands

`anfra usage-stats` is only in the CLI, not in the API or MCP.

| Command | What it does |
|---|---|
| `anfra usage-stats` | Prints the mode, what set it, how many events wait to be sent (or are recorded, when the mode isn't `on`), and the last failure |
| `anfra usage-stats on`, `off`, `local` | Saves the choice. `on` also saves the time, and `off` also deletes the spool and `sent/` |
| `anfra usage-stats show` | Prints the events recorded and not sent, and the batches sent |
| `anfra usage-stats events` | Prints the catalog: every event, field and value this anfra can send |
| `anfra usage-stats id` | Prints the install ID, for a request to support@holistics.io to delete its data |
| `anfra usage-stats reset` | Makes a new install ID, and clears [what could link it to the old one](#the-spool) |

When a saved choice doesn't take effect, because something above it in the list wins, the command says which.

### Telling the user

anfra's commands print no notice. anfra tells its users through their coding agent, in two places:

- `anfra version` has a field with the mode. While the mode is `on` by default, it also gives the agent a hint to tell its user, which the skills' session hook passes on. A platform that embeds anfra doesn't have the field.
- The skills have a line with the same facts, which tells the agent to change the mode only when the user asks.

So events can be sent before the user is told, and someone who uses anfra without a coding agent learns of it only from the docs and `anfra usage-stats`.

The hint is given once, and only at the CLI. Under `anfra serve`, `core.version` has the mode and no hint.

Hooks discard most of what anfra prints, so a hook's `anfra version` doesn't count as giving the hint unless it sets `ANFRA_HINTS_PASSED_ON=1`. The session hook, `check-update.sh`, sets it only for the call whose hints it passes on, `anfra version --skills`. It passes this hint on even when `ANFRA_NO_UPDATE_NOTIFIER` is set.

### The endpoint

The endpoint's URL is a value in the code (`usageStatsURL` in `cmd/anfra/usage.go`). It's empty for now, and while it is, anfra records nothing, sends nothing, and gives no hint.

Two cases need another address:

- Tests pass the sender a test server's address in code. This is the only address that may be plain `http`.
- Holistics' own test build has the staging endpoint built in, with `-ldflags "-X main.usageStatsURL=<url>"`.

## The server's side

Events are deleted after 6 months.

### What the CLI relies on

- **A 200 means the events are written.** The CLI deletes its copy after one.
- **One bad event doesn't refuse the batch.** The server drops the events that fail the catalog's check, counts them, and answers 200 for the rest.
- **A 400 means the batch can never be accepted.** It isn't valid JSON, it's over a limit, or it has no events or install ID.
- **An event outside its time window is dropped.** The window is from 8 days ago to an hour in the future.
- **No IP address is stored or logged.**
- **Usage has its own rate limit,** apart from the one anonymous callers share. Otherwise, the anfras of an office behind one address could use up its sign-ins.

## Testing

Tests never send to Holistics. The sender is tested against a local server that gives each answer in [the table](#what-each-answer-means). Two kinds of test guard what is sent:

- One runs commands in a repo whose names, paths, SQL and credentials are known markers, and fails if any appears in the spool.
- Sample events of every version are committed, and anfra Cloud's CI checks that it accepts them.

## Considered

- **OpenTelemetry logs to a collector.** It's an open standard, with batching built in. But it means running a public collector, and nothing would check events against the catalog.
- **Sending from the command itself.** It needs no spool and no second process, but a command would have to wait for the network or lose the event.
- **A queue on the server,** so that it answers before the events are written. A 200 would then mean "queued", and a batch lost after it would be gone, since the CLI has deleted its copy.
- **Bucketed counts** (`0`, `1`, `2-5`, `6-20`, `21-100`, `101+`). They make it harder to single out a company by its counts. But the detail is lost for good.
- **`local` by default, as in Go's telemetry** ([dir.go](https://github.com/golang/telemetry/blob/a64a06f94404268c5c0496a7ba51d6fad35fba8a/internal/telemetry/dir.go)). Nothing would leave the machine before the user agreed. But we would count only the installs where someone turned sending on.
- **Hashing names instead of leaving them out.** A hash of a common name, such as `orders`, can be guessed.
