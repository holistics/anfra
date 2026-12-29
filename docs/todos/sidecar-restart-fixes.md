# Sidecar restart fixes

Bugs that two reviews found in how anfra [restarts its sidecars](../designs/sidecar-restarts.md), and older ones found beside them. Paths without a folder are in `internal/sidecar`.

## Order

The items are in order of risk: likelihood times impact, each from 1 to 5. The scores are estimates from the code and the reproductions, not from production data.

| # | Item | Likelihood | Impact | Risk | New with sidecar restarts? | Fix in |
|---|---|---|---|---|---|---|
| 1 | [Stopping `anfra serve` cuts off running requests](#1-stopping-anfra-serve-cuts-off-running-requests) | 5 | 3 | **15** | No | Later |
| 2 | [The advised health check fails on a restricted server](#2-the-advised-health-check-fails-on-a-restricted-server) | 3 | 4 | **12** | The advice is | Later |
| 3 | [`sidecar_unavailable` isn't always safe to send again](#3-sidecar_unavailable-isnt-always-safe-to-send-again) | 2 | 5 | **10** | The promise is | Done |
| 4 | [`anfra validate` skips a Data App's checks without saying so](#4-anfra-validate-skips-a-data-apps-checks-without-saying-so) | 3 | 3 | **9** | No | Later |
| 5 | [Sidecars can't start where chmod is refused](#5-sidecars-cant-start-where-chmod-is-refused) | 2 | 4 | **8** | Yes | Done |
| 6 | [A restart can hang forever](#6-a-restart-can-hang-forever) | 2 | 4 | **8** | Partly | Done |
| 7 | [The query cache stays off after anfra gives up on canal-lake](#7-the-query-cache-stays-off-after-anfra-gives-up-on-canal-lake) | 2 | 3 | **6** | Yes | Won't fix |
| 8 | [canal-query refuses queries while it stops](#8-canal-query-refuses-queries-while-it-stops) | 2 | 3 | **6** | No | Later |
| 9 | [`last_exit` shows an older exit](#9-last_exit-shows-an-older-exit) | 3 | 2 | **6** | Yes | Later |
| 10 | [A write can run twice](#10-a-write-can-run-twice) | 1 | 5 | **5** | Yes | Later |
| 11 | [Another user can swap a sidecar's binary](#11-another-user-can-swap-a-sidecars-binary) | 1 | 5 | **5** | Partly | Later |
| 12 | [A Data App page can hide the repo's problems](#12-a-data-app-page-can-hide-the-repos-problems) | 2 | 2 | **4** | Yes | Later |
| 13 | [An anfra-node worker can outlive anfra](#13-an-anfra-node-worker-can-outlive-anfra) | 1 | 2 | **2** | Yes | Later |
| 14 | [A request that was never sent fails with `sidecar_exited`](#14-a-request-that-was-never-sent-fails-with-sidecar_exited) | 2 | 1 | **2** | Yes | Later |

| Score | Likelihood | Impact |
|---|---|---|
| 1 | Several rare things must happen together | A misleading message, with no harm |
| 2 | Needs an uncommon setup or failure | An operator is misled, or resources are wasted |
| 3 | Expected in some normal setups | Requests fail, a feature is off, or a broken app is published |
| 4 | Expected in most setups | anfra is down until someone steps in |
| 5 | Happens in routine use | Data is written twice, or credentials are exposed |

**Done** are the items that the PR that adds sidecar restarts fixed: those that could stop anfra from working, and the docs for item 3.

**Won't fix:** item 7. anfra gives up on canal-lake as it does on the other sidecars, so that one that can't start isn't tried forever. Restarting `anfra serve` brings the cache back.

**Later**, in other PRs:

- **Items 1, 2, 4 and 8** are older than sidecar restarts. For item 2, only the advice in the design doc is new.
- **Item 9** is new, but only `anfra status` is wrong: the log has the right exit.
- **Items 10 and 14** are new, but unlikely. Fix them together: both are about which process a connection belongs to. Until item 10 is fixed, `sidecar_unavailable` is not always safe to send again, even for a sidecar that anfra started.
- **Item 11** is partly new: the binary was checked even less before, but each restart is now another chance to swap it.
- **Item 13** is new, but needs a crash while anfra stops.
- **Item 12** is new, but it is in the web app, and reloading the page works around it.

## 1. Stopping `anfra serve` cuts off running requests

**Problem.** Stopping `anfra serve` should give running requests 5 seconds to finish. Instead, it stops the sidecars under them, and a query fails with "canal-query exited unexpectedly while running this request."

**Cause.** `srv.Serve` (`cmd/anfra/serve.go`) returns as soon as `Shutdown` begins, so the deferred closes stop the sidecars at once.

**Evidence.** The message was reproduced with a fake sidecar. The rest is from reading the code. Only the message is new; requests were cut off before too.

**Fix.** After `http.ErrServerClosed`, wait for `Shutdown` to return. Use another message when anfra itself stopped the sidecar.

**Test.** Stop the server during a request that takes 2 seconds. Expect the request to succeed.

## 2. The advised health check fails on a restricted server

**Problem.** The [design doc](../designs/sidecar-restarts.md#anfra-status) suggests `anfra status` as a container's health check. Beside a server with `ANFRA_RESTRICT_TO` set, that command always fails, so the platform restarts a healthy container again and again.

**Cause.** The CLI forwards no command to a restricted server (`cmd/anfra/commands.go`). So `anfra status` runs by itself, finds no sidecars, and answers `not_running`.

**Evidence.** From reading the code. The CLI already behaved this way; the advice is new.

**Fix.** Forward `status` to a restricted server too, and note the exception in [cli-vs-warm-server.md](../designs/cli-vs-warm-server.md) and [configs.md](../usage/configs.md).

**Test.** Run `anfra status` beside a restricted server. Expect the server's own answer.

## 3. `sidecar_unavailable` isn't always safe to send again

**Problem.** The design's [table of error codes](../designs/sidecar-restarts.md#the-error-codes) says that a request with this code was never sent. That isn't true for a sidecar at a URL: if it exits while running a request, the request gets the same code. A caller that follows the table can write rows twice.

**Cause.** `Unreachable` (`unreachable.go`) knows of an exit only for a process that anfra started. [engine.md](../usage/engine.md) says so correctly.

**Evidence.** From reading the code.

**Fix.** Limit the promise to sidecars that anfra started, in the table and in the comment on `SidecarExited` (`internal/errcode/errcode.go`).

## 4. `anfra validate` skips a Data App's checks without saying so

**Problem.** `anfra validate` and `anfra publish` can pass for a Data App that queries a dataset that doesn't exist, so its author publishes a broken app. This happens when the repo doesn't compile, or when anfra-node exits during the command.

**Cause.** `repoDatasets` (`internal/command/validate/validate.go`) returns nil for every failure. Its callers take that for a repo that doesn't compile and was already reported, so they skip the app's checks.

**Evidence.** From reading the code.

**Fix.** Return the error, and add one warning for each app that couldn't be checked.

**Test.** Validate one app in a repo with a broken `.aml` file. Expect a warning that the app's queries weren't checked.

## 5. Sidecars can't start where chmod is refused

**Problem.** When `ANFRA_HOME` is on a mount that refuses chmod, such as some SMB volumes, every command that needs a sidecar fails with `operation not permitted`. This is a regression: it worked before sidecar restarts.

**Cause.** `writeLocked` (`unpack_other.go`) creates the binary with mode `0600`, then fails if it can't change the mode to `0755`. The older code created the file with mode `0755`.

**Evidence.** Reproduced by making every chmod fail with `EPERM`. Not tried on a real SMB mount.

**Fix.** Create the temporary file with mode `0755` (`os.OpenFile` with `O_RDWR|O_CREATE|O_EXCL`), and drop the chmod.

**Test.** `TestUnpackAgain` already checks the final mode. A refused chmod needs a manual check on such a mount.

## 6. A restart can hang forever

**Problem.** If a restarted sidecar opens its socket but never answers `/health`, anfra never tries again and never gives up. Requests that need the sidecar fail until `anfra serve` is restarted, and the log has no `sidecar.restart_failed`.

**Cause.** `Client.WaitReady` (`canalquery/client.go` and `anfranode/client.go`) looks at its deadline only between two health checks, and one check can block forever.

**Evidence.** Reproduced with a fake sidecar and a 1-second deadline: after 20 seconds, anfra was still on its first restart. With the fix, it made 8 attempts in that time.

**Fix.** Run the health checks on a context that ends at the deadline. Keep the caller's own cancellation, and the last real failure, for the error.

**Test.** Start a sidecar that accepts connections and never answers. Expect `WaitReady` to fail at the deadline.

## 7. The query cache stays off after anfra gives up on canal-lake

**Problem.** Once anfra gives up on canal-lake, every query runs without the cache until `anfra serve` is restarted, and queries with `cache.cached_only` fail. The server still shows as `healthy`, so no health check restarts it. Before sidecar restarts, the next cached query started canal-lake again.

**Cause.** `StartOnDemand` (`process_supervisor.go`) returns the stored error of a sidecar that anfra gave up on, and nothing clears it.

**Evidence.** From reading the code.

**Decision.** Keep giving up, for the reason [above](#order).

## 8. canal-query refuses queries while it stops

**Problem.** When someone sends canal-query SIGTERM, for example to end a query that hangs, each new query fails after 1.5 seconds instead of waiting for a restart. This lasts until canal-query's running queries end: up to 10 minutes for a query, and 30 for an export.

**Cause.** canal-query closes its socket at once but keeps running. No restart begins before it exits, and `dial` (`process_supervisor.go`) gives up on a process that is still running.

**Evidence.** Reproduced with a fake sidecar that stops in the same way.

**Fix.** Set `SHUTDOWN_GRACE_SECONDS=1` for canal-query in `procSpec` (`canalquery/canalquery.go`), as `canallake.go` does for canal-lake.

**Test.** Send canal-query SIGTERM while it runs a long query. Expect a new query to wait and then succeed.

## 9. `last_exit` shows an older exit

**Problem.** When a restarted sidecar exits before it is ready, `anfra status` counts the restart but keeps the exit before it in `last_exit`. If canal-query is killed for using too much memory (137), and each restart then exits with code 1 because the disk is full, the status still shows 137. The operator looks into memory instead of the disk.

**Cause.** `ProcessSupervisor.start` returns only an error for a process that exited as it started. `restartProcessWheneverItExits` sets `stats.lastExit` only for a process that was ready.

**Evidence.** Reproduced every time: a sidecar killed once, whose three restarts each exited with code 3, showed `restarts: 3` and exit code 137.

**Fix.** Have `start` also return the exit of a process that ended by itself before it was ready. Record it in `stats.lastExit`, and call `setState` right away.

**Test.** Kill the fake sidecar with `broken` set, wait until anfra gives up, and expect exit code 3 in the status.

## 10. A write can run twice

**Problem.** A query whose sidecar exited while running it can fail with `sidecar_unavailable` (503), which tells the caller that sending it again is safe. If the query was an INSERT, the rows are then written twice.

**Cause.** `ProcessSupervisor.dial` (`process_supervisor.go`) lets a health check connect to a restarted sidecar that isn't marked ready yet, and returns that connection without its process. The connection goes back to the pool, and a later query reuses it. When the sidecar exits, `requestFailure` has no process to blame.

**Evidence.** Reproduced with a fake sidecar: with a health check every 1 ms, 40 of 40 running queries got the wrong code. In real use it is rare: the review estimates that an open Data App page leaves such a connection in about 1 of 400 restarts.

**Fix.** Check for a missing process before dialing. Then fail a `WithoutWait` request, and let any other wait again.

**Test.** Check the health of a sidecar that listens but isn't ready, then kill it while it runs a query on the same transport. Expect `sidecar_exited`.

## 11. Another user can swap a sidecar's binary

**Problem.** Another local user can change a binary between anfra's check and the start. anfra then runs their program with its own rights and the data sources' credentials. The design's [second rule](../designs/sidecar-restarts.md#a-replaced-program) is meant to prevent this. There are two ways past it, and closing only one isn't enough:

- **The file.** `openLocked` (`unpack_other.go`) checks that the binary is a regular file, but not who owns it or who can write to it. A restart that reuses the open file skips even that check. The attacker needs a file that they own or can write to, for example after someone ran `chmod -R 777` on `ANFRA_HOME`.
- **The folder.** `denyOthersWrite` looks at the folder's mode, but not its owner, who can replace any file in it. For example, a root service without `HOME` uses `/tmp/.anfra`, which a local user may have created first.

**Evidence.** Reproduced in part. A matching binary with mode `0777` was kept, and nothing was logged. `denyOthersWrite` returned no error for a folder of another user. The swap itself was only simulated.

**Fix.**

- **The file:** accept it only if anfra's user or root owns it and nobody else can write to it, also when reusing the open file. Otherwise unpack it again.
- **The folder:** log `sidecar.folder_writable` when `sidecars` or `ANFRA_HOME` belongs to neither anfra's user nor root.
- **The design doc:** add both rules.

On a mount that shows every file as `0777`, the file check makes anfra unpack the binary at every start. That is acceptable, because the sidecar still starts.

**Test.** Add a case to `TestUnpackAgain`: the same contents, writable by others. Checks of another owner need root, or a function that takes the owner as an argument.

## 12. A Data App page can hide the repo's problems

**Problem.** If anfra-node exits while a Data App page reloads, the page can show a healthy server and no problems, although the repo's AML is broken and the app failed. It stays that way until a file changes or the page is reloaded.

**Cause.** `problems()` (`web/appserve/src/lib/server.ts`) turns a failed validate into an empty list. `checkHealth` (`web/appserve/src/App.vue`) loads everything again only after the server itself was unreachable, not after a sidecar was down.

**Evidence.** From reading the code.

**Fix.** Make `problems()` throw when it gets no answer. Load again whatever failed, at the next health check that says the server is up.

**Test.** Fail one `core.validate`, then answer the next. Expect the problems to show without a reload.

## 13. An anfra-node worker can outlive anfra

**Problem.** If anfra-node's main process dies by itself while anfra stops, a worker in the middle of a compile keeps running, and holds up to about 1 GB of memory.

**Cause.** `Process.stop` (`process.go`) kills the process group only if the main process is still running after the wait. `WaitDelay` now reports the main process's exit although workers still run, so `stop` returns without killing them.

**Evidence.** Reproduced with a fake sidecar: the child process lived on after `Close`. Before sidecar restarts, it was killed.

**Fix.** Kill the process group right after `cmd.Wait` returns, in `StartProcess`.

**Test.** Start a fake sidecar `with_worker`, end its main process during `Close`, and expect the worker to end.

## 14. A request that was never sent fails with `sidecar_exited`

**Problem.** A request can fail with `sidecar_exited` (502), which says that sending it again may do the work twice, though nothing was sent. It should fail with `sidecar_unavailable` (503).

**Cause.** `transport.RoundTrip` (`transport.go`) remembers the process of the connection that the request got. If the request gets an idle connection to a process that just exited, `http.Transport` writes nothing and dials again. If that dial fails, `RoundTrip` still remembers the old process, and `requestFailure` blames its exit.

**Evidence.** Reproduced with restarts off, and after anfra gave up, by delaying when `http.Transport` sees the broken connection. Without the delay, 5 of 200 kills ended this way, with requests sent back to back and restarts off.

**Fix.** Forget the process when `http.Transport` starts to look for another connection (`GetConn` in `httptrace.ClientTrace`).

**Test.** Delay the read error of the idle connection, kill the sidecar, send a request, and expect `sidecar_unavailable`.
