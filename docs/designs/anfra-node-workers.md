# anfra-node workers

> Status: proposal, 2026-12-02. The [implementation plan](#implementation-plan) tracks what is built. Where a question is not settled, it says so in place (`> Open:`).
>
> How to read: this doc is the design, at a high level. The options we weighed, and the tests and measurements behind each decision, are in [anfra-node-workers/research.md](anfra-node-workers/research.md).

anfra-node runs every request on one JavaScript thread. A compile of a large repo holds the CPU for as long as it runs, and every other request waits behind it, even a health check. This doc proposes a pool of worker processes inside anfra-node. The parent process keeps the HTTP server and answers health checks, and each compile runs in a worker process. Requests then run in parallel, one org's compile can't take down another org's requests, and a compile that runs too long can be stopped.

For anfra-node itself (what it is, how anfra spawns it, its compile cache), see [sidecars.md](sidecars.md).

## What it is for

- **A shared anfra-node.** anfra-cloud runs one anfra-node for every org (`anfra-cloud/compose.release.yaml`). Without workers, one org's large compile delays every other org's request, and one compile that runs out of memory fails every org's requests at once.
- **Health while busy.** `GET /health` and `ping` answer while compiles run, so an orchestrator's liveness probe doesn't read a busy anfra-node as a dead one.
- **Using more than one core.** One anfra-node can use as many cores as its workers do.
- **Stopping a compile.** When the host gives up on a request (anfra-cloud's query times out after 2 minutes), anfra-node can stop the compile and free its worker.

Not for:

- **Making one compile faster.** A request still runs on one worker.
- **Fairness between orgs.** Which org's request runs next is decided by anfra-bi's admission (anfra-cloud's `.agents/projects/init-anfra-bi/WORKLOAD.md`, R1–R7). The pool runs what it is sent, in order.
- **A security boundary.** Workers run the same binary as the same user, and share the disk caches.

## Decision: processes, not threads

The workers are processes. Threads use the CPU as well as processes do (within about 4% in our tests), so the choice rests on what a process gives that a thread doesn't:

- **Isolation.** A worker that runs out of memory, or crashes in native code, dies alone. A thread that runs out of memory takes the whole process down, because Bun ignores `resourceLimits`.
- **Stopping a compile.** SIGKILL stops a worker in any code. A thread's `terminate()` interrupts JavaScript only, so it can't stop the Rust compiler, which runs as one long native call through NAPI.
- **Control.** The OS measures and limits processes, not threads. The pool can read each worker's memory and CPU, and kill or pin one worker.
- **Stability on Bun.** Bun marks `Worker` as experimental, "particularly for terminating workers", and has more open issues for workers than for spawning processes.

The pool is [workerpool](https://github.com/josdejong/workerpool), with process workers. A compiled binary re-runs its own `main` in each child, so each child gets `--worker`, and `main` then runs the worker instead of the server ([research](anfra-node-workers/research.md#pool-libraries)).

The research, with the alternatives and the numbers, is in [research.md](anfra-node-workers/research.md).

## How it works

```
host (anfra, anfra-bi)
  │  JSON-RPC over HTTP (Unix socket or TCP)
  ▼
parent process ── GET /health, ping, info ──► answered here
  │  pool: one queue, workers, memory and time limits
  │
  ├──► worker 0 (anfra-node --worker) ── its programs, catalogs, blobs
  ├──► worker 1
  └──► worker N-1
```

The parent answers `GET /health`, `ping` and `info` itself, and puts every other request into one queue. The first free worker takes the oldest request ([Choosing a worker](#choosing-a-worker)). While a request runs, the parent watches its time and the workers' memory, and kills a worker that crosses a limit, failing only its request ([Limits](#limits)).

How anfra-node does it is in its own workers design, `holistics-core/apps/anfra-node/docs/designs/workers.md`: a request's path, starting workers, the messages, crashes, shutdown, logs and settings.

### Choosing a worker

A request goes to the first free worker, oldest request first. The pool doesn't send a repo's requests to the worker that last served it.

- **No worker idles while requests wait.** Unlike a fixed worker per repo, two busy repos never queue behind each other while another worker is free.
- **Kept programs pay off with one worker.** Each worker keeps up to `ANFRA_PROGRAM_MEMORY_SIZE` programs. With several workers, a repo's next request may go to a worker that doesn't have its program, and loads it from the disk cache or compiles it ([Sharing programs](#sharing-programs-between-workers)). anfra runs one worker, and anfra-cloud keeps no programs.

### Sharing programs between workers

Workers share no memory. Each worker keeps its own programs, and all workers read and write the same disk cache (`ANFRA_COMPILE_CACHE_PATH`).

```
     worker 0                      worker 1
  kept programs                 kept programs
     │      ▲                      │      ▲
write│      │load             write│      │load
     ▼      │                      ▼      │
  ┌────────────────────────────────────────────┐
  │ disk cache: one entry per repo, with the   │
  │   time its request started (requestedAt)   │
  │ invalidated/: the time of the last clear   │
  │   (invalidatedAt)                          │
  └────────────────────────────────────────────┘
```

- **A request starts from the nearest copy.** It takes the worker's kept program, or else loads the repo's entry from the disk cache, or else compiles. From a copy, it re-interprets only the files that changed.
- **A worker writes a program back after a quiet second.** It writes a kept program to the disk cache 1 s after its last use, and at most 10 s after the first use it hasn't written, so a busy repo is still written. A worker that's killed loses at most 10 s of work.
- **Two timestamps guard against two races.** Each program carries `requestedAt`, when the last request that used the program started. Each clear leaves `invalidatedAt`, when the cache was cleared. The workers share one clock.
  - **An old program overwrites a newer program.** A worker doesn't save a program over a program with a later `requestedAt`.
  - **An old program comes back after a clear.** `aml.clear_cache` runs on a single worker, and can't reach the memory of the other workers. So every worker drops a program whose `requestedAt` isn't later than `invalidatedAt`, instead of using, loading or saving the program.
- **Writes don't corrupt the cache.** cacache writes each entry's content to a new file, and appends a line to its index. A read takes the last line.
- **A worker checks twice:** before it serializes a program (0.8 s for the x40 repo), and again just before it writes. So a write or a clear by another worker while it serializes is seen.
- **One gap remains: the write itself.** If a newer entry is written while a worker writes an older one, the older one can land last, and wins: cacache keeps the last write, and has no lock. The next request re-interprets the files that changed, so it's slower, not wrong.

> Open: under steady traffic, a worker writes each busy repo every 10 s, even when its files haven't changed (0.8 s of serializing each time for the x40 repo). Writing only when a request changed the files would avoid it.

> Open: what calls `aml.prune_cache`. When a repo's files change, the program of the previous version stays on disk, until a prune deletes the old versions. anfra-node never prunes by itself.

### Limits

The pool enforces its own limits, so anfra-node behaves the same on a laptop, in Docker and in Kubernetes. The platform's limit stays as the last resort, which the pool should never reach.

| Limit | Setting | When it's crossed | What the pool does |
|---|---|---|---|
| A request's time | `ANFRA_WORKER_TIMEOUT` | The request runs longer than the timeout | SIGKILL the worker, fail the request with a timeout error, start a new worker |
| One worker's memory | `ANFRA_WORKER_MEMORY_LIMIT` | The worker's memory is over its limit | SIGKILL the worker, fail its request with an error that names the limit, start a new worker |
| All of anfra-node's memory | `ANFRA_MEMORY_LIMIT` | The parent and all workers together are over the budget | SIGKILL the largest busy worker and fail its request. Above 80% of the budget, stop handing out requests, so they wait in the queue. |

- **Memory is the worker's own.** The pool reads `RssAnon` from `/proc/<pid>/status` every 100–250 ms. That counts what the worker allocated, including native memory from the Rust compiler, and leaves out the binary's pages that every worker shares. The pool never reads `smaps_rollup` or PSS: on a worker holding gigabytes, one read blocks the parent for about 65 ms, where `status` takes 0.1 ms ([research](anfra-node-workers/research.md#the-parent-stays-responsive)).
- **Headroom covers the gap between samples.** A compile can grow between two reads. The x40 test repo grew by about 1.2 GB over 14 s, under 100 MB per sample.

> Open: macOS has no `/proc`. The pool needs another way to read a worker's memory there, or it skips the memory limits on macOS, where anfra runs one worker for one user.

### Sizing

- **Workers.** A compile uses 1.5–2.8 cores, because of the engine's GC and JIT threads. So the default is about half the cores the process may use, and at least 1.
- **Headroom under a CPU limit.** The parent shares a container's CPU quota with its workers. If the workers' bursts use it up, the kernel pauses the parent too, and `GET /health` waits: 55–61 ms stalls with 4 workers under an 8-core cap, against 2–3 ms with room to spare ([research](anfra-node-workers/research.md#the-parent-stays-responsive)). The default worker count leaves that room.
- **Memory.** Each worker holds its own programs, catalogs and blobs. Workers can't share a kept program, as threads or as processes. An idle worker uses about 36 MB. With the JS compiler, a real repo of 1.5 MB of AML peaks at 1.1 GB and keeps 0.9 GB. With the Rust compiler, the same repo peaks at 0.35 GB ([research](anfra-node-workers/research.md#real-repos-and-steady-load)). Operators size workers by memory first: the budget divided by a large repo's peak, plus the programs each worker keeps.
- **Programs waiting to be written stay bounded under load.** With the JS compiler, a program is held until it's written to the disk cache, even after it leaves the kept set, and it waits at most 10 s ([Sharing programs](#sharing-programs-between-workers)). So a busy worker holds `ANFRA_PROGRAM_MEMORY_SIZE` programs plus every repo it served in the last 10 s ([research](anfra-node-workers/research.md#many-repos-in-one-process)).
- **Cache limits apply per worker.** `ANFRA_PROGRAM_MEMORY_SIZE` (programs kept), `MAX_CATALOGS` (16) and the blob cache's byte limit (64 MB) each apply to every worker.

> Open: whether the default worker count counts a container's CPU quota or the host's cores. `os.availableParallelism()` may count the host's.

### What the hosts set

anfra-node's settings, with their defaults, are in its workers design ("Settings").

anfra sets `ANFRA_WORKERS=1` for the anfra-node it spawns (`ProcSpec.DefaultEnv`, beside `ANFRA_PROGRAM_MEMORY_SIZE=1`). That anfra-node serves one repo for one user, so more workers would add memory and no parallelism. One worker still keeps `GET /health` answering, and lets anfra stop a compile. `ANFRA_NODE_ENV_ANFRA_WORKERS` overrides it ([sidecars.md](sidecars.md#environment)).

anfra sends each request's deadline, plus 5 s, in the `anfra-timeout-ms` header, because some commands may run longer than `ANFRA_WORKER_TIMEOUT`'s default of 2 minutes: `validate` may take 5. The 5 s let the caller give up first, so the user sees the command's own timeout error.

anfra-cloud sets `ANFRA_WORKERS` and `ANFRA_MEMORY_LIMIT` in its compose files, to match the cores and memory it gives anfra-node.

## Later

- **More than one anfra-node.** When one anfra-node isn't enough, the host can run several, with anfra-bi sending each repo to the same one. A heavy org can then get an anfra-node of its own, as aml-server's high-CPU hosts do. Each anfra-node still runs its own pool.
- **A fast lane.** aml-server keeps a separate pool for short requests (`FAST_LANE`). anfra-node may need one if short methods, such as `aql.validate`, wait too long behind compiles.
- **One GC marker per worker.** With `BUN_JSC_numberOfGCMarkers=1`, a compile used 10–20% less CPU at about the same speed ([research](anfra-node-workers/research.md#fewer-engine-threads-per-compile)). Its effect on peak memory isn't measured, and Bun doesn't document the setting, so workers run with Bun's default. If workers compete for CPU in production, measure memory with it, then make it the default.
- **CPU per worker.** If one worker's compile slows the others too much, the pool can pin each worker to its own cores on Linux (`sched_setaffinity`). Or it can start workers with the concurrent JIT off, which holds a compile to one core but makes it 5–40% slower ([research](anfra-node-workers/research.md#cpu)).
- **Cancelling inside the compiler.** If the Rust compiler checks a cancel flag in its main loops, a request can be stopped without killing its worker, and the worker keeps its programs. aml-server needs this too, because its 30 s abort can't interrupt a native compile.

## Alternatives considered

Details and numbers for each are in [research.md](anfra-node-workers/research.md).

- **Thread workers.** They use the CPU as well as processes do. But a thread that runs out of memory kills anfra-node, and `terminate()` can't stop a native compile.
- **A pool of our own.** It did the same as workerpool in about 300 lines, which we would have to maintain.
- **A fixed worker per repo, by hashing its id.** It keeps each repo's program in one place, but two busy repos on one worker wait while others idle.
- **More anfra-node processes instead of a pool.** aml-server scales this way, with pm2 running one process per core. It needs routing by repo in anfra-bi, a busy process still can't answer its health check, and nothing can stop a compile without killing the whole process.
- **Forking workers with copy-on-write.** Neither Bun nor Node can `fork()` without `exec`, and a forked JS heap shares little once the GC runs. At most it would share an idle worker's 36 MB.
- **Node instead of Bun.** Node's `resourceLimits` stops a worker that fills its JS heap without killing the process. But it doesn't count native memory, `terminate()` still can't stop native code, and Node's single executables are more limited than `bun build --compile`.

## Implementation plan

- [x] **Worker mode.** `--worker` starts the worker loop instead of the server, a worker refuses to start a pool, and a worker exits when its parent goes away.
- [x] **Pool.** One queue of at most 100 requests, the first free worker, a new worker for one that exits, and a shutdown that lets running requests finish.
- [x] **Parent.** `dispatch` answers `ping`, `info` and `GET /health` itself, and sends every other method to the pool. `ANFRA_WORKERS=0` keeps the single-process path.
- [x] **Bounded programs waiting to be written.** A program waits at most 10 s to be written, so the programs waiting don't grow under steady load.
- [x] **Shared disk cache.** The clear marker, the check that the newer entry wins, and the 10 s limit on a write's wait.
- [x] **Timeout.** `ANFRA_WORKER_TIMEOUT`, with the kill and the error.
- [ ] **Memory limits.** The per-worker limit, the budget for all of anfra-node, and `worker.killed` with their reasons.
- [x] **Logs and traces.** The worker's index and pid on each line, and the trace context across the boundary.
- [x] **anfra.** `ANFRA_WORKERS=1` in anfra-node's `DefaultEnv`, and each request's deadline in `anfra-timeout-ms`.
- [ ] **anfra-cloud.** `ANFRA_WORKERS` and `ANFRA_MEMORY_LIMIT` in its compose files.
- [ ] **Checks.** A smoke test of the built binary with two workers on Linux and macOS, and a test that one worker's out-of-memory error leaves the others running.
- [ ] **Measure.** The pool as a server, taking a queue of mixed requests over HTTP, catalog methods among them, with large results over IPC, and two orgs compiling at once with and without workers.
