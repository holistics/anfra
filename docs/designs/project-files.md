# Which files belong to a project

> Status: 2026-12-24. Proposal. Step 1 is written on a holistics-core branch and not merged. Nothing else is built.

An anfra project is a folder. Next to the user's models, datasets and Data Apps, that folder also holds files that have nothing to do with the project: Git's data, installed packages, and files that editors and coding agents keep for themselves.

So anfra has to decide which files belong to the project. It does this in two main places:

- **Local commands**, such as `anfra validate` and `anfra query`, load the project's AML and compile it.
- **`anfra publish`** sends the project to anfra Cloud, where the rest of the team uses it.

The two should always agree. Today they don't, so a project can work on your machine and break on Cloud, or the other way around.

This doc proposes one rule for both, and an `ignore` setting for folders that only the user knows about.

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

Linh asks Claude Code to work on a fix. To keep that work separate, Claude Code creates a Git worktree, which is a second full copy of the project. It puts the copy inside the project, in `.claude/worktrees/`:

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

Queries on datasets that use `orders` stop working too. Linh didn't change anything in the project. The only clue is the path in the error, and it doesn't say what to do about it.

Publish doesn't have this problem, because it skips every folder whose name starts with a dot.

### Publish takes too little

That same dot rule causes the second bug. `.holistics/` starts with a dot as well, but it's part of the project. It holds:

- `settings/`, such as the project's tags, with their colors and descriptions
- `modules/`, which are AML modules, the same as those in the top-level `modules/` folder

Local commands load these files, so everything works on Linh's machine. Publish leaves them out, so on Cloud:

- Tags keep their name, but lose their color and description.
- A dataset that uses the module `.holistics/modules/marketing` fails with `Cannot find name 'marketing'`.

The error on Cloud points at the dataset, not at the folder that wasn't sent, so the cause is hard to find.

### Why they disagree

| File | Local commands | Publish | Should be |
|---|---|---|---|
| `models/orders.model.aml` | used | used | used |
| `.claude/worktrees/fix-1/models/orders.model.aml` | **used** | skipped | skipped |
| `.holistics/settings/tags.aml` | used | **skipped** | used |

Each bold cell is one of the bugs above. Fixing them one by one would work for now, but the cause would stay: the rule is written separately in each place. The file watcher, which reloads `anfra serve` when a file changes, has its own copy too.

![Today, local loading, publish and the file watcher each have their own rule. In the proposal, one rule in anfra picks the files for all three.](project-files.svg)

## Goals

- Local commands, publish and the file watcher use the same files.
- Worktrees made by coding agents don't break a project.
- `.holistics/` is published.
- Users can leave out folders of their own.

Not goals:

- Reading `.gitignore`.

## The rules

| # | anfra skips | Example | Who decides |
|---|---|---|---|
| 1 | Names that start with `.`, and `node_modules` | `.claude/`, `.git/`, `apps/sales/.env` | Built in |
| 2 | Paths listed in `ignore` | `/examples` | The project |

Rule 1 has two exceptions:

- **`.holistics/`** at the project's root. Its `.aml` files are used and published.
- **`.anfra/config.yml`**, which is published as it is today.

After skipping those, anfra uses two kinds of files:

- **`.aml` files**, in any folder. They define the models and datasets, and anfra compiles them.
- **Everything in `apps/`.** These are the Data Apps: the pages people open, and the images and scripts they use.

It leaves out everything else, such as `README.md`. This is how publish already works today.

### The `ignore` setting

```yaml
# .anfra/config.yml

# Files and folders that aren't part of this project.
# anfra already skips node_modules and dot-folders, except .holistics.
ignore:
  - /examples
  - /models/draft.model.aml
```

- Each entry is one file or folder. A folder includes everything in it.
- Paths start at the project's root. There are no wildcards.
- It adds to rule 1 and can't turn it off.
- It covers `apps/` as well as AML.
- It's empty by default, and `anfra init` writes `ignore: []` with the comment above.
- It isn't allowed in `config.local.yml`. That file is personal, and one person's choice would remove files for the whole team.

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

Only paths inside the project count. Running anfra from inside `.claude/worktrees/fix-1` works, because that folder is then the root.

## How it works

The rule stays in `shared/repoformat`, which already defines resource folders and resource files. anfra Cloud imports the same package.

The main change is for local commands. anfra-node compiles the AML, and today it scans the folder itself. Instead, anfra will pick the files and send anfra-node the list:

```jsonc
// request to anfra-node
{
  "repoPath": "/home/linh/my-project",
  "files": [".holistics/settings/tags.aml", "models/orders.model.aml"]  // new
}
```

This keeps the rule in one language. If anfra sent the `ignore` entries instead, Go and TypeScript would each have to match them, and could drift apart again.

