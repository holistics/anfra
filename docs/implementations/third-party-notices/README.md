# Third-party notices: how the work splits

Every anfra release, on Linux, macOS and Windows, carries the license notices
of everything inside it, and `anfra licenses` prints them. Each repo writes the
notices for what it builds; anfra joins them.

This file is the index. Each module has its own spec, named by its id.

| Module id | Repo | What it does | Depends on |
|---|---|---|---|
| `canal-notices` | holistics/canal | Each anfra-canal release ships a notices file per target: canal's Go modules, DuckDB and its libraries, and on Windows the MinGW runtime | — |
| `node-notices` | holistics/holistics-core | Each anfra-node release ships one notices file: anfra-node's npm packages and Bun (the same on every target) | — |
| `anfra-licenses` | holistics/anfra | Writes anfra's own notices (Go modules, web JS and fonts), joins them with the two sidecars' files, embeds the result, adds `anfra licenses` | `canal-notices`, `node-notices` |

Build order: `canal-notices` and `node-notices`, in either order or together,
then `anfra-licenses`.

The notices file's format is defined once, in
[canal-notices.md](canal-notices.md#the-notices-file); the other
modules write and read the same format.

## Decided

- Each repo writes the notices for what it builds, in the same job that builds
  it, so the notices match what ships.
- The command is `anfra licenses`, as GitHub CLI's `gh licenses`.
- Go modules are listed with `go-licenses` in both anfra and canal, so their
  lists come out the same.
- DuckDB's notice is a fixed text, committed in canal, starting with its
  version; a check fails when the pinned version moves without it. Bun's is
  fetched from Bun's repo at the version that builds anfra-node, so it can't
  go stale.
- A sidecar release without its notices file stops anfra's release, as a
  missing binary does today.
- License checks on PRs: anfra's `dependency-review` job and canal's
  `licensed` check already refuse licenses outside their allowed lists;
  anfra-node had none, so `node-notices` adds one, scoped to the packages
  anfra-node ships (`notices.mjs --check`, with anfra's allowed list).
- holistics/anfra#172 ships no notices: its Windows-only
  `THIRD_PARTY_NOTICES.txt` was removed (2026-12-17), so every platform gets
  its notices together, from `anfra-licenses`.

## Not in this work

- Publishing anfra-node's JS bundle for JavaScriptCore's LGPL-2 (so users can
  rebuild anfra-node with their own JavaScriptCore). Decided: not published
  for now; the risk is accepted, to be reviewed later
  ([plan, Pending](plan.md#pending-javascriptcores-lgpl-2-in-anfra-node)).
- canal's `.licensed.yml` allowing `lgpl-3.0`: worth raising with canal's
  owners, separately.
