# Publish and pull

> Status: `anfra publish` is built. `anfra pull`, and publish naming its base, are proposed, not built. This is the CLI's side. The org's server, its ops and how it stores repos are the server's own design.

`anfra publish` sends a repo's files to its org, where they replace the published version: all of it, so a file not sent is deleted there ([publishing](../usage/publishing.md)). When two members publish to the same org, the second publish deletes whatever the first added, and neither sees it happen. Today the CLI only warns ("This repo was last published by …") and asks for confirmation, which an agent clears with `--yes`.

This design stops a publish from replacing work it hasn't seen, with two changes that ship together:

1. **A publish names its base,** the org's revision its files were built on. The server refuses it if the org has moved on, so a publish can't replace work it hasn't seen.
2. **`anfra pull` merges the org's published files into the folder,** with a three-way merge against the base ([treemerge](treemerge.md)). Files only one side changed are merged without asking. Files both sides changed get conflict markers, which the member resolves, usually with their agent. After a pull, the published revision is the folder's base, and the next publish goes through.

The refusal is what keeps work safe. Pull is how a member gets past it. Publish doesn't pull unless asked. A refused publish offers both ways past it, which an agent can follow literally: `anfra pull` to merge and review before publishing, or `anfra publish --pull` to merge and publish in one step when the member trusts their colleagues' changes. Either way, conflicts stop it, and nothing a colleague published is removed: their work is merged in, never replaced.

```mermaid
flowchart LR
    I[anfra init, then anfra pull] -->|base = published| E
    E[edit] --> P[anfra publish]
    P -->|base is the published revision| OK[published, base = new revision]
    P -->|someone published since the base, or no base| R[refused: pull_required]
    R --> PL[anfra pull]
    PL -->|clean| V[anfra validate] --> P
    PL -->|conflicts| C[resolve with the agent] --> V
    R --> PP[anfra publish --pull]
    PP -->|clean| OK
    PP -->|conflicts| C
```

The same everywhere: pull and publish read the folder's files and anfra's own state, never the folder's git history. A folder that's a git repo behaves exactly like one that isn't ([git in the folder](#git-in-the-folder)).

## The goals it serves

- **G1. No one's published work is replaced unseen, and none is lost for good.** Replacing someone's work always passes through a member, or their agent, having it in front of them, and the org keeps every version.
- **G2. Members only make decisions when there are conflicts.** Otherwise collaborating costs at most one `anfra pull`, and nothing when nobody else published, or the pull would change nothing.
- **G3. Agents can carry the work end to end,** from pulling and resolving to getting ready to publish, asking the member when it isn't clear what to keep.
- **G4. It works for every member, with or without git, and the same wherever it runs.**

When they pull against each other: safety first, then the most convenience safety allows. The explicit pull is what G1 and G2 give together: merging without one would publish work no one has seen. And the member's intent decides what others see: an agent may pull, resolve, take a side and undo a pull, but publishing is the member's call.

## Concepts

