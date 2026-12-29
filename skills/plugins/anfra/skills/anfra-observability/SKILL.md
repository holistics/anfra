---
name: anfra-observability
description: Set up observability for an Anfra repo on this machine, with a local stack that records what each anfra command did. Use when the user asks to trace, record or look back at what anfra commands (theirs or an agent's) did, or to turn on agent tracing, to debug or evaluate a coding agent's work.
---

# Observability for a repo

Observability lets the user see what anfra did in their repo: which commands ran, the ones you run
included, the steps in each, how long they took, and what failed. Use it to find out why a command was
slow or failed, or to review a coding agent's work.

It is the user's own record, not usage tracking by the developers of anfra or Holistics. Nothing is sent
to the internet unless deliberately configured so.

## How it works

1. Each anfra command records a **trace**: its steps, how long each took, and any error.
2. anfra sends the trace to the **endpoint** the user chose, in the OpenTelemetry format.
3. This skill sets up a local endpoint, the repo's **observability stack**: two Docker containers on the
   user's machine, an OpenTelemetry collector that receives traces and a ClickHouse database that keeps them.
4. To look back, the user or an agent queries the traces in ClickHouse.

**Agent tracing** is an extra, off by default. It labels each command with the coding agent's session and
the task it ran for, so one piece of an agent's work can be read together.

## Rules

- **Set it up only when the user asks.**
- **The user chooses where traces go.** Never set an endpoint they didn't give you, other than the local
  stack's. If another endpoint is set already, ask which one they want.
- **The user chooses whether traces hold their data.** By default they do: what each command asked for,
  the SQL it ran, what it answered, and an error's message, but never a query's rows. Tell the user so.
  Set `data` only to what they answer: `false` leaves their data out.
- **Only the user approves an endpoint on another machine.** If anfra warns `observability_not_allowed`,
  tell them which endpoint it is, and ask them to run the `allow` command it gives in a terminal.
- **Keep the settings on this machine.** They go in `.anfra/config.local.yml`, which is never committed.
  Use `.anfra/config.yml` only if the user asks to send the whole team's traces to one place.

## Set it up

Done means: `anfra status` shows the repo's `observability` as `on`.

### 1. Start the local stack

It needs Docker. If `docker info` fails, tell the user, and stop.

From the repo's folder:

```sh
anfra experimental observability init
```

This writes the stack's compose file and starts nothing. Run the `docker compose ... up -d` command
from its `hints`. The first time, Docker downloads the images, which takes a minute.

### 2. Turn it on

Add the settings from init's hints to `.anfra/config.local.yml`, and create the file if it isn't there:

```yaml
experimental:
  observability:
    enabled: true
    endpoint: <init's endpoint>
    agent_tracing: true # only if the user wants agent tracing
```

If `anfra serve` runs for this repo, restart it.

### 3. Check it

Run `anfra status`, and read its `observability` section:

| `state` | What to do |
|---|---|
| `on` | Nothing. If the user wants agent tracing, check that `agent_tracing` is on too |
| `off` | Check that the file sets both `enabled: true` and `endpoint`. An endpoint on another machine also needs the user's approval ([rules](#rules)) |
| `failing` | The endpoint doesn't answer. Check that the stack runs: `docker compose -f <init's file> ps` |

### 4. For agent tracing, start a new agent session

Tell the user to start one. A session that is already running, yours included, wasn't told to mark its
work as tasks.

If their agent isn't Claude Code, Codex, OpenCode or Goose, anfra can't read its session's id. Tell the
user to start it with `ANFRA_SESSION_ID` set, such as `ANFRA_SESSION_ID=$(uuidgen) amp`.

## More

- `anfra experimental observability --help`: what a trace holds, and how to record to a collector the
  user already runs.
- `anfra experimental observability init --help`: what init writes.
