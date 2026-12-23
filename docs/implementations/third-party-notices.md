# Implementation: third-party notices

Every anfra release, on Linux, macOS and Windows, carries the license notices of everything built into it, and `anfra licenses` prints them: a line for each project, then each one's license in full.

The work spans three repos, because anfra embeds two sidecars built elsewhere: anfra-canal (holistics/canal) and anfra-node (holistics/holistics-core). This doc says how the notices are made, what was decided and why, and where each piece stands.

## Why

anfra's binary holds other projects' code: Go modules, the npm packages and fonts of its pages, DuckDB and its libraries inside anfra-canal, and Bun inside anfra-node. Most of their licenses (MIT, BSD, Apache-2.0) let anyone pass the code on, on one condition: their notice goes with every copy. No release carried them before this work. A company's legal review asks for them, and a copyright holder can ask us to stop shipping their code without them.

## How it works

Each repo writes the notices for what it builds, in the job that builds it, so the list matches what ships. anfra joins them:

```text
canal release      ──► anfra-canal-<target>-NOTICES.txt  (one per target)
anfra-node release ──► anfra-node-NOTICES.txt            (the same for every target)
                       anfra-node.js                     (anfra-node's JavaScript, for the LGPL)
                            │ anfra's release downloads them with the binaries
                            ▼
scripts/notices.sh <target> ──► anfra's own notices, then the two files as they are,
                            │   into internal/licenses/files/THIRD_PARTY_NOTICES.txt
                            ▼
go build ──► embedded in the binary ──► `anfra licenses` prints it
anfra-node.js ──► published on anfra's release, next to the binaries
```

