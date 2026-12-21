# Spec: node-notices

Module of [README.md](README.md). Repo: holistics/holistics-core,
`apps/anfra-node`.

## Objective

Each anfra-node release ships, next to its binaries, one notices file that
lists the license of every third-party part built into them, with the full
license texts. anfra downloads it with the binaries and joins it into what
`anfra licenses` prints (`anfra-licenses`).

What's inside anfra-node, so what the file must cover:

| Part | Why it's inside | Source of the notice |
|---|---|---|
| npm packages anfra-node runs, and the ones they pull in (lodash, winston, yaml, cacache, js-sha256 through `@holistics/amql`, …) | `bun build --compile` bundles them into the binary | `pnpm licenses list --prod` for `@holistics/anfra-node...` (with the workspace packages it uses), run in the build job, after the install |
| chrono, as `@holistics/chrono` | A Holistics fork of `wanasit/chrono` (MIT) that dropped the license; built into `@holistics/date-parser`'s dist, which amql uses | a fixed text, committed: chrono's MIT license at v1.4.8 |
| Bun, and the libraries built into it (JavaScriptCore, BoringSSL, ICU, tinycc, …) | `bun build --compile` copies the whole Bun program into the binary | a fixed text, committed |
| Holistics' own packages (`@holistics/*`, including `@holistics/aml` from GitHub Packages) | anfra-node's own code | nothing: not third-party, but for forks (chrono) |

Success:

- Every anfra-node release has its notices file.
- An npm package added to or removed from anfra-node's dependencies, directly
  or through a workspace package, changes the file with no one editing it.
- Bumping Bun without updating its notice fails the build.

## The notices file

