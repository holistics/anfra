# Agent guidelines

## Before changing anything

- Read [docs/designs/philosophy.md](docs/designs/philosophy.md): what belongs in anfra core, and the guidelines a change should follow. The other [design docs](docs/README.md) cover each part; read the one for the part you change.
- [DEVELOPMENT.md](DEVELOPMENT.md) says how to set up, run, test and release.

## Code

Before naming anything, or adding a type, read [naming](docs/dev/naming.md). A name is read where it is read: with its package, receiver and arguments, and in the paths a flow builds through it. A type must be a concept, not a bundle of what the next function needs.

## UI

anfra's screens (appserve and the SDK's plugin UI) wear `@holistics/anfra-design` (`web/design`), the design package anfra Cloud shares. Before any UI change, read its [DESIGN.md](web/design/DESIGN.md): the rules, and the tokens for colour, type, radius and spacing. Take values from the tokens rather than writing them; if one is missing, add it to the package first.

## Prose

Text that anfra's users read, people or agents, has to be clear enough to act on. That covers error messages, warnings, hints, `--help`, command descriptions and `doc` tags. Before you write or change any of it, read [readable prose](docs/designs/readable-prose.md).

## Checks

While you work, run Go checks on the packages you changed, one command at a time. Don't chain `go test` with lint, and don't raise `-p` or `--concurrency`: a Go build, test or lint uses every core by default, and several at once can exhaust a laptop's memory. To limit Go on your machine, set `GOMAXPROCS` and `GOFLAGS=-p=<n>` in your agent's environment (Claude Code: `env` in `.claude/settings.local.json`).

Run what CI runs before you finish:

```sh
make ci         # the checks CI would run for your branch's changes
```

`make check` (every static check) and `make test` (every build and test) run everything, whatever changed.

If you changed a command's input or answer, regenerate the API contract and the SDK's types, and commit both:

```sh
scripts/openapi.sh generate
pnpm --filter @holistics/anfra-sdk generate
```

If you changed a store's SQL (`queries.sql`, or a migration in `migrations/`), regenerate its Go code with sqlc, and commit it:

```sh
scripts/sqlc.sh generate
```

If you changed dependencies (`go.mod`, `pnpm-lock.yaml`) or a sidecar's pin in `manifest.yml`, regenerate the third-party notices, and commit what changed in `third_party_notices/`:

```sh
pnpm notices:generate
```

## Commit messages

commitlint checks every commit, in a git hook and in CI. One bad commit fails CI, and fixing it means rewriting history, so get each message right when you commit.

- The rules are `commitlint.config.mjs`, extending `@commitlint/config-conventional`. Read it for the allowed types and scopes; they change.
- Header: `type: subject` or `type(scope): subject`, subject lowercase, imperative, no period.
- A change that breaks the core API's contract must say so: `feat!:`, or a `BREAKING CHANGE:` footer. CI checks.
- Wrap the body by hand at around 72 characters.

Check a branch's commits before pushing:

```sh
pnpm exec commitlint --from origin/main --to HEAD --verbose
```
