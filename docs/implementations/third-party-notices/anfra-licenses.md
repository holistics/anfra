# Spec: anfra-licenses

Module of [README.md](README.md). Repo: holistics/anfra. Depends on
`canal-notices` and `node-notices`: it needs sidecar releases that ship their
notices files, pinned in `manifest.yml`.

## Objective

Every anfra release, on every target, carries the license notices of
everything inside it, and `anfra licenses` prints them. A user, or a
customer's legal review, gets the whole list from the binary they have, with
nothing else to download or lose.

What a release binary holds, so what its notices cover:

| Part | Source of the notice |
|---|---|
| anfra's Go modules, and Go itself | `go-licenses`, per target (a Windows binary has modules a Linux one doesn't) |
| The JS and fonts of `anfra serve`'s pages (`web/appserve`, `web/design`) and the SDK's declaration bundle (`web/sdk`) | `pnpm licenses list --prod` |
| anfra-canal, with DuckDB and, on Windows, `duckdb.dll` | `anfra-canal-<target>-NOTICES.txt` from the pinned canal release |
| anfra-node, with Bun | `anfra-node-<target>-NOTICES.txt` from the pinned anfra-node release |

Success:

- `anfra licenses` on any released anfra prints the notices of that binary's
  target: anfra's part, then anfra-canal's, then anfra-node's.
- A Go module or npm package added to or removed from anfra changes the
  notices with no one editing them.
- A pinned sidecar release without its notices file stops the release.
- A PR that adds a dependency with a license outside the allowed list fails
  CI.

## The notices

anfra writes its own part in the format of
[canal-notices.md](canal-notices.md#the-notices-file), with the title
`anfra 0.40.0 (linux-x64) third-party notices`, then puts the two sidecars'
files after it, as they are. The joined file is what `anfra licenses` prints.

Nothing generated is committed: the release writes it per target, before each
target's `go build`, as it copies each target's sidecars today.

## The command

```
$ anfra licenses
anfra 0.40.0 (linux-x64) third-party notices
============================================

cloud.google.com/go/compute/metadata (v0.9.0) - Apache-2.0 - https://...
...
```

- `anfra licenses`, no flags, no arguments. It writes the text to stdout, so
  it pages and greps as any text: `anfra licenses | less`.
- A CLI-only command, as `anfra logs` is: it needs no repo and no server, and
  isn't part of the core API, so the API contract and the SDK's types don't
  change.
- A build without the notices (`go build` without `-tags embed_sidecar`, as in
  development) says so and fails, as anfra already does for its missing
  pages: `This anfra was built without its third-party notices; a released
  anfra has them.` Its wording follows
  [readable prose](../../designs/readable-prose.md).

## Tech stack

- Go 1.26 (`go.mod`), cobra for the command.
- `github.com/google/go-licenses/v2` v2.0.1, pinned in `tools/go.mod`'s
  `tool` block, as golangci-lint and sqlc are.
- pnpm 10 (`pnpm licenses`), Node, Bash.
- `.github/workflows/build_release.yml`, `.github/workflows/continuous_integration.yml`,
  `scripts/ci-areas.sh`.

## Commands

```sh
# anfra's own part, for one target (what CI checks, and the release's first step):
scripts/notices.sh own linux-x64 0.0.0 /tmp/own.txt

# The release's step: anfra's part joined with the two sidecars' files, into
# the file the binary embeds:
scripts/notices.sh join linux-x64 0.40.0 sidecars internal/notices/THIRD_PARTY_NOTICES.txt

# Build and run a release-like binary locally:
GOMAXPROCS=4 GOFLAGS=-p=2 go build -tags embed_sidecar -o /tmp/anfra ./cmd/anfra
/tmp/anfra licenses | head

# Checks (one at a time):
GOMAXPROCS=4 GOFLAGS=-p=2 go test ./internal/notices ./cmd/anfra
shellcheck scripts/notices.sh
make ci
```

## Project structure

```
internal/notices/notices.go           → Text(): the embedded notices, and
                                        whether this build has them
internal/notices/notices_release.go   → //go:build embed_sidecar: embeds
                                        THIRD_PARTY_NOTICES.txt by its exact
                                        path, so a release can't build without it
internal/notices/THIRD_PARTY_NOTICES.txt
                                      → written by the release; git-ignored
cmd/anfra/licenses.go                 → the anfra licenses command
cmd/anfra/main.go                     → adds it to the root
scripts/notices.sh                    → `own` and `join`
tools/go.mod, tools/go.sum            → the go-licenses pin
.github/workflows/build_release.yml   → downloads the sidecars' notices, joins
                                        per target
.github/workflows/continuous_integration.yml, scripts/ci-areas.sh
                                      → the PR check of anfra's own part
docs/designs/release.md, docs/implementations/windows.md
                                      → updated (below)
```

## How it works

**`scripts/notices.sh own <target> <version> <out>`** writes anfra's part:

1. `go-licenses report ./cmd/anfra` with the target's `GOOS` and `GOARCH`,
   with the templates canal uses (summary lines, then full texts), ignoring
   `github.com/holistics/anfra`.
2. `pnpm licenses list --prod --json`, for `anfra-appserve` (web/appserve) and
   `@holistics/anfra-sdk` and what they pull in (`@holistics/anfra-design`
   with its fonts), leaving out `@holistics/*`. Each package's LICENSE (and
   NOTICE) copied from its folder.
