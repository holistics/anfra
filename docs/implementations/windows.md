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
| Signing | Unsigned at first | `install.ps1` and `anfra update` download without the browser's "from the internet" mark, so SmartScreen doesn't block them. A browser download warns once |
| Install | `install.ps1` only, run as `irm … \| iex` | PowerShell's default execution policy refuses a downloaded `.ps1` file, but not a script piped to `iex` |
| CPU | x64 only. On ARM, `install.ps1` installs x64, which Windows runs emulated | A native arm64 canal needs DuckDB 2.0 first |
| Builds | Each repo builds Windows natively, on its own runner, like its other platforms | Each sidecar's release then tests its Windows binary where it runs |
| Tests | `GOOS=windows go vet ./...` on every pull request, and `go test` on a Windows runner for the packages whose code differs there | Nobody develops anfra on Windows, so a Windows break must show in the pull request that causes it |
| Line endings | publish and pull read text files as LF. `anfra init` writes `.gitattributes` | A file saved with CRLF on Windows publishes only when it really changed, and merges cleanly |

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
| The skills' hooks on Windows, the skills' PowerShell commands, the install docs | anfra, `skills/`, README, anfra.ai | Not started |

Checked by hand on Windows 11 for each piece, with the workflows' own steps where there's a workflow. What only GitHub can run, the Windows runners and the releases, hasn't run yet.

## What's left

- **The skills.** Their hooks parse a hook's JSON with `sed`, which leaves Windows paths with doubled backslashes, so they likely do nothing on Windows. And Windows PowerShell 5.1 drops the `"` inside an argument, so an agent passing AQL as an argument (`'... == "Hardware"'`) sends a different query: in PowerShell, the skills should pipe it in through stdin, which `anfra query` reads.
- **The install docs:** a Windows block in the README, a Windows section on anfra.ai's Installation page, and the Cloudflare redirect for `anfra.ai/install.ps1`, like `install.sh`'s.
- **Which Windows versions are supported.** anfra needs Windows 10 1803 or later. The docs should state a narrower promise, such as Windows 10 22H2 and Windows 11.
- **A clean-machine install,** with the first real release.

## Order of release

1. holistics-core: holistics/holistics-core#3379, then an anfra-node release with its Windows files.
2. canal: holistics/canal#138, then an anfra-canal release with its Windows files.
3. anfra: `manifest.yml` pinned to those two releases, then a release, the first with `anfra-windows-x64.zip`. A pin to a release without a Windows file fails the release, by name.
4. `install.ps1` on `main` only after that release is out, because users fetch it from `main`. Then the Cloudflare redirect.

How the release builds and publishes Windows is in [releases](../designs/release.md#the-first-release-with-windows).
