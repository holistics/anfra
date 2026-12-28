# Which files belong to a project

> Status: 2026-12-24. Proposal. Rollout Step 1 is written on an unmerged `holistics-core` branch. Nothing else is built yet.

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

The person who added `ignore` keeps their local copy. For teammates, the next pull removes the files, as it does for any file deleted on Cloud.

Pull already stops if a file is on Cloud and on your disk, but anfra skips it locally. We keep this check so pull doesn't overwrite your local copy. This can happen if you ignore a published file, and a teammate publishes before you do. To fix it, remove the `ignore` entry, pull, then add it back. The error message should say so.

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

Reading `.gitignore` is deferred. We can add it later alongside `ignore`.

## Rollout

### Steps

| Step | What changes | Where |
|---|---|---|
| 1 | `anfra-node` skips `node_modules` and names that start with `.` when it scans the project folder, except the root `.holistics/`. This fixes the worktree bug. | `anfra-node` |
| 2 | We remove the folder scan from `anfra-node`. The `anfra` CLI selects the files with the rule in `shared/repoformat`, and sends their paths in each compile request, in a new `files` field. The file watcher uses the same rule. | `anfra`, `anfra-node` |
| 3 | Publish uses the same rule, so it now includes `.aml` files in the root `.holistics/`. `shared/repoconfig` accepts the `ignore` setting. Both the CLI and Cloud import these packages. | `anfra`, anfra Cloud |

Steps 1 and 2 only affect local commands. Step 3 needs a new CLI and a new Cloud, so the rest of this section is about releasing it.

### The release timing problem

The CLI selects the files to publish, and Cloud checks each path again with its own copy of the rule. The two are released separately, so for a while they can have different rules:

- **If we release the CLI first,** it sends `.holistics/` files, and Cloud refuses the whole publish because its old rule doesn't allow those paths.
- **If we deploy Cloud first** and require the new rule, Cloud has to refuse every old CLI. Users can't publish until we release the new CLI.

### The solution: add a feature toggle on anfra Cloud

We add a feature toggle, `project_files_v2`, so that Cloud supports both the old flow and the new flow. It's off by default.

1. Deploy Cloud with the toggle off. Nothing changes for users.
2. Release the new CLI.
3. Turn the toggle on.

| CLI | Toggle off (old flow) | Toggle on (new flow) |
|---|---|---|
| Old | Works as today | Must update the CLI to pull or publish |
| New, project without `.holistics/` or `ignore` | Works as today | Works |
| New, project with `.holistics/` or `ignore` | Can't publish yet | Works |

**Example:** Anna has the new CLI, and a project with a `.holistics/` folder. If Anna publishes while the toggle is off, Cloud returns:

```
Not published, because this server doesn't support .holistics/ yet.
If your company hosts anfra Cloud, ask its admin to set
ANFRA_BI_PROJECT_FILES_V2=1. Otherwise, try again later.
```

Once the toggle is on, Anna can publish. Ben still has the old CLI, so a pull or publish returns:

```
Run `anfra update`, then try again.
```

### Pros and cons of the feature toggle

Pros:

- **We choose when to switch.** The CLI and Cloud don't have to be released at the same time.
- **It's simple.** Cloud needs a feature toggle and a version check, with no database change.
- **We can roll back** by turning the toggle off.

Cons:

- **New CLI, toggle off:** projects with `.holistics/` or `ignore` can't be published yet. We should turn the toggle on soon after the CLI release.
- **Toggle on:** users with an old CLI must update.
- **We turn the toggle on by hand.** Admins of a self-hosted Cloud do the same for theirs.
- **Rollback isn't a clean undo.** Some projects that already use `.holistics/` or `ignore` are affected, and we accept that (see [Rollback](#rollback)).

### How it works on Cloud

Cloud has two environment variables:

| Variable | Meaning |
|---|---|
| `ANFRA_BI_PROJECT_FILES_V2` | The feature toggle: old flow or new flow. Off by default. |
| `ANFRA_BI_PROJECT_FILES_V2_MIN_CLI` | The oldest CLI version the new flow accepts, such as `0.31.0`. It has a default, so most admins never set it. |

Cloud reads the toggle when it starts, and uses it in these places:

| | Toggle off (old flow) | Toggle on (new flow) |
|---|---|---|
| **Publish** | Checks paths with the old rule. Refuses `.holistics/` files, and `ignore` in `.anfra/config.yml`. | Checks paths with the new rule. Accepts both. |
| **List files for a pull** | Leaves out `.holistics/` | Includes `.holistics/` |
| **CLI version** | Not checked | Refuses publish and pull file-list requests if the version in the `User-Agent` header (such as `anfra/0.30.0`) is below `ANFRA_BI_PROJECT_FILES_V2_MIN_CLI` |

`shared/repoformat` keeps both rules until we remove the toggle, because Cloud needs the old one for the old flow.

Old CLIs already print the errors that Cloud returns, so users see the "Run `anfra update`" message without a CLI change.

Once most users have updated, we remove the toggle and the old flow.

### Self-hosted Clouds that aren't updated

An old version of Cloud doesn't have the toggle. With a new CLI, projects without `.holistics/` or `ignore` work as today. For projects that use `.holistics/` or `ignore`, publish fails with an error that Cloud already has. The old Cloud doesn't know `ignore`, but it puts the name of any unknown setting into its message:

| The project has | Error from the old Cloud |
|---|---|
| `.holistics/` | ".holistics/settings/tags.aml is not part of an anfra repo: a publish carries .aml files, Data Apps under apps/, and .anfra/config.yml, outside other dot-folders and node_modules." |
| `ignore` | "This organization's server doesn't support ignore yet, which a newer anfra added. Remove it from .anfra/config.yml to publish now, or publish it once the server is updated." |

### Rollback

If there's a serious bug after the release:

1. **Turn the toggle off on Cloud.** Cloud goes back to the old flow, and old CLIs work again.
2. **Withdraw the new CLI.** We mark the previous version as the latest on GitHub, so `anfra update` and the install script stop installing the new one. Users who already have it can install the previous version by hand.
3. **Release a fix, then turn the toggle on again.** If the bug was in the CLI, some users still have the bad version. For example, if `0.31.0` is bad and `0.31.1` has the fix, we first set `ANFRA_BI_PROJECT_FILES_V2_MIN_CLI=0.31.1`. Cloud then asks anyone on `0.31.0` to update.

Most projects aren't affected. Projects that already published `.holistics/` or `ignore` are affected:

- **`.holistics/`:** with the toggle off, Cloud leaves these files out when it lists files for a pull. The next publish can then remove them from Cloud, and a pull can remove them from teammates' folders.
- **`ignore`:** users have to delete it from `.anfra/config.yml` before they can publish again.

We can accept this because:

- Few projects will use these features right after the release.
- Turning the toggle off doesn't break published dashboards. Cloud still compiles every `.aml` file in the published version, until someone publishes a new one.
- Teams that use Git can get removed files back.
