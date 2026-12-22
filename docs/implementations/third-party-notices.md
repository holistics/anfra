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
| Bun | Its `LICENSE.md`, fetched at the version that builds anfra-node, without the full LGPL texts of JavaScriptCore and tinycc | `bun build --compile` puts all of Bun in. Bun's own download carries no license file at all ([decision needed](#decision-needed-javascriptcores-lgpl-in-anfra-node)) |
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
6. **A decision from Holistics' licensing owner** on JavaScriptCore's LGPL in anfra-node ([Decision needed](#decision-needed-javascriptcores-lgpl-in-anfra-node)). It doesn't block the steps above.

## Decision needed: JavaScriptCore's LGPL in anfra-node

For Holistics' licensing owner. One choice is open: how far anfra-node should go to meet the LGPL of two libraries inside it. The rest of the notices work doesn't depend on it.

### The problem

**What we ship.** anfra-node, the sidecar that compiles AML and AQL, is built with `bun build --compile`. That doesn't turn our JavaScript into machine code: it attaches our bundled JavaScript to a copy of the whole Bun program, the JavaScript runtime. So every anfra-node, inside every anfra release, contains all of Bun, and with it two libraries under the GNU Lesser General Public License (LGPL):

| Library | What it is | License | Used by anfra-node? |
|---|---|---|---|
| JavaScriptCore | WebKit's JavaScript engine (Apple and WebKit's contributors); it runs anfra-node's code | LGPL-2.0, or any later version | Yes, always |
| tinycc | A small C compiler, for Bun's `bun:ffi` | LGPL-2.1 | No, but it's in the binary, and a license applies to shipping code, not to running it |

anfra is open source (Apache-2.0) and published on GitHub, so anyone can download it and see Bun inside. anfra-node's own code is closed: its source is in the private holistics-core repo.

**What the LGPL asks.** It lets closed software use an LGPL library, on conditions. For a program that combines the library into one file, as anfra-node does, section 6 of LGPL-2.1 (LGPL-2.0 has the same) asks for four things:

| # | Condition | The license's words | Today |
|---|---|---|---|
| 1 | Say the library is used, and under the LGPL | "You must give prominent notice with each copy of the work that the Library is used in it and that the Library and its use are covered by this License." | **Met:** `anfra licenses` prints Bun's `LICENSE.md`, which says so |
| 2 | Include the LGPL's text | "You must supply a copy of this License." | **Not met:** Bun's `LICENSE.md` names the LGPL, without its text |
| 3 | Give the library's source | "Accompany the work with the complete corresponding machine-readable source code for the Library" (or a written offer of it) | **Mostly met:** Bun's `LICENSE.md` points to its WebKit source, public on GitHub, at the commit Bun pins |
| 4 | Let users change the library and rebuild the program, and allow that in our terms | "…with the complete machine-readable "work that uses the Library", as object code and/or source code, so that the user can modify the Library and then relink"; the terms must "permit modification of the work for the customer's own use and reverse engineering for debugging such modifications" | **Not met:** a user can't rebuild anfra-node with their own JavaScriptCore, because our bundled JavaScript isn't published |

Condition 4 asks for our *compiled* code, not our source: here, the minified JavaScript bundle, which is already inside every binary we ship.

**What others do.** Bun's own download (`bun-linux-x64.zip`) holds only the `bun` binary: no license file at all, neither Bun's nor the LGPL's. Many products that build with Bun ship nothing either. Common, and rarely enforced, but it doesn't change what the license says.

### What we do today

Option A below. anfra-node's notices carry Bun's `LICENSE.md`, which says JavaScriptCore and tinycc are inside and under the LGPL, and where their source is. Neither the LGPL's text nor anfra-node's JavaScript bundle is shipped. So conditions 1 and 3 are met, and 2 and 4 aren't. Decided on 2026-12-17 as a known, accepted risk, for review with you.

### The options

Each option builds on the one before it, unless it says otherwise.

**Option A: change nothing.**
- **What we ship:** Bun's `LICENSE.md` in the notices, as today.
- **Conditions met:** 1 and 3. Not 2 (the LGPL's text) or 4 (users can rebuild).
- **Work:** none.

**Option B: also ship the LGPL's text.**
- **What changes:** the notices also carry the license files of the two LGPL libraries, JavaScriptCore's (LGPL-2.0) and tinycc's (LGPL-2.1), fetched from their source at the exact versions Bun builds with, as Bun's `LICENSE.md` is fetched today.
- **Conditions met:** 1, 2 and 3. Not 4.
- **Work:** about 20 lines in `notices.mjs`, no upkeep. `anfra licenses` gets about 1,000 lines longer.

**Option C: B, and let users rebuild anfra-node with their own JavaScriptCore.**
- **What changes:**
  1. Each anfra-node release also publishes its JavaScript bundle: the compiled, minified code that's inside the binary, not our source.
  2. A short note says how to use it: rebuild Bun with your own changed JavaScriptCore (Bun documents how), run the bundle on it, and tell anfra to use that anfra-node with `ANFRA_NODE_URL`, which anfra already supports.
  3. You confirm that the terms anfra-node ships under allow changing it for one's own use, and reverse engineering to debug such changes, as section 6 asks.
- **Conditions met:** all four.
- **Work:** about a day: a step in anfra-node's release, the note, and your check of the terms. Almost no upkeep: each release publishes its bundle.
- **Side effect:** our minified JavaScript becomes a public download. It's already inside every binary anyone can download, so little new is exposed, and our source stays private.

**Option D (instead of C): ship Bun as a separate file.**
- **What changes:** anfra-node stops being one file. It becomes our JavaScript bundle plus a separate Bun program, which a user can replace with their own build, the way Chrome ships FFmpeg as its own `ffmpeg.dll`. With B's license texts.
- **Conditions met:** all four.
- **Work:** days: anfra's way of starting, unpacking and updating anfra-node changes, and two files must be kept in step.

**Option E (instead of all the above): stop using Bun.**
- **What changes:** anfra-node runs on Node.js instead of Bun. Node.js's engine, V8, is under a permissive license (BSD), so no LGPL code is left.
- **Conditions met:** the question goes away.
- **Work:** weeks: a different runtime, packaging and binary size, and anfra-node's build is redone, for a licensing reason.

| Option | What it is | LGPL conditions met | Work |
|---|---|---|---|
| A | Change nothing | 1, 3 | None |
| B | Also ship the LGPL's text | 1, 2, 3 | ~20 lines |
| C | B, and publish anfra-node's bundle so users can rebuild it | All | ~1 day |
| D | Ship Bun as a separate, replaceable file | All | Days |
| E | Stop using Bun | No LGPL left | Weeks |

### What can happen if we change nothing (option A)

From most to least likely:

| What | How likely | What it costs |
|---|---|---|
| Nothing | Most likely: enforcement of JavaScriptCore's LGPL against products built with Bun isn't known | Nothing |
| A user asks how to rebuild anfra-node with their own JavaScriptCore | Low | We'd need C, done under time pressure |
| A large customer's legal review flags an LGPL library linked into a binary, with no way to rebuild it | Low, and growing as anfra is sold to larger companies | A deal slows down until we do C |
| A copyright holder says we're breaking the LGPL | Very low | The serious one: section 8 says shipping it "except as expressly provided under this License … is void, and will automatically terminate your rights under this License". The LGPL-2.x has no grace period to fix it. In theory, anfra couldn't ship anfra-node, and so anfra, until the copyright holders allowed it again. In practice, a request to fix it usually comes first, but the license doesn't promise one |

This is the engineering team's reading of the license, not legal advice.

### The question

**Which option should anfra-node follow?**

- A: change nothing.
- B: also ship the LGPL's text.
- C: B, and publish anfra-node's bundle so users can rebuild it.
- D: ship Bun as a separate, replaceable file.
- E: stop using Bun.

Our recommendation is **C, publish the bundle**. It meets all four conditions for about a day of work and almost no upkeep, exposes nothing that isn't already in the binary, and keeps anfra-node on Bun. If publishing the bundle is a concern, **B, ship the LGPL's text**, is a cheap step up from today. D and E only make sense if Bun itself becomes a problem.

If you choose C, one more answer is needed from you: do the terms anfra-node ships under allow changing it for one's own use, and reverse engineering to debug that? anfra itself is Apache-2.0, which allows both; whether that covers anfra-node, whose source is closed, is for you to confirm.

## Why, in detail

### Each repo writes its own

The other way, anfra reading each sidecar's source at its pinned tag and listing it itself, was faster to start but less correct: it guesses what the build did (which app, which OS, which DuckDB), and when canal changes its build, anfra's list stays green but goes wrong. Written in the build job, a sidecar's list is what's in its binary, and a sidecar release without it fails anfra's release, by name, as a missing binary does.

### Lists of packages, and what's in the binary

`pnpm licenses list` for `@holistics/anfra-node...` covers anfra-node and the workspace packages it uses; without the `...`, the dependencies of those packages are missing (`js-sha256`, through `@holistics/amql`). It lists everything the install put in place, more than the binary holds, never less. The bundle's own list would be too few: `@holistics/date-parser` ships a prebuilt dist that already holds chrono and strftime, which Bun never sees as packages (checked on anfra-node v0.22.0's unminified binary).

### chrono

`@holistics/chrono` is a fork of [wanasit/chrono](https://github.com/wanasit/chrono) v1.4.8, MIT, made in 2024 on holistics-core's `chore/holistics-chrono` branch (holistics/holistics-core#1255, closed unmerged) and published as 1.4.8 without the original's `LICENSE.txt` or license field. It's in anfra-node's binary, through `@holistics/date-parser`, which amql's date parsing uses. Its notice is the original's `LICENSE.txt`, fetched from `wanasit/chrono` at the fork's version. The branch now has the license back (commit `b2d410ad0a`, unpublished); if a 1.4.9 with it is ever published, pnpm finds the license itself, and the fork entry can go.

### Not in this work

- canal's `.licensed.yml` allows `lgpl-3.0`, under "weak copyleft, OK for use without modification" (holistics/canal#87). No module uses it, and in a Go binary an LGPL module is always statically linked, which triggers LGPL's rebuild condition. Worth removing, in canal.
