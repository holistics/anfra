# Usage stats

By default, anfra records usage stats and sends them to Holistics. To stop that, run `anfra usage-stats off`, or `anfra usage-stats local` to keep them on your machine only.

They tell Holistics how anfra is used: which commands run, which errors they end with, which types of database are connected, and how much of the use is by coding agents.

## Choosing what anfra does

| Command | What it does |
|---|---|
| `anfra usage-stats on` | Records usage stats and sends them. This is the default. After you run it, only what is recorded from the next hour on is sent. |
| `anfra usage-stats local` | Records them on this machine only. |
| `anfra usage-stats off` | Stops recording, and deletes what was recorded on this machine. |
| `anfra usage-stats` | Prints which of these is in effect and what set it, how many events are waiting or recorded, and why sending last failed. |

You can also turn them off in these ways, which win over the command:

- Set `ANFRA_NO_USAGE_STATS=1` in the environment. If you set it before anfra's first run, nothing is ever recorded or sent.
- Set `DO_NOT_TRACK=1` in the environment, which other tools follow too. Any value but `0` or `false` works.
- If you manage the machine, create the file `/etc/anfra/usage-stats`, or `%ProgramData%\anfra\usage-stats` on Windows. It holds one word, `off` or `local`, and wins over everything else.

anfra also records nothing in CI, or when it's built from source, unless someone chose a mode there.

A server that is already running doesn't see a variable you set after it started. Run `anfra usage-stats off`, or restart the server.

## Reading what is recorded

- `anfra usage-stats show` prints the events recorded on this machine, and the batches already sent.
- `anfra usage-stats events` prints every event anfra can record, with each field and every value it can hold.

The events are in `~/.anfra/usage`, or under `ANFRA_HOME` if you set it. anfra keeps up to 7 days and 1 MB of events it hasn't sent, and the same of those it has. It deletes older ones when it records a new one.

## What is recorded

| Event | When | What it says |
|---|---|---|
| `command.ran` | A command finished, at the CLI or through `anfra serve` | Which command, how it was called (CLI, HTTP or MCP), how it ended, the error's code and who can fix it, and how long it took |
| `repo.described` | At most once a day for each repo | The types of its data sources, such as `postgresql`, and how many Data Apps it has |
| `serve.started` | `anfra serve` started | Whether it serves MCP and Data Apps, watches files, and listens on this machine only, and its `--restrict-to` |
| `app.opened` | Someone opened a Data App in `anfra serve` | Nothing else. It doesn't say which Data App, or who |

Asking for a command's help is recorded as `help.query`, for example, and not as a run of the command. A Data App's queries are recorded as `command.ran` too, but not the calls its page makes for itself, such as checking that the server is up.

Each event also has:

- a random ID and the time
- anfra's version, the operating system and the processor type
- whether it ran in CI or a container
- which coding agent ran the command, and whether one of the anfra skills' hooks did, when anfra can tell
- whether `ANFRA_INTERNAL=1` marks the machine as Holistics' own

## What is never recorded

- Your queries, their results, or your data
- The names of your models, datasets, fields, metrics, Data Apps or data sources
- Anything else in `data_sources.yml`, such as hosts and passwords
- File paths, repo names, Git remotes and host names
- User names, emails, and organizations
- The text of error messages

An event's fields hold only numbers, yes or no, and values from fixed lists that are part of anfra. Anything not on its list is recorded as `other`.

## Deleting what was sent

anfra sends events under a random ID that it makes for each install. To have what was sent under yours deleted, run `anfra usage-stats id` and email the ID to support@holistics.io.

`anfra usage-stats reset` makes a new ID and deletes the events on this machine. It doesn't delete what was already sent, so if you want that deleted too, note the old ID first.

To read how this works and why, see [the design](../designs/usage-stats.md).
