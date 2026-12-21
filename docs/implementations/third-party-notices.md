# Implementation: third-party notices

Every anfra release, on Linux, macOS and Windows, carries the license notices of everything built into it, and `anfra licenses` prints them: a line for each project, then each one's license in full.

The change spans three repos, because anfra embeds two sidecars built elsewhere: anfra-canal (canal) and anfra-node (holistics-core). This doc says how the notices are made, what was decided and why, where each piece stands, and the order it ships in.

## Why

> **Whoever has anfra can see the licenses of everything in it, from the binary they have.**

anfra ships other projects' code inside its binary: Go modules, the npm packages and fonts of its pages, DuckDB and its libraries inside anfra-canal, Bun inside anfra-node. Most of their licenses (MIT, BSD, Apache-2.0) let anyone pass the code on, on one condition: their notice goes with every copy. Until now, no release carried them. A company's legal review asks for them, and a copyright holder can ask anfra to stop shipping their code without them.

## How it works

Each repo writes the notices for what it builds, in the job that builds it, so the list matches what ships. anfra joins them:

```text
canal release   ──► anfra-canal-<target>-NOTICES.txt   (one per target)
anfra-node release ► anfra-node-NOTICES.txt            (one for every target)
                         │ anfra's release downloads both with the binaries
                         ▼
scripts/notices.sh <target> ──► anfra's own notices, then the two files as they are
                         │ into internal/licenses/files/THIRD_PARTY_NOTICES.txt
                         ▼
go build ──► embedded in the binary ──► anfra licenses prints it
```

