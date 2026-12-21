# Spec: node-notices

Module of [README.md](README.md). Repo: holistics/holistics-core,
`apps/anfra-node`.

## Objective

Each anfra-node release ships, next to each binary, a notices file that lists
the license of every third-party part built into that binary, with the full
license texts. anfra downloads these files with the binaries and joins them
into what `anfra licenses` prints (`anfra-licenses`).

What's inside anfra-node, so what the file must cover:

| Part | Why it's inside | Source of the notice |
|---|---|---|
| npm packages anfra-node runs, and the ones they pull in (lodash, winston, yaml, cacache, js-sha256 through `@holistics/amql`, …) | `bun build --compile` bundles them into the binary | `pnpm licenses list --prod`, run in the build job, after the install |
| Bun, and the libraries built into it (JavaScriptCore, BoringSSL, ICU, tinycc, …) | `bun build --compile` copies the whole Bun program into the binary | a fixed text, committed |
| Holistics' own packages (`@holistics/*`, including `@holistics/aml` from GitHub Packages) | anfra-node's own code | nothing: not third-party |

Success:

- Every target in an anfra-node release has its notices file.
- An npm package added to or removed from anfra-node's dependencies, directly
  or through a workspace package, changes the file with no one editing it.
- Bumping Bun without updating its notice fails the build.

## The notices file

The format is defined in
[canal-notices.md](canal-notices.md#the-notices-file). For
anfra-node:

- **Name:** `anfra-node-<target>-NOTICES.txt`, e.g.
  `anfra-node-windows-x64-NOTICES.txt`. One per target, as canal's; the
  contents are the same for every target today, but anfra then reads both
  sidecars the same way.
- **Title line:** `anfra-node 0.23.0 (linux-x64) third-party notices`.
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
# Write one target's notices, in the build job, after the install and build:
pnpm --filter @holistics/anfra-node run notices linux-x64 "$PWD/release/anfra-node-linux-x64-NOTICES.txt"

# What the script reads:
pnpm licenses list --prod --json --filter @holistics/anfra-node

# Lint the script:
shellcheck apps/anfra-node/scripts/notices.sh
```

## Project structure

```
apps/anfra-node/scripts/notices.sh      → writes one target's notices file
apps/anfra-node/scripts/notices/bun.txt → Bun's fixed text: its LICENSE.md,
                                          then the LGPL texts of JavaScriptCore
                                          and tinycc, at the Bun version used
apps/anfra-node/package.json            → a `notices` script, as `build_binary`
.github/workflows/anfra_node_build_release.yml
                                        → runs it per target, uploads the file
.changeset/<name>.md                    → a patch changeset, so the next
                                          release carries the notices
```

## How it works

`scripts/notices.sh <target> <out>`:

1. Runs `pnpm licenses list --prod --json` for `@holistics/anfra-node`, which
   reads the packages the install put in place. Leaves out `@holistics/*`.
   For each package, takes its name, version, license and folder, and copies
   the LICENSE (and NOTICE) file from that folder. A package with no license,
   or with no license file, fails the script, never skipped.
2. Reads the Bun version the build used (`bun --version`). Fails if
   `scripts/notices/bun.txt`'s first line isn't `Bun v<that version>`.
3. Writes the title, the summary lines (npm packages sorted by name, then
   Bun), then the full texts, to `<out>`.

`pnpm licenses list` lists every package the install put in place for
anfra-node, which can be more than `bun build` bundles (it leaves out what the
code never imports). Listing too many is safe; listing too few isn't.

In the workflow's build job, after the two `build_binary` runs:

- run the script into `release/anfra-node-<target>-NOTICES.txt`;
- upload it as its own artifact, `anfra-node-<target>-notices`, as the
  unminified binary already is, so the `docker` job's download of
  `anfra-node-linux-x64` still gets only the binary.

The `release` job already downloads every `anfra-node-*` artifact and uploads
`release/anfra-node-*`, so it needs no change.

## Code style

As `scripts/build-sidecar.sh` already is: `set -euo pipefail`, `HERE` for the
app folder, quoted variables, comments only for the why. The script fails
loudly; nothing is swallowed with `|| true`.

```bash
# The Bun the build used, not the one bun.txt was written for, is what ships.
bun_version="$(bun --version)"
head -n1 "$HERE/scripts/notices/bun.txt" | grep -qx "Bun v$bun_version" \
  || { echo "scripts/notices/bun.txt is not for Bun v$bun_version: update it" >&2; exit 1; }
```

## Testing strategy

- **The script, locally,** after `pnpm --filter "@holistics/anfra-node..." install`:
  the file is written; it has a summary line for each of anfra-node's direct
  dependencies outside `@holistics/*` (`cacache`, `dotenv`, `lodash`,
  `picomatch`, `winston`, `yaml`, `@opentelemetry/api`) and for the packages
  of workspace packages, e.g. `js-sha256`; no `@holistics/` line; Bun's
  section is there.
- **The version check:** with `bun.txt`'s first line edited to another
  version, the script fails and names both versions.
- **The workflow, on a branch,** with `release` off: every target has an
  `anfra-node-<target>-notices` artifact; the `docker` job is unaffected.
- No unit tests: a short script, checked by running it.

## Boundaries

- **Always:** keep the binaries, their artifacts and the `docker` job as they
  are; run `shellcheck`; conventional commits, checked by commitlint.
- **Ask first:** pushing, opening the PR, running the workflow, adding the
  changeset (it starts a release when merged).
- **Never:** hand-edit a generated notices file; skip a package the script
  can't classify; publish anfra-node's JS bundle (not in this work).

## Tasks

1. Check `pnpm licenses list --prod --json --filter @holistics/anfra-node`
   locally: it includes packages pulled in through workspace packages, and
   how `@holistics/*` packages appear, so the script can leave them out.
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
3. Write `scripts/notices.sh` and the `notices` package script; check it
   locally.
4. Run it in `anfra_node_build_release.yml`, with its own artifact.
5. Run the workflow on the branch; check each target's artifact.
6. Add a patch changeset.

## Success criteria

- [ ] `scripts/notices.sh` writes a file in the shared format, and fails on
      a package with no license or a Bun version mismatch.
- [ ] The workflow, run on the branch, produces
      `anfra-node-<target>-NOTICES.txt` for all five targets, each in its own
      artifact.
- [ ] The next anfra-node release has the five files.
- [ ] The binaries and the Docker image don't change.

## Open questions

None.