The cost is a bigger request: about 150 KB for a project with 3,400 AML files, by estimate. We should measure it before release.

anfra-node keeps its own scan, with rule 1, for older anfra versions that don't send a list.

### Ignoring files that are already published

A publish replaces everything on Cloud, so a file that isn't sent is deleted there. If `/examples` is already published and you add it to `ignore`, the next publish removes it.

That's intended. `ignore` means "not part of this project", so it has the same result as deleting the folder. Two things support it:

- `config.yml` is committed and published, so the whole team has the same list.
- On Cloud, only someone who manages the project's settings (an Admin, by default) can publish a change to `ignore`.

Publish has a check to change. It stops when a file on Cloud is also on your disk but wasn't selected, because that usually means a mistake. It should allow files that `ignore` leaves out.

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

## Alternatives

| Option | For | Against |
|---|---|---|
| **Built-in rule, plus `ignore`** (chosen) | Works with no setup, and can't be broken by accident | No way to load AML from another dot-folder |
| Put the defaults in the config, for users to edit | Users see and control everything | Someone adding `examples` can drop `node_modules` by mistake. Projects that have the list never get better defaults |
| Read `.gitignore` | Nothing new to learn | Generated AML is often git-ignored but still needed. Personal Git rules differ between machines |
| A separate `.anfraignore` file | Familiar | A second place for project settings, when `config.yml` is already shared and published |
| Skip only `.claude/worktrees` | Smallest change | Breaks again with the next tool that keeps copies in its own folder |

## Pros and cons

Pros:

- What works locally is what gets published.
- Existing projects are fixed without editing anything.
- New rules go in one place.

Cons:

- Anyone who keeps AML in another dot-folder has to move it. Publish already skips those files.
- anfra and anfra-node have to change together for the file list.

## Edge cases

| Case | What happens |
|---|---|
| A worktree in a normal folder, such as `worktrees/fix-1` | Still loaded, so names are duplicated. Add it to `ignore` (see [Later](#later-nested-projects)) |
| An `ignore` entry matches nothing | anfra warns, since it's probably a typo |
| An `ignore` entry is removed later | The files are part of the project again, and the next publish sends them |
| An ignored file still exists on Cloud, and a teammate changes it before getting the new `ignore` | Pull reports a conflict. The user's own version is in the pull's backup. We accept this because it should be rare |
| A symlink to a folder | Not followed. Publish already works this way, and local commands will too |

## Rollout

| Step | Change | Where |
|---|---|---|
| 1 | Local commands skip dot-folders and `node_modules`, except `.holistics/` | anfra-node |
| 2 | Publish `.holistics/` | anfra, anfra Cloud |
| 3 | One rule, with the file list sent to anfra-node | anfra, anfra-node |
| 4 | The `ignore` setting | anfra, anfra Cloud |

Step 1 fixes the worktree bug by itself, so it can ship first.

Older versions need care in two steps:

- **Step 2: update Cloud before the CLI.** Cloud checks uploads with the same rule, and would refuse `.holistics/` files from a newer CLI. After someone publishes those files, teammates on an older CLI can't pull until they update.
- **Step 4: an older CLI or Cloud refuses `ignore`,** because anfra rejects settings it doesn't know. The release notes should say to update first. A Cloud too old to support `config.yml` is the exception: publish warns that the config wasn't sent, but still removes the ignored files.

## Testing

- One list of paths and expected results, checked against local loading, publish and the watcher.
- A project with a worktree in `.claude/worktrees` validates, and its datasets can be queried.
- A project with tags and a module in `.holistics/` gives the same result locally and after a publish.
- Ignoring a published folder removes it from Cloud and leaves it on disk.

## Later: nested projects

A worktree can also be in a normal folder:

```
my-project/
  .anfra/config.yml
  worktrees/fix-1/
    .anfra/config.yml      <- a second project starts here
    models/orders.model.aml
```

anfra could skip any subfolder that has its own `.anfra/config.yml`. Go does this with `go.mod`, and [Bazel](https://bazel.build/concepts/build-ref) does it with `BUILD` files.

We're leaving this out for now:

- Rule 1 already covers Claude Code's worktrees, and `ignore` covers the rest.
- It can hide files by accident. If someone runs `anfra init` in `models/finance/` by mistake, that folder would stop loading, and the next publish could remove it from Cloud.

If users ask for it, anfra should name each folder it skips, and ask before a publish deletes files because of it.

## Open questions

1. When `ignore` removes files from Cloud, should publish list them, or ask first? This doc assumes neither, since deleting a file and publishing doesn't ask today.
2. Publish refuses a symlinked `.aml` file with an error. Should local commands refuse it too, or keep reading it?
