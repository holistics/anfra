# Implementation: anfra on Windows

anfra runs natively on Windows 10 22H2 and Windows 11, x64, in PowerShell or cmd, with every feature it has on macOS and Linux: the commands, `anfra serve`, the console, publish and pull, update, and the skills. A Windows user installs it with one line, `irm https://anfra.ai/install.ps1 | iex`.

The change spans three repos, because anfra embeds two sidecars built elsewhere: anfra-canal (canal) and anfra-node (holistics-core). This doc says how anfra works on Windows, what was decided and why, where each piece stands, and the order it ships in.

## Why native, and not WSL or Docker

> **A Windows user should run one PowerShell line, and then every feature works as it does on a Mac.**

- **WSL** works today, but it's a Linux machine inside Windows: the user installs it, works in its files, and their editor and agent have to reach into it. It stays a fallback for anyone who prefers it.
- **Docker** runs `anfra serve` for a team ([docker.md](../usage/docker.md)). It's not for a person's daily work: no console, and the login is lost when the container is removed.

## How it works

The design is the one anfra has on macOS and Linux ([sidecars](../designs/sidecars.md)). Only the mechanisms under it differ:

```text
install.ps1 ──► %USERPROFILE%\.anfra\bin\anfra.exe   (sidecars embedded inside)
                    │ unpacks each sidecar version once
                    ▼
%USERPROFILE%\.anfra\sidecars\anfra-canal-<hash>\anfra-canal.exe + duckdb.dll
%USERPROFILE%\.anfra\sidecars\anfra-node-<hash>\anfra-node.exe
                    │ puts them in a Job Object anfra creates,
                    │ in their own process group (a hidden console when anfra has none)
                    ▼
anfra ◄── Unix socket in %TEMP% ──► sidecar
                    │ stops them with Ctrl-Break; the Job Object ends them if anfra dies
```