- **The file:** a title line (`anfra-canal 1.3.0 (linux-x64) third-party notices`), a summary line per part (`name (version) - license - url`, GitHub CLI's layout), then each part's full texts under a banner. Each repo writes the same format, so anfra joins them by putting one after another.
- **Lists come from tools,** never by hand: `go-licenses` for Go modules (anfra, canal), `pnpm licenses list` for npm packages (anfra's pages and SDK, anfra-node). Our scripts decide what goes in and lay it out.
- **What no tool can see** is a text: DuckDB's and MinGW-w64's are committed in canal, with a version check; Bun's and chrono's are fetched from their repos at the version built in.
- **A build without notices** (from source, or `make build`) has none embedded, and `anfra licenses` says so.

## Decisions

| Topic | Decision | Why |
|---|---|---|
| Who writes what | Each repo writes the notices for what it builds, in its build job; anfra joins them | Only the build knows what's inside. Reading the sidecars' source from anfra would guess, and drift quietly ([details](#each-repo-writes-its-own)) |
| How users see them | Embedded in the binary, printed by `anfra licenses`, on every OS | Linux and macOS ship a bare `.gz`, which can't hold a second file, and a file next to the binary gets lost. GitHub CLI does the same (`gh licenses`) |
| Format | One plain text file per sidecar: per target for anfra-canal, one for anfra-node | anfra-canal's Windows build holds MinGW and `duckdb.dll`, the others don't. anfra-node's packages and Bun are the same everywhere |
| Full texts | Each package's own license and NOTICE files, as they are | A summary would mean judging what each license allows; one wrong call is a breach |
| A package with no license file | Its `package.json`'s license, by SPDX id with a link to its text, and its author | What common tools do. 15 of anfra-node's packages have none |
| Packages not shipped | Left out by name, each with why: ag-grid's, which `@holistics/design-system` brings and anfra-node never imports | `pnpm licenses` lists everything installed. Checked: they're not in the binary |
| Holistics' own packages | Left out (`@holistics/*`), but for forks of others' code: `@holistics/chrono` | A Holistics name doesn't make the code Holistics'. chrono is MIT code that's in the binary ([details](#chrono)) |
| Bun | Its `LICENSE.md`, fetched at the version that builds anfra-node, without the full LGPL texts of JavaScriptCore and tinycc | `bun build --compile` puts all of Bun in. Bun's own download carries no license file at all ([details](#bun-and-javascriptcores-lgpl)) |
| License checks on PRs | anfra's `dependency-review` job, canal's `licensed` check (now also on `app/anfra-canal`), and a new check for anfra-node's packages | anfra-node had none. Its check uses the notices' own list, so the two can't disagree |
| Size | Not compressed: about 3.2 MB of text, 1% of the binary, 0.17% of the download | Not worth the code to shrink |

## Status

| Piece | Where | State |
|---|---|---|
| anfra-canal's notices: Go modules, DuckDB and its 28 libraries with ICU, MinGW-w64 on Windows; `.licensed.yml` covers `app/anfra-canal` | holistics/canal#146 | Draft. Its release workflow, run on the branch, wrote all five targets' files. 4 Query test jobs fail there, as on other branches: tests against cloud warehouses |
| anfra-node's notices, and the license check on its PRs | holistics/holistics-core#3411 | Draft. Its release workflow and its license check passed on the branch (597 packages allowed). Its changeset releases anfra-node on merge |
| anfra's own notices (`scripts/notices.sh`) and `anfra licenses` | holistics/anfra#239 | Done, tested locally with the sidecars' files from those runs |
| The release joins and embeds them | holistics/anfra#239 | Waits for the two sidecar releases and holistics/anfra#172 ([What's left](#whats-left)) |
| `anfra licenses` in the docs site's CLI reference | holistics/anfra-docs#86 | Draft, to merge with the release |

## Keeping it working

The notices are generated, so a new dependency updates them by itself. What needs a person is what no tool sees.

| When you | Then |
|---|---|
| Add, remove or bump a Go module or npm package | Nothing: the next release lists it. A license outside the allowed lists fails the PR (anfra, canal, anfra-node) |
| Bump DuckDB in canal | canal's notices script fails until you run `scripts/notices/duckdb.sh <version>` and commit `duckdb.txt`, as its message says |
| Change canal's MinGW toolchain (`MINGW_URL`) | The script fails until `scripts/notices/mingw-w64.txt` is updated from mingw-w64's `COPYING.MinGW-w64-runtime.txt` at that version |
| Bump Bun in anfra-node's workflow | Nothing: its license is fetched at the version used |
| Add a C library to canal through cgo | Check its license is in the notices: `go-licenses` sees Go modules, not C code a module doesn't carry the license of |
| Add a fork of someone's code under `@holistics/` | Add it to `forks` in anfra-node's `notices.mjs`, with the original's license URL, or the fork's own `LICENSE` will be needed |
| See a package in pnpm's list that isn't in the binary, with a license that can't ship | Add it to `notShipped` in `notices.mjs`, saying why |

## What's left

1. **Release the sidecars:** merge holistics/canal#146, then an anfra-canal release (`pnpm bump app/anfra-canal <version>`); merge holistics/holistics-core#3411, which releases anfra-node.
2. **Merge holistics/anfra#172**, whose release build and Windows docs this changes.
3. **Join them in anfra's release** (holistics/anfra#239): pin both releases in `manifest.yml`; in `build_release.yml`, download canal's five notices files and anfra-node's one with the binaries (the missing-files check names them), and run `scripts/notices.sh` for each target before its `go build`. Then `docs/designs/release.md` and `docs/implementations/windows.md` say the notices are embedded.
4. **A release dry run:** the release workflow on the branch, without publishing, then `anfra licenses` from the Linux binary and the Windows zip.
5. **The docs site:** holistics/anfra-docs#86, with that release.

## Why, in detail

### Each repo writes its own

The other way, anfra reading each sidecar's source at its pinned tag and listing it itself, was faster to start but less correct: it guesses what the build did (which app, which OS, which DuckDB), and when canal changes its build, anfra's list stays green but goes wrong. Written in the build job, a sidecar's list is what's in its binary, and a sidecar release without it fails anfra's release, by name, as a missing binary does.

### Lists of packages, and what's in the binary

`pnpm licenses list` for `@holistics/anfra-node...` covers anfra-node and the workspace packages it uses; without the `...`, the dependencies of those packages are missing (`js-sha256`, through `@holistics/amql`). It lists everything the install put in place, more than the binary holds, never less. The bundle's own list would be too few: `@holistics/date-parser` ships a prebuilt dist that already holds chrono and strftime, which Bun never sees as packages (checked on anfra-node v0.22.0's unminified binary).

### chrono

`@holistics/chrono` is a fork of [wanasit/chrono](https://github.com/wanasit/chrono) v1.4.8, MIT, made in 2024 on holistics-core's `chore/holistics-chrono` branch (holistics/holistics-core#1255, closed unmerged) and published as 1.4.8 without the original's `LICENSE.txt` or license field. It's in anfra-node's binary, through `@holistics/date-parser`, which amql's date parsing uses. Its notice is the original's `LICENSE.txt`, fetched from `wanasit/chrono` at the fork's version. The branch now has the license back (commit `b2d410ad0a`, unpublished); if a 1.4.9 with it is ever published, pnpm finds the license itself, and the fork entry can go.

### Bun and JavaScriptCore's LGPL

`bun build --compile` attaches anfra-node's JS to a copy of the whole Bun program, so every anfra-node holds Bun and the libraries built into it: JavaScriptCore (LGPL-2.0) and tinycc (LGPL-2.1), used or not (anfra-node never uses tinycc, Bun's compiler for `bun:ffi`). Bun's `LICENSE.md` names them and where their source is. Bun's own download holds no license file at all; the notices carry Bun's `LICENSE.md`, without the LGPL texts themselves, which LGPL asks to go with the program.

LGPL also asks that a user can rebuild the program with their own version of the library. For anfra-node, that means publishing its JS bundle with each release, for a user to run on a Bun rebuilt with their own JavaScriptCore; anfra already uses an anfra-node the user runs, through `ANFRA_NODE_URL`, so nothing in anfra would change. Not done for now (decided 2026-12-17): enforcement is rare, and publishing is a small change in anfra-node's release. If it's revisited, `notices.mjs` can also fetch JavaScriptCore's `COPYING.LIB` and tinycc's `COPYING` at the commits Bun pins (`scripts/build/deps/webkit.ts`, `tinycc.ts`). To do: review with whoever owns licensing at Holistics, before a customer's legal review asks.

### Not in this work

- canal's `.licensed.yml` allows `lgpl-3.0`, under "weak copyleft, OK for use without modification" (holistics/canal#87). No module uses it, and in a Go binary an LGPL module is always statically linked, which triggers LGPL's rebuild condition. Worth removing, in canal.