- **Published revision:** the version of the repo the org serves now. `repos.status` names it.
- **Base:** the org's revision this folder last matched ([below](#the-base)).
- **Local, org:** the folder's version and the org's. They're `treemerge`'s "ours" and "theirs".
- **Sync state:** what the CLI keeps per org about this folder: the base, what the folder holds of it, and the pending record.
- **View:** the part of the repo a member may read, which is the part that a pull gives them ([below](#views)).
- **Pending record:** the record of a pull that isn't finished: one that's writing files, or left conflicts to resolve.

## The base

The base is the org's revision the folder last matched: the one it last published, or last pulled with no conflicts left. A three-way merge needs it to tell two kinds of difference apart. A file the org has and the folder doesn't could be a file a colleague added, or a file the member deleted. Only the base says which.

The CLI picks it the same way for pull and for publish:

1. **The folder's last sync,** from the sync state.
2. **Otherwise, the published revision, if every publishable file the org has is in the folder, with the same content.** A pull would take nothing, so there's nothing to merge. Files only the folder has are additions, which a publish sends.
3. **Otherwise, no base.** The merge uses an empty one ([treemerge, flow 2](treemerge.md#2-merge-with-no-base)).

Rule 2 covers, with one check:

- **A first publish to a new org.** An org's starting files hold no publishable file, so the rule holds for any folder, and replacing them is the point of a first publish.
- **A folder with files but no base,** such as a `git clone`, that has everything the org has, with or without files added since.
- **A folder that matches the org exactly.**

Rule 2 needs the published revision's file list, read only when the folder has no last sync. Both rules run in one step, after reading the published revision and before anything is uploaded.

## Views

An org can let a member read only part of its repo. `repos.list_files` then gives them only those files, and answers the **view**: the paths they're at, each covering what's at or under it. `""` covers the whole repo. The org's server decides what's in it. The CLI does three things with it:

- **It keeps the view and the files it was given with the base,** as `copy` in [the sync state](#the-sync-state). The server lists only what the member may read now, so it can't say later what the folder was given.
- **A publish sends the view with the base.** The server deletes a file that's in the view and not in the publish, and keeps the files outside it. The view sent is the one the folder was given, not what the member may read now. Otherwise, a folder they were given since would read as one they deleted.
- **A merge uses the files kept as its base.** So a change of access reads as a change on the org:

| Since the last pull or publish, the member… | In this folder, a pull… |
|---|---|
| Was given `finance/` | Adds its files, even when nobody has published since |
| Lost `finance/`, and hadn't edited a file in it | Deletes the file, and says why |
| Lost `finance/`, and had edited a file in it | Leaves a `modify_delete` conflict, with `no_access`, whose message says they can no longer read it. The server no longer gives the base's content, so the markers show none |

- **A publish doesn't stop for a change of access alone.** It stops, as always, when someone published and a pull would change the folder.
- **A pull says when it's partial,** without naming what's left out, since the member can't see it. A model in another folder then fails validation here as one that doesn't exist.
- **A file published outside the view isn't kept in `copy`.** The server may not list it to this member, so a pull would otherwise take it for a file they lost, and delete it. Changing that file again takes access to read its folder: the server refuses a publish that changes a file outside the view (`files_not_pulled`), since it could undo a change the member never saw.
- **An older anfra can't take a part for the whole repo.** It would see the base, not the view, and its next publish would delete everything else from the org. So when the view isn't the whole repo, the revision is written inside `copy`, where an older anfra doesn't look. It then finds no base, and stops with `pull_required`.
- **A base recorded before views has no `copy`.** If the member can read the whole repo, the base's list from the server is the same thing. Otherwise anfra can't tell which files they changed, so pull and publish refuse, and say to pull into a new folder.
- **A server from before views** refuses the new fields, and gives everyone the whole repo. `repos.status` answers `views: true` from a server that takes them. From an older one, the CLI sends none, and keeps `[""]` as the view. This is temporary, until every supported server takes views.

## Starting a folder

A folder without a base is a folder starting out: a new member, a new machine, a fresh clone, or a copy.

**`anfra init`, then `anfra pull`,** is how to join an org's existing repo. `init` writes no publishable file of its own (`.anfra/`, `.gitignore`, `AGENTS.md`, and a `.gitkeep` in each empty folder). The publishable files it does write are the org's starting files, `shared/README.aml` and `apps/shared/README.md` (`repoformat.StartingFiles`), with the same content as a new org's repo. A file both sides added with the same content is unchanged, so a folder fresh from `init` pulls with no base and gets no conflicts. Every other file of the org's is added, and the published revision becomes the base. For the same reason, the first publish from a fresh folder to a new org has nothing to pull.

```
$ anfra init acme
✓ Set up an anfra repo in acme, with 11 files.
Put your database in acme/.anfra/data_sources.yml, write models and datasets, then run `anfra validate`.
To work on a repo an org already has, run `anfra pull` in acme.

$ cd acme && anfra pull
? Which org? https://cloud.example.com/o/acme (signed in)
✓ This repo publishes to https://cloud.example.com/o/acme (.anfra/config.yml org.url).
✓ Pulled acme@4c1d07e from https://cloud.example.com/o/acme: added 42 files.
```

- **The install instructions and the skills say so:** `anfra init` to start a new repo, `anfra init` then `anfra pull` to work on one an org already has. The skills give agents `anfra pull --set-org <org>`, since an agent usually runs without a terminal.
- **`init` hints about pull,** as above.
- **Pull chooses the org as publish does.** With no org set, on a terminal, it offers the saved logins and signing in to a new one, then saves `org.url`. `--set-org` names the org directly. Without a terminal and with no org set, pull fails and names `--set-org`.
- **Pull needs an anfra repo,** a folder `init` set up. Elsewhere it fails and says to run `anfra init` first, so a mistaken pull, in a home folder say, can't scatter `.aml` files into it.

**Each command writes its own files.** `init` writes local files, which a publish never sends, and two kinds that it does: the repo's settings file, `.anfra/config.yml`, and the starting files. The settings file holds only anfra's defaults, so it changes no setting on the org. The starting files are the ones a new org's repo already holds. `pull` writes only publishable files, plus `org.url` when it chooses the org. So local files never reach the org, and the org's files never mix with local setup. A test keeps `init`'s files free of publishable ones but those, checks the settings file holds only defaults, and checks the starting files match `repoformat.StartingFiles`.

**The settings file in a fresh folder.** A pull with no base takes the org's `.anfra/config.yml` without a conflict when the folder's sets nothing but anfra's defaults and `org.url`, as `init`'s does, and then sets the folder's `org.url` again. A folder whose file sets anything else merges it as any file.

### A folder with files but no base

| How the folder got here | Has files | Has a base |
|---|---|---|
| `anfra init`, then `anfra pull` | Yes | Yes |
| `git clone` | Yes | No |
| A colleague's copy of their folder | Yes | No |
| A copy made without `.anfra/publish/`, or one whose state was deleted | Yes | No |

For every "files, no base" row:

- **If every file the org has is in the folder, unchanged,** the published revision is the base (rule 2), and the member edits and publishes normally. A clone of a team that commits what it publishes is usually here.
- **Otherwise, every file that differs is a conflict.** Without a base, anfra can't tell which version is newer: the org may be ahead, or the folder, file by file. Publishing as it is could replace the org's newer work, so publish refuses, and pull marks each differing file.
- **Each conflict takes one decision, which version is right,** made per file with `anfra pull --take org` or `--take local`. In a git folder, `git log -- <path>` usually tells which is newer. Without git, the member decides from what they know ("this copy is from last week").

A pull with no base says so: "This folder had no record of the org's files, so anfra can't tell which version of each differing file is newer. Pick one per file with `anfra pull --take org <path>` or `--take local <path>`." Files the org has and the folder doesn't are listed as "restored", since they may be files the member deleted.

## Components

```
 anfra pull, anfra publish     the commands: run the flows, write the output
 ─────────────────────────────────────────────────────────────────────────────
 syncstate   the sync state: base, pending record, lock
 workdir     the folder ⇄ tree: select and hash files, apply a merge safely, back up, restore
 remote      the org's server ⇄ tree: the published revision, file lists, file contents
 ─────────────────────────────────────────────────────────────────────────────
 treemerge   the merge itself (pure): three trees in, a result out
```

| Component | Owns | Doesn't |
|---|---|---|
| `syncstate` | Reading and writing the sync state per org, its lock, its folder's `.gitignore`, moving `published.json` into it | Deciding anything about files |
| `workdir` | Which files are the repo's (`repoformat.Publishable`), hashing them, refusing a file that's on disk but not selected, checking paths before writing, writing through temporary files, the backup, restoring it | Merging |
| `remote` | `repos.status`, `repos.list_files`, `repos.get_blobs`, batching within the server's limits, a blob reader over them | Anything about the folder |
| `treemerge` | Deciding the merge, conflicts and markers, checking resolution, taking a side ([treemerge](treemerge.md)) | Files, the network, the sync state |
| The commands | The flows below, choosing the base, refusals, output | |

## The sync state

Kept in the repo, in `.anfra/publish/`, which never reaches git:

```
.anfra/
  config.yml                  committed
  data_sources.yml            git-ignored: credentials
  publish/                    never committed: its own .gitignore holds `*`
    .gitignore
    state.json                per org: the base, and the pending record
    lock                      held while a pull or publish runs in this folder
    backup/                   an unfinished pull's backup, by blob id, for --abort
```

Unlike anfra's other state, which lives in `ANFRA_HOME` ([philosophy](philosophy.md#dont-bloat-the-users-machine-or-repo)), the sync state stays true with the repo's content: it says which org revision these files match, wherever they are. So it travels with them. A moved or renamed folder keeps its base, and a copy carries the base its files really match. It can't be rebuilt from the files, and losing it costs a pull full of conflicts.

`state.json`, per org:

```json
{
  "https://cloud.example.com/o/acme": {
    "base": "acme@8f3a91c…",
    "copy": {"view": [""], "files": {"marketing/ads.aml": "…"}},
    "pending": {
      "revision": "acme@4c1d07e…",
      "state": "conflicted",
      "conflicts": [
        {"kind": "content", "files": [{"path": "datasets/sales.aml", "base": "…", "local": "…", "org": "…"}], "marker_size": 7},
        {"kind": "binary", "files": [{"path": "apps/logo.png", "base": "…", "local": "…", "org": "…"}]}
      ],
      "before": {"datasets/sales.aml": "…", "models/refunds.aml": ""}
    }
  }
}
```

- **`base`** is written after a publish, after a pull with no conflicts, and when a pull's conflicts are found resolved.
- **`copy`** is what the folder holds of the base: its view, and the files in it with their blob ids ([views](#views)). When the view is only part of the repo, `base` is left out, and its revision is `copy.revision`. It's written with `base`, and the pending record has one for its own revision.
- **`pending`,** the pending record, exists only while a pull writes files (`writing`), or until its conflicts are resolved (`conflicted`). Each conflict is `treemerge`'s: its kind, paths, blob ids and marker size, so `--take` and the resolution check need nothing else.
- **A conflict** lists every path it covers with its three versions, since one conflict can cover several (`file_folder`, `path_collision`). `resolved` is set when a side is taken. A conflict with markers is resolved by its file's content, checked each time.
- **`before`** is each path the pull wrote or deleted, with its blob id before the pull, `""` for one the pull created. Undoing the pull, or `--take local`, puts these back.
- **The backup** is `.anfra/publish/backup/`, each file named by its blob id, never by its path: anfra-node reads every `.aml` file under the repo, dot folders included, so a backup named `models/orders.aml` would be compiled with the repo.
- **`lock`** is held by a pull or publish for as long as it runs, so two in one folder don't interleave. A second one fails at once, saying another is running. The system releases it when the process ends, so a crash never leaves it held.
- **On first run,** the revision in `ANFRA_HOME`'s `published.json` becomes `base`, and that file is removed.
- **`.anfra/publish/` ignores itself:** its own `.gitignore` holds `*`, as pytest's cache folder does, so nothing in it is committed, whatever the repo's own `.gitignore` says. `.anfra/` as a whole can't be ignored, since it holds committed config.
- **Recording the base is best-effort,** as recording `published.json` is today. In a folder that can't be written, such as a read-only mount, a publish still goes through, and the next one finds its base with [rule 2](#the-base). A pull can't run there anyway, since it writes the files.

```
                 pull: nothing to write, or a clean pull
              ┌─────────────────────────────────────────┐
              ▼                                         │
        ┌──────────┐  pull starts writing   ┌──────────┐│
   ───▶ │ synced   │ ─────────────────────▶ │ writing  ││
        │ base = R │                        │          ││
        └──────────┘ ◀──── --abort ──────── └────┬─────┘│
          ▲   ▲ │ publish                        │ written, with conflicts
          │   │ └──▶ synced, base = new revision │      │
          │   │                                  ▼      │
          │   │      every conflict resolved ┌──────────┤
          │   └───────────────────────────── │conflicted│
          │      (base = the pull's revision)│          │
          └──────────── --abort ──────────── └──────────┘
```

While `writing` or `conflicted`, publish refuses and pull refuses to pull again. `writing` only lasts while a pull runs, so finding it means the pull was killed, and only `--abort` gets out.

## Flows

### 1. Checking resolution

The first step of every pull and publish.

1. `syncstate`: read the pending record. With none, carry on.
2. If it's `writing`, refuse, and say to run `anfra pull --abort`.
3. For each conflicted file, `treemerge.Resolved` with the file's current content ([treemerge, flow 4](treemerge.md#4-check-whether-a-conflict-is-resolved)). A deleted file is resolved. A binary conflict is resolved only by `--take`.
4. All resolved: the pull's revision becomes the base, the backup is deleted, the record dropped. Otherwise refuse, naming the files.

### 2. Pull

1. `syncstate`: lock, then [flow 1](#1-checking-resolution).
2. `remote`: read the published revision. **Pick the base** ([above](#the-base)). If it's the published revision, and the view is the same too, the folder is up to date.
3. **Build the three trees:** the folder's (`workdir`, refusing a file on disk that isn't selected), the base's and the published revision's (`remote`). Paths the org has that aren't publishable, such as a starting `.gitignore`, never appear: `repos.list_files` lists only publishable files.
4. **`treemerge.Merge`** ([treemerge, flow 1](treemerge.md#1-merge-three-trees), or [flow 2](treemerge.md#2-merge-with-no-base) with no base), with `remote` and the folder as its blob reader, and the labels "local" and "org".
5. **`workdir.Apply`:** check every path ([below](#writing-files-safely)), back up each file that will change, write the pending record as `writing`, write each file through a temporary file and a rename, delete the files to delete.
6. **`syncstate`:** with no conflicts, the base becomes the published revision and the record is dropped. Otherwise the record becomes `conflicted`.
7. **Report** the changes and conflicts ([what members see](#what-members-see)), with two hints for what the pull leaves to the member:
   - **Data sources the repo uses that `.anfra/data_sources.yml` lacks,** each with its type on the org (`data_sources.list`), so the agent asks the user for that connection only. The names come from a text scan of the `.aml` files: pull runs no sidecar. It runs on every pull, since any pull can bring a model on a new data source. Scaffolding the file instead would cover only the first pull.
   - **Uncommitted changes in a git working tree** before the pull, other than under `.anfra/`: the hint says `--abort`, commit, and pull again keeps them apart in `git diff`.

### 3. Resolving by editing

How a member, or their agent, resolves the conflicts a pull left. anfra takes no part until the next command: resolution is read from the files ([flow 1](#1-checking-resolution)).

1. **See what's conflicted.** The pull's output lists each conflict, its kind and what to do. Later, the same files come from a refused publish, and the list from `anfra publish status` ([below](#seeing-the-conflicts-again)).
2. **Resolve each file, by its kind:**
   - **`content`, `add_add`:** edit the file. Each conflict shows the local version, the base and the org's, between markers. Keep the right result, and remove the markers.
   - **`modify_delete`, `delete_modify`:** the whole file is between markers. Delete the file to keep the deletion, or remove the markers to keep the changed version.
   - **`binary`, and the kinds without markers (`rename_rename`, `rename_delete`, `file_folder`, `path_collision`):** pick a side with `anfra pull --take` ([flow 4](#4-taking-a-side-anfra-pull---take-orglocal-path)).
   - **When it isn't clear which change to keep,** the agent asks the member. The skills say so, and the pull's hints say so to an agent reading them.
3. **Check the result** with `anfra validate`. A file can be free of markers and still be invalid AML, such as a measure kept from both sides.
4. **Publish,** or pull again. Either runs [flow 1](#1-checking-resolution) first: with every listed file resolved, the pull's revision becomes the base, and the command carries on. With some left, it refuses, naming them.

Resolving can be spread over several sessions and agents. Nothing is held open between commands: the pending record and the files are the whole state.

#### Seeing the conflicts again

Resolving often isn't done by whoever saw the pull's output, or not all at once:

- **A new agent session.** The member pulls with one agent, gets conflicts, and stops. The next day, another session is asked to finish the merge, and never saw the output.
- **A hand-off.** The member pulls in their own terminal, and asks their agent to resolve the conflicts.
- **A long resolution.** The agent resolves some files, then loses track, after its context was compacted say, of which are done.
- **Checking progress.** The member wants to know what's left, and the output in their terminal doesn't show what's been resolved since.

Each needs the conflicts listed again, with what each needs, and the obvious ways don't do it:

- **Publishing to find out is unsafe.** If everything happens to be resolved, the publish doesn't report: it publishes, work that may not have been reviewed or validated.
- **Searching for markers misses conflicts.** It finds text conflicts, but not binary ones or the kinds without markers, which need `--take`. It can't tell that a deleted file was a resolved `modify_delete`, and it can find marker-like lines that aren't conflicts.
- **The kind decides what to do:** edit, delete, or take a side. Only the pending record has it.

So two commands list them, without publishing, following anfra's convention that `status` describes and `check` judges ([todo](../todos/publish-status-and-check.md)):

- **Every refusal for unresolved conflicts** (`conflicts_unresolved`, from pull, publish or `publish check`) names each file with its kind, in its message and its details, and points to `anfra publish status`.
- **`anfra publish status`** shows how the folder stands, changing nothing: what a pull would bring in (`incoming`), what a publish would send (`unpublished`), and the pending record's unresolved conflicts, with their kinds. It compares the same three versions publish does, by blob id. `anfra status` hints at it in a repo with an org.

### 4. Taking a side: `anfra pull --take org|local <path>...`

1. `syncstate`: lock, read the pending record, check each path is in a conflict.
2. **org:** `treemerge.Take` gives the org's version of the conflict's paths, written or deleted from the org's blob ids through `remote`. **local:** the folder's version, restored from the backup, which undoes edits made to it since the pull.
3. The conflict is resolved, then [flow 1](#1-checking-resolution)'s step 4.

### 5. Undoing a pull: `anfra pull --abort`

1. `syncstate`: lock, read the pending record, `writing` or `conflicted`.
2. `workdir`: restore every backed-up file, delete the files the pull added.
3. `syncstate`: drop the record. The base is unchanged.

Many folders aren't git repos, and uncommitted work isn't in git anyway, so the backup is what makes a pull safe to run. Aborting after editing a file loses those edits too, and the command says so at a terminal before it runs.

### 6. Publish

What changes from today's flow, in order:

1. `syncstate`: lock, then [flow 1](#1-checking-resolution).
2. `workdir`: select and hash the files, refusing a file on disk that isn't selected.
3. Authenticate, as today.
4. `remote`: read the published revision, and **pick the base.** If it's the published revision, carry on. Otherwise, before anything changes, in the folder or on the org, **ask whether a pull would change the folder** ([below](#when-a-pull-would-change-nothing)):
   - **It would:** refuse with `pull_required`. With `--pull`, merge instead, as [flow 2](#2-pull) does: conflicts stop the publish with `conflicts_unresolved`, naming each file with its kind. A clean merge carries on, reading the folder again, and the result's `pulled` lists what came in.
   - **It wouldn't:** the org's changes since the base are already in the folder. Carry on, with the published revision as the base, and say so in the output.
5. Validate, after step 4, so it sees the merged files, then check the org's limits and data sources, as today.
6. Upload the missing blobs, as today, and publish with `base`. If the server answers `base_outdated`, someone published in between: refuse with the same `pull_required`.
7. `syncstate`: the base becomes the new revision.

#### When a pull would change nothing

Refusing for a pull that would do nothing is a step that protects no one's work, so publish skips it ([G2](#the-goals-it-serves)). The question "would a pull change the folder?" is `treemerge`'s classification alone ([treemerge, flow 7](treemerge.md#7-classify-without-merging)):

1. `remote`: list the base's files and the published revision's (`repos.list_files`). The folder's are already hashed.
2. `treemerge.Classify(base, folder, published)`, by blob id only, no file contents read.
3. A pull would change nothing when every path is `unchanged` or kept as the folder has it. Any path the pull would take, merge, or mark as a conflict means it would change something.

| Since the base, the org… | And the folder… | A pull would… | Publish |
|---|---|---|---|
| Changed `orders.aml` | Got the same change, through `git pull` say | Change nothing | Goes through |
| Added `refunds.aml` | Doesn't have it | Add it | Refused |
| Deleted `legacy.aml` | Still has it, unchanged | Delete it | Refused. Publishing would bring it back |
| Changed `sales.aml` | Changed it differently | Merge it | Refused |

With no base, the same check runs from an empty base, which is [rule 2](#the-base). It costs two file-list calls (paths and blob ids, no content) only when the folder is behind. The base's files come from the sync state ([views](#views)). The list from the server says whether the org still has that revision, and which of its contents it still gives.

The "last published elsewhere" warning and its confirmation go away, since the refusal replaces them. `--yes` has nothing left to confirm, so it's kept for a release with a warning that it does nothing, then removed. There's no `--force`: a member who wants to remove a colleague's work pulls it, deletes or edits those files, and publishes, so the removal is a choice made after seeing them. `anfra publish check` refuses, as publish would, when the last pull stopped partway or left conflicts unresolved, which it can tell offline. Step 4 needs the org, so check doesn't run it yet ([todo](../todos/publish-status-and-check.md)).

### 7. Starting a folder

`anfra init`, then `anfra pull`, which chooses the org and runs [flow 2](#2-pull). With no base and no publishable files, every file is added and nothing conflicts ([above](#starting-a-folder)).

## Writing files safely

- **Paths from the server are untrusted.** Before writing anything, `workdir` refuses a path that isn't publishable, is absolute, contains `..`, or leads through a symlink in the folder. Pull writes only inside the repo's folder, and only files a publish would send.
- **And the system enforces it.** Every read, write, rename and delete goes through an `os.Root` opened at the repo, or at the backup, so none can leave it, by `..` or by a symlink, even one made between the check and the write.
- **Selected versus present.** A file on disk that's in the base or the published revision but isn't selected (a symlink, or a file a newer anfra no longer publishes) makes pull and publish stop and name it. Otherwise the merge would read it as deleted, and the next publish would delete it from the org.
- **The merge is worked out in memory** by `treemerge` before any file is touched.
- **Line endings, on Windows: LF in the org, each file's own in the folder,** as git keeps them (`workdir.ReadsCRLFAsLF`; Linux and macOS use files' bytes as they are). `workdir.AsPublished` reads a text file's CRLF line breaks as LF wherever pull and publish hash or send it (`Read`, `ReadBlob`, the upload), so a file saved on Windows matches the same file saved on a Mac, and the merge compares LF with LF. A binary file (a zero byte in its first 8,000 bytes, git's rule, or bytes that aren't UTF-8, as a PDF has) and a lone CR are left as they are. When `Apply` writes over a file whose line breaks are all CRLF, it writes the new content, conflict markers included, with CRLF too; new, LF, mixed and binary files as the org has them. The backup keeps exact bytes, so `--abort` and `--take local` put a file back as it was. The hash format and the server don't change. A file the org already stores with CRLF (published before publish sent LF, or by another client) counts as the folder's file when its text is the same, line breaks aside (`asLocal`, in `compare.go`): it isn't sent again, a pull doesn't show it as changed, and the org's edits to it take and merge line by line, since the merge reads the org's copies as LF too. It becomes LF in the org the next time it's published with a change.
- **Each file is written to a temporary file and renamed into place,** after the backup and the pending record are written. A pull that's killed partway leaves `writing`, and `--abort` restores from the backup whatever was written.
- **Two commands in one folder don't interleave:** pull and publish hold the sync state's lock (`.anfra/publish/lock`). A second one fails at once, saying another is running, rather than waiting behind an upload. The lock goes with the process, so a crash never leaves it held.

## What the CLI needs from the org's server

The CLI relies on these ops of the org's API, which the server defines:

| Op | The CLI uses it for |
|---|---|
| `repos.status` | The published revision, who published it and when, and the server's limits |
| `repos.list_files` | A revision's files, as paths and blob ids: the base's and the published revision's |
| `repos.get_blobs` | File contents by blob id, in batches within the server's limits: only for files the pull takes or merges |
| `repos.list_missing_blobs`, `repos.create_blobs` | Uploading, as today |
| `repos.publish`, with `base` | Publishing only if the published revision is still `base`. Otherwise the server answers `base_outdated`, with who published and when |

**This needs a server that has these ops.** No attempt is made to work with an older one: there, pull and publish fail with the server's own error, such as an unknown field or op. The server takes them before a CLI that uses them is released.

## What members see

Pull's result follows the pretty-output conventions ([cli-pretty](cli-pretty.md)): `--yaml` and `--json` for agents and scripts, and the same fields drawn for a person at a terminal.

- **`conflicts`** groups the conflicts by kind, each with the paths it covers and a message saying what happened, naming its files. A kind is `treemerge`'s code, with ours as local and theirs as the org, so a program can branch on it.
- **`how_to_resolve`** says, once per kind present, how to resolve that kind. The same key leads to both: `conflicts.content` and `how_to_resolve.content`.
- **`hints`** say what's true of every conflict: `--take` can resolve any, then validate and publish, or undo the pull.

A pull with conflicts, at a terminal:

```
Pulled the changes bob@acme.com published on 2026-11-08 at 16:20 (acme@4c1d07e). 3 conflicts, of 3 kinds, to resolve.

Revision:      acme@4c1d07e
Published by:  bob@acme.com
Published at:  yesterday
Base:          acme@8f3a91c

Changes:
  PATH             CHANGE
  models/new.aml   added

Conflicts:
  binary:         You and the org both changed apps/logo.png, a binary file.
  content:        You and the org changed the same lines of models/a.aml.
  modify_delete:  You changed models/old.aml, and the org deleted it.

How to resolve:
  binary:         These files can't hold conflict markers. Keep one version with --take.
  content:        Edit each file to keep the right changes, and remove the conflict markers.
  modify_delete:  Delete the file to keep the deletion, or remove the conflict markers to keep your version.

Hints:
  To keep one version of whole files, run `anfra pull --take local <path>...` for yours, or `--take org <path>...` for the org's. It can resolve any conflict.
  Once every conflict is resolved, run `anfra validate`, then `anfra publish`.
  To undo this pull, run `anfra pull --abort`.
```

On a terminal too narrow for a section's lines, each value goes under its label instead. The same with `--yaml`:

```yaml
message: Pulled the changes bob@acme.com published on 2026-11-08 at 16:20 (acme@4c1d07e). 3 conflicts, of 3 kinds, to resolve.
org: {url: https://cloud.example.com/o/acme, name: Acme}
revision: acme@4c1d07e
published_by: bob@acme.com
published_at: 2026-11-08T16:20:00Z
base: acme@8f3a91c
changes:
  - {path: models/new.aml, change: added}
conflicts:
  binary:
    - {paths: [apps/logo.png], message: "You and the org both changed apps/logo.png, a binary file."}
  content:
    - {paths: [models/a.aml], message: You and the org changed the same lines of models/a.aml.}
  modify_delete:
    - {paths: [models/old.aml], message: "You changed models/old.aml, and the org deleted it."}
how_to_resolve:
  binary: These files can't hold conflict markers. Keep one version with --take.
  content: Edit each file to keep the right changes, and remove the conflict markers.
  modify_delete: Delete the file to keep the deletion, or remove the conflict markers to keep your version.
hints:
  - To keep one version of whole files, run `anfra pull --take local <path>...` for yours, or `--take org <path>...` for the org's. It can resolve any conflict.
  - Once every conflict is resolved, run `anfra validate`, then `anfra publish`.
  - To undo this pull, run `anfra pull --abort`.
```

Conflict kinds, and how each is resolved:

| Kind | What happened | Resolved by |
|---|---|---|
| `content` | You and the org changed the same lines | Editing the file and removing the markers, or `--take` |
| `add_add` | You and the org both added the file, differently (or, with no record of an earlier sync, it differs) | The same |
| `modify_delete` | You changed the file, and the org deleted it | Deleting it, or removing the markers to keep it, or `--take` |
| `delete_modify` | You deleted the file, and the org changed it | The same |
| `binary` | You and the org both changed a binary file | `--take` only: it can't hold markers |
| `file_folder` | A path is a file on one side and a folder on the other | `--take` only |
| `path_collision` | Two paths would be one file on systems that ignore case | `--take` only |

A clean pull ends with "Run `anfra validate` to check the merged files, then `anfra publish`." A pull with nothing new: "This folder already has everything published to Acme (acme@4c1d07e)." `--take` answers which conflicts it resolved (`taken`) and those left, and `--abort` the files it put back (`restored`).

A pull with conflicts exits 0: the conflicts are part of its result ([philosophy](philosophy.md#make-interfaces-work-for-agents-and-programs-not-only-people)). A pull that couldn't run exits non-zero:

| When | Code |
|---|---|
| The last pull's conflicts are unresolved | `conflicts_unresolved`, its details naming each conflict's kind and files |
| The last pull stopped partway through writing files | `pull_interrupted` |
| Not an anfra repo, another pull or publish running, a file anfra won't read as deleted | `precondition_failed` |
| No org, no terminal | `org_not_set` |
| `--take` on a path with no conflict, or a side other than `org` or `local` | `validation_failed` |

A publish that goes through although someone published since, because their changes are already in the folder:

```
$ anfra publish
✓ bob@acme.com published to https://cloud.example.com/o/acme on 2026-11-08 16:20, and their changes are already in this folder.
✓ Published 42 files to Acme, as revision acme@91b2e4f.
```

Refusals:

```
✗ Not published, because bob@acme.com published to https://cloud.example.com/o/acme on 2026-11-08 16:20, after this folder last pulled or published. Run `anfra publish --pull` to merge their changes and publish, or `anfra pull` to review them first.

✗ Not published, because datasets/sales.aml (content) still has conflicts from the last pull. Resolve them (`anfra publish status` says how), or undo that pull with `anfra pull --abort`, then try again.
```

With `--pull`:

```
$ anfra publish --pull
• Pulling bob@acme.com's changes…
✓ Pulled bob@acme.com's changes: 1 file added, 1 merged.
• Validating…
✓ Published 43 files to Acme, as revision acme@91b2e4f.

$ anfra publish --pull
✗ Not published, because pulling bob@acme.com's changes left 1 conflict, in models/orders.aml (content). Resolve it (`anfra publish status` says how), then run `anfra publish` again.
```

## Git in the folder

anfra decides nothing from git: pull and publish read only the folder's files. It reads git only to tell the member what they may not have meant, and git helps a member see what anfra did:

- **A pull writes into the working tree,** so its changes show in `git diff`, mixed with uncommitted work. When the working tree had uncommitted changes, pull says so after the fact, with the way back: `--abort`, commit, and pull again. Asking first would need a terminal, and agents have none. After a pull, the member commits the result.
- **Publish warns of what it gives the org that git's shared copy lacks,** without refusing, since a team may share through the org and use git only on its own. `publish` and `publish check` read `git status` locally, never fetching: the folder is on a branch other than the remote's default (`git_non_default_branch`), has commits not pushed (`git_unpushed`), or has files to publish not committed (`git_uncommitted`, counting only files a publish sends). Each warning states the fact and a general recommendation, such as merging into `main`, not git commands: someone who knows git doesn't need them, and someone who doesn't could lose work following them. Nothing is said outside git, without git installed, or about the branch on a detached HEAD, as CI checks out.
- **`git log -- <path>`** tells which version is newer when a folder with no base has conflicts.
- **Switching branches doesn't change the base.** Publishing from `main` after publishing from `feature` replaces the org's files with `main`'s, as today, including files only `feature` had. Pull and publish see only the folder's files, and the org keeps the history of what was replaced.

Teams that share through git and publish from CI need publishing driven by git itself, which this design doesn't cover.

## Later

- **Offering the pull.** At a terminal, a refused publish could ask "bob@acme.com published since. Pull their changes and publish?", for a member who doesn't know `--pull`.
- **`anfra cloudapi <op>`,** a generic call to any of the org's ops, as `gh api` is to GitHub's. The ops are public, and hiding them adds no security, so what makes a raw caller safe is each op itself (such as `repos.publish` requiring `base`). Before building it, ops that take secrets, such as `data_sources.create`'s connection, need an annotation in the contract, so the caller reads them from a file or stdin rather than from arguments ([secrets never in arguments](commands-and-api.md#secrets-never-in-arguments)).
- **Org subdomains.** anfra reads the org from an address's path, `/o/<org>`, and takes a page's address too, keeping only that part. If orgs get their own hosts, such as `acme.anfra.ai` (a possible later mode in anfra-cloud's identity design), an address alone can't tell an org's host from a server's. Parsing an address someone gave (`cloudapi.ParseAddress`) would then ask the server which org its host is, such as from a `/.well-known/anfra` document on the host. `anfra auth login <host>` already works, since the server picks the org, and `/o/<org>` addresses stay valid.
- **Pulling earlier, so conflicts are smaller.** `anfra serve` could show that the org has new changes, and the skills could tell agents to pull before starting a task. `anfra publish status` already says whether the folder is behind.