- **Starting:** each sidecar is put in a Job Object that anfra creates. A Job Object is a Windows feature: a group of processes that Windows manages as one. anfra creates one job, on the first sidecar start, with the rule `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`: when the job is closed, Windows kills every process in it. Only anfra holds the job, and anfra never closes it itself. Windows closes it when anfra ends, however it ends, a crash or `taskkill /F` included, and so kills the sidecars with it. That's Windows' answer to Linux's Pdeathsig, which kills a child when its parent dies. Without it, a sidecar would keep running after anfra crashed, and keep DuckDB's file locked (`tieToHost` in `internal/sidecar/proc_windows.go`).
- **Talking:** over Unix sockets, as on the other platforms. Windows 10 1803 and later have them.
- **Stopping:** Windows has no SIGTERM, so anfra sends Ctrl-Break, which reaches only processes on the sender's console. When anfra has no console, as when an agent starts it, it attaches to the sidecar's hidden console to send it.
- **The rest:** the files a user's repo and anfra's home hold (line endings, private files, renames), the terminal, `anfra update`, and the install. [Keeping it working](#keeping-it-working) lists where each lives.

## Decisions

| Topic | Decision | Why |
|---|---|---|
| Sidecar transport | Unix sockets, as on the other platforms. No fallback | Windows 10 1803+ has AF_UNIX, and anfra, Bun and canal's gRPC all used it unchanged on Windows 11 ([details](#sidecar-transport-unix-sockets-on-windows)) |
| Stopping a sidecar | Ctrl-Break, to the sidecar's process group. A hidden console per sidecar when anfra has none | Windows has no SIGTERM. Ctrl-Break is the one signal a process can catch and shut down on, and it only reaches a console anfra is attached to ([details](#stopping-a-sidecar-with-ctrl-break)) |
| Ending a sidecar with anfra | A Windows Job Object that anfra creates, which Windows closes when anfra ends, killing the sidecars in it | Windows has no Pdeathsig. A sidecar left running after anfra crashes would hold DuckDB's lock ([how](#how-it-works)) |
| DuckDB on Windows | canal links DuckDB's own `duckdb.dll`, shipped beside `anfra-canal.exe` | MotherDuck's extension has no MinGW build, so a static MinGW canal can't load it ([details](#motherduck-and-the-dll-build)) |
| Unpacking sidecars | A folder per version: `%USERPROFILE%\.anfra\sidecars\<name>-<hash>\<name>.exe`, with `duckdb.dll` beside `anfra-canal.exe`. Unused versions are removed when the next one unpacks | Windows can't replace a running `.exe`, and canal finds `duckdb.dll` only by that name, in its own folder ([details](#a-folder-per-sidecar-version)) |
| License notice | None yet for `duckdb.dll`, as Linux and macOS have none for the DuckDB inside canal; every platform gets its notices together, in a follow-up | DuckDB's license asks that its notice go with every copy, and the DLL is one; so does every other library inside anfra, on every platform, so one change covers them all ([details](#licenses)) |
| Download | `anfra-windows-x64.zip`, with `anfra.exe` at its top | Windows opens a `.zip` with a double-click. Linux and macOS keep their `.gz` |
| Checksums | None: downloads are trusted over HTTPS from GitHub, as on Linux and macOS | A checksum published in the same release proves nothing about where a file came from. HTTPS stops changes on the way, and a cut-short `.zip` or `.gz` fails to unpack. Signing is the real check ([signing, later](#code-signing-later)) |
| Signing | Unsigned at first | `install.ps1` and `anfra update` download without the browser's "from the internet" mark, so SmartScreen doesn't block them. A browser download warns once ([signing, later](#code-signing-later)) |
| Install | `install.ps1` only, run as `irm … \| iex` | PowerShell's default execution policy refuses a downloaded `.ps1` file, but not a script piped to `iex` |
| Supported Windows | Windows 10 22H2 and Windows 11, x64 | anfra needs Windows 10 1803 or later, but a narrower promise keeps old Windows bugs from becoming upkeep |
| CPU | x64 only. On ARM, `install.ps1` installs x64, which Windows runs emulated | A native arm64 canal needs DuckDB 2.0 first ([details](#why-no-arm64-build)) |
| Builds | Each repo builds Windows natively, on its own runner, like its other platforms. canal builds only `anfra-canal` for Windows | Each sidecar's release then tests its Windows binary where it runs. canal-query and canal-lake run on Linux servers, so a Windows failure mustn't block their releases |
| Tests | `GOOS=windows go vet ./...` on every pull request, and `go test` on a Windows runner for the packages whose code differs there | Nobody develops anfra on Windows, so a Windows break must show in the pull request that causes it |
| Line endings | On Windows, publish and pull read text files as LF (`workdir.ReadsCRLFAsLF`). A file the org itself stores with CRLF counts as unchanged when its text is the same. Linux and macOS use files' bytes as they are, as before. How git stores line endings is left to the team | A file saved with CRLF on Windows publishes only when it really changed, and merges cleanly. anfra reads git but never changes how it stores files; a mixed-OS team that wants LF in git sets `core.autocrlf` or its own `.gitattributes` |

## Status

| Piece | Where | State |
|---|---|---|
| anfra runs its sidecars on Windows: stops them with Ctrl-Break, ends them with anfra (a Job Object anfra creates), unpacks a folder per version with `duckdb.dll` | anfra, `internal/sidecar` | Done |
| Logins, exports, Data Apps' files and pull on Windows' file system | anfra, `internal/cliauth`, `internal/exports`, `internal/appserve`, `internal/publish` | Done |
| Line endings in publish and pull | anfra, `internal/publish/workdir`, `cmd/anfra` | Done |
| The terminal: colours, Unicode, the console, typed answers | anfra, `cmd/anfra` | Done |
| `anfra update`: the `.zip`, the running file moved aside | anfra, `internal/update` | Done |
| The release builds `anfra-windows-x64.zip`, and `install.ps1` installs it | anfra, `build_release.yml`, `install.ps1` | Done, not yet run on GitHub |
| The Windows checks on pull requests | anfra, `continuous_integration.yml` | Done, running on holistics/anfra#172 |
| anfra-canal's Windows build, against `duckdb.dll` | canal, `build_and_release_binaries.yml` | Released in anfra-canal 1.3.0 (holistics/canal#138), pinned in `manifest.yml` |
| anfra-node's Windows build, and its shutdown on Ctrl-Break | holistics-core, `anfra_node_build_release.yml`, `apps/anfra-node` | Released in anfra-node 0.22.0 (holistics/holistics-core#3379), pinned in `manifest.yml` |
| The skills on Windows: their hooks, and PowerShell lines to install, query and hash | anfra, `skills/` | Done |
| The install docs: anfra.ai's Installation page and its other install lines, the landing page, anfra's README | holistics/anfra-docs; holistics/anfra-landing; anfra | Written, waiting for the release: the two sites in draft PRs, holistics/anfra-docs#64 and holistics/anfra-landing#69; the README's line in its own pull request ([Order of release](#order-of-release)) |

Checked by hand on Windows 11 for each piece, with the workflows' own steps where there's a workflow. The `windows` job runs on GitHub on every pull request that changes Go code. The releases, which only GitHub can run, haven't run with Windows yet.

## Keeping it working

Nobody develops anfra on Windows, so Windows breaks quietly unless the code and the checks keep it in view. Code that differs on Windows lives in files named `*_windows.go` and `*_unix.go`, side by side, so a change to one is seen next to the other.

### Where Windows differs, and the rule for new code there

| Area | Code | When you add or change code here |
|---|---|---|
| Starting a sidecar | `internal/sidecar/process.go` (`configureProc` in `proc_windows.go`) | Start every long-lived child through it. On Windows it puts the child in its own process group, with no console window, and in the Job Object anfra creates (`tieToHost`), so the child dies with anfra. A process started elsewhere outlives anfra, holding DuckDB's lock. |
| Stopping a sidecar | `internal/sidecar/process.go` (`stop`), `stop_windows.go` (`interrupt`, `kill`) | Windows has no SIGTERM: anfra sends Ctrl-Break, and a sidecar must shut down on it (`SIGBREAK` in anfra-node, `os.Interrupt` in canal). A new sidecar needs the same. |
| A sidecar's files | `internal/sidecar/unpack_windows.go`, `anfracanal/embed_release_windows.go` | A running `.exe` or `.dll` can't be replaced, so each version unpacks to a folder of its own. `duckdb.dll` sits beside `anfra-canal.exe`. |
| Sockets | `internal/sidecar/socket_windows.go` | Unix sockets work on Windows, but their path must stay short, under `%TEMP%`. |
| Replacing a file | `internal/robustio` (`Rename`) | Windows refuses a rename while another program has the file open, briefly, such as antivirus. Save files through `robustio.Rename`, not `os.Rename`. |
| Private files | `internal/fileperm` (`OwnerOnly`, `IsOwnerOnly`) | Windows ignores `chmod`. A login or token file is made private with `fileperm.OwnerOnly`, which sets an owner-only access list. |
| Publish and pull | `internal/publish/workdir` (`AsPublished`, `nameProblem` in `names.go`) | Read a repo's text files through `workdir.ReadFile`, which on Windows turns CRLF into LF, before hashing or comparing. A name Windows can't hold (`CON`, a trailing dot) is refused on pull. |
| A setting for the whole machine | `internal/usagestats/machinefile_windows.go` | `/etc` is `%ProgramData%` on Windows. Ask Windows for the folder (`windows.KnownFolderPath`) and don't read the variable, which a user can change. |
| The terminal | `internal/cliui/escapes_windows.go`, `internal/pretty` (`utf8Terminal`), `internal/cancelreader` | Write output through `internal/cliui`. Read typed answers through `internal/cancelreader`, not `muesli/cancelreader` directly: reading a typed answer must give the console its mode back afterwards, or the next prompt can't be typed into. |
| Processes anfra starts or replaces | `internal/proc` (`Detach`, `NewGroup`, `Interrupt`, `Exec`) | Start, stop and replace anfra's own processes through it. Windows has no `exec`: `proc.Exec` runs the new anfra as a child, waits, and exits with its code. |
| Update | `internal/update` (`unpack.go`, `oldbinary_windows.go`) | Windows lets a running `.exe` be renamed but not overwritten, so update moves it aside to `.anfra.exe.old` and cleans it up the next time. |

### Pitfalls we hit

- **Go's `os.SameFile` on Windows reads a file's ID by its path, the first time it's asked.** Take the `os.Stat` of a file you'll compare later, and compare it at once, or after a rename you're comparing the new file with itself (`cmd/anfra/console.go`, `anfraFileAt`).
- **A test that runs anfra's commands can start the test program again,** through the background update check: each copy runs every test, and Windows ran out of memory. `cmd/anfra`'s `TestMain` sets `ANFRA_NO_UPDATE_NOTIFIER`. Keep it.
- **Windows PowerShell 5.1 drops the `"` inside an argument** it passes to a program, so `anfra query '... == "x"'` arrives without them. And it pipes text that isn't ASCII as `?`, unless `[Console]::OutputEncoding = $OutputEncoding = [Text.UTF8Encoding]::new($false)` is set first. Docs and skills for PowerShell pass a query through stdin.
- **PowerShell's default execution policy refuses a downloaded `.ps1` file** ([Decisions](#decisions), Install). Docs never give `.\install.ps1`, and a `.ps1` hook must be run with `-ExecutionPolicy Bypass`.
- **`install.ps1` runs in the user's own PowerShell window,** through `iex`: an `exit` would close it. Keep it ASCII, and say what failed with `return`, not `exit`.
- **Writing the user's PATH with `[Environment]::SetEnvironmentVariable` expands it,** turning `%USERPROFILE%\...` entries into fixed paths. `install.ps1` writes the registry value as stored, keeping its type.
- **Symlinks need administrator rights or developer mode on Windows.** Tests that need one skip there, saying why. On a CI runner that runs as administrator, as GitHub's do, they run.
- **Building on Windows in a CI runner:** git checks files out with CRLF, which breaks bash scripts. A `run:` step without `shell:` runs in PowerShell, where `${VAR}` isn't the environment's. And Git Bash gives paths as `/c/...`, which Node can't open.

### What will need work again

| What changes | What breaks on Windows | The guard today |
|---|---|---|
| canal's DuckDB version, or the Go bindings | `duckdb.dll` no longer matches: canal won't start (an older DLL), or runs the wrong DuckDB (a newer one) | canal's Windows build fails when `go.mod`'s bindings and the DLL's version differ, and its binary must answer `--version` beside the DLL |
| Holistics' `duckdb-go` fork (`holistics/duckdb-go`, a `replace` in canal's `go.mod`) | Today the fork changes Go code only, using DuckDB's official C API, so it works against the official `duckdb.dll`. A patch to DuckDB's C++ code, or a call to a C API function the official DuckDB doesn't have, would be missing from the DLL: canal would fail to start (a missing function) or behave differently on Windows | None: keep the fork Go-only, on the official C API. Otherwise DuckDB has to be built by Holistics, for every platform, and with Microsoft's compiler on Windows. Upgrading the fork moves three things together: its tag, the official `duckdb-go-bindings` version, and the DLL's version and sha256 in canal's Windows build |
| A new C library in canal | The MinGW build on Windows | canal's Windows build, on each anfra-canal release. Not on canal's pull requests, as macOS isn't: canal's pull requests build on Linux only |
| Bun, or a new npm package in anfra-node | anfra-node's Windows build, or its socket | anfra-node's Windows build answers `--version` on each release. Not yet on holistics-core's pull requests |
| A Windows runner's image, or MinGW | A build that worked stops working, or needs a newer Windows | anfra's `windows` job on Blacksmith's Windows Server 2025 (`blacksmith-4vcpu-windows-2025`, in public beta at Blacksmith), the sidecars' rows on Blacksmith's too (`blacksmith-2vcpu-windows-2025`); the MinGW download pinned by its sha256 |
| A file in holistics-core named with `>` or `:` (amql's test snapshots, sorbet's type files) | anfra-node's Windows checkout | Its Windows row turns off `core.protectNTFS` and leaves out `gems/` and `packages/amql/src/output/`. A bad name elsewhere fails the checkout, by name |
| A release asset's name | `anfra update` or `install.ps1` downloads nothing | None: the name is in three places (`build_release.yml`, `internal/update` `assetName`, `install.ps1`), kept in step by hand |
| The oldest Windows a build accepts | A user on an older Windows can't run a new release | None yet: a minimum-OS check is still to come, for every platform |
| A new skill, hook or doc page with shell commands | It works only in bash | None: review |
| Signing, once added | An expired certificate stops releases | Not signed yet |

Code that breaks the Windows build or the Windows tests of `internal/sidecar`, `internal/cliauth`, `cmd/anfra`, `internal/publish`, `internal/exports`, `internal/home`, `internal/update`, `internal/fileperm`, `internal/robustio`, `internal/appserve`, `internal/cliui`, `internal/pretty`, `internal/filelock` and `internal/usagestats` fails the pull request (`GOOS=windows go vet`, and the `windows` job). The job's list of packages is written by hand: a package that gets a `_windows.go` file goes on it, or its Windows tests never run.

## What's left

- **Codex's hooks on Windows** haven't been checked. Claude Code runs the skills' `sh` hooks there, through Git Bash (checked 2026-11-30: the AML check reported a broken file after an edit).
- **The install docs,** written and waiting for the release ([Order of release](#order-of-release), steps 5 and 6).
- **A clean-machine install,** with the first real release.
- **Code signing,** before a wide launch or selling to companies ([Code signing, later](#code-signing-later)).
- **Dropping `duckdb.dll`, if MotherDuck allows it.** Only MotherDuck can build its closed-source extension for `windows_amd64_mingw` ([why the DLL](#motherduck-and-the-dll-build)). If they publish one, canal's Windows row can go back to the static build, with one file and no DLL: drop the DLL download and the `duckdb_use_lib` tag in canal, and the DLL in anfra's release and `embed_release_windows.go`. Worth asking them.

## Code signing, later

The Windows binaries ship unsigned at first. A signature proves to Windows who published them.

### What unsigned costs

Installing with `irm … | iex`, `anfra update`, and running anfra day to day work without a warning: PowerShell downloads without the browser's "from the internet" mark, and anfra never asks for administrator rights. What goes wrong is at the edges, and it grows with more users and more company machines:

- **A browser download** of the `.zip`: running `anfra.exe` shows "Windows protected your PC", and the user must choose **More info**, then **Run anyway**.
- **Antivirus** treats unsigned programs with more suspicion, and anfra looks like what it dislikes: a large program that unpacks programs and runs them. A false alarm can quarantine `anfra.exe` or a sidecar, which breaks anfra with a confusing error. Company security tools are stricter than Defender.
- **Company-managed PCs** often run only signed programs, or approved publishers (AppLocker, WDAC). IT could allow anfra by file hash, but that changes every release. A signature lets IT approve the publisher once.
- **Smart App Control,** on Windows 11 PCs that have it on, can block unsigned programs Windows doesn't know yet.
- **A security review** by a customer may ask whether the binaries are signed.
- **Proof of origin:** without a signature, nothing beyond HTTPS from GitHub shows a download is the release's.

So sign before a wide launch or selling to companies, or as soon as someone reports a block or a false alarm. Start the identity check early: it takes days to weeks.

### The work

1. **Choose a provider.**
   - **Azure Trusted Signing**, about $10 a month, is the first choice: the keys stay in Azure, the certificates renew themselves, and GitHub Actions signs through OIDC, with no stored secret. The organization must pass Microsoft's identity check, which needs a business with a verifiable history.
   - **Otherwise, an OV certificate** from a certificate authority (DigiCert, Sectigo, SSL.com), about $220–440 a year. Its key must live on a hardware token or in a cloud signing service, which CI then also needs, and it expires every year.
   - An EV certificate no longer skips SmartScreen's reputation building, so it isn't worth its price.
2. **Verify the organization** with the provider. This is the wait.
3. **Sign:**
   - `anfra.exe`;
   - the sidecars, `anfra-canal.exe` and `anfra-node.exe`, which are unpacked and run from `%USERPROFILE%\.anfra\sidecars`. Sign them in anfra's release, after downloading them and before embedding them, so one signing setup covers all three. Or sign them in canal's and holistics-core's own releases.
   - Not `duckdb.dll`: DuckDB signs it already (v1.5.6: "Stichting DuckDB Foundation"). Check again when the DLL's version moves.
4. **Add the step to `build_release.yml`,** before the `.zip` is made, so it holds the signed files. The release builds on Linux, and Microsoft's `signtool` is Windows-only: sign with `jsign`, which runs on Linux and supports Azure Trusted Signing, or in a small Windows job. Timestamp every signature, so it stays valid after its certificate expires.
5. **Check it in CI:** `signtool verify /pa`, or `Get-AuthenticodeSignature`, so a release that failed to sign fails, rather than shipping unsigned.
6. **Test a signed `anfra-node.exe` first.** Bun keeps a compiled program's code at the end of its `.exe`, and a signature is written there too. Check the signed program still runs before signing the sidecars.
7. **Update the docs:** the Installation page's SmartScreen advice ("More info, then Run anyway"), `release.md`, and this doc.
8. **Keep it working:** an owner for the account and its cost, the provider's identity re-checks, and, for a bought certificate, a reminder before it expires: an expired certificate stops releases.

macOS's binaries are unsigned too: `install.sh` clears their quarantine flag instead. Signing and notarizing them is separate work, with an Apple Developer account.

## Order of release

1. holistics-core: holistics/holistics-core#3379, then an anfra-node release with its Windows files.
2. canal: holistics/canal#138, then an anfra-canal release with its Windows files.
3. anfra: holistics/anfra#172, `manifest.yml` pinned to those two releases, then a release, the first with `anfra-windows-x64.zip`. A pin to a release without a Windows file fails the release, by name. #172 also brings `install.ps1` to `main`, where users fetch it from; no one is sent to it until step 5.
4. anfra's README: its Windows install line, in its own pull request (branch `docs/readme-windows-install`), merged once the release is out. The skills' Windows lines reach users with the release.
5. The Cloudflare redirect, by whoever manages anfra.ai's Cloudflare, like `install.sh`'s: `https://anfra.ai/install.ps1` → 301 to `https://raw.githubusercontent.com/holistics/anfra/main/install.ps1`.
6. The sites, which deploy on merge: holistics/anfra-docs (the Installation page, the Quick start, the coding-agent pages) and holistics/anfra-landing (the home page's Windows tab, the install notes, `llms.txt`). Not before step 5, because they give `https://anfra.ai/install.ps1`.

How the release builds and publishes Windows is in [releases](../designs/release.md#the-first-release-with-windows).

## Why, in detail

The longer reasons behind the [decisions](#decisions). Most record checks run on a real Windows machine (Windows 11 25H2, x64) before the work started. Each check program ran on Linux first, so a failure on Windows was Windows'.

### Sidecar transport: Unix sockets on Windows

anfra talks to its sidecars over Unix sockets (AF_UNIX), a socket file in a private folder (`internal/sidecar/socket.go`): anfra → anfra-node (HTTP JSON-RPC, `node:http` in Bun), anfra → canal-query (HTTP), and canal-query → canal-lake (Arrow Flight over gRPC, address `unix:` + `CANAL_LAKE_SOCKET`). The question was whether they can keep doing so on Windows.

Bun's source says yes: on Windows, `listen(path)` makes a real AF_UNIX socket for a normal file path, and a named pipe only for a `\\.\pipe\` name (Bun's `src/bun.js/api/bun/socket.zig` and `packages/bun-usockets/src/bsd.c`). Go has supported AF_UNIX on Windows since Go 1.12. Named pipes are best avoided: Bun's named-pipe code has known crashes on Windows. Five checks confirmed it, with no code change in any repo:

| Check | Result |
|---|---|
| anfra → anfra-node: Bun's `node:http` on a socket at a `C:\` path, reached by anfra's Go dialer (`GET /health`, one JSON-RPC call) | Pass. A real AF_UNIX socket, which Go's `os.Lstat` reports as `ModeSocket` |
| canal-query → canal-lake: grpc-go with `unix:C:\Users\…\canal-lake.sock`, through canal's own `lakeclient` | Pass, with the address exactly as canal builds it |
| canal's `Listen` over a socket file left by a crash, and its refusal to delete a file that isn't a socket (canal's own tests) | Pass |
| Socket path length (AF_UNIX allows 108 bytes) | Pass for realistic profiles: the limit falls between 102 and 110 bytes, so a profile folder name of up to about 45 characters fits. Windows account names are at most 20; accented letters count two or three bytes each. Past the limit, the error is `bind: invalid argument` |
| anfra-node's stdin watchdog: the host closes stdin, exits without stopping it, or is killed with `taskkill /F` | Pass in all three: anfra-node exits. Bun sees Windows' anonymous pipe as a pipe, so it can't be orphaned while anfra starts it with stdin as a pipe. Its parent-PID check never fires on Windows, and never misfires |

Rechecked later with Bun 1.4.4, the release's: the socket, the watchdog and a stale socket file all pass again.

### Stopping a sidecar with Ctrl-Break

Windows has no SIGTERM, so anfra stops a sidecar with Ctrl-Break: Go delivers it to canal as `os.Interrupt`, and Bun to anfra-node as `SIGBREAK`. Ctrl-Break only reaches processes on the sender's console, so it depends on whether anfra has one:

| anfra | The sidecar starts with | Ctrl-Break sent | The sidecar |
|---|---|---|---|
| has a console | `CREATE_NEW_PROCESS_GROUP`, sharing anfra's console | directly | stops cleanly, at once |
| has a console | its own hidden console (`CREATE_NO_WINDOW`) | directly | not reached |
| has no console (started by an agent, detached) | `CREATE_NEW_PROCESS_GROUP` | directly | fails: "The handle is invalid" |
| has no console | its own hidden console | after anfra attaches to the sidecar's console (`AttachConsole`), then leaves it | stops cleanly, at once |

So `internal/sidecar` shares anfra's console when it has one, and otherwise gives each sidecar a hidden console that it attaches to, one stop at a time. Whether anfra has a console is read with `GetConsoleCP`: `GetConsoleWindow` said "none" from WSL, where Ctrl-Break still worked. Without a `SIGBREAK` handler, anfra-node ended at once with `0xC000013A` and skipped its shutdown: hence its handler (holistics/holistics-core#3379).

### canal on Windows

`anfra-canal` is Go with C code built through cgo: DuckDB (Holistics' `duckdb-go` fork over the official `duckdb-go-bindings`), Arrow's C interface, and the Oracle driver godror. It builds and works on Windows with **no change to canal's code**, given the right toolchain:

- **The toolchain must be the one DuckDB's Windows library was built with:** MinGW-Builds GCC 14.2.0, posix threads, SEH, **UCRT** (read from the library: `strings libduckdb_static.a | grep 'GCC: '`). Ubuntu's MinGW (GCC 13, MSVCRT) compiles everything, then fails to link on 5 symbols that only UCRT has (`__stdio_common_vswprintf`, `__imp___tzname`…), and its C++ library is a version behind. A DuckDB upgrade may move to a newer toolchain: read it again then.
- **It needs only Windows' own DLLs** (`KERNEL32`, `WS2_32`, `RstrtMgr` and UCRT's `api-ms-win-crt-`*). The Go bindings link MinGW's runtimes statically, so anfra embeds and unpacks canal as one file, with no Visual C++ Redistributable.
- **canal's own tests pass on Windows as on Linux:** its DuckDB tests, 12 of 12 (with canal-lake serving the cache, as canal's CI runs them; Arrow streaming included), and canal-lake's, 46 pass and 1 skip.
- **End to end,** started the way anfra starts it, on a Unix socket in `%TEMP%`: `/health`, a streamed DuckDB query in anfra's request format, and Ctrl-Break, after which canal shuts down and removes its socket.
- **Oracle** needs Oracle's Instant Client DLLs on Windows, as on other platforms.

### MotherDuck and the DLL build

The static MinGW build of canal can't use **MotherDuck**: DuckDB downloads extensions for its own platform, a MinGW-built DuckDB is `windows_amd64_mingw`, and MotherDuck publishes its extension only for `windows_amd64`, DuckDB built with Microsoft's compiler (MSVC). DuckDB's own `json` and `icu` exist for both.

| `extensions.duckdb.org/<version>/<platform>/motherduck.duckdb_extension.gz` | `windows_amd64_mingw` | `windows_amd64` |
|---|---|---|
| v1.5.6 (canal's DuckDB), v1.4.3, v1.3.2, v1.2.2 | 404 | 200 |

An MSVC-built extension can't load into a MinGW-built DuckDB: their C++ code doesn't mix. Building DuckDB ourselves with MinGW wouldn't help either: DuckDB's bindings already ship one, and it asks for the MinGW extension. So canal links **DuckDB's official MSVC-built `duckdb.dll`** through DuckDB's C API, which works across compilers: the bindings' `duckdb_use_lib` build tag links `-lduckdb` (`cgo_dynamic.go`), with `CGO_LDFLAGS=-L<folder>`. That DuckDB is `windows_amd64`.

| Check | Static (MinGW) build | DLL build |
|---|---|---|
| canal's DuckDB tests | 12 of 12 | 12 of 12 |
| canal-lake's tests | 46 pass, 1 skip | 46 pass, 1 skip |
| End to end, with Ctrl-Break | pass | pass |
| `INSTALL motherduck` / `LOAD motherduck` | fails: HTTP 404 for `windows_amd64_mingw` | loads |
| A live, read-only MotherDuck query | fails the same way | answers |
| Files | `anfra-canal.exe`, 231 MB | `anfra-canal.exe`, 164 MB, and `duckdb.dll`, 37 MB |

`duckdb.dll` links Microsoft's C++ runtime into itself, so it too needs only Windows' own DLLs. Holistics' `duckdb-go` fork changes Go code only, on DuckDB's C API, so it works against the official DLL. Two ways that don't work:

- **Cross-compiling the DLL build from Linux** with Ubuntu's MinGW: it builds, then crashes on its first query, mixing the MSVCRT in canal with the Microsoft runtime in `duckdb.dll`. The DLL build needs a UCRT MinGW too: a Windows runner, as canal's Windows row uses.
- **Leaving `duckdb.dll` for users to install:**

  | `duckdb.dll` | canal |
  |---|---|
  | none where Windows looks | can't start, not even `--version` (`0xC0000135`): every query fails, not only MotherDuck |
  | an older one, v1.4.3 | can't start (`0xC0000139`, entry point not found) |
  | a newer one, v2.0.1 | starts silently on the wrong DuckDB, then MotherDuck refuses that version |
  | v1.5.6, the bindings' own | works |

  So anfra ships the matching DLL itself, embedded beside canal, and canal's Windows build fails when the DLL's version and the bindings' differ.

### A folder per sidecar version

Every platform names a sidecar version by a hash of its contents, so an anfra still running an older version keeps it while a newer anfra unpacks its own. Windows can't replace a running `.exe`, so this matters more there. Windows adds a folder per version, `%USERPROFILE%\.anfra\sidecars\<name>-<hash>\<name>.exe` (`internal/sidecar/unpack_windows.go`), for two reasons:

- canal finds `duckdb.dll` only by that exact name, in its own folder, so each version needs a folder for its DLL. Renaming the DLL per version would stop canal finding it.
- Windows runs only files named `.exe`, and the folder keeps each program's name plain.

A single fixed folder would fail after every update while an older anfra still runs. Unused versions are removed when the next one unpacks; a folder whose program still runs is left for a later prune.

### Why no arm64 build

Windows on ARM PCs (Snapdragon laptops, Surface Pro) run the x64 build through Windows' own emulation. It works, and is slower. A native `windows-arm64` build needs work in every repo, and one of them can't start yet:

- **anfra-canal, the blocker.** canal is on DuckDB 1.5.6 (`duckdb-go-bindings v0.10506.0`), whose bindings have no Windows arm64 library. They can link DuckDB's official Windows arm64 builds only from `v0.20001.0`, DuckDB 2.0.1. So canal moves to DuckDB 2.0 first, then builds natively on an arm64 Windows runner, with the same `duckdb.dll` approach as x64.
- **anfra-node.** Bun builds for `bun-windows-arm64`, with a retest of the socket and the stop on Windows arm64. `@holistics/aml` ships no `win32-arm64` native add-on, so anfra-node would fall back to its WASM build, which compiles more slowly, unless aml adds one.
- **anfra.** Pure Go: `windows-arm64` in the release's target list, `internal/update`'s `assetName` and `install.ps1`.
- **CI.** An arm64 Windows runner for canal's and anfra-node's builds, and for anfra's Windows tests.

Revisit when canal is on DuckDB 2.0, or when people on Windows on ARM say the emulated build is too slow.

### Licenses

Shipping DuckDB's `duckdb.dll` means shipping its MIT license notice, which no release does yet:

- DuckDB's [MIT license](https://github.com/duckdb/duckdb/blob/main/LICENSE) lets anyone pass DuckDB on, on one condition: "the above copyright notice and this permission notice shall be included in all copies or substantial portions of the Software".
- The DLL is such a copy: DuckDB's own file, unchanged, inside `anfra.exe` and unpacked beside canal.
- DuckDB's download, `libduckdb-windows-amd64.zip`, holds no license file, so the notice doesn't come with the DLL. anfra has to add it.
- Without it, anfra would pass DuckDB on outside its license's terms. DuckDB could ask anfra to stop, and a company checking what it installs may refuse a release that leaves out a notice.
- The DLL ships unmodified: it's signed by "Stichting DuckDB Foundation" (checked 2026-11-25: signature valid). Changing it breaks that signature, and re-signing it as Holistics would misstate who made it.

But every platform's anfra embeds other projects' code: DuckDB inside canal, Apache Arrow (whose `NOTICE` should be passed on), godror and ODPI-C, Bun's runtime with WebKit's JavaScriptCore, and hundreds of Go and npm modules. No release ships their notices yet, so the Windows notice comes with every platform's, in one follow-up: anfra-canal's and anfra-node's releases write theirs, and anfra joins them, embeds them and prints them with `anfra licenses`. That follow-up, holistics/anfra#239, also carries anfra-node's own LGPL-2 question, for JavaScriptCore.
