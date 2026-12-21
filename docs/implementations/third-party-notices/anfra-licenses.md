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
| anfra-node, with Bun | `anfra-node-NOTICES.txt` from the pinned anfra-node release (one for every target) |

Success:

- `anfra licenses` on any released anfra prints the notices of that binary's
  target: anfra's part, then anfra-canal's, then anfra-node's.
- A Go module or npm package added to or removed from anfra changes the
  notices with no one editing them.
- A pinned sidecar release without its notices file stops the release.

A license outside the allowed list is already caught on the PR, by CI's
`dependency-review` job (`.github/dependency-review-config.yml`), for every
runtime Go and npm dependency a PR adds; this module adds no check of its own.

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
- A build without the notices (any build the release script didn't run
  before: from source, or `make build`) says so and fails: `This anfra was built without its third-party notices; a released
  anfra has them.` Its wording follows
  [readable prose](../../designs/readable-prose.md).

## Tech stack

- Go 1.26 (`go.mod`), cobra for the command.
- `github.com/google/go-licenses/v2` v2.0.1, pinned in `tools/go.mod`'s
  `tool` block, as golangci-lint and sqlc are.
- pnpm 10 (`pnpm licenses`), Node, Bash.
- `.github/workflows/build_release.yml`.

## Commands

```sh
# The release's step, per target: anfra's part and the two sidecars' files,
# into the file the binary embeds:
scripts/notices.sh linux-x64 0.40.0 sidecars internal/licenses/files/THIRD_PARTY_NOTICES.txt

# Build and run a release-like binary locally:
GOMAXPROCS=4 GOFLAGS=-p=2 go build -o /tmp/anfra ./cmd/anfra
/tmp/anfra licenses | head

# Checks (one at a time):
GOMAXPROCS=4 GOFLAGS=-p=2 go test ./internal/licenses ./cmd/anfra
shellcheck scripts/notices.sh
```

## Project structure

```
internal/licenses/licenses.go         → Text(): the embedded notices, and
                                        whether this build has them; embeds
                                        files/ as the pages' dist/ is
internal/licenses/files/.gitkeep      → keeps the embed pattern valid
internal/licenses/files/THIRD_PARTY_NOTICES.txt
                                      → written by the release; git-ignored
scripts/notices/modules.tmpl          → go-licenses' template, as canal's
cmd/anfra/licenses.go                 → the anfra licenses command
cmd/anfra/main.go                     → adds it to the root
scripts/notices.sh                    → writes one target's joined notices
tools/go.mod, tools/go.sum            → the go-licenses pin
.github/workflows/build_release.yml   → downloads the sidecars' notices, runs
                                        the script per target
docs/designs/release.md, docs/implementations/windows.md
                                      → updated (below)
```

## How it works

**`scripts/notices.sh <target> <version> <sidecars dir> <out>`** writes the
file one target's binary embeds:

1. `go-licenses report ./cmd/anfra` with the target's `GOOS` and `GOARCH`,
   with the template canal uses, ignoring `github.com/holistics/anfra`.
   go-licenses is built for the machine running it first: `go tool` under the
   target's `GOOS` would build it for the target. Go's own license is
   `$(go env GOROOT)/LICENSE`; each module's NOTICE files go with it.
2. `pnpm licenses list --prod --json`, for `anfra-appserve` (web/appserve) and
   `@holistics/anfra-sdk` and what they pull in (`@holistics/anfra-design`
   with its fonts), leaving out `@holistics/*`. Each package's LICENSE (and
   NOTICE) copied from its folder; for a package with none, what its
   `package.json` says: the license's SPDX id, with a link to its text, and
   the author.
3. Fails on a Go module or npm package whose license or license file it
   can't find: the notices would be incomplete. Which licenses are allowed is
   `dependency-review`'s job, on the PR.
4. Appends `<sidecars dir>/anfra-canal-<target>-NOTICES.txt` and
   `<sidecars dir>/anfra-node-NOTICES.txt`, as they are. A missing one fails
   it.

**The release** (`build_release.yml`):

- *Collect sidecar binaries:* also downloads canal's five
  `anfra-canal-<target>-NOTICES.txt` (the existing `-p 'anfra-canal-*'`
  already matches them) and `anfra-node-NOTICES.txt` (one more `-p`), and the
  missing-files check names all six.
- *Cross-build every target:* before each `go build`, runs the script for that
  target into `internal/licenses/files/THIRD_PARTY_NOTICES.txt`.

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
			text, ok := licenses.Text()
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
  fails with the message above. `internal/licenses`: nothing to test beyond
  that; the release check below covers the embed.
- **The script, locally,** with the pinned sidecar releases' notices
  downloaded (`gh release download`), for `linux-x64` and `windows-x64`: the
  file has the three titles in order; anfra's part has `golang.org/x/sys`,
  `vue` and the Inter font; the Windows one has a module the Linux one
  doesn't, or the two match if none differs. With one sidecar file removed,
  it fails naming it.
- **A release-like build:** `go build` after the script, then
  `anfra licenses` prints the file; on Windows, from the zip the workflow
  builds, the same, with `ANFRA_NO_UPDATE_NOTIFIER=1`.
- **The release workflow** on the branch, without publishing: every target
  builds.

## Boundaries

- **Always:** keep Linux's and macOS's behaviour outside this feature as on
  `main`; run Go with `GOMAXPROCS=4 GOFLAGS=-p=2`, one check at a time, on
  the changed packages; conventional commits.
- **Ask first:** pushing, opening the PR, running a workflow or a release;
  pinning new sidecar versions in `manifest.yml`; `make ci` or any run over
  the whole repo.
- **Never:** commit a generated notices file; hand-edit a sidecar's notices
  file.

## Tasks

1. Pin the first sidecar releases that ship notices in `manifest.yml`
   (after `canal-notices` and `node-notices` are released).
2. Pin go-licenses; write `scripts/notices.sh`; check anfra's part locally
   for two targets.
3. Add `internal/licenses` and `anfra licenses`, with the test for a build
   without notices.
4. Use the script in `build_release.yml`, with the sidecars' notices.
5. Update `release.md` and `windows.md`.
6. Run the release workflow on the branch without publishing; check
   `anfra licenses` on Linux and on Windows.

Tasks 2 and 3 don't need the new sidecar releases, so they can start before
task 1; task 4 needs task 1.

## Success criteria

- [ ] `anfra licenses` on a release-like build prints anfra's, anfra-canal's
      and anfra-node's notices for that target.
- [ ] A development build's `anfra licenses` fails with the message above.
- [ ] The release workflow fails when a pinned sidecar release has no notices
      file.

## Open questions

None.
