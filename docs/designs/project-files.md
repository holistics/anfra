# Which files belong to a project

> Status: 2026-12-30. Proposal. All of it is written, on branches that aren't merged yet: `anfra` (this one), `holistics-core` and anfra Cloud.

An anfra project is a folder. Next to the user's models, datasets and Data Apps, that folder also holds files that have nothing to do with the project: Git's data, installed packages, and files that editors and coding agents keep for themselves.

So anfra has to decide which files belong to the project. It does this in three places:

- **Local commands**, such as `anfra validate` and `anfra query`, load and compile the project's `.aml` files, which define its models and datasets.
- **`anfra publish`** sends the project to anfra Cloud, so the rest of the team can use it. They get the files with `anfra pull`.
- **The file watcher** reloads `anfra serve` when a project file changes.

All three should always agree. Today they don't, so a project can work on your machine and break on Cloud, or the other way around.

This doc proposes one rule for all three, and an `ignore` setting for folders that only the user knows about.

## The problem

We'll use one project throughout this doc:

```
my-project/
  .anfra/config.yml
  .holistics/settings/tags.aml      <- the project's tags
  models/orders.model.aml
  node_modules/                     <- installed packages
```

### Local commands take too much

Anna asks Claude Code to work on a fix. To keep that work separate, Claude Code creates a Git worktree, which is a second full copy of the project. It puts the copy inside the project, in `.claude/worktrees/`:

```
my-project/
  .claude/worktrees/fix-1/
    models/orders.model.aml         <- the copy
  models/orders.model.aml           <- the original
```

Local commands load every `.aml` file they find in the folder, so they load both. Now `orders` is defined twice:

```
Duplicated name 'orders' (there is another 'orders' in file
'/.claude/worktrees/fix-1/models/orders.model.aml').
```

Queries on datasets that use `orders` stop working too. Anna didn't change anything in the project. The only clue is the path in the error message, and the error doesn't say how to fix it.

Publish doesn't have this problem, because it skips every folder whose name starts with a dot.

### Publish takes too little

That same dot rule causes the second bug. `.holistics/` starts with a dot as well, but it's part of the project. It holds:

- `settings/`, such as the project's tags, with their colors and descriptions
- `modules/`, which are AML modules, the same as those in the top-level `modules/` folder

Local commands load these files, so everything works on Anna's machine. Publish leaves them out, so on Cloud:

- Tags keep their name, but lose their color and description.
- A dataset that uses the module `.holistics/modules/marketing` fails with `Cannot find name 'marketing'`.

The error on Cloud points at the dataset, not at the folder that wasn't sent, so the cause is hard to find.

### Why they disagree

| File | Local commands | Publish | Should be |
|---|---|---|---|
| `models/orders.model.aml` | used | used | used |
| `.claude/worktrees/fix-1/models/orders.model.aml` | **used** | skipped | skipped |
| `.holistics/settings/tags.aml` | used | **skipped** | used |

Each bold cell is one of the bugs above. Fixing them one by one would work for now, but the cause would stay: the rule is written separately in each place.

![Today, local loading, publish and the file watcher each have their own rule. In the proposal, one rule in anfra picks the files for all three.](project-files.svg)

## Goals

- Local commands, publish and the file watcher use the same files.
- Worktrees made by coding agents don't break a project.
- `.holistics/` is published.
- Users can leave out folders of their own.

Not goals:

- Reading `.gitignore`. We can add it later.

## The rules

| # | anfra skips | Example | Who decides |
|---|---|---|---|
| 1 | Names that start with `.`, and `node_modules` | `.claude/`, `.git/`, `apps/sales/.env` | Built in |
| 2 | Paths listed in `ignore` | `/examples` | The project |

Rule 1 has two exceptions:

- **`.holistics/`** at the project's root. Its `.aml` files are used and published.
- **`.anfra/config.yml`**, which is published as it is today.

From the remaining files, anfra uses two kinds:

- **`.aml` files**, in any folder. They define the models and datasets, and anfra compiles them.
- **Everything in `apps/`.** These are the Data Apps: the pages people open, and the images and scripts they use.

Apart from `.anfra/config.yml`, anfra leaves out everything else, such as `README.md`. This is how publish already works today.

anfra doesn't follow symlinked folders. Publish already works this way, and local commands will too.

### The `ignore` setting

```yaml
# .anfra/config.yml

# Files and folders that aren't part of this project.
# anfra already skips node_modules and names starting with ".", except .holistics.
ignore:
  - /examples
  - /models/draft.model.aml
```

