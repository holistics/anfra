# Implementation: third-party notices

Every anfra release, on Linux, macOS and Windows, carries the license notices of everything built into it, and `anfra licenses` prints them: a line for each project, then each one's license in full.

The work spans three repos, because anfra embeds two sidecars built elsewhere: anfra-canal (holistics/canal) and anfra-node (holistics/holistics-core). This doc says how the notices are made, what was decided and why, and where each piece stands.

## Why

anfra's binary holds other projects' code: Go modules, the npm packages and fonts of its pages, DuckDB and its libraries inside anfra-canal, and Bun inside anfra-node. Most of their licenses (MIT, BSD, Apache-2.0) let anyone pass the code on, on one condition: their notice goes with every copy. No release carried them before this work. A company's legal review asks for them, and a copyright holder can ask us to stop shipping their code without them.

## How it works

Each repo commits the notices for what it builds, so a change in them shows in the pull request that causes it. The developer regenerates them with `pnpm notices:generate`, the same command in all three repos, and each repo's CI checks they're current (`pnpm notices:check`). anfra copies the sidecars' folders at the tags it pins:

```text
holistics/canal          pnpm notices:generate ──► third_party_notices/                  (every target)
holistics/holistics-core pnpm notices:generate ──► apps/anfra-node/third_party_notices/
holistics/anfra          pnpm notices:generate ──► third_party_notices/anfra/            (anfra's own)
                                    and third_party_notices/anfra-canal/, anfra-node/, copied
                                    from those repos at the tags manifest.yml pins
                            ▼
anfra's release ──► scripts/join-notices.sh <target>: a title, then each folder,
                    into internal/licenses/files/THIRD_PARTY_NOTICES.txt
                            ▼
go build ──► embedded in the binary ──► `anfra licenses` prints it
anfra-node release ──► anfra-node.js ──► published on anfra's release, next to the binaries
```

- **Each folder** has an `index.txt`, a line per project (`name (version) - license - url`, and canal's `only on <targets>`; anfra-node's starts with its terms and the rebuild steps), and a folder per project with its license and NOTICE files as they are: `winston/LICENSE`, `github.com/spf13/cobra/LICENSE`, `duckdb/third_party/fmt/LICENSE`. The folder has no version in its name, so a bump that keeps the license changes one line of `index.txt`. Versions of a package with different licenses get a folder each under it (`glob/7.2.3/`). anfra adds a `VERSION` file to each sidecar's copy, naming the tag it was copied at.
- **The joined file** that `anfra licenses` prints is each folder's `index.txt`, then each license file under a line naming its path (`anfra-node/winston/LICENSE`). It exists only in the release.
- **The lists come from tools:** `go-licenses` for Go modules (anfra, canal), which follows each target's build, and `pnpm licenses list` for npm packages (anfra's pages and SDK, anfra-node). Our scripts only decide what goes in and lay it out.
- **What no tool can see is fetched** from its project's repo, at the version built in: DuckDB's licenses, the MinGW-w64 runtime's notice on Windows, Bun's license, the LGPL's texts, and chrono's license.
- **A build without notices** (from source, or `make build`) embeds none, and `anfra licenses` says so.

## Decisions

