# anfra-node workers: research

The options weighed for [anfra-node workers](../anfra-node-workers.md), and the tests behind the decision to run workers as processes. The tests ran in December 2026 on a 24-core Linux laptop, mostly on Bun 1.4.4 (the version anfra-node's release workflow pins) and 1.4.5 (the latest release). Where an older Bun behaved differently, it says so.

## Summary

| Question | Thread workers | Process workers |
|---|---|---|
| Use of the CPU | Same: within about 4% | Same |
| Memory, 4 compiles of 3 MB of AML at once ([bench](#bench-anfra-demo-data)) | JS 6.44 GB, Rust 1.37 GB | JS 6.45 GB, Rust 1.40 GB |
| One worker runs out of memory | The whole anfra-node dies | Only that worker dies |
| Stop a JS compile | `terminate()`, ~0.2 s | SIGKILL, 2–8 ms |
| Stop a native (Rust) compile | Not possible: it runs to the end | SIGKILL |
| Cap one worker's memory | Not possible in Bun | Sample `/proc`, then kill |
| Cap one worker's CPU | Only through the pool's size | Pinning, pausing, or engine settings per worker |
| Stability in Bun | `Worker` is experimental | `Bun.spawn` and IPC are not |
| A library that works in the compiled binary | poolifier | workerpool, [started with `--worker`](#workerpool-with---worker) |
| An idle worker | 31 MB | 36 MB |
| The parent's longest stall while 4 workers compile | 2–3 ms | 2–3 ms |
| Share a kept program between workers | Not possible | Not possible |

Threads and processes use the CPU the same, so the decision rests on isolation, stopping a compile, and control. Processes win all three.

## How anfra-node runs without workers

- **One event loop.** `src/rpc/server.ts` is one `http.createServer`. Each request is a promise chain on the main thread.
- **CPU work blocks.** Compiling, validating, showing AML, and loading or searching a catalog are synchronous. Reading a local repo is synchronous too (`readdirSync` and `readFileSync` in `src/amql-shell/source/filesystem.ts`).
- **One program per repo, shared.** `withRepoProgram` takes the repo's kept program, sets its files, and runs the method with no `await` in between. Only that synchronous stretch keeps two requests from changing a program under each other.
- **Caches in the heap.** Kept programs (`ANFRA_PROGRAM_MEMORY_SIZE`, a count, 0 by default and 1 when anfra spawns it), catalogs (`MAX_CATALOGS`, 16), and git blobs (64 MB).
- **Nothing stops a compile.** When the host gives up on a request, anfra-node keeps compiling until it is done.

## Compile cost and memory by repo size

Test repos are renamed copies of anfra-demo-data's models and datasets. Each test ran `aml.validate` three times in one process on Bun 1.4.5, from source, with an empty disk cache at the start: once cold, then twice more. It ran once with the program kept in memory (`ANFRA_PROGRAM_MEMORY_SIZE=1`) and once without (`0`). Memory is `RssAnon` after a full GC.

| Repo | Files | AML | Cold compile | Next compile, program kept | Next compile, from the disk cache | Peak RSS | Memory after, program kept | Memory after, not kept | Disk cache entry |
|---|---|---|---|---|---|---|---|---|---|
| x1 | 35 | 70 KB | 0.6–0.7 s | 0.03–0.04 s | 0.3 s | 0.19–0.20 GB | 134 MB | 75–82 MB | 0.4 MB |
| x10 | 350 | 0.7 MB | 1.8–2.1 s | 0.14–0.28 s | 0.9–1.6 s | 0.50–0.56 GB | 391 MB | 113–116 MB | 2.5 MB |
| x20 | 700 | 1.4 MB | 2.8–3.1 s | 0.25–0.36 s | 2.5 s | 0.78–1.05 GB | 614 MB | 136–148 MB | 4.8 MB |
| x40 | 1,400 | 2.9 MB | 4.7–6.4 s | 0.54–0.55 s | 3.7–4.5 s | 1.35–1.47 GB | 1,070 MB | 181–190 MB | 9.5 MB |

- **A kept program costs about 320 MB per MB of AML, plus about 170 MB.** x40's costs 1 GB. Its JS heap is 0.6 GB of that, and the engine's allocator keeps the rest after GC.
- **The peak is the same whether the program is kept or not**, about 0.45 GB per MB of AML. A worker's limit has to fit the peak of the largest repo it compiles, plus the programs it keeps for other repos.
- **Without a kept program, a worker falls back to 0.1–0.2 GB.** Once, x20's second compile left 558 MB after GC, and the third compile freed it again.
- **The disk cache saves little.** Loading x40 from it takes 3.7–4.5 s, against 4.7–6.4 s cold and 0.55 s for a kept program. Rebuilding the program from the cache takes 50 ms. The rest is compiling again.
- **An idle worker with anfra-node's compile code loaded** uses 36 MB as a process and 31 MB as a thread ([Sharing memory between workers](#sharing-memory-between-workers)).

A compile uses more than one core, because the engine runs garbage collection and JIT compilation on threads of its own. The x40 cold compile above used about 1.5 cores.

Runs before the laptop restarted timed x40's compile at 13–14 s, and the [engine settings](#fewer-engine-threads-per-compile) table comes from them. That's the speed of the released 0.15.0 binary ([Real repos and steady load](#real-repos-and-steady-load)), so those runs likely used older code. Compare that table's rows with each other, not with this one.

## CPU

### Threads use the CPU as well as processes

Four compiles at once, one per worker, on Bun 1.4.5:

| Repo | Pool | Wall time | Each compile | CPU time | Cores used | Peak memory |
|---|---|---|---|---|---|---|
| x10 | process | 6.3 s | 5.9–6.3 s | 47.6 s | 7.6 | 1.9 GB |
| x10 | thread | 6.5 s | 6.4–6.5 s | 42.7 s | 6.5 | 2.0 GB |
| x40 | process | 19.9 s | 19.4–19.9 s | 118.0 s | 5.9 | 4.7 GB |
| x40 | thread | 20.6 s | 20.2–20.5 s | 123.5 s | 6.0 | 5.2 GB |

Peak memory is the highest sum of PSS over the parent and its workers, sampled during one run of each case. The [anfra-demo-data bench](#bench-anfra-demo-data), with three runs of each case, replaces these memory figures: threads and processes peak within a few percent of each other, in either direction. The parent's 103–142 ms stalls came from the sampling itself ([The parent stays responsive](#the-parent-stays-responsive)).

The kernel schedules threads, not processes. Each Bun worker thread runs its own JS engine instance, with its own heap and event loop, and no lock is shared between instances. So four worker threads run on four cores, as four processes do. The common advice to use processes for CPU-bound work comes from Python and Ruby, whose interpreters let only one thread run code at a time (the GIL and GVL). It doesn't apply to JS engines, and Node's own docs recommend `worker_threads` for CPU-heavy JavaScript.

### Fewer engine threads per compile

Bun's engine takes settings from `BUN_JSC_*` environment variables, which it doesn't document. One worker on Bun 1.4.5:

| Repo | Settings | Cold compile | Warm compile |
|---|---|---|---|
| x10 | default | 4.0 s, 2.09 cores | 3.7 s, 1.65 cores |
| x10 | `numberOfGCMarkers=1` | 3.6 s, 1.79 cores | 3.2 s, 1.34 cores |
| x10 | `numberOfGCMarkers=1`, `useConcurrentJIT=0` | 5.5 s, 1.02 cores | 3.9 s, 1.01 cores |
| x40 | default | 13.4 s, 1.49 cores | 12.8 s, 1.35 cores |
| x40 | `numberOfGCMarkers=1` | 12.7 s, 1.35 cores | 13.1 s, 1.16 cores |
| x40 | `numberOfGCMarkers=1`, `useConcurrentJIT=0` | 18.8 s, 1.01 cores | 16.1 s, 1.02 cores |

- **One GC marker** saves CPU at no cost in speed. Bun's issue oven-sh/bun#44186 reports that worker threads in one process block on each other's GC marking, and that one marker halves the wall time of 8 allocating threads. Worker processes don't share a GC, so for them the gain is the CPU alone.
- **No concurrent JIT** holds a compile to one core, at a cost of 5–40% in speed. That makes "as many workers as cores" mean no worker slows another.
- These settings apply to a whole process. With processes, each worker can have its own. With threads, all share one.

### Ways to cap one worker's CPU

| Way | A hard cap? | Needs | For processes | For threads |
|---|---|---|---|---|
| Pinning to cores (`sched_setaffinity`) | Yes | Linux. No privilege, within the cores the process was given. | Yes, per pid | One thread can be pinned, but its engine's GC and JIT threads can't be told apart |
| A cgroup per worker (`cpu.max`) | Yes | Write access to a cgroup subtree, which Docker and Kubernetes don't give by default | Yes | No |
| Priority (`nice`) | No, only order | Nothing | Yes | Per thread on Linux, with the same problem with helper threads |
| Pausing (SIGSTOP and SIGCONT, as `cpulimit` does) | Yes, in bursts | Linux or macOS | Yes | No: a signal stops the whole process |
| Engine settings (one GC marker, no concurrent JIT) | Close to one core | Bun's undocumented `BUN_JSC_*` | Per worker | One setting for the whole process |
| Pool size (no more workers than cores) | No | Nothing | Yes | Yes |

macOS and Windows have no pinning API. A Kubernetes `limits.cpu` is a time quota across all of the host's cores, not a set of cores, so pinning in a container needs Kubernetes' static CPU manager or Docker's `--cpuset-cpus`.

## Memory

### Isolation

A worker that allocates until it runs out of memory, on Bun 1.2.10 and 1.4.5:

| | Process worker | Thread worker |
|---|---|---|
| What dies | Only the worker | The whole process, with its health check |
| Replacing the worker | 20–50 ms | — |

### Capping one worker's memory

| | Process worker | Thread worker |
|---|---|---|
| Measure one worker during a compile | `/proc/<pid>/status` (`RssAnon`), without the worker's help | Not possible. The kernel reports memory per process, and a synchronous compile blocks the worker from reporting its own heap. |
| Native memory (the Rust compiler) | Counted in the worker's memory | Not attributable to a worker |
| Act on one worker | SIGKILL frees all of it | `terminate()`. Freeing depends on the GC. |
| A heap limit built into the runtime | None in Bun | Node's `resourceLimits`. **Bun ignores it.** On Bun 1.4.4 and 1.4.5, a worker given `maxOldGenerationSizeMb: 128` grew past 900 MB. |

Use `RssAnon`, not RSS. RSS counts the binary's shared pages again in every worker, about 20 MB each.

Don't cap a worker with `ulimit -v`. JS engines reserve gigabytes of address space they never use, so the limit breaks them long before they use that much memory. Bun has no documented heap limit. `BUN_JSC_forceRAMSize` exists, but isn't documented.

### Two layers of caps, and how others do it

Practice outside anfra-node has two layers:

- **A cap per worker.** Celery restarts a worker after it exceeds `worker_max_memory_per_child`. Gunicorn restarts workers after `max_requests`, with jitter so they don't all restart at once. jest-worker restarts a worker whose memory is over `idleMemoryLimit` after a task. tinypool restarts one over `maxMemoryLimitBeforeRecycle`. All of these act between tasks, so none stops a task that keeps growing.
- **A cap on the whole.** The container's limit, where the kernel kills a process when it's reached.

The kernel's choice depends on the platform:

- **Kubernetes on cgroup v2** sets `memory.oom.group`, so an out-of-memory kill takes every process in the container, not just the largest. The kubelet's `singleProcessOOMKill` setting turns that off.
- **`oom_score_adj`** can be raised by any process for itself and its children, without privilege. A worker that raises its own score is killed before the parent when the kernel has to choose.

So the design enforces both layers in the pool, below the kernel's limit, where it can pick which worker dies and fail only its request.

### Sharing memory between workers

With `ANFRA_PROGRAM_MEMORY_SIZE` set, each worker keeps programs in its own heap, so a repo compiled by two workers is kept twice. These tests checked whether workers could share one copy instead. They ran on x40, on Bun 1.4.5.

| What | Result |
|---|---|
| Send a kept program to a thread (`postMessage`, `structuredClone`) | `DataCloneError`. A program is a graph of objects with classes and functions, which no JS runtime passes between threads or processes. |
| Serialize it (`serializeCache`, then `JSON.stringify`) | 0.8 s, 9.5 MB |
| Move the bytes to a thread in a `SharedArrayBuffer`, then decode and parse them there | 60 ms |
| Move them to a thread as a string, by `postMessage` | 45 ms |
| Move them to a process by IPC | 0.33 s, 14 ms of it parsing |
| Compile again from them | The same as loading from the disk cache: 3.7–4.5 s, against 0.55 s for a kept program |

- **Threads share an address space, not JS objects.** Each Bun worker has its own heap. A `SharedArrayBuffer` shares raw bytes only. Processes can share raw bytes too, through a file in the OS page cache.
- **The bytes are cheap to move. Compiling from them is not.** The disk cache already holds them for every worker.
- **So sharing doesn't favour threads.** Nothing keeps a repo's program in one worker: any worker that serves the repo may keep it ([Choosing a worker](../anfra-node-workers.md#choosing-a-worker)). At worst, memory for kept programs is workers × `ANFRA_PROGRAM_MEMORY_SIZE` × a program's size.
- **One shared copy would need a compiler that keeps its state in shared bytes**, or threads sharing one native heap. tsgo and rust-analyzer work this way, in Go and Rust ([industry.md](industry.md)). `@holistics/aml` keeps its state as JS objects.

An idle worker, with anfra-node's compile code loaded, average of 4:

| | Thread | Process |
|---|---|---|
| `RssAnon` | 31 MB | 36 MB |
| PSS | 34 MB | 39 MB |

A thread saves about 5 MB per worker. A kept program costs the same either way, because each thread has its own heap.

### Forking with copy-on-write

Postgres, Unicorn and Gunicorn (`--preload`) start a worker with `fork()` and no `exec`. The worker starts as a copy of the parent, and the two share their memory pages until one of them writes to a page. anfra-node can't start workers this way:

- **Neither runtime offers it.** Node's `child_process.fork()` "does not clone the current process", in Node's own words: it starts a new process and opens an IPC channel to it. Bun's `spawn` does the same.
- **Calling `fork()` through a native add-on isn't safe.** The child gets only the thread that called `fork()`. JavaScriptCore and V8 run their GC and JIT on other threads, so the child would start without them, and with locks that threads which no longer exist still hold.

And it would share little:

- **A garbage collector writes to the pages it scans.** Marking and moving objects copies each page they touch, so sharing fades after the first collections. Ruby compacts its heap before forking (`Process.warmup`), and Python has `gc.freeze()`, to keep more of it.
- **What a fork could share is the idle worker's 36 MB** (table above). Kept programs are compiled after the worker starts, so they are never shared.

## Stopping a compile

### How `terminate()` works

JS engines don't stop a thread from outside, because killing a thread in the middle of an allocation or while it holds a lock would corrupt memory the other threads use. Instead the parent sets a flag, and the worker's JS code checks it at safepoints, such as loop back-edges and function entries. At the next safepoint, the engine throws an exception that can't be caught, and tears the VM down.

Native code has no safepoints. Bun's source (`src/jsc/web_worker.rs`) says so: "Termination interrupts script, not a native call the worker is blocked in." V8's `TerminateExecution`, which Node uses, has the same rule.

### Tests

| Case | Bun 1.4.5 | Node 24.11 |
|---|---|---|
| `terminate()` during a JS compile (x40), or a JS loop in Node | Stops in 166–228 ms. Memory falls from ~470 MB to 16 MB, with no growth over three rounds. | Stops in ~2 ms |
| `terminate()` during a CPU-bound native call (a C loop in Bun, `crypto.pbkdf2Sync` in Node) | Runs to the end, with one core busy. The `close` event fires only then. | Runs to the end. The `exit` event and the `terminate()` promise resolve only then. |
| `terminate()` during a blocking native call (`usleep`) | Stops at once: the sleep is cut short | — |
| `process.exit()` during a CPU-bound native call | Exits at once | Waits until the call returns |
| SIGKILL of a process worker | Exits in 2–8 ms, in any code | Not tested. The kernel does the same for any process. |

On Bun 1.2.10, `terminate()` didn't stop a busy worker at all.

### What this means for the Rust compiler

aml-server's Rust compiler runs through NAPI as one synchronous call (`interpretStructuredMany`). With threads, a timed-out compile keeps its core and its memory until it returns, and the pool has one worker fewer meanwhile. aml-server has the same problem: its 30 s abort fires an `AbortController`, which a synchronous native call never sees.

There are two ways to stop a native compile:

- **SIGKILL a process worker.** It works in any code, and needs nothing from the compiler.
- **Cancel cooperatively.** The compiler checks a cancel flag or a deadline in its main loops. That needs a change to the Rust compiler, and stops a compile only as often as it checks.

## Stability

Bun's docs for v1.4.4 say "the `Worker` API is still experimental (particularly for terminating workers)". The Node compatibility page says `Worker` ignores `resourceLimits`. Neither marks `Bun.spawn` or its IPC as experimental.

Bun's issue tracker, on 2026-12-02:

| Label | Open | Closed |
|---|---|---|
| `Worker` | 21 | 106 |
| `bun:spawn` | 6 | 24 |
| `node:child_process` | 13 | 38 |

The open worker issues that matter to a compile pool:

- oven-sh/bun#44186: workers that allocate block on each other's GC marking.
- oven-sh/bun#49314: concurrent GC stalls with several threads.
- oven-sh/bun#49741: two busy workers each cost up to twice the CPU per call.
- oven-sh/bun#44216: `terminate()` lets a busy worker run for tens to hundreds of ms.
- oven-sh/bun#44886 and #46669: `terminate()` doesn't stop WebAssembly, and can leave a thread spinning.
- oven-sh/bun#43459: a parent's `postMessage` sometimes never reaches the worker.
- oven-sh/bun#22098 and #19725: workers in a compiled binary look for files on disk.

The open process issues are narrower. oven-sh/bun#46050 (a child waiting on an unref'd IPC channel spins a full core) is avoided by keeping the channel ref'd. oven-sh/bun#45527 (zombies on macOS) affects nested `bun:test` runs only.

Bun 1.2.10, which anfra-node pinned until November 2026, also had a MessagePort hang that stopped piscina's tasks, and no `createHistogram`. piscina runs on Bun 1.4.4, so the hang is fixed there.

## Pool libraries

The question was whether a library could replace our own pool. Each was tested with 2 workers and 4 tasks, run from source (`bun main.ts`) and in a compiled binary (`bun build --compile`, the way anfra-node ships) with the sources and `node_modules` hidden. Results on Bun 1.4.4 and 1.4.5 were the same.

| Pool | Kind | From source | Compiled |
|---|---|---|---|
| Our own (`Bun.spawn` and `--worker`) | process | Works | Works |
| Our own (`new Worker`) | thread | Works | Works |
| jest-worker 30.5.1 | process | Works | Fails: `Cannot find module './processChild'` |
| jest-worker 30.5.1 | thread | Works | Fails: `Cannot find module './threadChild'` |
| tinypool 2.2.0 | process | Works | The child re-runs the binary's `main` |
| tinypool 2.2.0 | thread | Works | Fails: `Cannot find module '/$bunfs/root/entry/worker.js'` |
| workerpool 10.0.3 | process | Hangs, and leaves its children running | The child re-runs the binary's `main` |
| workerpool 10.0.3 | thread | Hangs | Hangs |
| poolifier 6.1.1 | process (cluster) | Works | The child re-runs the binary's `main` |
| poolifier 6.1.1 | thread | Works | Works |
| piscina 5.3.2 | thread | Works | Fails: it looks for its worker at the build machine's path |

Why the compiled binary breaks them:

- **A library starts its worker from a file**, such as `node_modules/tinypool/dist/entry/process.js`. In a compiled binary, that file is inside the binary, not on disk, so a thread library can't find it.
- **A process library forks the binary** and passes it the file's path. A compiled binary always runs its own `main`, whatever path it's given. So each child starts the app again, which starts another pool, which forks again. Without a guard, the number of processes grows until the machine runs out. That happened during these tests, and took the test machine down.

### workerpool with `--worker`

workerpool can pass its child arguments of our choice (`forkArgs`). Given `--worker`, the binary's `main` runs the worker instead of the server, so the compiled binary works, and no child starts another pool. Bun also defines `self`, which makes workerpool take a child process for a thread; anfra-node works around it. The pool uses workerpool this way, and what it adds is in `holistics-core/apps/anfra-node/docs/designs/workers.md`.

The other libraries lack what the pool needs. jest-worker, for example, has no timeout per task, checks memory only between tasks, and always sends a key to the same worker, even when that worker is busy.

## aml-server

aml-server is the closest precedent. It runs on Node, behind HAProxy, with pm2 on dedicated hosts (the deploy repo's `templates/git_aml/aml_compiler/pm2-jsonrpc.config.js`).

| Layer | What it does |
|---|---|
| Processes | pm2 runs one process per vCPU, for each of two ports (7005, 7006). A host runs 2 × vCPUs processes. |
| Threads | Each process has two piscina pools (`AML` and `FAST_LANE`), each of 1 thread by default (`WORKER_THREAD_MAX_THREAD`). |
| Memory | `--max-old-space-size=16384` and pm2's `max_memory_restart: "16G"` per process. Nothing caps a whole host. |
| CPU | No cap. A host runs twice as many processes as cores. |
| Time | A 30 s abort per request, which can't interrupt a native compile |
| Routing | HAProxy round-robin, and a separate set of hosts for tenants with `aml_server:high_cpu_routing` on |

So aml-server isolates with processes, run by pm2, and keeps threads as a detail inside each one. A process holds about one compile, so one that runs out of memory loses one or two requests. One anfra-node with thread workers would hold a compile per worker from different orgs, and lose all of them at once.

## Real repos and steady load

The synthetic repos repeat one small project, so these tests used real ones, Holistics' own staging AML projects, kept as fixtures in the aml repo (`packages/aml/bench/aml-staging`, `packages/aml/tests/snapshots_2.0/holistics-staging/1`).

They ran against the released anfra-node 0.15.0 binary as a server, with one program kept. Running anfra-node from source can't test `aql.compile_to_sql`, which fails with "Not a Relationship object" even on the demo repo. Memory is the server's `RssAnon`, read from outside every 20 ms. Each repo got 12 requests: `aml.validate`, `aql.compile_to_sql`, `catalog.ingest` and `catalog.search`, three times over. An idle server holds 60 MB.

| Repo | Files | AML | First compile | Peak | Memory after it | Memory after 12 requests |
|---|---|---|---|---|---|---|
| prod-replica | 164 | 0.3 MB | 1.0 s | 264 MB | 241 MB | 252 MB |
| bigquerydw | 325 | 0.8 MB | 2.8 s | 774 MB | 547 MB | 622 MB |
| staging-all (four projects) | 702 | 1.5 MB | 4.0 s | 1,144 MB | 855 MB | 914 MB |
| x40, synthetic | 1,400 | 2.9 MB | 13.6 s | 2,034 MB | 1,372 MB | 1,549 MB |

- **Shape matters as much as size.** bigquerydw keeps 547 MB for 0.8 MB of AML, and staging-all 855 MB for 1.5 MB. The rule of thumb in [Compile cost](#compile-cost-and-memory-by-repo-size), which comes from the current source, is low for the released binary.
- **The version matters.** The 0.15.0 binary compiles x40 in 13.6 s, and the current source in 4.7–6.4 s. That explains the 13–14 s of earlier runs.
- **`catalog.ingest` has the highest peak of any method,** 80–500 MB above the kept program, and the catalog stays afterwards.
- **A second `aml.validate` peaks higher than the first**, because the kept program and the new compile's work overlap.
- **Memory creeps up**, by 60–180 MB over 12 requests.

### Many repos in one process

One server got 140 requests: 7 repos in turn (the 5 real ones, x10 and x20), each with a different method. With 300 ms between requests, it held 1.8–2.6 GB with `ANFRA_PROGRAM_MEMORY_SIZE=1`, and peaked at 2.95 GB. With `=3` it was much the same, peaking at 3.65 GB. Without the catalog methods it was still 2–2.6 GB, peaking at 4.2 GB.

With 1.5 s between requests and no catalogs, the same server held 300 MB.

The cause is `keepProgram` in `program-cache.ts`. A program is written to the disk cache 1 s after its last use, and every request restarts that timer. While requests keep arriving less than 1 s apart, nothing is written, and `unpersisted` holds every repo's program used since the last write, whatever `ANFRA_PROGRAM_MEMORY_SIZE` says. A busy server keeps every repo it serves. The pool needs this bounded, for example by writing a program out when it's dropped from the kept set, or after a fixed time rather than a quiet one.

## Bench: anfra-demo-data

A pool of 4 workers, as threads and as processes, with the JS and the Rust engine (holistics-core's `feat/anfra-rust-engine`, from source, Bun 1.4.5). The repos come from [anfra-demo-data](https://github.com/holistics/anfra-demo-data) at `b6d12ef`, AML files only.

**Workers.** Every run has 4.
- Threads are Bun `Worker`s. Processes are `bun` children with an IPC channel. Both run the same worker code.
- The parent starts the workers one at a time and waits until each has loaded anfra-node's compile code. Then it runs a full GC and records the idle memory. Timing starts after that.
- `ANFRA_AML_ENGINE` sets the engine for the whole pool.

**Requests.** 7 per worker, so 28 per run and 1,008 over all 36 runs. All 4 workers get their job at the same moment. Inside a worker, its requests run one after another with no pause:

| # | Request | What it does |
|---|---|---|
| 1 | `aml.validate` | A cold compile of the whole repo, and the validators |
| 2–6 | `aql.compile_to_sql`, 5 times | AQL to SQL on the kept program, over up to 3 of the repo's datasets in turn |
| 7 | `aml.validate` | Again, on the kept program |

- The query is `<model> | select(<model>.<dimension>, count(<model>.<dimension>))`, with a model of the dataset and two of its dimensions.
- Data sources are `{ dbtype: 'postgresql' }`, which only sets the SQL dialect. No database is reached, and no query runs.
- `ANFRA_PROGRAM_MEMORY_SIZE=1`, so each worker keeps its repo's program. Every run starts with an empty disk cache.

**Repos.**

| Set | Worker 1 | Worker 2 | Worker 3 | Worker 4 |
|---|---|---|---|---|
| Smallest | `demo` (37 files, 75 KB) | `finance` (15 files, 37 KB) | `grab_sg` (13 files, 30 KB) | `opencode` (14 files, 15 KB) |
| 758 KB | `demo` scaled 10 times (370 files) | The same | The same | The same |
| 3.0 MB | `demo` scaled 40 times (1,480 files) | The same | The same | The same |

In the larger sets, each worker compiles the same files under a repo id of its own. So each builds and keeps its own program, as four orgs' repos would.

**Runs.** 12 cases: 3 repo sets, 2 engines, 2 kinds of pool. Each ran 3 times, in interleaved order (round, then repo set, then engine, then pool), so slow spells on the laptop spread across cases. One run at a time, each in its own systemd scope, capped at 8 cores (`CPUQuota=800%`), 10 GB and 256 tasks, at `nice` priority, on a 24-core laptop.

**Measurement.**
- Memory is sampled by the parent every 25 ms: PSS summed over the parent and its workers, and `RssAnon` for each worker. Idle is before the jobs, peak during them, and after is 1.5 s after the last worker finishes.
- CPU time is the parent's and the workers', from `/proc/<pid>/stat`. Cores used is CPU time divided by wall time.
- Each worker reports each request's time and any error. No run had an error.

The table gives medians of the 3 runs, with the range of the peak.

**What it leaves out.**
- **The server.** Workers call anfra-node's functions (`validateAml`, `compileAqlToSql`) directly. There's no HTTP, JSON-RPC or queue, and results don't pass back through the parent. [Real repos and steady load](#real-repos-and-steady-load) tests those parts, in one process.
- **Catalog methods.** `catalog.ingest` has the highest peak of any method.
- **Sustained load, and a worker serving several repos.** Each worker serves one repo, once.
- **Spread-out traffic.** All 4 workers start at the same moment, the worst case for the peak.
- **The released binary.** The 0.15.0 binary compiles more slowly than this source, and holds a little more memory.

The next measure is the pool itself, as a server, taking a queue of mixed requests, catalog methods among them. It's on the [implementation plan](../anfra-node-workers.md#implementation-plan).

| Each worker's repo | Engine | Pool | Wall time | Cores used | Idle | Peak | After | Each worker after |
|---|---|---|---|---|---|---|---|---|
| 13–37 files, 15–75 KB | JS | process | 2.3 s | 6.0 | 182 MB | 669 MB (668–696) | 630 MB | 118–187 MB |
| 13–37 files, 15–75 KB | JS | thread | 2.2 s | 5.0 | 162 MB | 640 MB (640–681) | 617 MB | — |
| 13–37 files, 15–75 KB | Rust | process | 1.1 s | 3.9 | 182 MB | 356 MB (348–361) | 332 MB | 58–94 MB |
| 13–37 files, 15–75 KB | Rust | thread | 1.5 s | 3.7 | 157 MB | 339 MB (336–354) | 318 MB | — |
| 370 files, 758 KB | JS | process | 12.8 s | 6.7 | 182 MB | 2.22 GB (2.21–2.24) | 2.05 GB | 436–531 MB |
| 370 files, 758 KB | JS | thread | 11.9 s | 6.4 | 160 MB | 2.21 GB (2.17–2.35) | 2.08 GB | — |
| 370 files, 758 KB | Rust | process | 8.6 s | 5.7 | 181 MB | 752 MB (748–761) | 639 MB | 129–157 MB |
| 370 files, 758 KB | Rust | thread | 8.8 s | 5.3 | 160 MB | 710 MB (706–719) | 598 MB | — |
| 1,480 files, 3.0 MB | JS | process | 40.6 s | 6.0 | 183 MB | 6.45 GB (6.25–6.51) | 5.57 GB | 1.18–1.61 GB |
| 1,480 files, 3.0 MB | JS | thread | 38.5 s | 5.8 | 161 MB | 6.44 GB (6.23–6.65) | 5.94 GB | — |
| 1,480 files, 3.0 MB | Rust | process | 31.1 s | 5.5 | 182 MB | 1.40 GB (1.39–1.43) | 1.17 GB | 268–288 MB |
| 1,480 files, 3.0 MB | Rust | thread | 31.8 s | 5.1 | 160 MB | 1.37 GB (1.37–1.41) | 1.07 GB | — |

- **Threads and processes cost the same.** Peaks differ by 0–6%, in either direction, within the spread between runs. Wall times match. Threads start about 22 MB lower, the idle difference of 4 workers.
- **The engine is what matters.** Rust peaks 1.9 times lower on the smallest repos, 3 times on 758 KB and 4.6 times on 3 MB, and finishes 20–50% sooner.
- **Memory grows with the number of workers.** Each worker holds its compile's memory afterwards: 1.2–1.6 GB per 3 MB repo with JS, about 280 MB with Rust. N workers that have compiled large repos hold about N times that.
- **The validators take most of the time on large repos.** With 4 workers at once on 3 MB repos, a cold `aml.validate` takes 23–25 s with JS and 16–17 s with Rust. The second, on the kept program, takes about 14.5 s with either engine. `aql.compile_to_sql` on a kept program takes 15–70 ms.
- **Some runs were 2–3 times slower,** all in the third round, with the same memory. Other load on the laptop is the likely cause. The medians leave them out.

### The parent stays responsive

The bench's sampler first reported the parent stalling for up to 239 ms. These runs, of the largest case (JS, process workers), time the stall on a separate 5 ms timer:

| Memory sampling | CPU cap on the group | Parent's longest stall | Time per sample |
|---|---|---|---|
| `smaps_rollup` (PSS) | 8 cores | 113 ms | 65 ms on average, up to 118 ms |
| None | 8 cores | 61 ms | — |
| None | 16 cores | 3 ms | — |
| `/proc/<pid>/status` (`RssAnon`) | 8 cores | 55 ms | 0.1 ms |
| `/proc/<pid>/status` (`RssAnon`) | 16 cores | 2 ms | 0.1 ms |

- **Reading `smaps_rollup` blocks the reader.** It walks the whole of a process's memory, which takes tens of milliseconds once a worker holds gigabytes. `/proc/<pid>/status` takes 0.1 ms.
- **A CPU cap pauses the parent with its workers.** The workers average under 8 cores, but the engine's GC and JIT threads come in bursts. When a burst uses up the group's quota early in a 100 ms period, the kernel pauses every process in the group, the parent too, until the next period. Lowering the workers' priority doesn't help, because a paused group runs nothing.

Without either, the parent's longest stall is 2–3 ms while 4 workers compile.

## How compilers and language servers do it

Details and sources are in [industry.md](industry.md).

- **Tools for one user use threads in one process.** tsgo, rust-analyzer, clangd, gopls, Sorbet and Turbopack share a read-only view of the project across threads, and an edit cancels the requests it made stale. Their compilers check for cancellation as they work, so they never need to kill anything. When one crashes, the editor restarts the whole server.
- **Code that can crash, hang, or belongs to another tenant goes in a separate process, or something stronger.** Examples: rust-analyzer's proc-macro processes ("bad proc macros may panic or segfault"), Bazel's persistent workers, Gradle's `processIsolation`, Jest, Roslyn's ServiceHub, Compiler Explorer (nsjail per compile), and Vercel and Sourcegraph (a microVM per job).
- **The closest peer, Malloy Publisher, built the same pool for the same reason.** Its compiles moved to worker threads because one on the event loop failed the Kubernetes liveness probe. It runs one compile per worker, queues the rest, and replaces a worker past twice its 120 s timeout. It can use threads because its compiler is pure JS, which `terminate()` can stop.
- **The exception is Cloudflare Workers.** It runs many tenants' V8 isolates in one process. That works because tenant code is pure JS or Wasm, and Cloudflare still moves a suspicious Worker into a process of its own.
- **Large compiled state is shared on disk, or by routing.** gopls, clangd and Turbopack share it through files. Bazel routes work to a worker kept warm for its kind of action, and Cube Cloud pins each tenant to its own API nodes.
- **A memory limit is usually soft, or checked between jobs.** Jest restarts a worker between test files, Pyright empties its caches, and gopls sets a soft Go limit. Bazel can kill a busy worker over its limit, but that is experimental, off by default, and warned to "crash your build".
- **Stopping is cooperative first, then a kill.** Gradle interrupts a task, and shuts down its daemon if the task ignores that for 10 s. Compiler Explorer stops a compile after 20 s, and drops a queued job that waited too long. Roslyn's compiler server cancels a compile when its client disconnects. Looker's validators have no timeout, and a 2021 community post says only restarting the instance stops them.

## Rust and NAPI

anfra-node can use aml's Rust compiler instead of its JS one, which ships as a NAPI addon (`aml_napi.node`, `CompilerNapi`).

- **A NAPI call is synchronous** unless the addon uses NAPI's async work. `interpretStructuredMany` is synchronous, so it blocks its thread for the whole compile. A pool is still needed.
- **Its memory is native.** It isn't counted in a JS heap limit, but it is counted in a process's `RssAnon`.
- **It can't be interrupted** from JavaScript ([Stopping a compile](#stopping-a-compile)).

Each of these favours processes. The process pool works the same with either compiler, because a worker only calls the compiler.

### The Rust engine, tried

holistics-core's branch `feat/anfra-rust-engine` (`2b3695212`, aml 9.10.0) adds `ANFRA_AML_ENGINE=rust`. These tests ran it as a server, from source on Bun 1.4.5, with the requests and measurements of [Real repos and steady load](#real-repos-and-steady-load). `ts` is the same branch with the JS compiler.

| Repo | Files | AML | Engine | First `aml.validate` | Memory after it | Peak over 12 requests | Memory after 12 requests | `aql.compile_to_sql`, kept program |
|---|---|---|---|---|---|---|---|---|
| bigquerydw | 325 | 0.8 MB | ts | 2.8 s | 561 MB | 783 MB | 632 MB | 52–59 ms |
| bigquerydw | 325 | 0.8 MB | rust | 1.2 s | 141 MB | 257 MB | 230 MB | 15–17 ms |
| staging-all | 702 | 1.5 MB | ts | 3.8 s | 855 MB | 1,126 MB | 896 MB | 83 ms |
| staging-all | 702 | 1.5 MB | rust | 0.9 s | 184 MB | 345 MB | 261 MB | 66 ms |
| x40 (synthetic) | 1,400 | 2.9 MB | ts | 14.3 s | 1,433 MB | 2,164 MB | 1,690 MB | 406 ms |
| x40 (synthetic) | 1,400 | 2.9 MB | rust | 10.5 s | 295 MB | 556 MB | 383 MB | 76 ms |

Under steady load, 140 requests across 7 repos with 300 ms between them, the Rust engine held 350–450 MB and peaked at 562 MB. The TS engine held 0.8–2.5 GB and peaked at 3.3 GB.

- **Memory is 4–5 times lower.** The Rust engine frees a program it doesn't keep at once (`free()`), so it doesn't have the TS engine's growth under load.
- **A compile is faster, but `aml.validate` on x40 isn't.** It still takes 9.5–10.5 s, the same as the TS engine's kept program. That time goes to the validators, not the compiler.
- **The built binary loads the addon.** `bun build --compile` (Bun 1.4.4, the build script unchanged) embeds `aml_napi.node`. At run time Bun writes it to `/tmp/.bun-<uid>-<hash>.node` and loads that file, so the binary needs a writable `/tmp`. Run from outside the source tree, the binary compiled staging-all with the Rust engine's memory: 179 MB after the first compile.

With the Rust engine, a worker's memory is mostly native. A JS heap limit wouldn't see it, but `RssAnon` does, so the design's per-worker limit still works.

## Not measured

- The cost of a large result, such as a whole catalog, over IPC.
- Process workers on macOS.
- Whether one worker pinned to two cores keeps a small compile fast next to a large one.