- Each entry is one file or folder. A folder includes everything inside it.
- Each path must start with `/`, which means the project's root. There are no wildcards.
- `ignore` adds to rule 1 and can't override it.
- `ignore` covers `apps/` as well as AML, so `anfra serve` doesn't list or open an ignored app.
- `ignore` can't include `.anfra/`, because that folder holds the setting itself.
- `ignore` is empty by default. `anfra init` writes it commented out, because older CLIs refuse unknown settings even when empty.
- `ignore` isn't allowed in `config.local.yml`. That file is personal, and publishing with it would remove files on Cloud for the whole team.

### The result

| File | In the project? | Why |
|---|---|---|
| `models/orders.model.aml` | Yes | |
| `apps/sales/index.html` | Yes | |
| `.holistics/settings/tags.aml` | Yes | Exception to rule 1 |
| `.claude/worktrees/fix-1/models/orders.model.aml` | No | Rule 1 |
| `apps/sales/.env` | No | Rule 1 |
| `examples/demo.model.aml` | No | Rule 2 |
| `README.md` | No | Not AML, and not in `apps/` |

The rules only look at paths inside the project. Running `anfra` from inside `.claude/worktrees/fix-1` still works, because that folder becomes the root.

## How it works

The rule stays in `shared/repoformat`, a Go package that both the `anfra` CLI and anfra Cloud import.

The main change is for local commands. The CLI uses `anfra-node`, a TypeScript program, to compile the AML. Today, `anfra-node` scans the project folder itself. In this proposal, the CLI picks the files and sends `anfra-node` the list in each compile request:

```jsonc
// request to anfra-node
{
  "repoPath": "/home/anna/my-project",
  "files": [".holistics/settings/tags.aml", "models/orders.model.aml"]  // new
}
```

This keeps the matching logic in one language. If `anfra` sent the `ignore` entries instead, both Go and TypeScript would have to implement the matching rule, and they could drift apart again.

The request gets bigger: about 150 KB for 3,400 AML files, by estimate.

If a request for a folder has no `files`, `anfra-node` returns an error.

### Ignoring files that are already published

A publish replaces the project on Cloud, so a file that isn't sent is deleted there. If `/examples` is already published and you add it to `ignore`, the next publish removes it.

That's intended. `ignore` means "not part of this project", so it has the same result as deleting the folder. Two things keep this safe:

- `config.yml` is published with the project, so the whole team gets the same list.
- On Cloud, only someone who manages the project's settings (an Admin, by default) can publish a change to `ignore`.

Publish names the ignored files it removed from Cloud. The person who added `ignore` keeps their local copy. For teammates, the next pull removes the files, as it does for any file deleted on Cloud, and says why.

Pull works as normal, even for files you ignore. If you and a teammate both changed the same file, you get a conflict. There's one exception: if a file is gone from Cloud, or you can no longer read it there, and you already ignore it, pull keeps your copy.

If you have your own unpublished files in a folder a teammate ignores, they stay on your machine but are no longer published, and pull names them. Cloud also refuses a publish that includes files its own `ignore` list covers.

## What other tools do