| Topic | Decision | Why |
|---|---|---|
| Who writes the notices | Each repo, for what it builds, committed. anfra copies the sidecars' at its pins, and its release joins them | Only a repo's own build settings say what's inside its binary. Committed, a change shows in the pull request that causes it |
| How users see them | Embedded in the binary and printed by `anfra licenses`, on every OS | Linux and macOS ship a bare `.gz`, which can't hold a second file, and a file next to the binary gets lost. GitHub CLI does the same (`gh licenses`) |
| How they're kept current | The developer runs `pnpm notices:generate` and commits what changed, on a pull request that changes dependencies (or, in anfra, a sidecar's pin). CI runs `pnpm notices:check` on those pull requests and fails, saying what to run, if they're stale. It's part of the check each repo requires to merge (anfra's `ci_passed`, canal's `test_passed`, holistics-core's CircleCI `ci_passed`), so stale notices can't merge; other pull requests skip it. In holistics-core it runs when `apps/anfra-node/` or `pnpm-lock.yaml` changes, since anfra-node's notices list the dependencies of the workspace packages it uses too, and the JS package tests wait for it, so a stale file fails the pipeline before they run. A dependency change outside anfra-node's packages runs it, and it passes. The output is the same on every machine: Go's version is read from `go.mod`, Bun's from `.bun-version` | The way anfra already handles generated files (the OpenAPI contract, sqlc's code), and Kubernetes its dependencies' licenses. The other way, CI committing the notices to the pull request, needs a token that can write in pull request workflows, and a GitHub App so the checks run again on its commit (with the workflow's own token, GitHub holds them for a maintainer's approval). It adds a bot commit to every dependency pull request, rejects the developer's next push until they pull it, and can't push to a fork's branch. GitHub CLI dropped the developer-runs way because of Dependabot's many pull requests; none of our repos has a dependency bot |
| What goes in | Each project's own license and NOTICE files, as they are | A summary would mean judging what each license allows, and one wrong call is a breach |
| Layout | A folder per project, without its version, and an `index.txt` listing them, as Kubernetes does (`LICENSES/vendor/`) | One file of 25,000 lines was too large for GitHub to show in a diff, and hard for a person or an agent to read. A folder per project is read one project at a time, and a dependency bump changes one line |
| Which packages | Those declared as real dependencies (`dependencies`), of anfra-node and of the workspace packages it depends on (`--filter-prod`), and of anfra's pages and SDK. A package with only type declarations (`@types/*`, `csstype`) is left out | What ships, and not the dev tools: following dev dependencies brought 400 packages anfra-node doesn't hold (design-system, Vue, ag-grid, through amql's dev tools). A few listed packages still don't ship (14 in anfra-node, about 30 in anfra's pages, such as Vue's compilers), found by comparing with the real builds. They stay: a list of exceptions would fail silently if a later version started shipping one. Reading the builds instead misses code inside prebuilt files (glob's, aml-std's) and the pages' CSS |
| Texts no tool can see | Fetched when the notices are written, from each project's repo at the version built in | Nothing to update by hand when a version changes. A release then needs GitHub to answer. If it doesn't, the build fails, so a release never ships without notices |
| DuckDB (canal) | Its own `LICENSE`, and every license file in its `third_party` folders, its extensions' included, but `catch` and `imdb`, which only its tests use. One GitHub API call lists them | These are the libraries DuckDB builds in. The rule works for DuckDB 1.5 and 2.0 alike. Licenses written inside DuckDB's own source files, outside these folders, are left out for now |
| canal's targets | One folder for all five targets: the modules any of them builds in, a module only some build in marked `only on <targets>` in `index.txt`, plus MinGW-w64's runtime notice, only on Windows | Simpler to review and to ship than one per target. A notice for code a target doesn't hold does no harm |
| MinGW-w64 (canal, Windows only) | The runtime's notice, at the version in `MINGW_URL` (its `rt_vN`) | The Windows build links MinGW-w64's runtime into `anfra-canal.exe`, and the runtime's notice asks to go with it. Linux and macOS don't use MinGW |
| npm packages (anfra-node) | `pnpm licenses list --prod` for `@holistics/anfra-node...`, with `--filter-prod`. A package with no license file gets its `package.json`'s license, by SPDX id, and its author | The workspace packages' Vite builds copy in what they import, so a workspace package importing a package outside its dependencies would hold code the list misses. Checked: none does (aml-std's `glob` is only in a build script, custom-chart-template-parser's `vega-lite` is a type import). The bundle's own list would miss code inside prebuilt packages: `@holistics/date-parser` holds chrono and strftime |
| Packages left out | Holistics' own (`@holistics/*`), but forks of others' code | Holistics' code needs no third-party notice |
| chrono | `@holistics/chrono` is listed as wanasit/chrono, with that project's `LICENSE.txt` fetched at the fork's version (v1.4.8) | It's a fork of MIT code that dropped the license, and it's in the binary. A Holistics name doesn't make the code Holistics' |
| License checks on PRs | anfra's `dependency-review` job, canal's `licensed` check (now also covering `app/anfra-canal`), and, for anfra-node, its notices check in CircleCI: `notices.mjs` refuses a license outside anfra's list | A license that can't ship must be stopped before it merges, or it has to be reverted. holistics-core's own `licensed` check allows MPL-2.0 and LGPL-3.0, which are fine on Holistics' servers but not in a binary anyone downloads, and it can't check anfra-node's packages alone |
| Licences that don't match their label | Accepted as a risk. Go modules have no label: `go-licenses` names each licence from its file's text, matching it against 266 known texts at 80% confidence. So a different licence's text is caught (a GPL-3.0 text, in a module whose code says MIT, is named GPL-3.0), but a standard licence with a few words changed isn't (MIT with a non-commercial sentence added is still named MIT). npm packages' licences are read from their label (`"license"` in `package.json`), and their texts are copied as they are, unchecked. Code copied into a package without its licence text isn't detected anywhere | It's rare: Socket found 19 of the 12,180 most-used npm packages labelled MIT (0.16%) shipping another licence's text, and a ScanCode scan of anfra-node's 139 packages found only harmless differences (2026-12). If one slips through, we shipped the author's own label and text in good faith, and can replace the package: owners usually send a notice and ask for a fix, as GPL-3.0's 30-day cure and the GPL Cooperation Commitment for GPL-2.0 expect. Checking every text with a scanner that scores each match (ScanCode before each release), which would flag a changed licence, or finding copied code (SCANOSS, Black Duck) costs more than the risk for now. OpenChain (ISO/IEC 5230) asks for a documented way to handle this, not for zero risk |
| Size | Not compressed: about 2.5 MB of text joined, 1% of the binary | Not worth the code to shrink |

## anfra-node: the LGPL and its own terms

Decided by Holistics on 2026-12-22. This is the engineering team's reading of the licenses, not legal advice.

**The problem.** anfra-node is Holistics' modeling and query engine (the AML compiler, the AQL engine and SQL generation), closed source. `bun build --compile` attaches its JavaScript to a copy of the whole Bun program, and Bun contains libraries under the GNU LGPL: JavaScriptCore, the engine that runs anfra-node, and tinycc. Anyone can download anfra-node inside anfra's releases. The LGPL lets closed software ship such a library on four conditions ([LGPL-2.1](https://www.gnu.org/licenses/old-licenses/lgpl-2.1.html), section 6), and they bind whoever distributes it, which is us:

| # | Condition | How anfra-node meets it |
|---|---|---|
| 1 | Say the library is used, under the LGPL | Bun's license, in anfra-node's notices, names the libraries |
| 2 | Include the LGPL's text | The LGPL's text for each version Bun's license names (2.0 and 2.1), fetched from SPDX's license list at a fixed release (gnu.org refuses Node's downloads) |
| 3 | Give the library's source | Bun's license points to its source |
| 4 | Let users rebuild the program with their own version of the library, and allow it in our terms | `anfra-node.js` on each anfra release, the rebuild steps at the top of anfra-node's notices, `ANFRA_NODE_BIN` honoured by a release, and the permission in anfra-node's terms |

**What we chose.** Publishing anfra-node's compiled JavaScript was the cheapest way to meet condition 4. The other options were a written offer to send it on request (keeping every release's code for three years), shipping Bun as a separate replaceable file (days of work), or dropping Bun (weeks). The Bun-compiled projects we found stop at conditions 1 to 3, and Bun itself gives no answer for compiled programs ([oven-sh/bun#25931](https://github.com/oven-sh/bun/issues/25931)). The cost is that anyone can download anfra-node's minified JavaScript. It was already inside every binary, but harder to get at.

**How it works:**

- **`anfra-node.js`** is built next to the binary, by the same script with the same flags (`build-sidecar.sh`, `BUNDLE=1`). The binary itself is built as before. We don't compile the binary from the published file, because that drops the Rust AML engine's add-on, and the LGPL asks for a file that rebuilds anfra-node, not for the binary's exact bytes. In anfra-node's release workflow, a stock Bun compiles the file alone, and the result must run.
- **The Rust AML engine's add-ons are left out of `anfra-node.js`,** so a rebuilt anfra-node runs the default AML engine. The add-on talks to Bun through Node-API, a fixed interface, not to JavaScriptCore, so it needs no relinking. Publishing it couldn't be undone, and adding it later is small.
- **The notices don't name the LGPL libraries themselves.** They point to Bun's license, fetched at the version built in, so a Bun upgrade needs no change to them.
- **`ANFRA_NODE_BIN`** now wins over the embedded anfra-node, in a release too (`internal/sidecar/binary.go`), so a user's rebuild can replace it.

**anfra-node's own terms.** anfra-node had none, inside releases whose only stated license is anfra's Apache-2.0. That could be read as letting anyone copy Holistics' engines, and it left out the permission the LGPL asks of the terms. anfra-node's `LICENSE` now says it may be used only as part of anfra and redistributed only inside unmodified anfra releases, and that modifying it for one's own use, and reverse engineering to debug that, are allowed. Forbidding all redistribution would break Docker images and mirrors of anfra, and Apache-2.0 would give the engines away.

## Status

| Piece | Where | State |
|---|---|---|
| anfra-canal's committed notices (Go modules, DuckDB's licenses, MinGW-w64 on Windows), `pnpm notices:generate`, and the notices check in `test_passed` | holistics/canal#146 | Draft. `pnpm notices:check` reproduces the committed folder. Tested locally for DuckDB 1.5.6, and for 2.0.1 with holistics/canal#150's dependencies. 3 Query test jobs fail there, as on other canal branches, because of the cloud warehouses' credentials |
| anfra-node's committed notices, `pnpm notices:generate`, and the notices check in CircleCI's `ci_passed` | holistics/holistics-core#3411 | Draft. Tested on a test PR: a dependency change outside anfra-node's packages ran the check and passed. Locally, an anfra-node upgrade without regenerating fails it, and regenerated changes one line of `index.txt` per package |
| anfra-node's terms, the LGPL texts, the rebuild steps, `anfra-node.js` | holistics/holistics-core#3411 | Draft. anfra-node's release workflow passed with `anfra-node.js` and its rebuild check |
| anfra's committed notices, `pnpm notices:generate`, the notices check in `ci_passed`, the release joining the notices (`scripts/join-notices.sh`), `anfra licenses`, `ANFRA_NODE_BIN` | holistics/anfra#239 | Draft. Its notices check fails until `manifest.yml` pins sidecar releases tagged after their folders are committed: today's pins have none to copy. Copying a folder at a tag was tested on Kubernetes' license folder, and joining with local copies of the sidecars' folders |
| `anfra licenses` in the docs site's CLI reference | holistics/anfra-docs#86 | Draft, to merge with the release |

## Keeping it working

The notices are generated, so most changes need nothing. What needs a person is what no tool sees.

| When you | Then |
|---|---|
| Add, remove or bump a Go module or npm package | Run `pnpm notices:generate`, and commit what it changed. CI's `pnpm notices:check` fails until you do. A license outside the allowed lists fails the pull request (anfra, canal, anfra-node) |
| Pin a new sidecar release in `manifest.yml` | Run `pnpm notices:generate` in anfra, which copies that release's folder from its repo (`gh` signed in with access to it), downloading only the files that changed, and commit it. The release fails if a folder's `VERSION` isn't the pin |
| Add a package whose code ends up in what ships, CSS and fonts included | Declare it in `dependencies`, not `devDependencies`, or the notices miss it: `tailwindcss` and `tw-animate-css` moved for this, since their CSS is in anfra's pages |
| Bump DuckDB in canal | Run `pnpm notices:generate` in canal, and commit: its licenses are fetched at the version `go.mod`'s `duckdb-go-bindings` names |
| Change canal's MinGW toolchain (`MINGW_URL`) | Run `pnpm notices:generate` in canal, and commit: the runtime's notice is fetched at its version |
| Bump Bun (`apps/anfra-node/.bun-version` in holistics-core) | Run `pnpm notices:generate` there, and commit. It fails if Bun's license names an LGPL version other than 2.0 or 2.1 |
| Add a C library to canal through cgo | Check its license is in the notices. `go-licenses` sees Go modules, not C code a module doesn't carry the license of |
| Add a fork of someone's code under `@holistics/` | Add it to `forks` in anfra-node's `notices.mjs`, with the original's license URL |
| Make the Rust AML engine anfra-node's default | Revisit leaving its add-ons out of `anfra-node.js`, because a rebuild without them would no longer work like the release |
| Get a notice from a copyright holder about their licence | Answer quickly, and involve a lawyer. Replace the package, or meet its licence (a missing notice: add it), and release the fix. Agree with the owner what to do about the releases already out, and keep a record of what was done and when |

