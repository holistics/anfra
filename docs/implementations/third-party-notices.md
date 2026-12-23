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

anfra-node release ► anfra-node.js  (the binary's JavaScript, for the LGPL)
                         │ anfra's release downloads it with the binaries
                         ▼
attached to anfra's release, next to the binaries
```

- **The file:** a title line (`anfra-canal 1.3.0 (linux-x64) third-party notices`), a summary line per part (`name (version) - license - url`, GitHub CLI's layout), then each part's full texts under a banner. Each repo writes the same format, so anfra joins them by putting one after another.
- **Lists come from tools,** never by hand: `go-licenses` for Go modules (anfra, canal), `pnpm licenses list` for npm packages (anfra's pages and SDK, anfra-node). Our scripts decide what goes in and lay it out.
- **What no tool can see** is a text, fetched from its repo at the version built in: DuckDB's and the libraries it builds in, and, on Windows, the MinGW-w64 runtime's (canal); Bun's and chrono's (anfra-node).
- **A build without notices** (from source, or `make build`) has none embedded, and `anfra licenses` says so.

## Decisions

| Topic | Decision | Why |
|---|---|---|
| Who writes what | Each repo writes the notices for what it builds, in its build job; anfra joins them | Only the build knows what's inside. Reading the sidecars' source from anfra would guess, and drift quietly ([details](#each-repo-writes-its-own)) |
| How users see them | Embedded in the binary, printed by `anfra licenses`, on every OS | Linux and macOS ship a bare `.gz`, which can't hold a second file, and a file next to the binary gets lost. GitHub CLI does the same (`gh licenses`) |
| Format | One plain text file per sidecar: per target for anfra-canal, one for anfra-node | anfra-canal's Windows build holds MinGW and `duckdb.dll`, the others don't. anfra-node's packages and Bun are the same everywhere |
| Full texts | Each package's own license and NOTICE files, as they are | A summary would mean judging what each license allows; one wrong call is a breach |
| Texts no tool can see | Fetched when the notices are written, from each project's repo at the version built in: DuckDB's own license and every license file in its `third_party` folders, its extensions' included (one GitHub API call lists them, with the workflow's own token), MinGW-w64's runtime notice on Windows, Bun's, the LGPL's, chrono's | Nothing to update by hand when a version changes. The cost: a release needs GitHub to answer; when it doesn't, the build fails, and never ships without notices |
| A package with no license file | Its `package.json`'s license, by SPDX id with a link to its text, and its author | What common tools do. 15 of anfra-node's packages have none |
| Packages not shipped | Left out by name, each with why: ag-grid's, which `@holistics/design-system` brings and anfra-node never imports | `pnpm licenses` lists everything installed. Checked: they're not in the binary |
| Holistics' own packages | Left out (`@holistics/*`), but for forks of others' code: `@holistics/chrono` | A Holistics name doesn't make the code Holistics'. chrono is MIT code that's in the binary ([details](#chrono)) |
| Bun | Its `LICENSE.md`, fetched at the version that builds anfra-node, then the LGPL's text for each version Bun's license names (2.0 and 2.1), from SPDX's license list at a fixed release | `bun build --compile` puts all of Bun in, with JavaScriptCore and tinycc, under the LGPL. Bun's own download carries no license file at all |
| anfra-node's own terms | Closed: used only as part of anfra, redistributed only inside unmodified anfra releases; modifying it for one's own use and reverse engineering to debug that are allowed, as the LGPL asks. In anfra-node's `LICENSE`, at the top of its notices. Draft wording, for a lawyer to review | anfra is Apache-2.0, which could be read as covering anfra-node. Decided by Holistics on 2026-12-22 ([anfra-node's licenses](#anfra-node-the-lgpl-and-its-own-terms)) |
| The LGPL's rebuild condition | Each anfra release publishes anfra-node's JavaScript, `anfra-node.js`; anfra-node's notices say how to rebuild it with one's own JavaScriptCore; `ANFRA_NODE_BIN` runs it, in a release too | The LGPL asks that users can relink a program with their own version of the library. Decided on 2026-12-22: option C1 in [anfra-node's licenses](#anfra-node-the-lgpl-and-its-own-terms) |
| How `anfra-node.js` is built | Next to the binary, from the same source and flags (`build-sidecar.sh`, `BUNDLE=1`); the binary is built as before. CI compiles the file alone with a stock Bun and runs it | Compiling the binary from the published file drops the Rust AML engine's add-on, or embeds all five platforms' (+23 MB). The LGPL asks for a file that rebuilds anfra-node, not the binary's exact bytes |
| The Rust AML engine's add-ons | Left out of `anfra-node.js`: a rebuilt anfra-node runs the default AML engine | The Rust engine is opt-in (`ANFRA_AML_ENGINE=rust`), and its add-on talks to Bun through Node-API, not to JavaScriptCore, so it needs no relinking. Publishing it can't be undone; adding it later is small. For the licensing owner to confirm |
| License checks on PRs | anfra's `dependency-review` job, canal's `licensed` check (now also on `app/anfra-canal`), and a new check for anfra-node's packages | anfra-node had none. Its check uses the notices' own list, so the two can't disagree |
| Size | Not compressed: about 3.2 MB of text, 1% of the binary, 0.17% of the download | Not worth the code to shrink |

## Status

| Piece | Where | State |
|---|---|---|
| anfra-canal's notices: Go modules, DuckDB and its 28 libraries with ICU, MinGW-w64 on Windows; `.licensed.yml` covers `app/anfra-canal` | holistics/canal#146 | Draft. Its release workflow, run on the branch, wrote all five targets' files. 4 Query test jobs fail there, as on other branches: tests against cloud warehouses |
| anfra-node's notices, and the license check on its PRs | holistics/holistics-core#3411 | Draft. Its release workflow and its license check passed on the branch (597 packages allowed). Its changeset releases anfra-node on merge |
| anfra-node's terms, the LGPL texts, the rebuild steps and `anfra-node.js` | holistics/holistics-core#3411 | Written, tested locally: the binary comes out as before, and a stock Bun 1.4.4 rebuilds a working anfra-node from `anfra-node.js` alone. Not yet run in its CI |
| `ANFRA_NODE_BIN` wins over the embedded anfra-node | holistics/anfra#239 | Done |
| anfra's own notices (`scripts/notices.sh`) and `anfra licenses` | holistics/anfra#239 | Done, tested locally with the sidecars' files from those runs |
| The release joins and embeds them, and publishes `anfra-node.js` (`build_release.yml`) | holistics/anfra#239 | Written. Runs once `manifest.yml` pins sidecar releases that ship the files ([What's left](#whats-left)) |
| `anfra licenses` in the docs site's CLI reference | holistics/anfra-docs#86 | Draft, to merge with the release |

## Keeping it working

The notices are generated, so a new dependency updates them by itself. What needs a person is what no tool sees.

| When you | Then |
|---|---|
| Add, remove or bump a Go module or npm package | Nothing: the next release lists it. A license outside the allowed lists fails the PR (anfra, canal, anfra-node) |
| Bump DuckDB in canal | Nothing: its licenses are fetched at the version `go.mod`'s `duckdb-go-bindings` names. A new library under DuckDB's `third_party/` with no license file fails the script, naming it |
| Change canal's MinGW toolchain (`MINGW_URL`) | Nothing: the runtime's notice is fetched at its version, the URL's `rt_vN` |
| Bump Bun in anfra-node's workflow (`bun-version`) | Nothing: its license is fetched at the version used, and the notices name no LGPL library themselves, pointing to Bun's license. If Bun's license names a library under an LGPL version other than 2.0 or 2.1, `notices.mjs` fails, saying so |
| Add a C library to canal through cgo | Check its license is in the notices: `go-licenses` sees Go modules, not C code a module doesn't carry the license of |
| Add a fork of someone's code under `@holistics/` | Add it to `forks` in anfra-node's `notices.mjs`, with the original's license URL, or the fork's own `LICENSE` will be needed |
| Make the Rust AML engine anfra-node's default | Revisit leaving its add-ons out of `anfra-node.js`: a rebuild without them would no longer work like the release |
| Change how anfra-node's binary is built (`build-sidecar.sh`) | Nothing: the binary and `anfra-node.js` share its flags. CI checks the file still rebuilds anfra-node |
| See a package in pnpm's list that isn't in the binary, with a license that can't ship | Add it to `notShipped` in `notices.mjs`, saying why |

## What's left

1. **Release the sidecars:** merge holistics/canal#146, then an anfra-canal release (`pnpm bump app/anfra-canal <version>`); merge holistics/holistics-core#3411, which releases anfra-node.
2. **Pin both releases in `manifest.yml`** (holistics/anfra#239), and merge it with the pin: from then on, the release stops, naming the files, if a pinned release lacks its notices or `anfra-node.js`. `build_release.yml` already downloads them, runs `scripts/notices.sh` for each target before its `go build`, and attaches `anfra-node.js` to the release.
3. **A release dry run:** the release workflow on the branch, without publishing, then `anfra licenses` from the Linux binary and the Windows zip, and a rebuild from the release's `anfra-node.js` run with `ANFRA_NODE_BIN`.
4. **The docs site:** holistics/anfra-docs#86, with that release.
5. **A lawyer reviews anfra-node's terms** (`apps/anfra-node/LICENSE` in holistics-core), and **the licensing owner confirms** that leaving the Rust AML engine's add-ons out of `anfra-node.js` is enough ([anfra-node's licenses](#anfra-node-the-lgpl-and-its-own-terms)). The terms ship only once reviewed.

## Why, in detail

### Each repo writes its own

The other way, anfra reading each sidecar's source at its pinned tag and listing it itself, was faster to start but less correct: it guesses what the build did (which app, which OS, which DuckDB), and when canal changes its build, anfra's list stays green but goes wrong. Written in the build job, a sidecar's list is what's in its binary, and a sidecar release without it fails anfra's release, by name, as a missing binary does.

### Lists of packages, and what's in the binary

`pnpm licenses list` for `@holistics/anfra-node...` covers anfra-node and the workspace packages it uses; without the `...`, the dependencies of those packages are missing (`js-sha256`, through `@holistics/amql`). It lists everything the install put in place, more than the binary holds, never less. The bundle's own list would be too few: `@holistics/date-parser` ships a prebuilt dist that already holds chrono and strftime, which Bun never sees as packages (checked on anfra-node v0.22.0's unminified binary).

### chrono

`@holistics/chrono` is a fork of [wanasit/chrono](https://github.com/wanasit/chrono) v1.4.8, MIT, made in 2024 on holistics-core's `chore/holistics-chrono` branch (holistics/holistics-core#1255, closed unmerged) and published as 1.4.8 without the original's `LICENSE.txt` or license field. It's in anfra-node's binary, through `@holistics/date-parser`, which amql's date parsing uses. Its notice is the original's `LICENSE.txt`, fetched from `wanasit/chrono` at the fork's version. The branch now has the license back (commit `b2d410ad0a`, unpublished); if a 1.4.9 with it is ever published, pnpm finds the license itself, and the fork entry can go.

### anfra-node: the LGPL and its own terms

Decided by Holistics on 2026-12-22. This is the engineering team's reading of the licenses, not legal advice.

**What anfra-node is:** Holistics' modeling and query engine, packaged for anfra: the AML compiler (`@holistics/aml`), the AQL query engine (`@holistics/amql`) and SQL generation (`@holistics/sql-generation`), closed source, in the private holistics-core repo. `bun build --compile` attaches its minified JavaScript to a copy of the whole Bun program. Every anfra release embeds it, and anyone can download those (55 releases by 2026-12-22, since v0.3.0 on 2026-07-23). The LGPL applies to distribution, so that is what counts.

**The LGPL:** Bun contains JavaScriptCore, the engine that runs anfra-node (LGPL-2.0 or later), and tinycc, a C compiler anfra-node never uses but still ships (LGPL-2.1). The LGPL lets closed software ship such a library on four conditions ([LGPL-2.1](https://www.gnu.org/licenses/old-licenses/lgpl-2.1.html), section 6), which bind whoever distributes it, so us:

| # | Condition | Before | Now |
|---|---|---|---|
| 1 | Say the library is used, under the LGPL | Bun's license file says so | The same |
| 2 | Include the LGPL's text | Missing | The LGPL 2.0 and 2.1 texts end anfra-node's notices |
| 3 | Give the library's source | Bun's license points to its repo | The same |
| 4 | Let users rebuild the program with their own version of the library, and allow it in our terms | Missing: anfra-node's JavaScript wasn't published, and anfra-node had no terms | `anfra-node.js` on each release, the rebuild steps in the notices, `ANFRA_NODE_BIN` in releases, and the permission in anfra-node's terms |

**The options were:** A, Bun's license file only (conditions 1 and 3); B, A plus the LGPL texts; C, B plus anfra-node's compiled JavaScript for users to rebuild with; D, B plus Bun as a separate, replaceable file (days of work); E, no Bun at all (weeks). **We chose C**, the cheapest that meets all four, in its form **C1**: each release publishes the JavaScript, rather than C2, a written offer to send it on request, which means keeping every release's code for three years and answering requests. The cost: anyone can download anfra-node's minified JavaScript; it was already inside every binary, but harder to get at.

**The Rust AML engine's add-ons are left out of `anfra-node.js`.** The Rust engine is opt-in (`ANFRA_AML_ENGINE=rust`; the default is TypeScript), compiled into a native add-on per platform, which talks to Bun through Node-API, a fixed interface every Bun provides whatever JavaScriptCore is inside: it needs no relinking, and the JavaScript is the part a user can't make themselves. But anfra documents the Rust engine as a user setting, so whether the LGPL's "complete work" (section 6a) takes it in is a legal reading. Publishing the add-ons can't be undone; adding them later is a small change.

**anfra-node's own terms:** it had none, no license file and no license in its `package.json`, inside releases whose only stated license is anfra's Apache-2.0. That could be read as letting anyone copy Holistics' engines, and it left out the permission the LGPL asks of the terms: to "permit modification of the work for the customer's own use and reverse engineering for debugging such modifications". The options were closed and redistributable only inside anfra, closed with no redistribution at all (which would break Docker images, mirrors and package managers, and contradict anfra's Apache-2.0), or Apache-2.0 like anfra (which gives the engines away). **We chose the first:** anfra-node may be used only as part of anfra and redistributed only inside unmodified anfra releases; modifying it for one's own use, and reverse engineering to debug that, are allowed. The LGPL doesn't ask us to allow redistribution. The wording is a draft, for a lawyer to review.

**How others handle it** (checked on 2026-12-22): Bun gives no answer for compiled programs ([oven-sh/bun#25931](https://github.com/oven-sh/bun/issues/25931), unanswered), and its own download ships no license files. The Bun-compiled projects we found stop at A or B; none that is closed publishes its compiled code. For LGPL libraries in closed programs in general: a replaceable file, as Chrome ships FFmpeg (D); compiled parts to relink, allowed but rarely done (C); or a runtime under a permissive license, as Deno and Node.js use (E).

**Still open:** a lawyer reviews anfra-node's terms (`apps/anfra-node/LICENSE` in holistics-core), which ship only once reviewed; and Holistics' licensing owner confirms that leaving out the Rust add-ons is enough.

### Not in this work

- **Licenses written inside DuckDB's own source files**, outside its `third_party` folders, aren't in canal's notices yet: ALP and ALP-RD (`src/include/duckdb/storage/compression/`), `merge_sort_tree.hpp` (Salesforce's), `md5.cpp`, `checksum.cpp`, nanoarrow and the ADBC headers, and the Unicode data in the ICU extension. Debian's copyright file for DuckDB lists them ([1.5.1](https://sources.debian.org/src/duckdb/1.5.1-2/debian/copyright)), as does sq's notices for 2.0.1 (neilotoole/sq).
- **DuckDB 2.0's Go libraries link in TPC-H and TPC-DS** (`go.duckdb.org/libduckdb`'s `prebuilt.go`), which DuckDB's own releases dropped because TPC-H is under the TPC's end user license agreement, not an open-source license ([duckdb#15880](https://github.com/duckdb/duckdb/issues/15880)). To settle before canal moves to 2.0 (holistics/canal#150).
- canal's `.licensed.yml` allows `lgpl-3.0`, under "weak copyleft, OK for use without modification" (holistics/canal#87). No module uses it, and in a Go binary an LGPL module is always statically linked, which triggers LGPL's rebuild condition. Worth removing, in canal.