| Tool | Always skips | User setting | Reads `.gitignore`? |
|---|---|---|---|
| [Go](https://github.com/golang/go/blob/master/src/cmd/go/internal/help/helpdoc.go) | Names starting with `.` or `_`, `testdata`, nested modules | `ignore` in `go.mod`, adds | No |
| [Rill](https://github.com/rilldata/rill/blob/main/runtime/drivers/repo.go) | A fixed list, such as `.git` and `node_modules` | `ignore_paths` in `rill.yaml`, adds | Not in its ignore check |
| [dbt](https://docs.getdbt.com/reference/dbtignore) | Reads only set folders, such as `models/` | A `.dbtignore` file | Not mentioned in its docs |
| [ESLint](https://eslint.org/docs/latest/use/configure/ignore) | `node_modules`, `.git` | In its config, adds, and can un-ignore | Only if you import it |
| [Ruff](https://docs.astral.sh/ruff/settings/) | About 20 folder names | One setting replaces the list, another adds to it | Yes |
| [Prettier](https://prettier.io/docs/ignore) | `node_modules`, `.git` and similar | A `.prettierignore` file | Yes |

Go and Rill are the closest to anfra: they load a project from a folder that has a config file. Both use a built-in list that the user can add to, and so does this proposal.

The tools that read `.gitignore` by default are linters and formatters. If they miss a file, it goes unformatted. If anfra misses a file, a dataset disappears.

## Pros and cons

Pros:

- What works locally is what gets published.
- Works with no setup, and can't be broken by accident.
- Existing projects are fixed without editing anything.
- New rules go in one place.

Cons:

- Anyone who keeps AML in another folder that starts with `.` has to move it. Publish already skips those files.

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| Put the defaults in the config, for users to edit | Users see and control everything | Users can delete a default by accident, and then the worktree bug comes back. If we add a new default in a later anfra version, existing projects don't get it, because the old list is already written in their config |
| A separate `.anfraignore` file | Familiar | A second place for project settings, when `config.yml` is already shared and published |
| Skip only `.claude/worktrees` | Smallest change | Breaks again with the next tool that keeps copies in its own folder |

Reading `.gitignore` is deferred. We can add it later as a setting that's off by default. First we need to decide what happens for people who don't use Git, because `.gitignore` isn't published.

## Rollout

### What changes where

Everything ships in the same release:

| Change | Where |
|---|---|
| We remove the folder scan from `anfra-node`. The `anfra` CLI selects the files with the rule in `shared/repoformat`, and sends their paths in each compile request, in a new `files` field. The file watcher uses the same rule. This fixes the worktree bug. | `anfra`, `anfra-node` |
| Publish uses the same rule, so it now includes `.aml` files in the root `.holistics/`. `shared/repoconfig` accepts the `ignore` setting. Both the CLI and Cloud import these packages. | `anfra`, anfra Cloud |

The first change only affects local commands. The second needs a new CLI and a new Cloud, so the rest of this section is about releasing it.

### The release problem

The CLI uses the file rule to pick the files to publish, and Cloud uses it to check them. The two are updated separately, so for a while they can have different rules. An old CLI doesn't know that `.holistics/` is part of the project, and an old Cloud refuses it.

### The solution: the CLI and Cloud must use the same rule

We add a new field, `project_files_version`, to the API between the CLI and Cloud. It says which version of the file rule each side uses. The new rule is `2`. Today's CLI and Cloud don't have the field, so a missing field means the old rule.

| Where | Who sends it | Who checks it |
|---|---|---|
| Publish request, and the request that lists files for a pull | CLI | Cloud |
| Status response | Cloud | CLI |

If the two sides don't match, `anfra pull`, `anfra publish` and `anfra publish status` stop, and say which side to update:

| CLI | Cloud | Pull and publish |
|---|---|---|
| New | New | Work |
| Old | New | Stop: update the CLI |
| New | Old | Stop: ask the admin to update Cloud |

This applies to every project, even one without `.holistics/` or `ignore`. Local commands, such as `anfra validate`, don't talk to Cloud, so they always work.

**Old CLI, new Cloud.** The new CLI sends its number when it publishes, and when it lists files for a pull:

```jsonc
// publish request to anfra Cloud
{
  "base": "...",
  "files": [...],
  "project_files_version": 2  // new
}
```

An old CLI doesn't send it, so Cloud refuses the request:

```
This anfra is too old for this organization. Run `anfra update`, then try again.
```

**New CLI, old Cloud.** The new Cloud also returns `project_files_version: 2` in its status response, which the CLI reads before it pulls or publishes. An old Cloud doesn't return it, so the CLI stops before it sends or pulls any files:

```
Not pulled, because this anfra needs a newer anfra Cloud. Ask your admin to update it.
To keep working until then, install the previous version:
curl -fsSL https://anfra.ai/install.sh | ANFRA_VERSION=0.31.0 bash
```

On Windows, the message shows the PowerShell command.

### Release order

1. **Test the new CLI and the new Cloud together,** before either is released.
2. **Deploy Cloud,** with the release candidate of the CLI, as we usually do. Old CLIs can't pull or publish from now on.
3. **Release the CLI right away.** Until it's out, `anfra update` has nothing to install, so this step can't wait.

For a self-hosted Cloud, the admin updates Cloud first, then users update the CLI.

### Pros and cons of this release plan

Pros:

- **It's simple.** Each side makes one check, with no special handling for `.holistics/` or `ignore`.
- **It's safe.** An old CLI can't remove `.holistics/` from Cloud, because it can't publish.
- **We can reuse it.** The next change to the rule uses `3`.

Cons:

- **Everyone has to update,** even for projects that don't use the new features. This includes CI jobs that use a fixed version.
- **Users of a self-hosted Cloud can update the CLI too early.** They have to install the previous version until their admin updates Cloud.
- **Old CLIs are blocked for a short time,** between the Cloud deploy and the CLI release.

We also considered:

| Option | Why not |
|---|---|
| A feature toggle on Cloud | Someone has to turn it on for each server |
| Let old and new versions work together | Both sides need special handling for `.holistics/` and `ignore` |

### If there's a bug after the release

We release a fix for the side that has the bug. We don't go back to a previous version:

- **CLI:** the new Cloud refuses the previous version.
- **Cloud:** the previous version refuses `.holistics/`, and old CLIs could publish again and remove it.
