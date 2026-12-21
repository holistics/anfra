# Tasks: third-party notices and `anfra licenses`

Plan: [plan.md](plan.md). Run Go with `GOMAXPROCS=4 GOFLAGS=-p=2`, one check at
a time. Ask before pushing, opening a PR, running a workflow, or releasing.

## Phase 1: canal

## Task 1: Check what the Windows binary links

**Description:** Find out whether `anfra-canal-windows-x64.exe` has the
MinGW-w64 runtime (winpthreads, the C runtime's start-up code) linked in, and
whether the toolchain archive the workflow downloads carries its license
files. Decides the Windows-only section of canal's notices.

**Acceptance criteria:**
- [x] The DLLs the binary imports are listed (`objdump -p`), from the
      `anfra-canal-v1.3.0` release asset.
- [x] The answer, and where the license text comes from, is written into
      canal-notices.md.

**Verification:**
- [x] Manual check: the import list shows no `libwinpthread-1.dll` /
      `libstdc++-6.dll` (linked in) or shows them (not linked in).

**Dependencies:** None

**Files likely touched:** `canal-notices.md`

**Estimated scope:** XS

## Task 2: Write anfra-canal's notices for one target, locally

**Description:** In canal: pin go-licenses, write the templates, DuckDB's
fixed text and `scripts/notices.sh`, and produce `linux-x64`'s file locally.

**Acceptance criteria:**
- [x] `scripts/notices.sh anfra-canal linux-x64 0.0.0 /tmp/n.txt` writes the
      shared format, with a line per module `go list -deps ./app/anfra-canal`
      reports outside the standard library and `h_canal`, and DuckDB's section.
- [x] It fails on a DuckDB version mismatch, naming both versions.
- [x] It fails on a module whose license it can't find.

**Verification:**
- [x] Manual check: the three points above, run locally.
- [ ] `shellcheck scripts/notices.sh` passes (not installed here: `bash -n` only).

**Dependencies:** Task 1 (for the Windows section only; Linux can start first)

**Files likely touched:**
- `tools/go.mod`, `tools/go.sum`
- `scripts/notices.sh`
- `scripts/notices/duckdb.txt`, `scripts/notices/report.tmpl`, `scripts/notices/texts.tmpl`

**Estimated scope:** M

## Task 3: Write them in the release, for every target, and check anfra-canal's licenses

**Description:** Run the script in `build_and_release_binaries.yml`'s build
step for anfra-canal, so the file lands in `release/`; add `app/anfra-canal`
to `.licensed.yml`.

**Acceptance criteria:**
- [x] A `workflow_dispatch` run on the branch, `release` off, gives each of
      the five targets' artifacts its `-NOTICES.txt`.
- [x] canal-query's and canal-lake's builds are unchanged.
- [ ] The PR's license check lists `Anfra Canal` and passes (runs when go.mod or .licensed.yml changes).

**Verification:**
- [ ] The workflow run (ask first), and the PR's `license-check.yml` run.
- [ ] commitlint on the branch's commits.

**Dependencies:** Task 2

**Files likely touched:**
- `.github/workflows/build_and_release_binaries.yml`
- `.licensed.yml`

**Estimated scope:** S

### Checkpoint: canal
- [ ] PR reviewed and merged; anfra-canal release cut (ask first)

## Phase 2: holistics-core

## Task 4: Check what `pnpm licenses` reports for anfra-node

**Description:** Run `pnpm licenses list --prod --json --filter
@holistics/anfra-node` after the install, and confirm it lists packages of
workspace packages and how `@holistics/*` packages appear.

**Acceptance criteria:**
- [x] `js-sha256` (through `@holistics/amql`) is listed, or the script's
      approach is changed in node-notices.md before task 5.
- [x] How to leave out `@holistics/*` is known.

**Verification:**
- [x] Manual check of the JSON.

**Dependencies:** None

**Files likely touched:** `node-notices.md` (only if the approach changes)

**Estimated scope:** XS

## Task 5: Write anfra-node's notices, locally

**Description:** Write `bun.txt` (Bun v1.4.4's `LICENSE.md`, then
JavaScriptCore's and tinycc's LGPL texts), `scripts/notices.sh` and the
`notices` package script; produce the file locally.

**Acceptance criteria:**
- [x] The file has a line for each direct dependency outside `@holistics/*`,
      for `js-sha256`, no `@holistics/` line, and Bun's section with both
      LGPL texts.
- [x] It fails on a Bun version mismatch, naming both versions.
- [x] It fails on a package with no license; one with no license file gets
      its license's SPDX id and author.

**Verification:**
- [x] Manual check: the three points above, run locally.
- [x] `node scripts/notices.mjs` runs (a Node script: no shellcheck).

**Dependencies:** Task 4

**Files likely touched:**
- `apps/anfra-node/scripts/notices.sh`
- `apps/anfra-node/scripts/notices/bun.txt`
- `apps/anfra-node/package.json`

**Estimated scope:** S

## Task 6: Write them in the release

**Description:** Run the script in `anfra_node_build_release.yml`'s linux-x64
build job, upload the file as its own artifact, and add a patch changeset.

**Acceptance criteria:**
- [x] A run on the branch, `release` off, gives one `anfra-node-notices`
      artifact holding `anfra-node-NOTICES.txt`.
- [x] The binaries' artifacts and the `docker` job are unchanged.
- [x] A patch changeset is added (ask first: merging it starts a release).

**Verification:**
- [ ] The workflow run (ask first).
- [ ] commitlint on the branch's commits, by its exit code.

**Dependencies:** Task 5

**Files likely touched:**
- `.github/workflows/anfra_node_build_release.yml`
- `.changeset/<name>.md`

**Estimated scope:** S

### Checkpoint: holistics-core
- [ ] PR reviewed and merged; anfra-node release cut (ask first)

## Phase 3: anfra

## Task 7: Write anfra's own notices

**Description:** Pin go-licenses in `tools/go.mod`; write
`scripts/notices.sh <target> <version> <sidecars dir> <out>`: anfra's Go
modules for the target, its web JS and fonts, in the shared format, then the
sidecars' files appended. No allowed list: `dependency-review` checks
licenses on the PR.

**Acceptance criteria:**
- [x] For `linux-x64` and `windows-x64`, with two sample sidecar files, it
      writes the three titles in order; anfra's part has `golang.org/x/sys`,
      `vue` and the Inter font, and no `@holistics/` or
      `github.com/holistics/anfra` line.
- [x] It fails naming a missing sidecar file; a package with no license
      file gets its license's SPDX id and author.

**Verification:**
- [x] Manual check: the two points above.
- [ ] `shellcheck scripts/notices.sh` passes (not installed here: `bash -n` only).

**Dependencies:** None

**Files likely touched:**
- `tools/go.mod`, `tools/go.sum`
- `scripts/notices.sh`, `scripts/notices/report.tmpl`, `scripts/notices/texts.tmpl`

**Estimated scope:** M

## Task 8: Add `anfra licenses`

**Description:** `internal/notices` (the shared file and the
`embed_sidecar`-only embed) and the `anfra licenses` command, with the test
for a build without notices.

**Acceptance criteria:**
- [x] A development build's `anfra licenses` fails with "this anfra was built
      without its third-party notices; a released anfra has them".
- [x] With a notices file in place and `-tags embed_sidecar`, it prints the
      file.
- [x] `THIRD_PARTY_NOTICES.txt` under `internal/notices/` is git-ignored.

**Verification:**
- [x] `GOMAXPROCS=4 GOFLAGS=-p=2 go test ./cmd/anfra ./internal/notices`
- [x] Manual check: a local `-tags embed_sidecar` build with a sample file.

**Dependencies:** None

**Files likely touched:**
- `internal/notices/notices.go`, `internal/notices/notices_release.go`
- `cmd/anfra/licenses.go`, `cmd/anfra/main.go`, a test in `cmd/anfra`
- `.gitignore`

**Estimated scope:** M

### Checkpoint: anfra's own part
- [ ] The changed packages' tests and lint, and `shellcheck`, pass; review
      before the release work

## Task 9: Join the sidecars' notices in the release

**Description:** Pin the sidecar releases that ship notices; in
`build_release.yml`, download canal's five notices files and anfra-node's
one, check them, and run the script per target before each `go build`.

**Acceptance criteria:**
- [ ] The release workflow's missing-files check names the six notices files.
- [ ] The script, run locally on the pinned releases' files, writes each
      target's notices.

**Verification:**
- [ ] Manual check: the script locally, with the pinned releases downloaded.

**Dependencies:** Tasks 3, 6, 7, 8; holistics/anfra#172 merged

**Files likely touched:**
- `manifest.yml`
- `.github/workflows/build_release.yml`

**Estimated scope:** S

## Task 10: Update the docs

**Description:** `release.md`'s build step and `windows.md`'s notice decision
and Licenses section say the notices are embedded and printed by
`anfra licenses`, instead of "a follow-up". (#172 already removed the
backlog item.)

**Acceptance criteria:**
- [ ] No doc says the notices are still to come.

**Verification:**
- [ ] `git grep -n "follow-up" docs/designs/release.md docs/implementations/windows.md` finds no notices line.

**Dependencies:** Task 9

**Files likely touched:**
- `docs/designs/release.md`
- `docs/implementations/windows.md`

**Estimated scope:** XS

## Task 11: Dry-run the release; check `anfra licenses` on Linux and Windows

**Description:** Run the release workflow on the branch without publishing,
then run `anfra licenses` from the built Linux binary and from the Windows
zip.

**Acceptance criteria:**
- [ ] Every target builds.
- [ ] `anfra licenses` prints anfra's, anfra-canal's and anfra-node's
      sections on Linux and on Windows.

**Verification:**
- [ ] The workflow run (ask first).
- [ ] Manual check on Windows, with `ANFRA_NO_UPDATE_NOTIFIER=1`, after
      checking free memory; no anfra process left after.

**Dependencies:** Tasks 9, 10

**Files likely touched:** none

**Estimated scope:** S