The format is defined in
[canal-notices.md](canal-notices.md#the-notices-file). For
anfra-node:

- **Name:** `anfra-node-NOTICES.txt`, one for every target: its npm packages
  and Bun are the same on each.
- **Title line:** `anfra-node 0.23.0 third-party notices`, with no target.
- **Summary lines:** `name (version) - license - url`, one per npm package,
  then Bun's three:
  `Bun (v1.4.4) - MIT - https://github.com/oven-sh/bun/blob/bun-v1.4.4/LICENSE.md`,
  `JavaScriptCore (in Bun v1.4.4) - LGPL-2.0-or-later - https://github.com/oven-sh/WebKit`,
  `tinycc (in Bun v1.4.4) - LGPL-2.1 - https://github.com/TinyCC/tinycc`.
- **Full texts:** each package's LICENSE file (and NOTICE, if it has one), then
  Bun's fixed text.

## Tech stack

- pnpm 11 (`packageManager` in the root `package.json`), Node 24.
- Bun 1.4.4, set by the workflow's `oven-sh/setup-bun` step.
- Bash and Node (no new dependency), for the script.
- The release workflow `.github/workflows/anfra_node_build_release.yml`.

## Commands

```sh
# Write the notices, in the linux-x64 build job, after the install and build:
pnpm --filter @holistics/anfra-node run notices "$PWD/release/anfra-node-NOTICES.txt"

# What the script reads:
pnpm licenses list --prod --json --filter '@holistics/anfra-node...'

# Bun's notice, after a Bun bump:
apps/anfra-node/scripts/notices/bun.sh 1.4.5
```

## Project structure

```
apps/anfra-node/scripts/notices.mjs     → writes the notices file (Node: it
                                          reads pnpm's JSON)
apps/anfra-node/scripts/notices/bun.txt → Bun's fixed text: its LICENSE.md,
                                          then the LGPL texts of JavaScriptCore
                                          and tinycc, at the Bun version used
apps/anfra-node/scripts/notices/bun.sh  → writes bun.txt for a Bun version
apps/anfra-node/scripts/notices/chrono.txt
                                        → chrono's fixed text

apps/anfra-node/package.json            → a `notices` script, as `build_binary`
.github/workflows/anfra_node_build_release.yml
                                        → runs it once, uploads the file
.github/workflows/anfra_node_licenses.yml
                                        → runs it with --check on PRs that
                                          change pnpm-lock.yaml or anfra-node
.changeset/<name>.md                    → a patch changeset, so the next
                                          release carries the notices
```

## How it works

`scripts/notices.mjs <out>`:

1. Runs `pnpm licenses list --prod --json` for `@holistics/anfra-node...`:
   anfra-node and the workspace packages it uses, whose own dependencies
   (`js-sha256`, through `@holistics/amql`) `--filter @holistics/anfra-node`
   alone leaves out. Leaves out `@holistics/*`, Holistics' own, but for forks
   of others' code with a fixed text (chrono), and the packages in
   `notShipped`, each with why (ag-grid's, which `@holistics/design-system`
   brings and anfra-node never imports). For each package, copies its
   LICENSE (and NOTICE) files; for a package with none, what its
   `package.json` says: the license's SPDX id, with a link to its text, and
   the author. A package
   with no license anfra-node can pass on (Unknown, Commercial) fails the
   script, never skipped.
2. Reads the Bun version the build used (`bun --version`). Fails if
   `scripts/notices/bun.txt`'s first line isn't `Bun v<that version>`.
3. Writes the title, the summary lines (npm packages sorted by name, then
   Bun), then the full texts, to `<out>`.

`pnpm licenses list` lists every package the install put in place for
anfra-node, which can be more than `bun build` bundles (it leaves out what the
code never imports). Listing too many is safe; listing too few isn't. The
bundle's own list would be too few: a workspace package's prebuilt dist holds
packages Bun never sees as such, as `@holistics/date-parser`'s holds chrono
and strftime (checked 2026-12-21 on anfra-node v0.22.0's unminified binary).

**The license check.** anfra-node had none. With `--check`, the script
checks the same packages against an allowed list, anfra's own (MIT, ISC,
BSD-2/3-Clause, Apache-2.0, 0BSD, BlueOak-1.0.0, CC0-1.0, Python-2.0,
Unlicense, WTFPL, Zlib, MIT-0; one side of an OR is enough, every side of an
AND is needed), skips Bun, and writes nothing. `anfra_node_licenses.yml` runs
it on PRs that change `pnpm-lock.yaml` (every dependency change does) or
`apps/anfra-node/**`. A license outside the list, GPL, AGPL or LGPL among
them, fails the PR for a person to decide; writing the notices refuses it
too. Only anfra-node's packages are judged, so other teams' PRs aren't.

In the workflow's build job, for `linux-x64` only, after the two
`build_binary` runs:

- run the script into `release/anfra-node-NOTICES.txt`;
- upload it as its own artifact, `anfra-node-notices`, as the unminified
  binary already is, so the `docker` job's download of `anfra-node-linux-x64`
  still gets only the binary.

The `release` job already downloads every `anfra-node-*` artifact and uploads
`release/anfra-node-*`, so it needs no change.

## Code style

As holistics-core's other Node scripts: ES modules, `node:` imports, no new
dependency, comments only for the why. The script fails loudly, saying how to
fix it: a stale fixed text names the command that rewrites it.

## Testing strategy

- **The script, locally,** after `pnpm --filter "@holistics/anfra-node..." install`:
  the file is written; it has a summary line for each of anfra-node's direct
  dependencies outside `@holistics/*` (`cacache`, `dotenv`, `lodash`,
  `picomatch`, `winston`, `yaml`, `@opentelemetry/api`) and for the packages
  of workspace packages, e.g. `js-sha256`; no `@holistics/` line; Bun's
  section is there.
- **The version check:** with another Bun on PATH, the script fails, names
  both versions, and says to run `scripts/notices/bun.sh`.
- **A license it can't pass on:** with ag-grid taken off `notShipped`, the
  script fails naming it.
- **The workflow, on a branch,** with `release` off: there's one
  `anfra-node-notices` artifact; the `docker` job is unaffected.
- No unit tests: a short script, checked by running it.

## Boundaries

- **Always:** keep the binaries, their artifacts and the `docker` job as they
  are; run `shellcheck`; conventional commits, checked by commitlint.
- **Ask first:** pushing, opening the PR, running the workflow, adding the
  changeset (it starts a release when merged).
- **Never:** hand-edit a generated notices file; skip a package the script
  can't classify; publish anfra-node's JS bundle (not in this work).

## Tasks

1. Check `pnpm licenses list` locally. Done 2026-12-21: `--filter
   @holistics/anfra-node` misses `js-sha256`; `@holistics/anfra-node...`
   has it, and also ag-grid's (Commercial, not shipped) and
   `@holistics/chrono` (a fork with no license); 15 packages have no license
   file.
2. Write `scripts/notices/bun.txt`: `Bun v1.4.4` on its first line, then:
   - Bun v1.4.4's `LICENSE.md` as it is (from Bun's repo at the tag
     `bun-v1.4.4`). It names the libraries built into Bun, with links; their
     texts aren't copied, as Bun's own releases don't;
   - JavaScriptCore's `Source/JavaScriptCore/COPYING.LIB` (LGPL 2.0), from
     Bun's WebKit (`oven-sh/WebKit`) at the version Bun v1.4.4 pins;
   - tinycc's `COPYING` (LGPL 2.1), at the version Bun v1.4.4 pins.

   LGPL asks that the program come with a copy of the license, which Bun's
   `LICENSE.md` names but doesn't hold. Each text is the file its project
   ships, so no one picks a version.
3. Write `scripts/notices.mjs` and the `notices` package script; check it
   locally.
4. Run it in `anfra_node_build_release.yml`'s linux-x64 job, with its own
   artifact.
5. Run the workflow on the branch; check the artifact.
6. Add a patch changeset.

## Success criteria

- [x] `scripts/notices.mjs` writes a file in the shared format, and fails on
      a package with no license or a Bun version mismatch.
- [ ] The workflow, run on the branch, produces `anfra-node-NOTICES.txt`, in
      its own artifact.
- [ ] The next anfra-node release has the file.
- [ ] The binaries and the Docker image don't change.

## Open questions

None.
