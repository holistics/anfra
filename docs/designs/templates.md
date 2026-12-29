# App templates

`shared/templates` fetches a template, recommends how its names map onto a repo's, and applies that mapping. It also checks a template for its author and says what the index tells of it. It reads text and writes nothing, so the CLI and a platform each do their own I/O. The product design is anfra-os' `docs/cdd/app-templates.md`.

## A template

A template is a folder with a `anfra-template.json`: apps under `apps/`, and optionally modeling (`models/`, `datasets/`) and data (`example-data/*.duckdb` with `.anfra/data_sources.yml`). A templates repo is public on GitHub, with an `index.json` at its root that lists its templates, their releases and what their apps use. Each template is a folder inside it, so its ID is `owner/repo/path`; `owner/repo` alone is refused.

- **A release is identified by the hash of its files** (`Template.FilesHash`): Go's `h1:` hash of a module (`dirhash.Hash1`), over each file's path within the template's folder and its content. File modes, the tarball's bytes and the commit aren't part of it. So the index can list a release in the commit that makes it, and a release's line in the index, `{version, hash, tarball}`, is written once and never changes.
- **`IndexFetcher.Fetch` of a release** reads the repo's index at its default branch, gets the release's tarball, and refuses it unless the files of the template's folder hash to what the index gives for that version. The latest release is read from a freshly fetched index. A named version is read from the cached index when it is under a day old and lists that version, else from a fresh one, so a release made since the cache was written is found. The cached copy is used when GitHub can't be reached. It reads only the template's folder, so the repo's `index.json`, README, `.github/` and other templates are never read, and aren't hashed.
- **An index entry describes its latest release alone**: its fields, models, parts and manifest keys. An older release is described by the `index.json` at its tag, `<folder>@<version>`, which its release committed. Fetch uses that entry only when its `latest` is the version asked for and its line for that version gives the same hash as the default branch's index. Otherwise it refuses the version, as it does when the tag has no `index.json`. It never describes one release with another's fields.
- **`Fetch` of a commit** gets the commit's archive and reads the index at the full commit the archive holds. That index describes the files only when they hash to its entry's latest release, as at a release's own commit. Any other commit comes back undescribed (`Template.Described` is false), and the caller describes it from its own files, as it does a folder.
- **A release's commit** (`Template.Commit`) is the one its tarball names. It is recorded in what the install writes, and checked against nothing but its form, a full commit.
- **What the hash doesn't stop.** Whoever can push to a templates repo and make its releases writes the index and the tarball alike, so the hash proves that a tarball holds what the index lists, not that the index is honest. That is why only the official repo is trusted (`Ref.Official`).
- **What Fetch reaches.** It reads only over HTTPS, from GitHub's hosts: a release's tarball must be an asset of a release of the same repo, and every redirect is checked the same way, five at most. The owner, the repo, the path and the ref must look like names GitHub gives, and are escaped in each URL. Each answer has a size limit, counted while it's read: 5 MiB for an index, 100 MiB for a tarball, 256 MiB and 2,000 entries unpacked. A request gives up after 30 seconds without a byte, or 10 minutes in all.
- **`Ref.Official`** tells a release of the official templates repo (`holistics/anfra-templates`) from anything else. A commit isn't official even there, since GitHub serves a fork's commits under its parent's name. A caller uses it to refuse the rest unless the user says they trust them.
- **`ReadLocalTemplate`** reads a folder on disk. Its ID is `local:` and the folder's name, so the path never gets into an installed app. It reads through an `os.Root`, skips the folder's own `.git`, a folder or a file, and refuses a symlink, any other file that isn't regular, and a file with more than one name, so a link can't copy a file from outside the folder into the repo.
- **A template holds only what it installs**: `apps/*.html`, `models/**.aml`, `datasets/**.aml`, `example-data/*.duckdb`, `.anfra/data_sources.yml`, `anfra-template.json`, and the gallery's `preview.png`, which no part installs. Anything else in the template's folder is refused, a README or a template nested in it included, in a tarball, a folder and `Apply` alike, and so is a path that some file system reads as another: a folder starting with a dot, `node_modules`, a `\` or `:`, a control character, a name Windows reserves or trims, a name over 255 bytes or a path over 1,024, and two paths that are the same once case and Unicode normalization are set aside. Each file has a size limit: 5 MiB for an app, 1 MiB for AML, 256 KiB for the manifest, 64 KiB for `data_sources.yml`, 1 MiB for the preview, 200 MiB for a `.duckdb`.
- **Parts.** Phase 1 installs apps alone, apps with modeling and data, or modeling and data (`Parts.Check`).
- **A data source** is added only when it has a plain name and nothing but `type: duckdb` and a `connection.path` to a `.duckdb` file of the template, directly under `example-data/`, ending in exactly `?access_mode=read_only&enable_external_access=false`. No other option, setting or `${VAR}`: DuckDB reads its options' names in any case, and the last one set wins, so any other query could turn access back on.
- **The modeling is checked by anfra-node's compiler**, never by reading its text (`Mapper.Compiler`, aml.show at the index detail with digests). First it is capped: 500 files, 8 MiB, brackets 64 deep. Then it is compiled three times, each with a deadline, and any error or answer that can't be read refuses the install:
  - **A**, in `Apply`: the template's modeling alone. It must compile with no problem, so it names nothing of the repo's, and each of its datasets must query the template's own data source.
  - **B**, in `Resolve`: the repo as it is, with the template's data sources known to the compiler. No dataset of B's may query a data source the template adds that the repo's `data_sources.yml` doesn't set up: anfra-node gives no problem for a data source nobody set up, so after the install that dataset would query the template's data. B is compiled whenever the install adds a data source, with modeling or without.
  - **C**, in `Resolve`: a copy of the repo's AML files, dot folders and `node_modules` included, with the template's laid over it, under the repo's ID. C must give B's problems, B's datasets as they are, and A's as they are. So a template can't fill a name a broken dataset of the repo is missing, or change what a dataset of the repo compiles to.
- **`Resolve`** sets an install's modeling, data and data sources against the repo: new, reused (the same bytes at the same path) or a clash, which the caller refuses. A file clashes when the repo has other content at its path, or the same path in another case or Unicode form, or a file where the path has a folder, or when it defines a model or dataset that B has in another file. Resolve reads the repo's folder at each path itself, so a `.duckdb` file of the user's counts as much as their AML.

## What is mapped

Only apps installed alone from a template that ships modeling are mapped. With modeling and data they're copied as they are, since the template's own names are then right, and refused when their `anfra-datasets` lists anything but a dataset A compiles to. Any other name could be one of the repo's datasets. An explorer, a template without modeling, gets the datasets the user picks in its `<meta name="anfra-datasets">`, and an empty list when they pick none, never the author's.

The mapper reads an app's names from its [app declaration](app-declaration.md#written-as-data) and its [names block](app-declaration.md#the-names-block), and never from its JavaScript:

| Name | Where |
|---|---|
| Datasets | A query's or a filter's `dataset`, the names block's `datasets`, and `anfra-datasets` |
| Fields and models | A query's AQL, through anfra-node's `aql.references` with AQL v2; a filter's `field` and every `appliesTo`; the names block's `fields` and `models` |
| Values | A string the AQL compares with a field; a filter's `default` and `suggestedOptions`; a value in the names block |

A bare name in AQL is a model when the template's index lists it as one (`Template.Models`), and a dataset-level field otherwise. `orders | sum(orders.amount)` maps `orders` as a model and `orders.amount` as a field, each on its own.

## Plan

`Mapper.Plan` recommends a target for each name the chosen apps use, for the user or an agent to confirm.

- **A field's target has the same kind and type**, and its name or label matches the template field's name, label or one of the author's synonyms once case, underscores and plurals are set aside. There is no scoring: anything else is unmatched, and the plan gives what's needed to decide, the field's description, definition and sample values, and the user's fields of that kind and type.
- **A dataset is ranked** by how many of its fields match.
- **A model's target** is the user model that most of its fields' targets are in.
- **A value is read only for a target the caller gives**, its field's and its datasets', never for a recommendation: a template's synonyms could steer one to any field, and the values would land in the plan. One plan reads 20 fields' values at most. A match differs from the value at most by case.
- A field that a filter or date drill names is marked: controls take no expression.

## Apply

`Mapper.Apply` rewrites the strings that name a template's names, and nothing else, then writes each app's [template block](data-apps.md#the-datasets-an-app-uses) with the install ID it's given and the part of the mapping that app uses. The same template, commit, parts, mapping and install ID give the same bytes, so `Apply` with an app's block gives that app again.

- **Every dataset must be mapped**, and Apply refuses one that isn't. A name left in `anfra-datasets` could match a dataset someone creates later.
- **A field, model or value with no target keeps its name**, and is listed with its file and line (`Changeset.Unmapped`).
- **A field's target may be an AQL expression**, written in parentheses in AQL and in a names block, whose fields the app's code writes into its AQL. It's refused for a field that a filter or a date drill names. A dataset's or a model's target must be a name: a dataset with a space would list two in `anfra-datasets`.
- **A target with a control character or a line break is refused.**
- **A target is escaped for where it goes.** In a JSON string, a `<` is written `\u003c`. Between backticks nothing can be escaped, so a target that would leave a backtick, `${`, `</script` or `<!--` there is refused. A value in AQL is quoted, with `\` and `'` escaped.
- **AQL must be between backticks**: in quotes, its spans don't line up with the file.
- **Each app declaration and names block is read again** once mapped, and must give no error. Each query's AQL is read again with `aql.references`, and must give each target where the template's name was and every other name as it was. The names inside an expression a field is mapped onto aren't compared.
- **Values of the repo's are listed** (`Changeset.Values`) when an app holds one in place of the template's, since whoever can open the app reads it.
- **An app's code isn't rewritten.** Apply lists each `model.field` of the template it finds in a string of a script, and each `dataset: '…'`, with its target (`Changeset.InCode`), for the user or an agent to fix.

What it doesn't stop:

- An app's code runs with each reader's access to the datasets it's mapped onto, and can send what it reads out. So only templates from the official repo are trusted (`Ref.Official`).
- The compiles run on the user's machine. A template that makes anfra-node slow or crash within the caps stops the install at the deadline, and `anfra serve` would compile the same files anyway.

- A related but wrong target gives wrong numbers.
- `aql.references` doesn't list a relationship that `with_relationships('…')` names, or a string compared with a query function's parameter, so those keep the template's names. A query whose names it can't all read is refused.
- A name the code builds from parts, or a bare field name in the code, isn't listed.

## Remove

`Mapper.Removal` tells which of an install's modeling and data files can go. A file is the template's only at the path it installed it at, with the bytes the template has there, so an edited or moved file is kept. The rest is compiled twice by anfra-node, the repo as it is and the repo without those files, and the modeling goes only all together, when the second gives no new problem, every dataset but the template's as it was, and no app listing a dataset that would be gone. A `.duckdb` file stays while a dataset left queries the data source on it.

`AddDataSources` and `RemoveDataSourcesOf` edit `data_sources.yml` line by line, and refuse a file whose other entries that would change, such as one in flow style.

## Check and the index

`Checker.Check` checks a template in a templates repo before it is released. It reads the apps' declarations and names blocks as text, as the mapper does, and runs no app. Each finding has a file, a line and a severity: an error fails the check, a warning doesn't.

- **What add refuses** fails it with add's message: the paths, the limits (`fileProblems`), the data source, and compile A of the modeling, each with the same error text. The template is also packed as a release's tarball and run through `CheckTarball`, which applies fetch's limits on entries, bytes unpacked and bytes compressed, and fetch's check of the files' hash. Release runs it again on the tag's real tarball, against the hash its index lists, before it pushes anything.
- **The template's own modeling** is compiled once, staged in a temporary folder under its own repo ID, and read with aml.show for its datasets, models, fields and metrics. A model named like a dataset-level metric is an error, since a bare name in AQL can't tell one from the other.
- **An app declaration**: its AQL must be between backticks and read with `aql.references` under AQL v2. Each query validates against the template's dataset (`aql.validate`), and its compiled SQL's outer columns must each be a column the query aliases, so a column add would rename with its field can't slip through. A name the query defines (a column, const, metric, dimension, function or parameter) must not be one the dataset has, unless it's a column that reads that very field, `revenue: revenue`. A filter's or date drill's fields must be the dataset's.
- **A names block**: its datasets, models and fields must be the modeling's.
- **`anfra-datasets`** must list exactly the datasets the declaration and the block name.
- **Without modeling**, an app holds no declaration or names block, and its `anfra-datasets` is `content=""`: nothing would have the names, and add gives an explorer the user's datasets.
- **An app with a template block** came from an install, and is an error.
- **Warnings**: an app with neither a declaration nor a names block, which add can't map; a `model.field` or `dataset: '…'` of the template in an app's code, which add doesn't rewrite; a metric the apps use that the manifest doesn't describe, and a described field no app uses.

`Checker.Entry` is what the index says of a template: its manifest's keys, its parts with each app's datasets, and its models. The fields, models, values and datasets come from the declarations and names blocks only, and a text dimension's samples from the template's data. An app of a template with modeling that has neither is marked `unmappable`. `Checker.Describe` gives the same fields and models for a template no index describes, such as one read from a folder, and needs no manifest ready for a release, so `add` recommends from a folder as it does from a release. `shared/templates/index.schema.json` is the index's schema.

## The CLI

`anfra template add` and `anfra template remove` (`cmd/anfra/template*.go`) do the I/O around the package, and `init`, `new`, `check`, `index` and `release` are the author's tools.

- **add** takes `owner/repo/path[@version|#commit]`, or a folder: an argument that starts with `.`, `/` or `~` is a folder. Only an official release installs without `--untrusted`, and with it add warns. It plans against the repo's catalog (`anfra show`, and `query` for values), then asks in a terminal, takes the recommendations with `--yes`, or else refuses unless the flags (`--dataset`, `--model`, `--field`, `--value`, `--mapping`) give every name. `--plan` writes the plan and nothing else. A dataset with no target, or a name given that the repo doesn't have, is refused before anything is written.
- **Writing** goes through an `os.Root` of the repo: each file is created, never overwritten, a reused file's bytes are checked again, and a failure takes back every file and folder written. So a file that appeared since the plan, or a folder linked out of the repo, writes nothing.
- **What's left to fix** is listed with the app and line, in order: names a filter or date drill uses, since the app doesn't open until they're fixed, then queries, then names in code. A query that defines a name the dataset also has, unless it reads it as `revenue: revenue`, is listed too, since one can be read in place of the other. `anfra validate` lists the same from the apps alone, and an explorer that doesn't list some of the repo's datasets.
- **remove** takes an install ID, an app, a folder holding one install's apps, or for an install with no app, its template at a version. It deletes each app whose bytes are still the template's, and keeps an edited one or one with a copy. Its modeling and data go only once confirmed in a terminal or with `--modeling`, after the template is fetched again at its commit; when it can't be, they're kept with a warning. A template installed from a folder with no app has no name remove takes, since its folder can't be read again, so add's hint says to delete its files by hand.
- **check** takes template folders, finds the templates repo above each (`featured.json` or `.git`), and runs `Check` with anfra-node. It adds an error when git ignores the template's `data_sources.yml`, since a release ships what the tag holds.
- **index** reads each template at its latest release tag, `<folder>@<version>`, on the checked-out history, stages it in a temporary folder with its data source pointed at the staged data, and runs `Entry` with canal-query for the samples. So an entry describes its latest release alone. Each release gets one line, `{version, hash, tarball}`: the hash is of the template's files as the tag holds them (`Template.FilesHash`), read from git's archive of the tag with line endings pinned, so git's config doesn't change the files. A line is written once: a version the committed `index.json` already lists keeps its line, matched by version, and no older tag is read again. Index does read the latest release's tag, for the entry, and fails when its files no longer hash to the line's hash, since the tag moved and the entry would describe files add refuses. `--tarballs` writes every release's tarball, built from its tag and named after it (`_`→`__`, `/`→`_-`, `@`→`_v`, `+`→`_p`). A tarball built again holds the same files, so it is the same release whatever its bytes.
- **init** writes a templates repo: `featured.json`, a README and a GitHub Actions workflow. **new** adds a template folder; with `--example`, the sample project's modeling and data and a declarative dashboard kept in `cmd/anfra/templaterepo/example/`.
- **release** makes a release as one commit. It checks the template, writes the version into `anfra-template.json`, commits and tags `<folder>@<version>`, builds the index from that tag, amends the commit with `index.json` and moves the tag to it. Nothing is pushed until then, the template's folder is the same in both commits, and the amended commit keeps the first one's date, so the hash, the entry and `updated_at` hold, and `index` run later writes the same file. So the `index.json` at a release's tag describes that release, which is what Fetch reads for a version that is no longer the latest. Then it builds the tarball from the tag and runs `CheckTarball`, pushes the tag alone, creates the GitHub Release and uploads the tarball, and pushes the default branch last. The index on the default branch therefore never lists a tarball that isn't uploaded. When that last push is refused because the branch moved, the release is finished with a merge, `git pull --no-rebase`, which keeps the tagged commit.
- **What a release made by hand lacks.** A tag made with `git tag`, and indexed in a later commit, has no `index.json` at the tag that lists it. It installs while it is the latest release, and is refused by version once a newer one is out.