- **Each file** has a title line (`anfra-canal 1.3.0 (linux-x64) third-party notices`), a summary line per project (`name (version) - license - url`), then each project's full license under a banner. All three repos write this format, so anfra joins the files by putting one after another.
- **The lists come from tools:** `go-licenses` for Go modules (anfra, canal) and `pnpm licenses list` for npm packages (anfra's pages and SDK, anfra-node). Our scripts only decide what goes in and lay it out.
- **What no tool can see is fetched** from its project's repo, at the version built in: DuckDB's licenses, the MinGW-w64 runtime's notice on Windows, Bun's license, the LGPL's texts, and chrono's license.
- **A build without notices** (from source, or `make build`) embeds none, and `anfra licenses` says so.

## Decisions

| Topic | Decision | Why |
|---|---|---|
| Who writes the notices | Each repo, in its build job. anfra joins them | Only a build knows what's inside it: which app, which OS, which DuckDB. If anfra read the sidecars' source instead, its list would guess, and go wrong quietly when a sidecar's build changed |
| How users see them | Embedded in the binary and printed by `anfra licenses`, on every OS | Linux and macOS ship a bare `.gz`, which can't hold a second file, and a file next to the binary gets lost. GitHub CLI does the same (`gh licenses`) |
| What goes in | Each project's own license and NOTICE files, as they are | A summary would mean judging what each license allows, and one wrong call is a breach |
| Texts no tool can see | Fetched when the notices are written, from each project's repo at the version built in | Nothing to update by hand when a version changes. A release then needs GitHub to answer. If it doesn't, the build fails, so a release never ships without notices |
| DuckDB (canal) | Its own `LICENSE`, and every license file in its `third_party` folders, its extensions' included, but `catch` and `imdb`, which only its tests use. One GitHub API call lists them | These are the libraries DuckDB builds in. The rule works for DuckDB 1.5 and 2.0 alike. Licenses written inside DuckDB's own source files, outside these folders, are left out for now |
| MinGW-w64 (canal, Windows only) | The runtime's notice, at the version in `MINGW_URL` (its `rt_vN`) | The Windows build links MinGW-w64's runtime into `anfra-canal.exe`, and the runtime's notice asks to go with it. Linux and macOS don't use MinGW |
| npm packages (anfra-node) | `pnpm licenses list --prod` for `@holistics/anfra-node...`. A package with no license file gets its `package.json`'s license, by SPDX id, and its author | The `...` adds the dependencies of the workspace packages anfra-node uses (`js-sha256`). The list holds more than the binary, never less. The bundle's own list would miss code inside prebuilt packages: `@holistics/date-parser` holds chrono and strftime |
| Packages left out | Holistics' own (`@holistics/*`), and ag-grid's, which `@holistics/design-system` brings but anfra-node never imports | Checked: ag-grid isn't in the binary |
| chrono | `@holistics/chrono` is listed as wanasit/chrono, with that project's `LICENSE.txt` fetched at the fork's version (v1.4.8) | It's a fork of MIT code that dropped the license, and it's in the binary. A Holistics name doesn't make the code Holistics' |
| License checks | On PRs, anfra's `dependency-review` job and canal's `licensed` check (now also covering `app/anfra-canal`). For anfra-node, its release: `notices.mjs` refuses a license outside anfra's list | holistics-core's own `licensed` check allows MPL-2.0 and LGPL-3.0, which are fine on Holistics' servers but not in a binary anyone downloads, and it can't check anfra-node's packages alone. So anfra-node's stricter list applies when its notices are written: a bad license is caught at release instead of on its PR, which is rare enough not to need a PR check of its own |
| Size | Not compressed: about 3.2 MB of text, 1% of the binary | Not worth the code to shrink |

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
| anfra-canal's notices: Go modules, DuckDB's licenses, MinGW-w64 on Windows | holistics/canal#146 | Draft. Tested locally for DuckDB 1.5.6, and for 2.0.1 with holistics/canal#150's dependencies. Its release workflow hasn't run since the switch to fetching. 4 Query test jobs fail there, as on other canal branches, because of the cloud warehouses' credentials |
| anfra-node's notices | holistics/holistics-core#3411 | Draft. Its release workflow passed on the branch |
| anfra-node's terms, the LGPL texts, the rebuild steps, `anfra-node.js` | holistics/holistics-core#3411 | Draft. The release workflow passed with `anfra-node.js` and its rebuild check. Fetching the LGPL texts is tested locally, not yet in CI |
| anfra's own notices, `anfra licenses`, `ANFRA_NODE_BIN` | holistics/anfra#239 | Done, with tests |
| The release embeds the notices and publishes `anfra-node.js` (`build_release.yml`) | holistics/anfra#239 | Written. Runs once `manifest.yml` pins sidecar releases that ship the files |
| `anfra licenses` in the docs site's CLI reference | holistics/anfra-docs#86 | Draft, to merge with the release |

## Keeping it working

The notices are generated, so most changes need nothing. What needs a person is what no tool sees.

| When you | Then |
|---|---|
| Add, remove or bump a Go module or npm package | Nothing. A license outside the allowed lists fails the PR (anfra, canal, anfra-node) |
| Bump DuckDB in canal | Nothing. Its licenses are fetched at the version `go.mod`'s `duckdb-go-bindings` names |
| Change canal's MinGW toolchain (`MINGW_URL`) | Nothing. The runtime's notice is fetched at its version |
| Bump Bun in anfra-node's workflow (`bun-version`) | Nothing, unless Bun's license names an LGPL version other than 2.0 or 2.1. Then `notices.mjs` fails and says so |
| Add a C library to canal through cgo | Check its license is in the notices. `go-licenses` sees Go modules, not C code a module doesn't carry the license of |
| Add a fork of someone's code under `@holistics/` | Add it to `forks` in anfra-node's `notices.mjs`, with the original's license URL |
| See a package in pnpm's list that isn't in the binary, with a license that can't ship | Add it to `notShipped` in `notices.mjs`, saying why |
| Make the Rust AML engine anfra-node's default | Revisit leaving its add-ons out of `anfra-node.js`, because a rebuild without them would no longer work like the release |

