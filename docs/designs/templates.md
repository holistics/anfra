# App templates

`shared/templates` fetches a template, recommends how its names map onto a repo's, and applies that mapping. It reads text and writes nothing, so the CLI and a platform each do their own I/O. The product design is anfra-os' `docs/cdd/app-templates.md`.

## A template

A template is a folder with a `manifest.json`: apps under `apps/`, and optionally modeling (`models/`, `datasets/`) and data (`example-data/*.duckdb` with `.anfra/data_sources.yml`). A templates repo is public on GitHub, with an `index.json` at its root that lists its templates, their releases and what their apps use.

- **`IndexFetcher.Fetch`** reads the repo's index, at its default branch or at the commit asked for, and gets the release's tarball, which must match the index's SHA-256, or the commit's archive. The index is cached for a day, and the cached copy is used when GitHub can't be reached.
- **`ReadLocalTemplate`** reads a folder on disk. Its ID is `local:` and the folder's name, so the path never gets into an installed app. It reads regular files only, through an `os.Root`: a symlink is left out, as a release's tarball leaves it out, so a planted link can't copy a file from outside the folder into the repo.
- **Parts.** Phase 1 installs apps alone, apps with modeling and data, or modeling and data (`Parts.Check`).
- **A data source** is added only when it has a plain name and nothing but `type: duckdb` and a `connection.path` to a `.duckdb` file of the template, directly under `example-data/`, ending in exactly `?access_mode=read_only&enable_external_access=false`. No other option, setting or `${VAR}`: DuckDB reads its options' names in any case, and the last one set wins, so any other query could turn access back on.
- **The modeling names only that data source.** Every `data_source_name` in it must be the template's data source by its name in quotes, not a constant. The check reads the text and fails closed, so one in a comment counts too. A template with modeling and no data source can't be installed.
- **`Resolve`** sets an install's modeling, data and data sources against the repo: new, reused (the same bytes at the same path) or a clash.

## What is mapped

Only apps installed alone from a template that ships modeling are mapped. With modeling and data they're copied as they are, since the template's own names are then right, and refused when their `anfra-datasets` lists anything but a dataset that a file of the modeling starts by declaring as `Dataset name { … }`. A dataset decides where its queries run, and must name its data source, which the check above holds to the template's. Any other name could be one of the repo's datasets, or one that takes its data source from one of the repo's, as `Dataset d = hr.extend({})` or a constant does, or a declaration in a comment that declares nothing. Only the start of a file can't be inside a comment, a string or a heredoc. An explorer, a template without modeling, gets the datasets the user picks in its `<meta name="anfra-datasets">`, and an empty list when they pick none, never the author's.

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
- **A value is read only for a chosen target**, so a plan doesn't query every dataset. A match differs from the value at most by case.
- A field that a filter or date drill names is marked: controls take no expression.

## Apply

`Mapper.Apply` rewrites the strings that name a template's names, and nothing else, then writes each app's [template block](data-apps.md#the-datasets-an-app-uses) with the install ID it's given and the part of the mapping that app uses. The same template, commit, parts, mapping and install ID give the same bytes, so `Apply` with an app's block gives that app again.

- **Every dataset must be mapped**, and Apply refuses one that isn't. A name left in `anfra-datasets` could match a dataset someone creates later.
- **A field, model or value with no target keeps its name**, and is listed with its file and line (`Changeset.Unmapped`).
- **A field's target may be an AQL expression**, written in parentheses in AQL. It's refused for a field that a filter or a date drill names. A dataset's or a model's target must be a name: a dataset with a space would list two in `anfra-datasets`.
- **A target is escaped for where it goes.** In a JSON string, a `<` is written `\u003c`. Between backticks nothing can be escaped, so a target that would leave a backtick, `${`, `</script` or `<!--` there is refused. A value in AQL is quoted, with `\` and `'` escaped.
- **AQL must be between backticks**: in quotes, its spans don't line up with the file.
- **Each app declaration and names block is read again** once mapped, and must give no error.
- **An app's code isn't rewritten.** Apply lists each `model.field` of the template it finds in a string of a script, and each `dataset: '…'`, with its target (`Changeset.InCode`), for the user or an agent to fix.

What it doesn't stop:

- A related but wrong target gives wrong numbers.
- `aql.references` doesn't list a relationship that `with_relationships('…')` names, or a string compared with a query function's parameter, so those keep the template's names. A query whose names it can't all read is refused.
- A name the code builds from parts, or a bare field name in the code, isn't listed.
