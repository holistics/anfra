# Developing anfra

For working on anfra itself. How it's designed is in [docs/designs](docs/designs/); start with the [philosophy](docs/designs/philosophy.md) and the [architecture](docs/designs/architecture.md). Conventions for writing its code are in [docs/dev](docs/dev/): [naming](docs/dev/naming.md) (how to judge a name, and when values deserve a type), the [design patterns](docs/dev/design-pattern.md) it draws on, and [error mapping](docs/dev/error-mapping.md).

## Prerequisites

- Go, at the version in `go.mod`.
- Node, at the version in `.nvmrc`, and pnpm, at the version in `package.json`'s `packageManager` (`corepack enable` picks it up).
- tmux, only for `make dev-tmux`.

anfra is developed on macOS or Linux; on Windows, in WSL. Windows users run it natively, so CI checks the Windows code on every pull request: `GOOS=windows go vet` in `make ci-go`, and the `windows` job's tests ([anfra on Windows](docs/implementations/windows.md#keeping-it-working)).

Then, once:

```sh
make setup
```

It installs the web workspace (`web/`) and the git hooks that check commit messages, writes `.env.local` from `.env.local.example` if there is none (it never overwrites one), downloads the sidecars, and builds the docs, both below. Fill `.env.local` in: `ANFRA_DEV_REPO`, the repo `make dev` serves. The `Makefile` reads it and exports it to everything it runs.

The `Makefile`'s other tools (air, hivemind, overmind, golangci-lint) are pinned in `tools/go.mod` and run with `go tool`: nothing to install.

### Sidecars

anfra built from source embeds no sidecars, so it needs them from elsewhere. `manifest.yml` pins the release of each that anfra's own releases embed, and that is the one to develop and test against: `scripts/sidecars.sh` downloads it for your machine into `.sidecars/` (git-ignored), one copy of each. anfra-node's is its unminified build, so its spans carry the source's function names (`_compile`, not `OA8`); a release from before anfra-node published one gives the minified build, which anfra's releases embed.

```sh
make sidecars   # download the pinned releases, replacing the ones there; after a pin moves
```

