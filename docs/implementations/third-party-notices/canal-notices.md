# Spec: canal-notices

Module of [README.md](README.md). Repo: holistics/canal.

## Objective

Each `anfra-canal-v*` release ships, next to each binary, a notices file that
lists the license of every third-party part built into that binary, with the
full license texts. anfra downloads these files with the binaries and joins
them into what `anfra licenses` prints (`anfra-licenses`).

What's inside anfra-canal, so what the file must cover:

| Part | Where it's inside | Source of the notice |
|---|---|---|
| canal's Go modules (drivers, Arrow, gRPC, …) and Go itself | every target | `go-licenses`, run in the build job, with the build's tags |
| ODPI-C, inside godror | every target | godror's `LICENSE.md`, which already includes ODPI-C's notice: nothing extra |
| DuckDB and its built-in libraries (brotli, ICU, re2, zstd, …) | linked in on Linux and macOS (`duckdb-go-bindings`); `duckdb.dll` on Windows | a fixed text, committed |
| MinGW-w64 runtime (the C runtime's start-up code) | Windows only: linked into `anfra-canal-windows-x64.exe` (checked 2026-12-21, below) | a fixed text, committed: mingw-w64's `COPYING.MinGW-w64-runtime.txt` |

Success:

- Every target in an anfra-canal release has its notices file.
- A Go module added to or removed from anfra-canal changes the file with no
  one editing it.
- Bumping DuckDB without updating its notice fails the build.
- canal's license check (`license-check.yml`, with `.licensed.yml`) also
  covers `app/anfra-canal`, so a module only anfra-canal uses can't bring in a
  license outside the allowed list.

## The notices file

The format every sidecar writes and anfra reads.

- **Name:** the sidecar's name, its target if the file is per target, then
  `-NOTICES.txt`. anfra-canal's are per target, since a Windows binary holds
  parts a Linux one doesn't: `anfra-canal-linux-x64-NOTICES.txt`,
  `anfra-canal-windows-x64-NOTICES.txt`. anfra-node's is one for every
  target: `anfra-node-NOTICES.txt`.
- **Encoding:** UTF-8, LF line breaks.
- **Content,** in this order:

```
anfra-canal 1.3.0 (linux-x64) third-party notices
=================================================

cloud.google.com/go/bigquery (v1.74.0) - Apache-2.0 - https://github.com/googleapis/google-cloud-go/blob/bigquery/v1.74.0/bigquery/LICENSE
DuckDB (v1.5.6) - MIT - https://github.com/duckdb/duckdb/blob/v1.5.6/LICENSE
...

================================================================================
cloud.google.com/go/bigquery
================================================================================

<the full LICENSE, and NOTICE if the module has one>

================================================================================
DuckDB
================================================================================

<DuckDB's fixed text>
...
```

  1. A title line: the component, its version, and its target for a file
     per target.
  2. A summary: one line per part, `name (version) - license - url`, the
     format `go-licenses report` writes with GitHub CLI's template.
  3. Each part's full texts, under a banner of `=` lines and its name.

anfra joins files by putting them one after another, so a file must not
depend on what comes before or after it.

## Tech stack

- Go 1.26.10 (`go.mod`), cgo with DuckDB, built natively per target.
- `github.com/google/go-licenses/v2` v2.0.1, pinned with a `tool` line in
  `tools/go.mod`, as golangci-lint is.
- Bash, for the script.
- The release workflow `.github/workflows/build_and_release_binaries.yml`.

## Commands

```sh
# Write one target's notices, in the build job, after `go build`
# (same env: GOOS/GOARCH of the runner, the build's -tags, CC on Windows):
scripts/notices.sh anfra-canal linux-x64 1.3.0 release/anfra-canal-linux-x64-NOTICES.txt

# Check the script locally:
GOFLAGS=-tags=duckdb_arrow scripts/notices.sh anfra-canal linux-x64 0.0.0 /tmp/n.txt

# Lint the script:
shellcheck scripts/notices.sh
```

## Project structure

```
scripts/notices.sh            → writes one target's notices file
scripts/notices/duckdb.txt    → DuckDB's fixed text: its LICENSE and each
                                third_party/*/LICENSE, at the version pinned
scripts/notices/duckdb.sh     → writes duckdb.txt from DuckDB's source at a
                                version, for each DuckDB bump
scripts/notices/mingw-w64.txt → the MinGW-w64 runtime's fixed text, for
                                Windows, at the toolchain's runtime version
scripts/notices/modules.tmpl  → go-licenses' template: each module's name,
                                version, license, URL and license file
tools/go.mod, tools/go.sum    → the go-licenses pin
.licensed.yml                 → adds app/anfra-canal to the apps it checks
.github/workflows/build_and_release_binaries.yml
                              → runs the script per target, for anfra-canal
```

## How it works

`scripts/notices.sh <app> <target> <version> <out>`:

1. Runs `go-licenses report ./app/<app>` with `modules.tmpl`, in the
   environment of the build that just ran, ignoring canal's own module
   (`--ignore h_canal`). A module whose license go-licenses can't find or
   recognise fails the script, never skipped. Go itself isn't a module: its
   license is `$(go env GOROOT)/LICENSE`, the Go that built. Each module's
   NOTICE files, beside its license file, go with it (Apache Arrow has one).
2. Reads DuckDB's version from `go.mod`'s `duckdb-go-bindings` line:
   `v0.1MMPP.0` is DuckDB `1.MM.PP` (`v0.10506.0` → `1.5.6`). Fails if
   `scripts/notices/duckdb.txt`'s first line isn't `DuckDB v<that version>`,
   saying to run `scripts/notices/duckdb.sh <version>`.
3. On a Windows target, adds `scripts/notices/mingw-w64.txt`. Fails if its
   first line, `mingw-w64 v<major>`, doesn't match the `-rt_v<major>-` of the
   toolchain the workflow downloads (`MINGW_URL` in
   `build_and_release_binaries.yml`).
4. Writes the title, the summary lines (Go modules, then DuckDB, then
   MinGW-w64), then the full texts, to `<out>`.

The workflow runs it in the existing build step, for `anfra-canal` only, and
the file lands in `release/` beside the binary. The publish step already
uploads everything in `release/`.

## Code style

As canal's scripts already are (`scripts/check-anfra-canal-contents.sh`):
`set -euo pipefail`, quoted variables, a short comment only where the why
isn't plain. The script fails loudly; nothing is swallowed with `|| true`.

```bash
# duckdb-go-bindings v0.1MMPP.0 is DuckDB 1.MM.PP.
b=$(awk '$1 == "github.com/duckdb/duckdb-go-bindings" {print $2}' go.mod)
duckdb="1.$((10#${b:4:2})).$((10#${b:6:2}))"
```

## Testing strategy

- **The script, locally,** on Linux: the file is written; its summary has one
  line for each module `go list -deps ./app/anfra-canal` reports outside the
  standard library and `h_canal`; DuckDB's section is there.
- **The version check:** with `duckdb.txt`'s first line edited to another
  version, the script fails and names both versions.
- **The license check:** the PR's `license-check.yml` run lists
  `Anfra Canal` and passes.
- **The workflow, on a branch,** with `workflow_dispatch` and `release`
  unchecked: every target's artifact holds its `-NOTICES.txt`; the Windows
  one has the MinGW-w64 section.
- No Go tests: nothing here is Go code.

## Boundaries

- **Always:** keep canal-query's and canal-lake's builds and releases as they
  are; run `shellcheck` on the script; conventional commits, checked by
  commitlint.
- **Ask first:** pushing, opening the PR, running the workflow, cutting an
  anfra-canal release; changing `.licensed.yml` beyond adding
  `app/anfra-canal`.
- **Never:** hand-edit a generated notices file; skip a module the script
  can't classify.

## Tasks

1. Check what the Windows binary links. Done 2026-12-21, on
   `anfra-canal-v1.3.0`'s `anfra-canal-windows-x64.exe`:
   - it imports `KERNEL32.dll`, the `api-ms-win-crt-*` DLLs (Windows' own C
     runtime) and `duckdb.dll`, and no MinGW DLL (`libwinpthread-1.dll`,
     `libstdc++-6.dll`, `libgcc_s_seh-1.dll`);
   - it holds no winpthreads or C++ runtime code (DuckDB's C++ is in
     `duckdb.dll`), but its `GCC: (… MinGW-Builds project) 14.2.0` marks
     show MinGW's C runtime start-up code, statically linked;
   - the toolchain is `rt_v12`, so the runtime is mingw-w64 v12.0.0, whose
     `COPYING.MinGW-w64-runtime/COPYING.MinGW-w64-runtime.txt` is written for
     this case: "statically linked against the MinGW-w64 runtime … notices
     are included when distributing the code in binary form". It becomes
     `scripts/notices/mingw-w64.txt`.
2. Write `scripts/notices/duckdb.txt` from DuckDB v1.5.6's sources (its `LICENSE`
   and each `third_party/*/LICENSE`).
3. Pin go-licenses in `tools/go.mod`; write the templates and
   `scripts/notices.sh`; check it locally.
4. Run it in `build_and_release_binaries.yml` for anfra-canal.
5. Run the workflow on the branch; check each target's file.
6. Add `app/anfra-canal` to `.licensed.yml`'s apps; the license check passes
   on the PR.

## Success criteria

- [ ] `scripts/notices.sh` writes a file in the format above for every
      anfra-canal target, and fails on an unclassified module or a DuckDB
      version mismatch.
- [ ] The workflow, run on the branch, produces `anfra-canal-<target>-NOTICES.txt`
      for all five targets.
- [ ] The next `anfra-canal-v*` release has the five files.
- [ ] canal-query's and canal-lake's releases don't change.
- [ ] The license check lists and passes `app/anfra-canal` on the PR.

## Open questions

- Does the next anfra-canal release need its own version bump (1.3.1), or does
  it wait for the next canal change?
