# Implementation: anfra on Windows

anfra runs natively on Windows 11 x64, in PowerShell or cmd, with every feature it has on macOS and Linux: the commands, `anfra serve`, the console, publish and pull, update, and the skills. A Windows user installs it with one line, `irm https://anfra.ai/install.ps1 | iex`.

The change spans three repos, because anfra embeds two sidecars built elsewhere: anfra-canal (canal) and anfra-node (holistics-core). This doc says what had to change and why, where each piece stands, and the order it ships in.

## Why native, and not WSL or Docker

> **A Windows user should run one PowerShell line, and then every feature works as it does on a Mac.**

- **WSL** works today, but it's a Linux machine inside Windows: the user installs it, works in its files, and their editor and agent have to reach into it. It stays a fallback for anyone who prefers it.
- **Docker** runs `anfra serve` for a team ([docker.md](../usage/docker.md)). It's not for a person's daily work: no console, and the login is lost when the container is removed.

## Decisions

| Topic | Decision | Why |
|---|---|---|
| Sidecar transport | Unix sockets, as on the other platforms. No fallback | Windows 10 1803+ has AF_UNIX, and anfra, Bun and canal's gRPC all used it unchanged on Windows 11 ([findings](../research/windows-sidecar-transport.md)) |
| DuckDB on Windows | canal links DuckDB's own `duckdb.dll`, shipped beside `anfra-canal.exe` | MotherDuck's extension has no MinGW build, so a static MinGW canal can't load it ([findings](../research/windows-canal-build.md)) |
| License notice | `anfra-windows-x64.zip` carries DuckDB's MIT license in `THIRD_PARTY_NOTICES.txt` | Shipping the DLL needs it. Notices for every platform are in the [backlog](../todos/backlog.md#third-party-license-notices-in-releases) |
| Download | `anfra-windows-x64.zip`, with `anfra.exe` at its top | Windows opens a `.zip` with a double-click. Linux and macOS keep their `.gz` |
| Checksums | `anfra update` checks `SHA256SUMS` on every platform, and `install.ps1` does too | Windows binaries are unsigned at first, so the checksum is what proves a download is the release's |
| Signing | Unsigned at first | `install.ps1` and `anfra update` download without the browser's "from the internet" mark, so SmartScreen doesn't block them. A browser download warns once ([signing, later](#code-signing-later)) |
| Install | `install.ps1` only, run as `irm … \| iex` | PowerShell's default execution policy refuses a downloaded `.ps1` file, but not a script piped to `iex` |
| Supported Windows | Windows 10 22H2 and Windows 11, x64 | anfra needs Windows 10 1803 or later, but a narrower promise keeps old Windows bugs from becoming upkeep |
| CPU | x64 only. On ARM, `install.ps1` installs x64, which Windows runs emulated | A native arm64 canal needs DuckDB 2.0 first ([why](#why-theres-no-arm64-build)) |
| Builds | Each repo builds Windows natively, on its own runner, like its other platforms | Each sidecar's release then tests its Windows binary where it runs |
| Tests | `GOOS=windows go vet ./...` on every pull request, and `go test` on a Windows runner for the packages whose code differs there | Nobody develops anfra on Windows, so a Windows break must show in the pull request that causes it |
| Line endings | publish and pull read text files as LF. `anfra init` writes `.gitattributes` | A file saved with CRLF on Windows publishes only when it really changed, and merges cleanly |

### Why there's no arm64 build

Windows on ARM PCs (Snapdragon laptops, Surface Pro) run the x64 build through Windows' own emulation. It works, and is slower. A native `windows-arm64` build needs work in every repo, and one of them can't start yet:

- **anfra-canal, the blocker.** canal is on DuckDB 1.5.6 (`duckdb-go-bindings v0.10506.0`), whose bindings have no Windows arm64 library. They can link DuckDB's official Windows arm64 builds only from `v0.20001.0`, DuckDB 2.0.1. So canal moves to DuckDB 2.0 first, then builds natively on an arm64 Windows runner, with the same `duckdb.dll` approach as x64.
- **anfra-node.** Bun builds for `bun-windows-arm64`, with a retest of the socket and the stop on Windows arm64. `@holistics/aml` ships no `win32-arm64` native add-on, so anfra-node would fall back to its WASM build, which compiles more slowly, unless aml adds one.
- **anfra.** Pure Go: `windows-arm64` in the release's target list, `internal/update`'s `assetName` and `install.ps1`.
- **CI.** An arm64 Windows runner for canal's and anfra-node's builds, and for anfra's Windows tests.

Revisit when canal is on DuckDB 2.0, or when people on Windows on ARM say the emulated build is too slow.

## Where it stands

| Piece | Where | State |
|---|---|---|
| anfra runs its sidecars on Windows: stops them with Ctrl-Break, ends them with anfra (a Job Object), unpacks a folder per version with `duckdb.dll` | anfra, `internal/sidecar` | Done |
| Logins, exports, Data Apps' files and pull on Windows' file system | anfra, `internal/cliauth`, `internal/exports`, `internal/appserve`, `internal/publish` | Done |
| Line endings in publish and pull | anfra, `internal/publish/workdir`, `cmd/anfra` | Done |
| The terminal: colours, Unicode, the console, typed answers | anfra, `cmd/anfra` | Done |
| `anfra update`: the `.zip`, `SHA256SUMS` on every platform, the running file moved aside | anfra, `internal/update` | Done |
| The release builds `anfra-windows-x64.zip`, and `install.ps1` installs it | anfra, `build_release.yml`, `install.ps1` | Done, not yet run on GitHub |
| The Windows checks on pull requests | anfra, `continuous_integration.yml` | Done, not yet run on GitHub |
| anfra-canal's Windows build, against `duckdb.dll` | canal, `build_and_release_binaries.yml` | In review: holistics/canal#138 |
| anfra-node's Windows build, and its shutdown on Ctrl-Break | holistics-core, `anfra_node_build_release.yml`, `apps/anfra-node` | In review: holistics/holistics-core#3379 |
| The skills on Windows: their hooks, and PowerShell lines to install, query and hash | anfra, `skills/` | Done |
| The install docs: anfra's README, anfra.ai's Installation page and its other install lines, the landing page | anfra; holistics/anfra-docs; holistics/anfra-landing | anfra's done; the two sites in progress |

Checked by hand on Windows 11 for each piece, with the workflows' own steps where there's a workflow. What only GitHub can run, the Windows runners and the releases, hasn't run yet.

## Keeping it working

Nobody develops anfra on Windows, so Windows breaks quietly unless the code and the checks keep it in view. Code that differs on Windows lives in files named `*_windows.go` and `*_unix.go`, side by side, so a change to one is seen next to the other.

### Where Windows differs, and the rule for new code there

| Area | Code | When you add or change code here |
|---|---|---|
| Starting a sidecar | `internal/sidecar/process.go` (`configureProc` in `proc_windows.go`) | Start every long-lived child through it. On Windows it puts the child in its own process group, with no console window, and in anfra's Job Object, so the child dies with anfra. A process started elsewhere outlives anfra, holding DuckDB's lock. |
| Stopping a sidecar | `internal/sidecar/stop_windows.go`, `job_windows.go` | Windows has no SIGTERM: anfra sends Ctrl-Break, and a sidecar must shut down on it (`SIGBREAK` in anfra-node, `os.Interrupt` in canal). A new sidecar needs the same. |
| A sidecar's files | `internal/sidecar/unpack_windows.go`, `anfracanal/embed_release_windows.go` | A running `.exe` or `.dll` can't be replaced, so each version unpacks to a folder of its own. `duckdb.dll` sits beside `anfra-canal.exe`. |
| Sockets | `internal/sidecar/socket_windows.go` | Unix sockets work on Windows, but their path must stay short, under `%TEMP%`. |
| Replacing a file | `internal/robustio` (`Rename`) | Windows refuses a rename while another program has the file open, briefly, such as antivirus. Save files through `robustio.Rename`, not `os.Rename`. |
| Private files | `internal/fileperm` (`OwnerOnly`, `IsOwnerOnly`) | Windows ignores `chmod`. A login or token file is made private with `fileperm.OwnerOnly`, which sets an owner-only access list. |
| Publish and pull | `internal/publish/workdir` (`AsPublished`, `names_windows.go`) | Read a repo's text files through `AsPublished`, which turns CRLF into LF, before hashing or comparing. A name Windows can't hold (`CON`, a trailing dot) is refused on pull. |
| The terminal | `internal/cliui/escapes_windows.go`, `internal/pretty/utf8_windows.go`, `cmd/anfra/linereader_windows.go` | Write output through `internal/cliui`. Reading a typed answer must give the console its mode back afterwards, or the next prompt can't be typed into. |
| Running anfra again | `cmd/anfra/detach_windows.go`, `console_restart_windows.go`, `console_server_windows.go` | Windows has no `exec`: the console runs the new anfra as a child, waits, and exits with its code. |
| Update | `internal/update` (`unpack_windows.go`, `oldbinary_windows.go`) | Windows lets a running `.exe` be renamed but not overwritten, so update moves it aside to `.anfra.exe.old` and cleans it up the next time. |

### Pitfalls we hit

- **Go's `os.SameFile` on Windows reads a file's ID by its path, the first time it's asked.** Take the `os.Stat` of a file you'll compare later, and compare it at once, or after a rename you're comparing the new file with itself (`cmd/anfra/console.go`, `anfraFileAt`).
- **A test that runs anfra's commands can start the test program again,** through the background update check: each copy runs every test, and Windows ran out of memory. `cmd/anfra`'s `TestMain` sets `ANFRA_NO_UPDATE_NOTIFIER`. Keep it.
- **Windows PowerShell 5.1 drops the `"` inside an argument** it passes to a program, so `anfra query '... == "x"'` arrives without them. And it pipes text that isn't ASCII as `?`, unless `[Console]::OutputEncoding = $OutputEncoding = [Text.UTF8Encoding]::new($false)` is set first. Docs and skills for PowerShell pass a query through stdin.
- **PowerShell's default execution policy refuses a downloaded `.ps1` file.** Docs give `irm https://anfra.ai/install.ps1 | iex`, never `.\install.ps1`. A `.ps1` hook must be run with `-ExecutionPolicy Bypass`.
- **`install.ps1` runs in the user's own PowerShell window,** through `iex`: an `exit` would close it. Keep it ASCII, and say what failed with `return`, not `exit`.
- **Writing the user's PATH with `[Environment]::SetEnvironmentVariable` expands it,** turning `%USERPROFILE%\...` entries into fixed paths. `install.ps1` writes the registry value as stored, keeping its type.
- **Symlinks need administrator rights or developer mode on Windows.** Tests that need one skip there, saying why. On a CI runner that runs as administrator, as GitHub's do, they run.
- **Building on Windows in a CI runner:** git checks files out with CRLF, which breaks bash scripts. A `run:` step without `shell:` runs in PowerShell, where `${VAR}` isn't the environment's. And Git Bash gives paths as `/c/...`, which Node can't open.

### What will need work again

| What changes | What breaks on Windows | The guard today |
|---|---|---|
| canal's DuckDB version, or the Go bindings | `duckdb.dll` no longer matches: canal won't start (an older DLL), or runs the wrong DuckDB (a newer one) | canal's Windows build fails when `go.mod`'s bindings and the DLL's version differ, and its binary must answer `--version` beside the DLL |
| Holistics' `duckdb-go` fork (`holistics/duckdb-go`, a `replace` in canal's `go.mod`) | Today the fork changes Go code only, using DuckDB's official C API, so it works against the official `duckdb.dll`. A patch to DuckDB's C++ code, or a call to a C API function the official DuckDB doesn't have, would be missing from the DLL: canal would fail to start (a missing function) or behave differently on Windows | None: keep the fork Go-only, on the official C API. Otherwise DuckDB has to be built by Holistics, for every platform, and with Microsoft's compiler on Windows. Upgrading the fork moves three things together: its tag, the official `duckdb-go-bindings` version, and the DLL's version and sha256 in canal's Windows build |
| A new C library in canal | The MinGW build on Windows | canal's Windows build, on each release. Not yet on canal's pull requests |
| Bun, or a new npm package in anfra-node | anfra-node's Windows build, or its socket | anfra-node's Windows build answers `--version` on each release. Not yet on holistics-core's pull requests |
| A Windows runner's image, or MinGW | A build that worked stops working, or needs a newer Windows | anfra's `windows` job on Blacksmith's Windows Server 2025 (`blacksmith-4vcpu-windows-2025`, in public beta at Blacksmith), the sidecars' rows on GitHub's `windows-2022`; the MinGW download pinned by its sha256 |
| A file in holistics-core named with `>` or `:` (amql's test snapshots, sorbet's type files) | anfra-node's Windows checkout | Its Windows row turns off `core.protectNTFS` and leaves out `gems/` and `packages/amql/src/output/`. A bad name elsewhere fails the checkout, by name |
| A release asset's name | `anfra update` or `install.ps1` downloads nothing | None: the name is in three places (`build_release.yml`, `internal/update` `assetName`, `install.ps1`), kept in step by hand |
| The oldest Windows a build accepts | A user on an older Windows can't run a new release | None yet: a minimum-OS check is still to come, for every platform |
| A new skill, hook or doc page with shell commands | It works only in bash | None: review |
| Signing, once added | An expired certificate stops releases | Not signed yet |

Code that breaks the Windows build or the Windows tests of `internal/sidecar`, `internal/cliauth`, `cmd/anfra`, `internal/publish`, `internal/exports`, `internal/home`, `internal/update`, `internal/fileperm` and `internal/robustio` fails the pull request (`GOOS=windows go vet`, and the `windows` job).

## What's left

- **Codex's hooks on Windows** haven't been checked. Claude Code runs the skills' `sh` hooks there, through Git Bash (checked 2026-11-30: the AML check reported a broken file after an edit).
- **The install docs on anfra.ai,** written and waiting for the release ([Order of release](#order-of-release), steps 5 and 6).
- **A clean-machine install,** with the first real release.
- **Code signing,** before a wide launch or selling to companies ([Code signing, later](#code-signing-later)).
- **Dropping `duckdb.dll`, if MotherDuck allows it.** The DLL is there only because MotherDuck publishes its DuckDB extension for `windows_amd64` (Microsoft's compiler) and not for `windows_amd64_mingw`. A DuckDB we build with MinGW wouldn't help: DuckDB's own bindings already ship one, which is canal's static Windows build, and it asks for the MinGW extension. MotherDuck's extension is closed source, so only MotherDuck can build that. If they publish a `windows_amd64_mingw` build, canal's Windows row can go back to the static build, with one file and no DLL: drop the DLL download and the `duckdb_use_lib` tag in canal, and the DLL in anfra's release and `embed_release_windows.go`. Worth asking them.

## Code signing, later

The Windows binaries ship unsigned at first. A signature proves to Windows who published them.

### What unsigned costs

Installing with `irm … | iex`, `anfra update`, and running anfra day to day work without a warning: PowerShell downloads without the browser's "from the internet" mark, and anfra never asks for administrator rights. What goes wrong is at the edges, and it grows with more users and more company machines:

- **A browser download** of the `.zip`: running `anfra.exe` shows "Windows protected your PC", and the user must choose **More info**, then **Run anyway**.
- **Antivirus** treats unsigned programs with more suspicion, and anfra looks like what it dislikes: a large program that unpacks programs and runs them. A false alarm can quarantine `anfra.exe` or a sidecar, which breaks anfra with a confusing error. Company security tools are stricter than Defender.
- **Company-managed PCs** often run only signed programs, or approved publishers (AppLocker, WDAC). IT could allow anfra by file hash, but that changes every release. A signature lets IT approve the publisher once.
- **Smart App Control,** on Windows 11 PCs that have it on, can block unsigned programs Windows doesn't know yet.
- **A security review** by a customer may ask whether the binaries are signed.
- **Proof of origin:** without a signature, only `SHA256SUMS` shows a download is the release's, and it comes from the same place as the file.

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
4. **Add the step to `build_release.yml`,** before the `.zip` and `SHA256SUMS` are made, so the checksums cover the signed files. The release builds on Linux, and Microsoft's `signtool` is Windows-only: sign with `jsign`, which runs on Linux and supports Azure Trusted Signing, or in a small Windows job. Timestamp every signature, so it stays valid after its certificate expires.
5. **Check it in CI:** `signtool verify /pa`, or `Get-AuthenticodeSignature`, so a release that failed to sign fails, rather than shipping unsigned.
6. **Test a signed `anfra-node.exe` first.** Bun keeps a compiled program's code at the end of its `.exe`, and a signature is written there too. Check the signed program still runs before signing the sidecars.
7. **Update the docs:** the Installation page's SmartScreen advice ("More info, then Run anyway"), `release.md`, and this doc.
8. **Keep it working:** an owner for the account and its cost, the provider's identity re-checks, and, for a bought certificate, a reminder before it expires: an expired certificate stops releases.

macOS's binaries are unsigned too: `install.sh` clears their quarantine flag instead. Signing and notarizing them is separate work, with an Apple Developer account.

## Order of release

1. holistics-core: holistics/holistics-core#3379, then an anfra-node release with its Windows files.
2. canal: holistics/canal#138, then an anfra-canal release with its Windows files.
3. anfra: `manifest.yml` pinned to those two releases, then a release, the first with `anfra-windows-x64.zip`. A pin to a release without a Windows file fails the release, by name.
4. `install.ps1` on `main` only after that release is out, because users fetch it from `main`. The README's Windows line goes with it, and the skills' with the release.
5. The Cloudflare redirect, by whoever manages anfra.ai's Cloudflare, like `install.sh`'s: `https://anfra.ai/install.ps1` → 301 to `https://raw.githubusercontent.com/holistics/anfra/main/install.ps1`.
6. The sites, which deploy on merge: holistics/anfra-docs (the Installation page, the Quick start, the coding-agent pages) and holistics/anfra-landing (the home page's Windows tab, the install notes, `llms.txt`). Not before step 5, because they give `https://anfra.ai/install.ps1`.

How the release builds and publishes Windows is in [releases](../designs/release.md#the-first-release-with-windows).