It needs [gh](https://cli.github.com), logged in (`gh auth login`) as an account that can read holistics/holistics-core and holistics/canal, whose releases are private.

`make dev`, `make test-sidecars` and `make build` run `scripts/sidecars.sh check` first: it downloads a sidecar `.sidecars/` lacks, and fails when one is not the pinned version (each says its version with `--version`), with how to fix it. It never replaces one on its own: `make sidecars` does.

To run your own build of a sidecar instead, set, in `.env.local`, an absolute path to it. The check holds it to the pin too; `ANFRA_SIDECAR_SKIP_VERSION_CHECK=1` runs one whose version is not the pin on purpose.

- `ANFRA_NODE_BIN`: anfra-node. In anfra-node's repo, from its folder: `bash scripts/build-sidecar.sh <out path>`.
- `ANFRA_CANAL_BIN`: anfra-canal, which runs canal's services: canal-query (`anfra-canal query`) and canal-lake (`anfra-canal lake`), which the query cache stores results in. In canal's repo, from its root: `CGO_ENABLED=1 go build -tags=duckdb_arrow -o <out path> ./app/anfra-canal`. It needs cgo, for DuckDB, so it builds for the machine it runs on only. The check also holds the services it says it contains (`--version`) to `anfra_canal_services`.
- `ANFRA_CANAL_QUERY_BIN`, `ANFRA_CANAL_LAKE_BIN`: a canal-query (`./app/query`) or canal-lake (`./app/lake`) built alone, run in place of anfra-canal's. The check holds each to its pin in `anfra_canal_services`.

Or set `ANFRA_NODE_URL` / `ANFRA_CANAL_QUERY_URL` to dial sidecars already running, so a rebuild of anfra doesn't respawn them; the check leaves those alone. See [sidecars](docs/designs/sidecars.md).

### The docs

`anfra docs` serves the docs built into anfra. An anfra built from source has none built in, and reads them from `.docs/docs.gob.gz` (git-ignored) in the checkout instead. `make docs` builds that file from the docs releases that `manifest.yml` pins, which are the ones a release of anfra embeds:

```sh
make docs   # download the pinned docs releases, if .docs/ lacks them, and build the docs
```

It needs gh, logged in as an account that can read holistics/amql-landing and holistics/anfra-docs. `make setup`, `make dev` and `make build` run it too. Without the docs, `anfra docs` fails with `docs_unavailable`, and everything else works.

To see a docs change in `anfra docs` before it's released, export the docs in their repo (`pnpm export-docs --out <folder>`), and set the folder in `.env.local` as an absolute path. `make docs` then builds from it, in place of the pinned release:

- `ANFRA_DOCS_AMQL_GUIDES_DIR`: the AML and AQL docs, from holistics/amql-landing.
- `ANFRA_DOCS_ANFRA_DOCS_DIR`: anfra's docs, from holistics/anfra-docs.

`make ci-docs` checks that searches find what they should in the docs. [Moving the docs' pins](docs/designs/release.md#the-docs-pins) says how a new docs release gets into anfra.

## Running it

```sh
make dev        # the Go server, the SDK and the frontend, each rebuilt on change, in one terminal
make dev-tmux   # the same under overmind, in tmux: restart or attach to each process on its own
```

`make dev` runs `anfra serve` in the repo `ANFRA_DEV_REPO` names (in `.env.local`), rebuilt by air on every Go change. Its pages redirect to the frontend's Vite dev server (`ANFRA_APPSERVE_DEV_URL`), which reloads on every edit. `make` lists every target.

To run a command against a repo yourself, build and call it from the repo's folder:

```sh
make build                           # bin/anfra, with the frontend, the sidecars and the docs built in, as a release is
cd <repo> && <path to>/bin/anfra show
```

## Checks

CI (`.github/workflows/continuous_integration.yml`) runs one job per area of the repo, and only the jobs whose area a change touches ([CI](docs/designs/ci.md)). Each job runs a make target, so you can run the same checks:

```sh
make ci           # the checks CI would run for your branch: the areas it changed since origin/main
make ci-<area>    # one CI job: lint, go, docs, api, api-breaking, web, skills or manifest
make check        # every static check: lint, vet, type-checks, generated files fresh, versions agree
make test         # every build and test: Go (with -race), the SDK, the frontend, the skills
```

`make ci` starts by saying which areas it runs and which it skips. Commit lint, the dependency review, and the check that a release PR is the bot's run only in CI.

CI also runs every job on `main` each hour that `main` changed, whatever the change (`full_ci.yml`), to catch what the areas miss. To start one by hand, for example to retry after a fix: `gh workflow run continuous_integration.yml --ref main`.

golangci-lint and sqlc run at the versions `tools/go.mod` pins, as CI's do. The Go tests run with `-race`, as CI's do. `GO_TEST_FLAGS=` turns it off, for a faster run that misses data races.

Some Go tests run commands against real sidecars (`internal/app/sidecars_test.go`), and the dev warehouse (`docker compose -f docker-compose.dev.yml up -d postgres`). They skip themselves unless `ANFRA_NODE_BIN` and `ANFRA_CANAL_BIN` are both set, and `make test` then says so. `make ci-sidecars` starts the warehouse and runs those tests alone, as CI does, against the pinned sidecars or your own. `make test-sidecars` runs every Go test with them; `make test` runs them too when `.env.local` names both, after checking their versions.

### The skills

The anfra skills' source is in `skills/`: the `anfra` plugin, its marketplaces for each agent, and the README that people install from. `pnpm skills:check`, which `make test` runs, checks them: each skill's front matter, the links between them, the session hook's tests, and the facade's build and publish.

- **The source carries no version.** The build writes it into the manifests, and the stamp at the end of each skill, when a release publishes them. A skill in `skills/` must not end with a stamp.
- **To see what a release would publish:** `pnpm skills:build --version 0.0.0 --source dev --out /tmp/anfra-skills`.
- **Commits** that change them take the `skills` scope. `pnpm bump` writes them into `skills/CHANGELOG.md` too, which is published with the skills.

See [where the skills live](docs/designs/agent-setup.md#where-the-skills-live).

#### Writing a skill for anfra users

A skill is a shortcut to anfra's commands, not a reference to them. [skills/AGENTS.md](skills/AGENTS.md) says how to write one.

### When the API changes

An op's input or answer is part of the core API's contract:

```sh
scripts/openapi.sh generate            # api/openapi.yaml, from the commands
pnpm --filter @holistics/anfra-sdk generate       # the SDK's types (web/sdk/src/api/schema.d.ts), from it
```

Commit both. CI refuses a stale one, and a breaking change that no commit declares (`feat!:`, or a `BREAKING CHANGE:` footer). See [commands and API](docs/designs/commands-and-api.md).

### When a store's SQL changes

A store's SQL is generated into Go: sqlc, at the version `tools/go.mod` pins, turns its `queries.sql` into typed code in `gen/`, checked against its schema, the migrations in `migrations/` (the query cache's store, `internal/querycache/store/sqlite`). After changing either, or adding a migration:

```sh
scripts/sqlc.sh generate    # each store's gen/, from its queries.sql and migrations
```

Commit it. CI refuses stale code (`scripts/sqlc.sh diff`).

## Observability

What a trace records, and what may leave the user's machine, is set out in [observability](docs/designs/observability.md). This section is what to do when you change it.

**To see your build's traces,** run `bin/anfra experimental observability init` in a test repo, start the compose file its hint names, and set the endpoint it names in the repo's `.anfra/config.local.yml`. Run `bin/anfra`, not the `anfra` on your `PATH`, or the traces come from the installed release.

**A new op needs no tracing code.** `shared/apikit` gives each op its span, `anfra.op.<op>`, with `anfra.op`, `error.type`, the caller's attributes, and its input and answer as payload events.

**When you add to a trace:**

- **An answer that holds rows or SQL** implements `apptracing.Payloader`, so its payload leaves them out (`internal/command/query/result.go`).
- **An attribute or event** is declared in `shared/telemetry/keys.go`, and set with `apptracing.SetAttributes(ctx, telemetry.X.Is(v))`. Lint refuses setting one on a span directly. Name it by the [naming rules](docs/designs/observability.md#attribute-names), and declare it `data` or `meta` by [data in spans](docs/designs/observability.md#user-data). Declare it `meta` only when no value it can hold comes from the user: nothing downstream catches that mistake, so a reviewer checks every new `meta(...)`.
- **A span** is named for its step or route, never for a value such as a dataset, a file or a path: the filter doesn't change span names.

**Before you finish:**

- `go test ./shared/telemetry/ ./cmd/anfra/` checks the registry, the docs' tables and the root span's attributes. The registry test runs only the commands it lists, so add yours there when it sets new attributes (`TestEveryRecordedKeyIsDeclared`).
- `make test-sidecars` runs `TestNoDataLeavesInTraces`: a canary value through anfra and the real sidecars, which must not be exported with data off, and must be with data on. CI doesn't run it, so run it after changing what a query records, and before pinning a new sidecar release.

## Commits and releases

Commit messages are checked by commitlint, in a git hook and in CI: the rules, types and scopes are in `commitlint.config.mjs`. `pnpm commit` writes one interactively.

Each release starts as a release candidate (rc), which anfra Cloud releases with first. `release_candidate_pr.yml` opens the rc PR every day but Sunday, on `release/rc`, at the rc the commits since the last release call for (`pnpm bump next`; `pnpm next-version` prints it). It updates `manifest.yml`, the SDK's version and the rc's section of `CHANGELOG.md`, which you can edit there. Merging it tags the rc, which the release workflows publish as a prerelease, and the rc's build opens the release PR, on `release/next`. Merge that once anfra Cloud runs the rc: it tags the rc's commit as the release, and the workflows publish the binaries, the image, the SDK on npm, and the skills to [holistics/anfra-skills](https://github.com/holistics/anfra-skills), when they changed. Run `release_candidate_pr.yml` by hand to cut the next rc, to name it, or to put it on a new branch, for an rc that needs commits of its own. See [release](docs/designs/release.md).

The Docker image is built from release binaries; the `Dockerfile`'s header says how to build it locally.

### Cloud login URL

Optionally set `ANFRA_CLOUD_URL` when running `make build` or `make build-dev` to embed the
cloud servers bare `anfra auth login` offers. Builds validate supplied values, but do not
require one. A release embeds the servers `manifest.yml` lists under `cloud_servers`, each an
`id`, a `label`, and a `url` unless it's upcoming. `scripts/cloud-url -manifest manifest.yml`
checks them, and turns them into this format. `make build` doesn't read the manifest, so a
local build offers the production servers only if you set them.

The value is one server's URL, or a list of servers separated by `;`. Each entry in a list is
`Label=URL`, or a label alone for a server that isn't available yet:

```sh
ANFRA_CLOUD_URL="United States=https://us.anfra.ai;Europe;Asia Pacific;Middle East"
```

Login shows a server without a URL as upcoming, and the cursor skips it. Labels can't contain
`'`, because the build passes the value to the linker in single quotes. In `.env.local`, write
the value without quotes, because make keeps them as part of it. Pass the value on make's
command line (`make build ANFRA_CLOUD_URL=...`) to override `.env.local`'s.

Set `ANFRA_CLOUD_SUPPORT_EMAIL` too, a bare address, and login shows "Need another region? Send
us an email at <address>." under the build's servers, the address a `mailto:` link. A release
embeds `manifest.yml`'s `cloud_support_email`. Login hides the note when a runtime
`ANFRA_CLOUD_URL` replaces the build's servers, since that address is for the build's.

At runtime, `ANFRA_CLOUD_URL` overrides the built-in list, in the same format. An explicitly
empty value disables it. Bare `anfra auth login` shows the servers alongside organization URL
entry; with neither setting, it goes straight to URL entry. The binary does not load
`.env.local`; set the runtime override in the shell or process environment.
Without terminal stdin and stderr, supply an explicit organization URL.

Each URL must be an absolute HTTPS origin, or HTTP on literal `127.0.0.1` or `[::1]` for
local testing, without userinfo, query, fragment or a path other than `/`. Login lowercases
the scheme and hostname and removes the default port and final slash.

For a local cloud server, run `ANFRA_CLOUD_URL=http://127.0.0.1:5173 bin/anfra auth login`.
Use the cloud's public origin (Vite in local development), not `localhost` for HTTP.

## Debugging

- **Logs:** each repo's go to `<ANFRA_HOME>/repos/<repo id>/logs/anfra.log` (`~/.anfra` by default; `anfra status` in the repo prints the path), anfra's records and the sidecars' stderr together. `anfra serve` also writes them to stderr, and `ANFRA_LOG_STDERR` changes that for any command (`1` on, `0` off); `LOG_LEVEL` sets the level. A Data App open in `anfra serve` adds its runtime errors and console warnings there too, as `"service":"app"` lines with the app's path (`ANFRA_NO_APP_LOGS=1` turns that off); see [errors in a Data App](docs/designs/errors/data-apps.md#where-they-go-per-host).
- **Traces:** set `ANFRA_EXPERIMENTAL_OBSERVABILITY=1`, and `OTEL_EXPORTER_OTLP_ENDPOINT` to a collector's OTLP/HTTP receiver. One command or request becomes one trace, through to anfra-node. See [observability](#observability).
- **Versions:** a build from source reports `<release>+<commit>[.dirty]` (`anfra version`), so a log or trace says which source it came from.

See [configs](docs/usage/configs.md) for every setting.

## Known pitfalls

- **"anfra serve is already running for this repo"** under `make dev`: air can leave a server running when changes arrive while it rebuilds, and the next one then refuses to start. Stop the stray `anfra serve` (it is still listed by `anfra status` in that repo).
- **A build with `-tags embed_sidecar` or `-tags embed_docs`** embeds whatever is in `internal/sidecar/*/assets/` or `internal/docs/assets/` (git-ignored), which can be stale. Only releases need those tags.
- **Images built on anfra's:** a root `RUN` step that writes to `$HOME` leaves root's files in anfra's home. See [docker](docs/usage/docker.md).