3. Fails on a Go module or npm package whose license isn't on the allowed
   list: MIT, ISC, BSD-2-Clause, BSD-3-Clause, 0BSD, Apache-2.0, OFL-1.1,
   MPL-2.0, Unlicense, CC0-1.0, Python-2.0, BlueOak-1.0.0, Zlib. A license it
   can't recognise fails it too. GPL, AGPL and LGPL aren't on it: one needs
   a person's decision first.

**`scripts/notices.sh join <target> <version> <sidecars dir> <out>`** runs
`own`, then appends `<sidecars dir>/anfra-canal-<target>-NOTICES.txt` and
`anfra-node-<target>-NOTICES.txt`. A missing one fails it.

**The release** (`build_release.yml`):

- *Collect sidecar binaries:* also downloads `anfra-canal-*-NOTICES.txt` and
  `anfra-node-*-NOTICES.txt` (the existing `-p 'anfra-canal-*'` already
  matches canal's; anfra-node's list of patterns gets one per target), and
  the missing-files check names all ten.
- *Cross-build every target:* before each `go build`, runs `join` for that
  target into `internal/notices/THIRD_PARTY_NOTICES.txt`.

**CI on a PR:** a new `notices` area in `scripts/ci-areas.sh`, for changes to
`go.mod`, `go.sum`, `pnpm-lock.yaml`, `web/*/package.json` and
`scripts/notices.sh`. Its job runs `own` for `linux-x64` and `windows-x64`,
so a license outside the allowed list fails the PR, not the release. It
needs no secrets, so it runs on forks' PRs too.

**Docs:**

- `docs/designs/release.md`, the build step: the notices are joined per target
  and embedded.
- `docs/implementations/windows.md`: the "License notice" decision and the
  Licenses section point to `anfra licenses`.
- The links in `release.md` and `windows.md` to "a follow-up" point to this
  PR's work: `anfra licenses`.

holistics/anfra#172 already removed the backlog item "Third-party license
notices in releases"; the LGPL question it carried is in the
[plan](plan.md#pending-javascriptcores-lgpl-2-in-anfra-node).

## Code style

The command, as `cmd/anfra`'s commands are, with its text by
[readable prose](../../designs/readable-prose.md):

```go
// newLicensesCmd prints the third-party notices of this anfra's target: its
// own, anfra-canal's and anfra-node's.
func newLicensesCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "licenses",
		Short: "Show the licenses of the third-party code inside anfra",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			text, ok := notices.Text()
			if !ok {
				return errors.New("this anfra was built without its third-party notices; a released anfra has them")
			}
			_, err := io.WriteString(cmd.OutOrStdout(), text)
			return err
		},
	}
}
```

The package follows `internal/appserve`'s declaration bundle: a release-only
file embeds the file by its exact path, and the shared file answers whether
the build has it. Names checked against [naming](../../dev/naming.md) when
written.

## Testing strategy

- **Go tests:** `cmd/anfra`: `anfra licenses` in a test build (no notices)
  fails with the message above. `internal/notices`: nothing to test beyond
  that; the release check below covers the embed.
- **The script, locally:** `own` for `linux-x64` and `windows-x64` writes the
  file; it has `golang.org/x/sys`, `vue`, and the Inter font; the Windows one
  has a module the Linux one doesn't, or the two match if none differs. A
  package given a GPL license in a scratch copy of the JSON fails it.
- **`join`, locally,** with the pinned sidecar releases downloaded
  (`gh release download`): the file has the three titles in order; with one
  sidecar file removed, it fails naming it.
- **A release-like build:** `go build -tags embed_sidecar` after `join`, then
  `anfra licenses` prints the file; on Windows, from the zip the workflow
  builds, the same, with `ANFRA_NO_UPDATE_NOTIFIER=1`.
- **The release workflow** on the branch, without publishing: every target
  builds.

## Boundaries

- **Always:** keep Linux's and macOS's behaviour outside this feature as on
  `main`; run Go with `GOMAXPROCS=4 GOFLAGS=-p=2`, one check at a time;
  conventional commits; `make ci` before finishing.
- **Ask first:** pushing, opening the PR, running a workflow or a release;
  pinning new sidecar versions in `manifest.yml`; adding a license to the
  allowed list.
- **Never:** commit a generated notices file; hand-edit a sidecar's notices
  file.

## Tasks

1. Pin the first sidecar releases that ship notices in `manifest.yml`
   (after `canal-notices` and `node-notices` are released).
2. Pin go-licenses; write `scripts/notices.sh own`, with the allowed list;
   check it locally for two targets.
3. Add the `notices` CI area and job.
4. Add `internal/notices` and `anfra licenses`, with the test for a build
   without notices.
5. Write `join`; use it in `build_release.yml`.
6. Update `release.md` and `windows.md`.
7. Run the release workflow on the branch without publishing; check
   `anfra licenses` on Linux and on Windows.

Tasks 2–4 don't need the new sidecar releases, so they can start before
task 1; task 5 needs task 1.

## Success criteria

- [ ] `anfra licenses` on a release-like build prints anfra's, anfra-canal's
      and anfra-node's notices for that target.
- [ ] A development build's `anfra licenses` fails with the message above.
- [ ] The release workflow fails when a pinned sidecar release has no notices
      file.
- [ ] A PR adding a dependency outside the allowed list fails the `notices`
      job.

## Open questions

None.
