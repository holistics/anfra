# Implementation: restarting a sidecar

Implements [restarting a sidecar](../designs/sidecar-restarts.md), on top of [#235](https://github.com/holistics/anfra/pull/235), which splits the sidecars' configs. Each step is one commit that builds and passes its tests.

## 1. The settings

- [x] Add `sidecar.Config.Restart`: the most attempts, the longest delay and the longest wait.
- [x] Read the three `ANFRA_SIDECAR_RESTART_*` variables in `cmd/anfra/serve.go`, and refuse to start on a value anfra can't use, naming the variable.
- [x] Test each default and each refused value.

## 2. The shared `ProcessSupervisor`, with canal-query on it

canal-query comes first, to show how `Sidecar`, `Process` and `Client` connect.

- [x] `internal/sidecar/process.go`: keep how the process exited, and kill what is left of the process group after an exit.
- [x] Add `sidecar.ProcessSupervisor` in `internal/sidecar/process_supervisor.go`: start, watch `Done`, restart with the delays, give up after the most attempts, stop with anfra.
- [x] Add `WaitReady`, which holds a request until the sidecar is ready, up to the longest wait.
- [x] Log `sidecar.exited`, `sidecar.restart_failed` and `sidecar.stopped`, and add `down_for` and `attempt` to `sidecar.ready`.
- [x] canal-query: give its `Sidecar` a `ProcessSupervisor`, and send the client's requests over its `Transport`. `Sidecar`'s own health check and `anfra status` skip the wait.
- [x] Record the wait as a trace step, `wait_for_sidecar`.
- [x] Test `sidecar.ProcessSupervisor` with a small fake sidecar.
- [x] Test that a canal-query at a URL, or one that a one-shot command starts, neither restarts nor waits.

## 3. anfra-node and canal-lake on the shared `ProcessSupervisor`

- [x] anfra-node: start and wait as canal-query does.
- [x] canal-lake: give its `Sidecar` a `ProcessSupervisor`, start at the first cached query, and remove the restart code in `canallake.go`. A query waits at most 1 second for canal-lake, then runs uncached.
- [x] Test that an anfra-node at a URL, and the sidecars that a one-shot command starts, neither restart nor wait.

## 4. The sidecar's binary

- [x] Add a shared lock to `internal/filelock`.
- [x] `internal/sidecar/unpack_other.go`: lock each unpacked binary, and keep a locked binary at cleanup.
- [x] `internal/sidecar/anfracanal/anfracanal.go`: check for the file before each start, instead of unpacking once per process.
- [x] In `anfra serve`, check the binary's contents before each start. If the contents differ, unpack again and log `sidecar.binary_replaced`.
- [x] Let only the owner of the `sidecars` folder write to it, also when the folder exists already.
- [x] Test the lock, a restart after the binary was deleted, and a restart after the binary was replaced by one of the same size.

## 5. The error for requests that were running

- [x] Add `errcode.SidecarExited` with its details, HTTP status 502 in `cmd/anfra/serve.go`, help text in `cmd/anfra/errors.go`, and the code in `engine/engine.go`.
- [x] Return `sidecar_exited` from both clients when the sidecar exits while running the request, and never send the request again.
- [x] Test both error codes, including a query whose rows have started to arrive.

## 6. `anfra status`

- [x] `internal/command/status/status.go`: add `restarting` and `stopped`, `restarts`, `last_exit` and the server's `started_at`, and list canal-lake once started.
- [x] Regenerate the API contract (`scripts/openapi.sh generate`) and the SDK's types (`pnpm --filter @holistics/anfra-sdk generate`), which also picks up step 5's error code.

## 7. The docs

- [x] `docs/usage/configs.md`: the three settings. `docs/usage/engine.md`: the new error code.
- [x] `docs/designs/sidecars.md`: replace the "Known gap" paragraph with a link to the design.
- [x] `docs/todos/duckdb-open-files.md`: remove section 3.

## 8. The final checks

- [x] Kill each real sidecar under `anfra serve` while queries arrive: only the requests running at each kill fail, and none of anfra-node's workers are left.
- [x] Measure how long each restart takes: canal-query and canal-lake 0.05 to 0.12 seconds, anfra-node 0.5 to 0.55 seconds (Linux, a small repo).
- [x] Run `go test ./cmd/anfra/`, then `make ci`.
