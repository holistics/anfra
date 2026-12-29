# Restarting a sidecar

When one of its [sidecars](sidecars.md) exits, `anfra serve` starts the sidecar again. Requests that arrive meanwhile wait. Only the requests that the sidecar was running fail.

## Overview

A request here is one message from anfra to a sidecar, such as "run this SQL" to canal-query. One command, such as `anfra query`, can send several.

`anfra serve` starts all three sidecars, and restarts each one separately. It sends requests to anfra-node and canal-query, but only canal-query calls canal-lake:

```mermaid
flowchart LR
    anfra["anfra serve<br/>3 Sidecars"] --> node["anfra-node"]
    anfra --> query["canal-query"]
    query -->|cached queries| lake["canal-lake"]
    anfra -.->|"starts, never calls"| lake
```

What happens to a request depends on when it arrives:

| When the request arrives | What happens to it |
|---|---|
| Before the exit, so the sidecar was running it | It fails with `sidecar_exited`. anfra [never sends it again](#requests-that-were-running). |
| While the sidecar restarts | It [waits](#requests-that-wait), then runs as usual. |
| After the sidecar has been down for the [longest wait](#settings) | It fails at once with `sidecar_unavailable`, until the sidecar is back. |
| After anfra [gave up](#delays-and-giving-up) on the sidecar | It fails at once with `sidecar_unavailable`, until `anfra serve` is restarted. |

### Architecture

Three types, in `internal/sidecar` and each sidecar's own package, split the work:

| Type | Lives | Does |
|---|---|---|
| **`Sidecar`** | As long as anfra | Starts, restarts and stops the program. Opens connections once the program is ready. |
| **`Process`** | One run of the program | Reports when and how the program exited. |
| **`Client`** | As long as anfra | Sends each request at most once, and reads the answer. Knows nothing about restarts. |

`Client` and `Sidecar` meet only when `Client` needs a new connection:

```mermaid
flowchart TD
    subgraph serve["anfra serve"]
        command["command"] -->|"1. runs a query"| client["Client"]
        client -->|"2. asks for a connection"| sidecar["Sidecar"]
        sidecar -->|"3. connection, once the program is ready"| client
        sidecar -->|"starts, stops"| process["Process"]
        process -->|"exited, and how"| sidecar
    end
    client -->|"4. sends the query, reads the rows"| program["program, such as canal-query"]
    process -->|"one run of"| program
```

While the program restarts, a request waits at step 3. If `Client` already has an open connection, it skips steps 2 and 3.

canal-lake has no `Client`, because only canal-query calls it. A sidecar at a URL has no `Process`, and its `Client` connects to the URL directly.

## How a sidecar is restarted

anfra notices that the sidecar exited, starts it again, and slows down if it keeps exiting.

### What triggers a restart

**Only one thing triggers a restart: the sidecar's process exits, and anfra didn't stop it.**

| What happens | Restarted? |
|---|---|
| The sidecar crashes, or exits with any exit code | Yes |
| Something else kills it, such as the out-of-memory killer | Yes |
| A restart fails | Yes, after a [delay](#delays-and-giving-up) |
| The sidecar hangs, or is slow | No |
| anfra stops it while shutting down | No |

A hung sidecar isn't restarted because it looks the same as a slow one from outside. Restarting a slow sidecar would fail the requests it is running.

Restarts apply only to sidecars that `anfra serve` started, and only after the server has started:

- **A one-shot command** doesn't restart its sidecars. It needs them only until it ends.
- **A sidecar at a URL** (`ANFRA_NODE_URL`, `ANFRA_CANAL_QUERY_URL`), or one that a platform gives the engine, is for its own deployment to restart. Requests to it don't wait.
- **A sidecar that can't start with the server** makes `anfra serve` fail with the reason.

canal-lake first starts when a cached query needs it. From then on, it is restarted like the others.

### The steps of a restart

1. **The operating system tells anfra that the sidecar exited,** and how: an exit code, or the signal that killed it.
2. **anfra makes new requests wait.**
3. **anfra kills the processes that the sidecar left behind,** such as anfra-node's workers, so they don't hold memory that the new process needs. On Windows, anfra can't do this ([backlog](../todos/backlog.md#windows-end-anfra-nodes-leftover-workers-after-a-crash)).
4. **anfra checks the sidecar's binary on disk,** and unpacks it again if it is [missing](#keeping-the-sidecars-binary) or [was replaced](#a-replaced-program).
5. **anfra starts the new process at the same socket,** so everything that connects to the sidecar keeps the same address. anfra first removes the old socket file, which a killed sidecar leaves behind.
6. **Once the sidecar is ready, the waiting requests run.**

The first requests after a restart are slower, because the old process's memory is gone. canal-query has to open its database connections again, and anfra-node has to read its compiled program from disk.

### Delays and giving up

A sidecar that keeps exiting must not use up the machine, so anfra restarts it less and less often, then gives up.

- **The first attempt has no delay.** It doesn't wait for a request either.
- **After a failed attempt, anfra waits 100ms.** The delay doubles with each further failure, up to a [longest delay](#settings). Each delay is shortened at random, by up to half, so that sidecars failing together don't all retry at the same moment.
- **An attempt has failed** if the sidecar doesn't become ready, or exits within 30 seconds of becoming ready.
- **After 30 seconds of running, the count of failed attempts goes back to zero.** So crashes spread over weeks don't add up.
- **After [too many failed attempts](#settings) in a row, anfra gives up.** The sidecar stays down until `anfra serve` is restarted.

A request never starts a sidecar that exited. Otherwise each request would skip the delay, and a busy server would restart the sidecar continuously.

The delays limit the restarts, not the work. If the waiting requests together need too much memory, the sidecar exits again once they run, and the growing delay spaces out these rounds.

### Keeping the sidecar's binary

A restart needs the sidecar's binary, which anfra unpacked to disk. But each anfra version deletes the binaries that other versions unpacked. So after an upgrade, a command could delete the binary that a server still running the old version needs. Two rules prevent that:

1. **anfra doesn't delete a binary in use.** On Linux and macOS, each anfra process holds a shared lock (`flock`) on every binary it unpacked, and a cleanup skips locked files. The operating system releases the lock when the process ends, even by a crash. Windows needs no lock, since it doesn't delete the binary of a running program.
2. **anfra unpacks a missing binary again.** anfra checks before each start. This covers what the lock can't: a person or an older anfra without the lock deleting the file, a file system without locks, and, on Windows, a cleanup between the exit and the restart.

The lock is on the binary itself, and a cleanup can delete the file just before anfra locks it. So after locking, anfra checks that the path still leads to the locked file, and otherwise unpacks again.

## What happens to requests

A request that arrives after the exit waits for the restart. A request that was already running fails.

### Requests that wait

**A request waits before anything is sent,** at the point where it needs a connection to the sidecar. So waiting can't run a query twice.

- **The longest wait counts from when the sidecar went down,** not from when the request arrived. So if a sidecar can't start, requests don't each hang for the whole wait.
- **A request stops waiting early** if its command is cancelled or times out, or if anfra stops.
- **`anfra status` never waits.**
- **A query waits at most 1 second for canal-lake,** then runs without the cache. A longer wait could take more time than the query itself.

### Requests that were running

**anfra never sends a request again once the sidecar may have started it.** The sidecar may have finished the work before exiting, so a second run could write a user's data twice. The request may also be what ended the sidecar.

anfra doesn't keep a list of requests that are safe to repeat, because one mistake in the list could corrupt data. The caller knows what the request does, so the caller decides.

If only one of anfra-node's workers crashes, only the request in that worker fails. anfra-node keeps running, so there is no restart.

### The error codes

For a sidecar that anfra started, the code tells the caller whether the sidecar may have started the request:

| Code | HTTP status | Meaning | Safe to send again? |
|---|---|---|---|
| `sidecar_unavailable` | 503 | The request was never sent, because the sidecar was down. | Yes |
| `sidecar_exited` | 502 | The sidecar exited while running the request, or just as anfra was sending it. | Only if running it twice does no harm. It may also end the sidecar again. |

Two limits on `sidecar_unavailable`:

- **A sidecar at a URL** may have started the request. anfra can't tell whether such a sidecar exited, so a request that it was running gets this code too. Send it again only if running it twice does no harm.
- **A sidecar that exits again right after a restart** can, rarely, give this code to a request that it was running ([known bug](../todos/sidecar-restart-fixes.md#10-a-write-can-run-twice)).

```yaml
error:
  code: sidecar_exited
  message: canal-query exited unexpectedly while running this request.
  details:
    sidecar: canal-query
    exit_code: 137
```

If a signal killed the sidecar, `exit_code` is 128 plus the signal's number, as in shells and Docker: 137 is `SIGKILL`.

A connection can break shortly before anfra learns of the exit. So anfra waits up to 1.5 seconds for the exit before it chooses the code.

## Settings

[configs.md](../usage/configs.md#anfra-serve-1) says what each variable does and which values it takes. They apply to every sidecar that `anfra serve` starts. If the wait, the attempts or the delay has a value that anfra can't use, the server doesn't start, and the error names the variable.

| Variable | Default | Why this default |
|---|---|---|
| `ANFRA_SIDECAR_RESTART_ENABLED` | `1` | A server should recover without anyone's help. `0` turns off both restarts and waiting. |
| `ANFRA_SIDECAR_RESTART_MAX_WAIT` | `10s` | A sidecar usually starts in under a second, so this covers the first several attempts. |
| `ANFRA_SIDECAR_RESTART_MAX_ATTEMPTS` | `10` | anfra tries for about a minute, then reports a sidecar that can't recover. `0` also turns off both restarts and waiting. |
| `ANFRA_SIDECAR_RESTART_MAX_DELAY` | `30s` | It matters only with more than 10 attempts, since 10 never reach a delay this long. |

The number of attempts decides how long anfra keeps trying. With the default longest delay, the delays add up to at most:

| Attempts | Total delay before anfra gives up |
|---|---|
| 5 | 1.5 seconds |
| 10 | 51 seconds |
| 20 | 6 minutes |
| 100 | 46 minutes |

The time that each attempt takes to fail comes on top.

Raise the number of attempts where nothing restarts `anfra serve` itself. The sidecar then has longer to recover from a problem such as a full disk.

## What anfra records

### Logs

Each [event](logs.md) names its sidecar. Alert on the first four:

| Event | Level | What it means |
|---|---|---|
| `sidecar.stopped` | error | anfra gave up. The sidecar stays down until `anfra serve` is restarted, so this is the most urgent for availability. |
| `sidecar.restart_failed` | error | The sidecar is still down, and an attempt just failed. |
| `sidecar.exited` | error | The sidecar exited, and anfra didn't stop it. It may have recovered since. |
| `sidecar.binary_replaced` | warning | The sidecar's binary [was changed on disk](#a-replaced-program). Find out who or what changed it. |
| `sidecar.folder_writable` | warning | anfra couldn't stop other users from [writing to the `sidecars` folder](#a-replaced-program). |
| `sidecar.spawned` | info | A process was started, for the first time or again. |
| `sidecar.ready` | info | The sidecar is ready. After a restart, the event says how long it was down. |

An `exit_status` of `signal: killed` in `sidecar.exited` usually means the out-of-memory killer. The event doesn't say so, because anfra can't tell that from someone running `kill -9`.

### Which request caused the exit

anfra can't tell, because all the requests ran in one process. To find the likely cause in the log:

1. Find the `sidecar.exited` record.
2. List the `http.request` records with the code `sidecar_exited`, logged within seconds of it and naming the same sidecar. These are the requests that were running.
3. If there is only one, it probably caused the exit. If there are several, look for one that also shows up at other exits.

A sidecar that crashes in its own code often logs a stack trace just before `sidecar.exited`. The out-of-memory killer leaves none.

### Traces

A request that finds the sidecar down records a step, `wait_for_sidecar`. The step shows why the request was slow, or why it failed.

### `anfra status`

```yaml
server:
  state: degraded
  started_at: 2026-12-21T08:02:45Z
  sidecars:
    node:
      health: ok
    canal-query:
      health: restarting
      restarts: 3
      last_exit:
        at: 2026-12-24T10:37:12Z
        exit_code: 137
```

- **`health`** is `ok`, `restarting`, or `stopped`. `stopped` means that no restart is coming, because anfra gave up or restarts are off.
- **`restarts` and `last_exit`** count from `started_at`, failed attempts included. They stay after the sidecar recovers, so a sidecar that crashes between two checks still shows. They are absent if it never exited.
- **canal-lake** is listed once a cached query has started it. It never makes the server `degraded`, since queries run without the cache.
- **A sidecar at a URL** has only `health`.

A container's health check can use `anfra status`, which fails when the server is `degraded`. Let the check fail several times in a row before the platform restarts the container. Otherwise the platform may restart it just as a sidecar is about to recover.

## What it costs

While the sidecars run, restarts add no measurable time to a command. `anfra serve` starts about 40 ms slower, partly because it checks for [a replaced program](#a-replaced-program).

These are medians, without and with restarts and the binary checks, from release-style builds on one Linux laptop with an NVMe disk and a very small DuckDB repo:

| What | Without | With |
|---|---|---|
| One-shot `anfra validate` | 390 ms | 396 ms |
| One-shot `anfra query`, SQL | 171 ms | 170 ms |
| One-shot `anfra query`, AQL | 625 ms | 608 ms |
| `anfra query` through `anfra serve`, SQL | 32 to 34 ms | 32 to 36 ms |
| `anfra query` through `anfra serve`, AQL | 64 ms | 63 ms |
| `anfra serve`, until it answers | 444 ms | 487 ms |

The differences for commands are within the variation between runs. `validate` and one-shot AQL vary the most, so a slowdown of up to about 30 ms could go unseen there.

- **Comparing a whole binary** takes 6 to 9 ms when the file is in the system's disk cache. Otherwise the file is read from disk first, which takes 30 to 50 ms on this laptop, and longer on a slower disk.
- **A request to a sidecar** allocates about 0.6 KB more. Its time doesn't change measurably, nor does the time to stream 100,000 rows.

## Security

### A replaced program

A sidecar runs as anfra's user and receives credentials. Someone who can write to `<ANFRA_HOME>/sidecars` could replace a binary with a malicious program, then wait for the next crash. Two rules prevent that:

1. **`anfra serve` compares the whole file with the copy embedded in anfra before each start.** If they differ, anfra unpacks the binary again. Comparing sizes isn't enough, since a malicious file can have the same size.
2. **Only anfra's user can write to the `sidecars` folder.** This covers a file replaced between the check and the start. anfra removes the write permission of other users, also from a folder that exists already. On Windows, the folder has the access rules of the folder above.

If anfra can't change the folder's permissions, because another user owns it, anfra logs `sidecar.folder_writable` and relies on the first rule.

What these rules don't cover:

- **One-shot commands** compare only the size, because every command would pay for [reading the whole files](#what-it-costs).
- **A binary that anfra doesn't embed,** such as one at `ANFRA_CANAL_BIN` in a build from source, has no copy to compare with.
- **Someone who already runs programs as anfra's user** could replace `anfra` itself.

### Other risks

- **Nobody can take over the socket while the sidecar is down.** Only anfra's user can open the socket's folder, and a restart uses the same folder.
- **A caller can send a request that crashes a sidecar again and again,** which fails the other running requests each time. anfra doesn't block it, but the log shows [which requests were running](#which-request-caused-the-exit).
- **`sidecar_exited` reveals only the sidecar's name and exit code,** not SQL, paths, data or the other requests.

## The code

The [architecture](#architecture) in more detail:

- **`sidecar.ProcessSupervisor`** is the part of `Sidecar` that all three sidecars share: the current `Process`, the restarts and the wait. It restarts from a `Loop` of [`shared/routine`](background-routines.md), with that package's `Backoff` for the delays.
- **`Process.Done`** is the channel that closes when the program exits. A child process that holds the sidecar's output open would delay it, so `Cmd.WaitDelay` limits that to a second.
- **`sidecar.Config.Restart`** holds the [settings](#settings). Without it, nothing restarts and no request waits.
- **`sidecar.EmbeddedBinary`** unpacks, checks and locks a binary, and cleans up other versions. canal-query and canal-lake share one, as both run anfra-canal.
- **`sidecar.Config.ShouldCheckBinary`** turns on the check of the whole file. Only `anfra serve` sets it.
- **`errcode.SidecarExited`** is a public error code with typed details, so it is in the OpenAPI contract and the SDK's types.
