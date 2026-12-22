# App templates

> Status: in progress. Built: the parser calls, the install record, and `shared/templates`' Fetch, Plan, Apply, Resolve and Remap, `anfra template add`, `map` and `remove` with every phase 1 selection of parts and from a folder on disk, `anfra template check`, `index`, `init`, `new` and `release`, and the `anfra-add-template` and `anfra-author-template` skills. Phase 1: templates of HTML Data Apps with their modeling and data, installed from the CLI, with apps installed alone mapped onto the user's datasets. This is core's side: the `shared/templates` package, the parser calls it needs from anfra-node, the install record and the `anfra template` commands. The gallery, the cloud Templates page and the templates repo's CI are designed elsewhere.

A template is a set of ready-made Data Apps, shipped with the modeling and data they run on. A user installs the parts they want. With the modeling and data, the apps run on the template's own data as they are. With the apps alone, the user maps the fields the apps use to fields of their own datasets, and the installer rewrites the apps' AQL once, at install, into plain apps that query the user's data. Nothing is rewritten when a query runs.

The mapping is deterministic. A mapper recommends a target for each field, and the user or their agent confirms it. The same template, version and mapping always give the same files, byte for byte. That is what lets an install be re-mapped later, and updated to a new version, with a three-way merge over the user's own edits.

## Concepts

| Term | Meaning |
|---|---|
| Template | A folder with a `manifest.json`, a `preview.png` and its parts. |
| Part | Apps (`apps/*.html`), modeling (`models/`, `datasets/`) or data (`example-data/*.duckdb` and its data source). Each depends on the one below it. A template whose apps reference fields ships all three; one whose apps reference none ships apps only. Parts are detected from the files, never declared. The user picks which to install ([parts](#parts)). |
| Template ID | `<owner>/<repo>[/<path>]`, for example `<owner>/anfra-templates/ecommerce-overview`, or `<owner>/cohort-retention` for a template at a repo's root. |
| Version | In `manifest.json`, set only by `anfra template release`. Each release is a git tag, `<path>@<version>`, for example `ecommerce-overview@1.2.0`. |
| Interface | The references the installed parts make that no installed part satisfies. For apps installed alone, that is the datasets their handles name and the fields their AQL fragments use. It is computed from the code, never declared. |
| Mapping | A target for each reference in the interface: a dataset for each template dataset, an AQL expression for each field, and a value for each mapped literal. |
| Mapper | The deterministic code that recommends a mapping (`Plan`) and rewrites a template with one (`Apply`). |
| Install record | `.anfra/templates.yml` in the user's repo: one entry per install, with its source, version, commit, parts, mapping and file hashes. |
| Index | `index.json`, built by `anfra template index` and committed at the root of its templates repo. Every client reads it to find the repo's templates, their releases and the fields they need. |

## Where it lives

```txt
shared/templates/       Fetch, Plan, Apply, Resolve, Remap, the record, the app handler, Check and the index's Entry. No I/O but the default fetcher's.
cmd/anfra/template*.go  anfra template add | map | remove | check | index | init | new | release
cmd/anfra/templaterepo/ what init and new write: the README, the workflow, and the e-commerce example's app and manifest
internal/sidecar/anfranode/  AppExtract, AQLReferences and AQLFragmentReferences, the Go side of the parser calls
```

`shared/templates` is outside `internal/` so a platform that embeds anfra can import it and run the same install from its own UI. It reaches nothing directly. Each caller supplies what it needs:

```go
// Fetcher returns a template's files and metadata at a version or commit.
// IndexFetcher is the default.
type Fetcher interface {
	Fetch(ctx context.Context, ref Ref) (Template, error)
}

// Parser is anfra-node's template calls. anfra-node's client is one, so the
// CLI passes its own, and a platform the one engine.Connect gives it.
type Parser interface {
	AppExtract(ctx context.Context, html string) (anfranode.AppExtractResult, error)
	AQLFragmentReferences(ctx context.Context, req anfranode.AQLFragmentRequest) (anfranode.AQLReferencesResult, error)
}

// Datasets reads AQL in the user's repo, for Apply to check field targets:
// expr's kind and type as a field of dataset, or why it is not one.
type Datasets interface {
	Field(ctx context.Context, dataset, expr string) (Field, error)
}
```

`Plan` takes a catalog of the user's datasets, fields and distinct values, read as the user:

```go
// Catalog is the user's datasets as the user reads them. Field reads the
// expressions Plan composes.
type Catalog interface {
	Datasets
	List(ctx context.Context) ([]CatalogDataset, error)
	Values(ctx context.Context, dataset, field string) ([]string, error)
}
```

A `CatalogField` has its name as AQL names it in the dataset (`model.field` or a bare name), label, kind, type, description, `ai_context` and a metric's definition. The writer is the caller's too: the CLI writes the changeset to disk, and a platform commits it as the member. `Apply`, `Resolve` and `Remap` write nothing.

The commands are CLI-only, like `anfra skills`. They are not core HTTP or MCP ops: a core server shouldn't fetch from the internet and write repo files for its callers. A GUI calls the package through its own endpoint.

## Template format

```txt
<owner>/anfra-templates/
  featured.json               # template IDs in gallery order
  ecommerce-overview/
    manifest.json             # required
    preview.png               # required, 2:1
    apps/overview.html        # apps: one or more
    apps/retention.html
    models/ecommerce/*.model.aml               # modeling
    datasets/ecommerce/ecommerce.dataset.aml
    example-data/ecommerce.duckdb              # data
    .anfra/data_sources.yml                    # its data source, no credentials
  cohort-retention/           # the same ecommerce stack, other apps
  metric-catalog/             # apps only: references no fields
```

Any folder with a `manifest.json` is a template, and its ID is the folder's path. Files sit in the same folders as in an anfra repo (`apps/`, `models/`, `datasets/`), and the parts are detected from them. Templates that share a stack hold identical copies of it, which git stores once. The template's data source is DuckDB, its file is under `example-data/`, and it is opened read-only with no access outside that file. So it holds no secret, and is committed as `.anfra/data_sources.yml`, not as the `.example` an anfra repo commits: `anfra serve` and `anfra query` run in a template's folder from a clone, as in any repo.

`manifest.json` holds only what authors know and the code can't say: title, description, version, `min_anfra_version`, category, tags, authors, the `apps` list, and per field of the template's datasets a `description` (required for metrics), `synonyms` and the meaning of each literal value that can be mapped (`values`). `network` lists extra origins the apps load from, and must be empty in phase 1, since in a published repo only an Admin can change `apps.allow_origins`. Names, kinds and types are derived from the apps and the template's own modeling and data by `anfra template index`, never restated by the author.

### What authors may write

Apps are normal apps: consts, helpers, field tables, runtime values, several datasets. What the mapper must rewrite sits in two places only, a tagged AQL literal and a dataset handle, so extraction needs no data-flow analysis. The SDK's strict mode enforces that when the app runs. `anfra template check` enforces the rest, each rule with its line.

A template with modeling is strict:

- The app calls `Anfra.createApp({ strict: true })`, with `strict: true` a literal.
- AQL is written in `Anfra.aql` tagged literals, each a fragment. A hole takes another fragment, spliced as AQL, or a JS value that the SDK writes as a quoted AQL literal (`aql.date`, `aql.datetime` and `aql.dateRange` for dates, `aql.number` for a number from a result row). `aql.join(list, sep)` combines fragments. In strict mode its separator is a fragment, or one of the plain strings `", "` (the default), `" and "` and `" or "`: other text in a string would be AQL that extraction can't see, and these hold no name to map, so `check` needs no exemption for them. A fragment separator such as `` aql` + ` `` doesn't parse as AQL on its own, so `check` takes a fragment with no hole that holds only one of `+ - * / % ,`, `and` or `or` as a separator, which names no field, and doesn't require it to parse.
- A dataset is a handle, `Anfra.dataset('ecommerce')`, with a literal name.
- The app lists, in `<meta name="anfra-datasets" content="ecommerce ecommerce_refunds">`, exactly the datasets its handles name: none missing, since the server refuses a Data App's calls on a dataset it doesn't list ([data-apps.md](data-apps.md#the-datasets-an-app-uses)), and none extra, since `add` maps each one listed. `add` rewrites the list with the dataset mapping.
- In strict mode `createQuery`, `update`, `createFilter` and `mapControl` throw on an `aql` or `field` that is a plain string, or a `dataset` that is not a handle. So a literal `dataset`, `aql` or `field` argument is not mapped: the SDK refuses it.
- A value the user may need to map, such as a status, is written in the AQL text (`orders.status == 'completed'`). A hole is for runtime values, which are not mapped. A hole that is a string literal, or a const bound to one, fails `check`, since the value would never be mapped.
- A hole stands where a whole name or value can. Not inside a string or date literal, not as a model name (`${m}.status`), and not inside a list literal (`orders.status in [${a}, 'x']`: the AQL grammar takes no identifier there). Pass the whole list as one hole, `orders.status in ${statuses}`.
- `aql.raw` fails `check`: raw text hides names from the mapper.
- The tag, the handles and `createApp` are used by their own names: `Anfra.aql` (or `const { aql } = Anfra`), `Anfra.dataset(…)`, `Anfra.createApp(…)`. Binding them to another name, passing them as values or reading them by a computed key hides a use from extraction. `check` fails on each one it can see ([accepted gaps](#accepted-gaps)).
- Every output column has an alias, so the row keys the app's JS reads survive the rewrite.
- No name the query defines (an alias, a `select` column, a `const`, a function parameter, a declaration) reuses the name of a field of the template's dataset. The rewrite tells a defined name from a field by scope, and a shared name is read differently by the v1 and v2 compilers, sometimes as the field.
- A query gives the same references under both AQL compilers ([v1 and v2](#v1-and-v2)), so it installs into a repo on either.
- Date ranges are relative to the template data's latest date, not today.
- Two of the template's datasets don't define the same bare dataset-level field name (a metric such as `revenue`), since the mapper keys a field by that name once for the whole template.

### Apps that need no mapping

Some apps name no field of the template's at all. A data explorer or a metric explorer lists the reader's datasets and fields at runtime (`Anfra.datasets`) and builds its queries from what the reader picks. Its interface is empty, so there is nothing to map, and installing it is a copy. A template made only of such apps, like `metric-catalog`, ships no modeling or data.

Static extraction can't tell such an app from one that meant to use fragments and handles and didn't, so the template's parts decide which it is. Nothing is declared:

- **A template with modeling** has fields to reference, so its apps are mapped: every app follows the strict rules above.
- **A template without modeling** has no fields to reference, so its apps are dynamic. Strict mode is not required, and fragments and `aql.raw` are allowed for structure. `check` fails instead if extraction finds a literal `dataset`, `aql` or `field` argument, an `Anfra.dataset` with a literal name, or a tagged fragment that references a field, since that would be a field nothing satisfies. Each app has `<meta name="anfra-datasets" content="">`, an empty list, since the template can't know the user's datasets. `add` asks which of the user's datasets the apps may use and writes them into that list, so the apps are otherwise copied byte for byte, with no Plan, and the record's mapping keeps the datasets picked, so `remove` and updates treat them like any other install.

There is no "all datasets" list. A `content="*"` was considered and rejected: the list holds the datasets' names, written out, which is what protects the reader from a tampered library, what a platform checks before letting someone edit the app, and what its share dialog shows. It may come later as a feature of core and the platforms alike. So the datasets picked are a snapshot: a dataset added to the repo after the install isn't listed until `anfra template map <install> --datasets all`, and `anfra validate` hints at it.

An author who meant to write a mapped app and wrote it dynamic still gets the strict rules' failures with their lines, because their template ships modeling. The cost is that one template can't mix the two kinds: an explorer beside mapped dashboards ships as a template of its own.

### Parts

A part selected is copied in. A part left out is the user's own: the layer above it is mapped onto it. The user installs any non-empty set, where data needs modeling and zero apps needs modeling.

| Selection | Copied in | User maps | Phase |
|---|---|---|---|
| Apps | Apps | The apps' dataset fields to the user's dataset fields | 1 |
| Apps, modeling, data | Everything | Nothing. Runs on the template's data | 1 |
| Modeling, data | Models, datasets, data | Nothing | 1 |
| Apps, modeling | Apps, models, datasets | The models' tables and columns to the user's warehouse | 2 |
| Modeling | Models, datasets | The models' tables and columns to the user's warehouse | 2 |

Before phase 2, the CLI lists the phase 2 selections disabled. Modeling is all or nothing: picking a subset of apps narrows only the files copied and, for apps alone, the fields to map. Phase 1 allows any SQL in a template's models; the index records whether they're portable, for phase 2.

| Part | Installed at | `--into DIR` |
|---|---|---|
| Apps | The install folder: the template's folder name under `apps/`, for example `apps/ecommerce-overview/`, for a release and a folder on disk alike. Each app is marked as the install's ([install record](#install-record)) | Picks another folder |
| Modeling | The template's own paths, for example `models/ecommerce/orders.model.aml` | Doesn't apply |
| Data | The template's own path, for example `example-data/ecommerce.duckdb`. Its data source is added to `.anfra/data_sources.yml` and its `.example`, with a relative, read-only path and no external access, as `anfra init --example` does. add and map refuse a data source that breaks the rules `anfra template check` applies to it | Doesn't apply |

Modeling and data keep their paths so templates that share a stack share its files:

- Nothing is overwritten or renamed. An existing install folder refuses the install, with a hint to use `--into`: a second install of the same template needs it.
- A model, dataset or data source already in the repo with the same path and the same bytes is **reused**. The record lists it under both installs.
- One with the same name but different content is a **clash**. The install is refused, naming each clash. Renaming becomes a mapping entry in phase 2.
- The same template can be installed more than once, in different folders. Each install has its own name in the record.

So two ecommerce templates installed whole share one stack, and so does a repo made with `anfra init --example`, since the ecommerce templates use the Sample project's paths and contents.

## Fetch

A reference is written three ways:

| Reference | Installs |
|---|---|
| `<id>` | The latest release tag. |
| `<id>@1.2.0` | That released version. |
| `<id>#<ref>` | A commit or branch, fetched from the repo directly. |
| `./<path>`, `/<path>`, `~/<path>` | The template in that folder on disk, as it is: how an author tries a template they are writing. |

The default fetcher, `IndexFetcher`, reads the index of the template's own repo: `index.json` at the root of `<owner>/<repo>` on GitHub, at its default branch (`https://raw.githubusercontent.com/<owner>/<repo>/HEAD/index.json`), or at the ref a `#<ref>` names. There is no central index: any public GitHub repo laid out as a templates repo, with the `index.json` that `anfra template index` writes committed at its root, can be installed from. anfra.ai only aggregates repos' indexes for its website. A missing index, and a repo that is private or missing, which GitHub answers alike, fail with one error naming the repo and the ref: it must be public and hold an `index.json` from `anfra template index`. Repos are fetched anonymously, so private repos are out of reach. `RawURL`, `GitHubURL` and `ReleaseURL` point the fetcher at another host than GitHub's, for tests.

It caches each repo's index, one file per repo and ref, in the folder its caller gives it (the CLI's is the anfra home folder) and refetches it at most once a day. When the fetch fails, it uses the cached copy, however old, without complaint. Its `Off` setting stops it fetching indexes at all, for the switch next to `ANFRA_NO_UPDATE_NOTIFIER`; it then reads only the cached copies.

Of the index, the fetcher reads, per template ID, `latest` (the latest release's version), `releases` (each with its `version`, `commit`, `tarball` URL and `sha256`) and `fields` (per field, keyed as `manifest.json` keys them, its `kind`, `type` and the template `datasets` whose apps use it; for Plan its `label`, the authored `description`, `synonyms` and `values`, a metric's `definition` in the template's dataset, and `controls`, each `{app, call, value}` a filter control sets on it). `anfra template index` writes these keys among the rest.

A release's tarball is an asset of the GitHub Release of its tag, downloaded anonymously from `https://github.com/<owner>/<repo>/releases/download/<tag>/<asset>`. It holds the repo's archive at the tag, as GitHub serves one: every file under one top folder, the template at its path within. The fetcher checks the tarball against the index's SHA-256 and refuses a mismatch. A `#<ref>` fetch gets the repo's archive at that ref from `codeload.github.com`, with no checksum, and reads its commit from the archive's global header, where `git archive` writes it. Its fields are those the index at that ref gives, so a branch with a regenerated index installs as it is there, and a ref with no index, or whose index doesn't list the template, fails. Neither path calls the GitHub API, so none hits its rate limits. A platform supplies its own fetcher: from its own cache, or from an offline bundle on premise.

A folder on disk isn't fetched. Its path starts with `.`, `/` or `~`. Only `~` and `~/…` expand to the home folder, and `~user/…` is refused rather than read as a folder under it. A folder that ships data with its data source only as `.anfra/data_sources.yml.example` is refused with `check`'s rename message, since the install would leave the data with no data source. The CLI reads it as it is, `ReadTemplate`, with the fields its apps use worked out by the checker's `Entry`, as `index` works them out for a release, so it needs anfra-node and canal-query. Its ID is the folder's absolute path, with no version or commit.

A template's `min_anfra_version` newer than the running anfra fails the fetch, with a hint to run `anfra update`.

## Extraction and rewrite

This is the part the parser process provides. anfra-node already parses AQL, and runs in a JavaScript runtime that can parse JS, so it gets two read-only calls. Go splices their results.

1. `app.extract` lists, in an app's inline scripts, every `Anfra.aql` tagged literal (its chunks and holes), every `Anfra.dataset('<literal>')`, every `aql.raw` and whether `createApp` is strict, all with their spans, and reports as a problem each literal `dataset`, `aql` or `field` an SDK call is given.
2. `aql.references`, in fragment mode, lists the field references and compared literals of one tagged literal, given its text and its hole spans.
3. Go replaces each dataset handle's name with its user dataset, each field span with its target, and each mapped literal with its value, from the end of the file backwards so earlier offsets stay valid.
4. Go validates. Each field target must validate, with kind and type, in every user dataset its template datasets map to. Each rewritten fragment is read again, in fragment mode, and must give no problem.

Install runs no whole query. `template check` already validated every startup query against the template's own stack, in the app declaration reader. Queries created after load are covered by strict mode at runtime and, from phase 4, the browser check. Only referenced spans change, so the installed app keeps the template's formatting and comments.

### The parser calls

Both calls are pure functions of their input. They take no repo, read no files, keep no cache and generate no seeds, so they behave the same in every build and on every host, and need no repo id.

**Spans.** A span is `{ "start": n, "end": m }`: byte offsets into the input as UTF-8, start inclusive and end exclusive. Byte offsets, not JavaScript string indexes, because Go slices bytes. Input with any character outside ASCII would otherwise splice at the wrong place. Splicing every returned span with its own text must reproduce the input byte for byte, fragments included. The spans are only valid if the text anfra-node receives encodes back to the file's bytes, so Go refuses an app that isn't valid UTF-8 (`utf8.Valid`) before calling `app.extract`: JSON would turn each invalid byte into U+FFFD and shift every later span.

**Problems.** Neither call fails on input it can't fully handle. It returns what it found, plus a `problems` list in source order, each `{ "code", "message", "line", "column" }` with 1-based positions. A column counts UTF-16 code units, as amql's diagnostics do. `code` is a stable string from the tables below, for Go to branch on; `message` is for people and may change. A JSON-RPC error means the call itself failed (bad params, a crash), never that the app or query was wrong.

**Where the Go side lives.** `internal/sidecar/anfranode` (`template.go`) has `Client.AppExtract` and `Client.AQLReferences` and `Client.AQLFragmentReferences`, with the result types and problem codes as Go types that mirror the calls' own. [The Go client](#the-go-client) lists them.

#### `app.extract`

```json
// params
{ "html": "<!doctype html>…" }

// result (offsets illustrative)
{
  "fragments": [
    {
      "line": 12,
      "span": { "start": 410, "end": 462 },
      "chunks": [
        { "value": "ecommerce_orders.status == ", "span": { "start": 410, "end": 437 } },
        { "value": "", "span": { "start": 462, "end": 462 } }
      ],
      "holes": [{ "kind": "const_string", "span": { "start": 437, "end": 462 } }]
    }
  ],
  "datasets": [{ "value": "ecommerce", "span": { "start": 300, "end": 309 }, "line": 8 }],
  "raws": [{ "line": 25, "span": { "start": 838, "end": 857 } }],
  "strict": true,
  "problems": [
    { "code": "literal_argument", "message": "createQuery: aql is a string literal, so pass an aql tagged literal instead", "line": 51, "column": 9 }
  ]
}
```

- It reads every inline `<script>` in the HTML, classic or module, finding them as a browser's HTML parser does. Nothing inside a comment or a raw-text element (`style`, `textarea`, `title`, `xmp`, `iframe`, `noembed`, `noframes`, `noscript`) is a script. Inside a script, a nested `<!--<script>…</script>` doesn't end it. Classic scripts read each other's top-level names, as the browser does, and a module reads its own.
- A `<script src>` (or an SVG script with `href`), and a data script (`application/json`, `application/ld+json`, `importmap`, `speculationrules`), are skipped without a problem. A script of any other non-JS type, such as `text/babel`, is a problem. The type comes from `type`, or from `language` when `type` is absent. Inline event handler attributes are not read either.
- An SVG `<script>` is read when its text is plain. One holding markup, character references or CDATA is a problem. So is a `<script>` inside a `<template>`, which the browser never runs.
- A script that doesn't parse is a problem, and the others are still read. A comment, a script, or any other element whose content is text (`<plaintext>` included) that is never closed is a problem. So is input that ends inside a tag. Nothing after an unclosed comment is read.

**`fragments`.** One entry per template literal tagged `aql` or `<receiver>.aql`, wherever it appears. A fragment written in another's hole is listed on its own, and is a hole of kind `other` in the outer one.

- `span` is the literal's contents, without its backticks. The fragment's text is the HTML's bytes at that span.
- `chunks` is the literal text between the holes, one more than `holes`, some empty. `value` is the source text, which is the value: a chunk with a backslash is a problem (`escaped_literal`). A CRLF stays as written, so offsets into the text stay valid.
- `holes` lists each `${…}` in order, with its `span` from the `${` to the `}`, in the HTML's coordinates, and its `kind`:

| Kind | The hole's expression |
|---|---|
| `string_literal` | A string literal, or a template literal without `${}`. |
| `const_string` | A name bound, in the scope the hole reads it in, to a `const` whose initializer is a string literal or a template literal without `${}`. |
| `other` | Anything else: a fragment, a call, a runtime value. |

**`datasets`.** One entry per `Anfra.dataset('<literal>')`, with the literal's contents as `span` and `value`. A destructured `dataset(…)` is not counted as a handle: it is an `aliased_sdk_name` problem, so call it as `Anfra.dataset(…)`.

**`raws`.** One entry per use of `aql.raw` or `<receiver>.aql.raw`: a call with any argument, or a template literal it tags. `span` is the whole expression, so `check` can point at it.

**`strict`.** True when the app calls `Anfra.createApp`, and each call's declaration has the literal `strict: true`. Only `Anfra.createApp` counts, whatever else is named `createApp`.

**Literal arguments.** `app.extract` reads no SDK call, only the literals a strict template must not pass. A call is found by its method name and the number of its arguments, whatever the receiver is called: `app.createQuery(…)`, `a?.createQuery(…)`, `a['createQuery'](…)`. A bare `createQuery(…)` isn't recognized, and neither is a call with the wrong number of arguments for the SDK's signature. In each declaration object below, a string literal or a template literal, with or without `${}`, is a `literal_argument` problem at its line. A fragment, a handle or a variable there is not.

| Method | Keys that take a fragment or a handle |
|---|---|
| `createQuery(name, { dataset, aql })` | `dataset`, `aql` |
| `createFilter(name, { field, dataset? })` | `field`, `dataset` |
| `mapControl(from, to, { field })` | `field` |

`createDateDrill` and `mapCrossFilter` are not recognized: they take no such argument. A `createFilter` without `field` is a manual filter, and its `default` and `options` values are not read.

| Code | Problem |
|---|---|
| `literal_argument` | A string or template literal passed as the `dataset` or `aql` of `createQuery`, the `field` or `dataset` of `createFilter`, or the `field` of `mapControl`'s options. Strict mode throws on it at runtime, and in an apps-only template it names a field or dataset nothing satisfies. |
| `dynamic_dataset` | An `Anfra.dataset` name that isn't a literal, so the dataset isn't listed. |
| `escaped_literal` | A dataset name or tagged literal contains a backslash, a line continuation included. |
| `call_shape` | An `Anfra.dataset` call has the wrong number of arguments. |
| `unreadable_script` | A script the browser would run can't be read: it doesn't parse, its type isn't JS, it is an SVG script holding markup, character references or CDATA, or it sits inside a `<template>`. An unclosed comment or text element, or input that ends inside a tag, too. |
| `aliased_sdk_name` | `Anfra`, its `aql` tag, `Anfra.dataset` or `Anfra.createApp` is read where its use can't be followed, so a fragment, a handle, a raw or the strict flag may go unlisted: bound to another name, assigned, passed, returned, stored, or read by a computed key. Also `dataset` destructured from `Anfra`, `aql` destructured under another name or with a default, and a tagged literal whose tag is a name `aql` that isn't the SDK's tag where it stands. `const { aql } = Anfra` is followed, and is the way to write the tag short. The tag read from the global object (`window.aql`, `globalThis.aql`, `self`, `frames`, `top`, `parent`, a top-level `this`) is followed, or reported. |

**What `check` does with each code** is [below](#what-check-does-with-the-codes).

#### `aql.references`

One call, two modes. The mode is chosen by `holes`: absent is a whole query, present is a fragment, **even when it is empty**.

```json
// whole query. options may be left out; a non-object options, or a non-boolean useV2Compiler, is an invalid_input error
{ "options": { "useV2Compiler": true }, "aql": "explore {\n  dimensions { m: ecommerce_orders.created_at | month() }\n  measures { revenue }\n  filters { ecommerce_orders.status == 'completed' }\n}" }

// fragment: the text of one tagged literal, and its holes' spans in that text
{ "aql": "ecommerce_orders.status == ${k}", "holes": [{ "start": 27, "end": 31 }] }

// result, either mode
{
  "references": [
    { "kind": "field", "model": "ecommerce_orders", "name": "created_at", "span": { "start": 28, "end": 55 } },
    { "kind": "field", "name": "revenue", "span": { "start": 81, "end": 88 } },
    { "kind": "literal", "value": "completed", "field": "ecommerce_orders.status", "span": { "start": 130, "end": 141 } }
  ],
  "problems": []
}
```

**The `holes` rule.** `holes` is always an array in fragment mode and never `null`. A fragment with no holes sends `"holes": []`, and a whole query sends no `holes` at all. A client that omits an empty list, or sends `null`, silently turns a fragment into a whole query, which then fails to parse a measure list or an expression. So the Go client has two methods, one per mode, instead of one request with an optional list: `AQLFragmentReferences` always writes the field, `AQLReferences` never does.

**What a reference is.**

- A `field` reference is any name the query reads from its dataset: `model.field` (with `model` set), or a bare name, such as a dataset metric. Its span covers the whole reference, `ecommerce_orders.created_at`, so Go replaces it in one piece. `model` is absent for a bare name.
- A name the query itself defines, where the compiler can see it, is not a reference. That covers an alias, a `select` column, and a declaration (`metric`, `dimension`, `const`, `function`). When such a name is also a dataset field's, the compilers disagree on which one a later read means, so the authoring rules forbid it. An unaliased dimension binds no name: after `dimensions { orders.status }`, a bare `status` is read from the dataset, so it is a field. Names in `sorts` and query options are never references, since they name output columns and options.
- Function names, grains (`month()`, `interval(1 month)`, `'week'`) and keywords (`true`, `null`) are never references.
- A `literal` is a string literal compared with a field reference by `==`, `!=`, `is`, `is not`, `in` or `not in`, with either side first, in an expression or a filter's params. `is null` and `is true` compare no string. Its `field` is that reference's full name, followed through an alias of a plain field (`s == 'a'` where `s: orders.status` gives `orders.status`). Its span includes the quotes, since Go writes a whole new literal, and its `value` is the text between them.
- The call is syntactic. It does not resolve names against a dataset, because when apps are installed alone the template's dataset is not in the user's repo, and a platform reads repos by revision. Whether a bare name is a metric or a dimension, and its type, comes from the index, which is built where the template's dataset exists.
- A bare model name looks like a bare field. When the same name also qualifies a field in the query (`orders.status`), it is a problem rather than a reference. Anywhere else it is listed as a field, and `check` and `index` refuse it against the template's dataset. The call doesn't guess which function arguments are models: guessing wrong drops a real reference, as in `exclude(revenue, orders.status)`, where the first argument is a measure.

**Fragment mode.**

- The text is a fragment's contents. Each hole becomes an identifier padded to the hole's byte length (`${x}` is at least 4 bytes), so the spans of everything else need no offset table. The text is parsed as it is, else wrapped in `explore { measures { … } }`, else in `explore { filters { … } }`, so a fragment may be a query, an expression, or a list of measures. The `filters` wrapper uses the same grammar rule as `measures`, so it parses nothing the measures wrapper doesn't: a list of conditions is one expression joined with `and`. The wrapper's own text is never in a span.
- A hole is read as a name that stands for whatever it holds. It is not a reference and is dropped from the result, and a literal compared with a hole is not listed (`orders.status == ${k}` has the field and no literal).
- Each hole span must parse, on its own, as exactly one `${…}`. Otherwise the call fails with an `invalid_input` error: the caller took the span from somewhere other than `app.extract`.
- The call reads no dataset, so a hole is never expanded: a fragment passed in another's hole is its own entry in `fragments`, and is read on its own.

| Code | Mode | Problem |
|---|---|---|
| `global_module` | both | A name read from the global module (`::revenue`, `::orders.status`). It is never listed, nor is a literal compared with it, since a template mapping can't rewrite it. |
| `ambiguous_model` | both | A bare model name where the same name also qualifies a field. |
| `parse_error` | whole query | The AQL doesn't parse. It returns no references and this one problem, because the parser has no error recovery. |
| `unparsable_fragment` | fragment | The fragment parses in no form: not as it is, not as a list of measures, not as a list of conditions. Includes a hole after `@` (`@${d}`). No references. |
| `misplaced_hole` | fragment | A hole that doesn't stand where a whole name or value can: inside a string or date literal, or joined to the text around it. The references the rest of the fragment has are still returned. |
| `hole_in_name` | fragment | A hole that is part of a dotted name: `${m}.status`, `orders.${f}`. |

A metric reference is told from a dimension by the index, not by this call. The difference matters only to the mapper's hard filter, which reads the index.

#### v1 and v2

A repo picks its AQL compiler in `.anfra/config.yml` (`aql.compiler.version`). Both compilers use the same parser, but their scopes differ:

- **v1 only:** an alias can be read by a later sibling in the same block, in `dimensions` (and from pivot `rows` into `columns`) and in `measures`. `measures { n: count(orders.id), m: n * 2 }` is valid in v1, and v2 reports that `n` is not defined.
- **Name clashes:** when an alias has the same name as a dataset metric, v2's `having` reads the metric and v1's reads the alias.
- **Constants:** a `const` body sees later metrics in v1, and only earlier declarations in v2.
- **Result filters:** a measure alias is visible only in a filter on the result, one that compares the bare alias. v2 looks for it through `and`, `or` and `not(…)`. v1 looks only at the filter's top.
- **Both:** a dimension alias is visible in measures, every filter and having, and a measure alias in having. An alias is never visible in its own definition, so in `revenue: revenue * 2` the inner `revenue` is the metric. A metric, dimension or function body sees every declaration in its program, consts included, and the query itself sees only those above it. A `select` column is visible to later pipe stages only. Params see no aliases.
- **Sort keys:** v1 resolves a `sorts` key that isn't an output column against the dataset, and v2 refuses it. The call never lists sort keys, which is safe because every template query must validate under v2.

So `aql.references` takes `options.useV2Compiler` (default `true`), as `aql.validate` does, and scopes as that compiler does. The installer passes the user's repo's setting. `check` reads every fragment under both and fails where the references differ, which with the alias rule keeps a template installable into a repo on either compiler.

### The rewrite

| Reference | Replaced with |
|---|---|
| A dataset handle's name (`Anfra.dataset('ecommerce')`) | The mapped dataset's name. |
| A field reference in a fragment | The target, as AQL text. A bare field name is written as it is. Anything else is wrapped in parentheses, `(net_revenue / orders_count)`. |
| A literal in a fragment | The mapped value, as an AQL string literal in the template's quote style. An unmapped literal is left as it is. |

Every span, from `app.extract` and from the fragments' references moved into the HTML ([composing the calls](#the-go-client)), is in the HTML's coordinates, so the rewrite is one splice from the last span to the first. Holes are never touched: a hole holds a runtime value or another fragment, which is rewritten on its own.

Then Go checks the result. Each field target validates, with its kind and type, in every user dataset the template datasets that use it map to. The rewritten app is extracted again, and every fragment is read again in fragment mode: a fragment that now gives a problem fails the whole install.

### The Go client

`internal/sidecar/anfranode/template.go`. The types mirror the calls' own TypeScript, and a field anfra-node leaves out is left out here too.

```go
// Span is a range in UTF-8 bytes: Start inclusive, End exclusive.
type Span struct{ Start, End int }
func (s Span) Of(src string) string  // src[s.Start:s.End]
func (s Span) Len() int
func (s Span) Shifted(by int) Span

type Problem[Code ~string] struct {
	Code    Code
	Message string
	Line, Column int
}

func (c *Client) AppExtract(ctx context.Context, html string) (AppExtractResult, error)

type AppExtractResult struct {
	Fragments []ExtractedFragment
	Datasets  []ExtractedDataset
	Raws      []ExtractedRaw
	Strict    bool
	Problems  []Problem[AppExtractProblemCode]
}

type ExtractedFragment struct {
	Line   int
	Span   Span              // the literal's contents: the fragment's text
	Chunks []ExtractedChunk  // one more than Holes
	Holes  []ExtractedHole   // Kind (HoleStringLiteral, HoleConstString, HoleOther) and Span
}
func (f ExtractedFragment) HoleSpans() []Span // the holes, relative to the fragment's text

type ExtractedDataset struct{ Value string; Span Span; Line int }
type ExtractedRaw struct{ Line int; Span Span }

// Whole-query mode: sends no "holes".
func (c *Client) AQLReferences(ctx context.Context, req AQLQueryRequest) (AQLReferencesResult, error)
// Fragment mode: always sends "holes", as an array, whether req.Holes is nil or empty.
func (c *Client) AQLFragmentReferences(ctx context.Context, req AQLFragmentRequest) (AQLReferencesResult, error)

type AQLQueryRequest struct{ AQL string; Options AQLReferencesOptions }
type AQLFragmentRequest struct{ AQL string; Holes []Span; Options AQLReferencesOptions }
type AQLReferencesOptions struct{ UseV2Compiler *bool } // nil is anfra-node's default, true

type AQLReferencesResult struct {
	Fields   []FieldReference   // Model ("" for a bare name), Name, Span
	Literals []LiteralReference // Value (between the quotes), Field, Span (with the quotes)
	Problems []Problem[AQLReferencesProblemCode]
}
```

anfra-node lists the two kinds of reference in one array, in source order. Go splits them in two lists, each in that order, so a caller never branches on a kind. Both call types are plain values, built whole.

The problem codes are typed constants: `ProblemLiteralArgument`, `ProblemDynamicDataset`, `ProblemEscapedLiteral`, `ProblemCallShape`, `ProblemUnreadableScript` and `ProblemAliasedSDKName` for `app.extract`; `ProblemGlobalModule`, `ProblemAmbiguousModel`, `ProblemParseError`, `ProblemUnparsableFragment`, `ProblemMisplacedHole` and `ProblemHoleInName` for `aql.references`.

**Composing the calls.** For each fragment `f` of `html`, as the mapper does:

1. The fragment's text is `f.Span.Of(html)`: the HTML's bytes at the fragment's span.
2. Its holes are `f.HoleSpans()`: each hole's span moved by `-f.Span.Start`, so they are relative to that text.
3. `AQLFragmentReferences` answers spans relative to the text. Move each by `+f.Span.Start` to have its place in the HTML.
4. Splice from the last span to the first. A fragment's references never overlap its holes, and a nested fragment is a hole of the outer one, so no two spans overlap.

The tests hold this, against a real anfra-node, on an app with non-ASCII text inside its scripts, between spans and inside a fragment, and a literal compared with a field in a tagged literal. Splicing each span with its own text gives the HTML back byte for byte, once for the leaf spans (dataset names, field references, literal references, holes and raws, which never overlap) and once for the fragments' spans. A rewrite that renames every dataset and model leaves none of the template's names. The calls refuse input that is not valid UTF-8 before they reach anfra-node, since the JSON encoding would replace the bad bytes and shift every span.

### What `check` does with the codes

Every problem fails `check` in a template with modeling, because what can't be read could hide a name the mapper must rewrite. In a template without modeling a name nothing satisfies is the failure, so `dynamic_dataset`, which only says what the app builds at runtime, is allowed there. `literal_argument` fails in both.

| Result | With modeling | Without modeling |
|---|---|---|
| `literal_argument` | Fails: strict mode refuses it, so it is never mapped. | Fails: a field or dataset nothing satisfies. |
| `dynamic_dataset` | Fails: a handle whose name is not a literal can't be mapped. | Ignored: a runtime handle is what an explorer builds. |
| `escaped_literal`, `call_shape`, `unreadable_script`, `aliased_sdk_name` | Fails. | Fails: the unread part could hold a field. |
| `strict` is false | Fails. | Not required. |
| A `raws` entry | Fails. | Allowed. |
| A hole of kind `string_literal` or `const_string` | Fails: write the value in the AQL text, so it can be mapped. | Allowed. |
| `unparsable_fragment`, `misplaced_hole`, `hole_in_name` | Fails. | Fails: an unread fragment could hold a field. |
| `global_module`, `ambiguous_model` | Fails. | Fails. |
| A field reference or literal in a fragment | Mapped. | Fails: a field nothing satisfies. |
| An `Anfra.dataset('<literal>')` in `datasets` | Mapped, to the user's dataset. | Fails: a dataset nothing satisfies. |

`check` also runs each fragment's references under v1 and v2 ([v1 and v2](#v1-and-v2)), and the rules in [what authors may write](#what-authors-may-write).

### Accepted gaps

Extraction follows the SDK's own names and does no data-flow analysis. It reports what it can see and not follow. These are not followed, by design, and not reported: they are not honest mistakes, templates are written in-house until the community phase (4), and strict mode at runtime is the backstop for what a running app builds:

- `eval`, `new Function`, and any code built from strings.
- A computed name, `window['Anf' + 'ra']`.
- An aliased global object, `const w = window; w.aql`.
- ES module imports.
- A sloppy function's `this`, read as the global object.

`<script src>` and inline event handler attributes are skipped by extraction, so a fragment built there would be invisible. `check` closes both in Go: it scans every app's HTML and fails on a `<script src>` to a file of the template, and on a handler attribute whose code names `Anfra` or `aql`. A `<script src>` to another origin, a CDN library, passes. `aliased_sdk_name`, such as `const H = window.Anfra`, fails `check` in every template, apps-only ones included, since the mapper can't follow a call through an alias.

## Plan

`Mapper.Plan(ctx, template, parts, catalog)` recommends a mapping for the layer above the cut. In phase 1 that is apps installed alone: their datasets and fields onto the user's. For any other selection the plan lists only the parts. It is deterministic and uses no LLM. The fields are those the chosen apps' fragments use, read with the parser as `Apply` reads them, and each field's template datasets are the index's `datasets` for it among those the chosen apps' handles name.

1. **Datasets first.** For each template dataset, each user dataset is ranked by how many of the template dataset's fields have a candidate in it, for example "`sales`: 9 of 11 fields", then by the sum of their best scores, then by name. The top one is recommended. Several template datasets may get the same user dataset.
2. **Then fields, once for the stack.** Each field is planned once, by its key. A candidate is a user field that reads in every user dataset the field's template datasets are recommended to map to.
3. **Hard filter.** Kind and type must agree: a metric maps to a metric, a date dimension to a date or datetime dimension, text to text, number to number.
4. **Score each candidate**, out of 100:
   - name, up to 60: the best overlap of the template field's name, label or a synonym with the user field's name or label. Names are split on case and underscores, abbreviations spelled out (`amt`, `ts`, `ord`, `n`), plurals dropped, and a few words that mean the same in dataset names brought to one (`created`, `placed`, `timestamp` and `date`; `revenue`, `sales` and `gmv`; `refund` and `return`). A field's model's words are left out of its name, so `fct_orders.ord_status` reads as status.
   - values, up to 15: for a field the AQL compares with literals, the share of them that match one of the candidate's values.
   - description, up to 15: the share of the template field's description words, less its name's, that the user field's description or `ai_context` has.
   - aggregation, 10: a metric whose definition starts with the same function, `sum` with `sum`.
   - model, up to 15: the overlap of the two fields' model names.

   A candidate under 20 isn't listed. A field with none is unmatched.
5. **Compose derived metrics.** A template metric whose definition is made of other metrics the apps use, such as `revenue / total_orders`, is recommended as `(net_revenue) / (orders_count)` once each part has a candidate, if the expression reads in every mapped user dataset through `Catalog.Field`. It scores 50, so a user's own field that scores as well wins.
6. **Match values** among the values of the field's target, `values_of` in the plan: the one the mapping given to `Plan` names, else the top candidate. They match by string (the same value, the same stemmed words, or one's words within the other's) and then by the authored meaning. A match must be the only best one. An unmatched literal is flagged, never guessed. Only literals in the AQL are mapped. The values the chosen apps' filter controls set (the index's `controls`) are listed to check after install.

The result is the `--plan --json` output: every file of every part the template ships, with its size and whether the selection takes it; the dataset ranking per template dataset; per field, its kind, type, description, template datasets, top three candidates with their scores and the reason for each ("synonym match: net sales"), and each literal's match; the unmatched fields; and the control values to check after install. Reused files and clashes are `Resolve`'s, which the caller runs on the changeset. The weights are tuned on the repos in `shared/templates/testdata/catalogs`, three naming styles with datasets the template has nothing to do with.

## Apply

`Mapper.Apply(ctx, template, parts, mapping, target)` returns a changeset: the selected parts' files, the apps rewritten when they are installed alone, the data sources to add when data is selected, the target (the install's name and folder), and the record entry. It writes nothing.

- The parts are detected from the template's files (`Template.Shipped`), and the selection is checked against them (`Parts.Check`): at least one part, data only with modeling, and only the phase 1 selections. Each refusal names its rule.
- Modeling (`models/`, `datasets/`) and data (`example-data/*.duckdb`) are copied byte for byte at their template paths. The data sources are those of the template's `.anfra/data_sources.yml`, each entry's YAML with its keys in order of name.
- Apps go under the install folder, each with `<meta name="anfra-template" content="<install>/<template file>">` first in its `<head>`, so the marker is part of the bytes. With modeling they are otherwise copied as they are, `anfra-datasets` list included, and the record's mapping is empty whatever was passed. From a template that ships no modeling, each app's `anfra-datasets` meta is rewritten to the mapping's `listed` datasets, those the user picked, and the record's mapping keeps only them; with none picked, the template's empty list stays.
- Apps installed alone from a template with modeling are mapped. Every typed artifact has a handler that extracts its references and rewrites them; phase 1 ships the app handler. Phase 2 adds AML, with an `aml.references` call.
- The interface is the references the selected parts make that no selected part satisfies: the template datasets the chosen apps' handles name, and the fields their fragments use. Every one needs a target. Missing ones fail `Apply`, which names them all.
- A dataset name or a mapped value is written between the template's own quotes, so it can't hold that quote, a backslash, a backtick, `${` or a line break: a tagged literal reaches AQL raw, and extraction refuses escapes. A field target can't hold a backslash, a backtick or `${`.
- Each target is checked once in every user dataset that a template dataset using the field maps to (the index's `datasets` for the field), through `Datasets`: it must read there, as the field's kind and type, a datetime standing for a date. A field the index doesn't describe can't be checked, and fails `Apply`.
- A mapped app's `anfra-datasets` meta lists the user datasets its handles became, sorted, each once: two template datasets mapped onto `sales` list `sales` once. The first such meta is rewritten in place, any other is removed, and an app with none gets one first in its `<head>`. Everything else keeps its bytes.
- Each rewritten app is extracted again, and each fragment read again. Any problem fails `Apply`, naming the app and the line. `Apply` runs no whole query.
- Same template, commit, parts, mapping and target give the same bytes. The record's file hashes depend on it, and so does re-mapping.

`Resolve(changeset, repo)` sets the changeset's modeling and data files, and its data sources, against what the caller read of the repo: its AML files, its files at the changeset's paths, and its `data_sources.yml`. Each is **new**, **reused** (the same path and bytes, or a data source with the same entry) or a **clash** (the same path with other bytes, a model or dataset name another file declares, or a data source of the same name set up differently), with a reason. Names are read from each AML file's `Model <name>` and `Dataset <name>` declarations. It is pure; the caller refuses an install with any clash, and records reused files under the install too.

`Remap(ctx, base, theirs, ours)` is the merge of a re-map, below.

## Install record

`.anfra/templates.yml`, written by the installer:

```yaml
installs:
  cohort-retention:
    template: <owner>/cohort-retention
    version: 1.0.0
    commit: 8be02d4
    parts:
      apps: [cohorts.html]
      modeling: true
      data: true
    mapping: {}
    files:
      apps/cohort-retention/cohorts.html:
        hash: sha256:0a7f3c21…
        app: apps/cohorts.html
      datasets/ecommerce/ecommerce.dataset.aml:
        hash: sha256:77c2f5a9…
        objects: [dataset ecommerce]
      example-data/ecommerce.duckdb:
        hash: sha256:d18e6b40…
        data_source: ecommerce
      models/ecommerce/orders.model.aml:
        hash: sha256:e4b19d06…
        objects: [model orders]
  ecommerce-overview:
    template: <owner>/anfra-templates/ecommerce-overview
    version: 1.2.0
    commit: 3f2a9c1
    parts:
      apps: [overview.html, retention.html]
      modeling: false
      data: false
    mapping:
      datasets:
        ecommerce: sales
      fields:
        ecommerce_orders.created_at: orders.placed_at
        revenue: net_revenue
        aov: net_revenue / orders_count
      values:
        ecommerce_orders.status:
          completed: delivered
    files:
      apps/ecommerce-overview/overview.html:
        hash: sha256:9c41e0b7…
        app: apps/overview.html
      apps/reports/retention.html:
        hash: sha256:51d2a8f0…
        app: apps/retention.html
```

- A template added from a folder on disk has the folder's absolute path as its `template`, and no `version` or `commit`. Its apps go in `apps/<folder>/`. It is a development install: `add` warns that only this machine has the path, and `anfra publish` warns, naming each such install, that the published record shows the path and teammates can't `map` it. Neither blocks. `map` reads the folder again, as it is then, and fails naming it if it is gone. It replays the folder as it is now as the merge's base, so an author's change since the install reaches a file the user didn't edit, but not one they did: the base and the new version are the same there, so the user's file wins with no conflict.
- Entries are keyed by install name: the template's folder name, then `-2`, `-3` for further installs of the same template, whatever folder `--into` picks. A name an app's `anfra-template` meta still uses is skipped too, so a new install's apps are never copies of an app the record no longer lists. The writer keeps entries and keys in a stable order, so `anfra pull` merges two members' installs as text.
- `files` lists each file where it is now, with its hash as installed, for edit detection and the merge's base, and what it is found by when it moves:

  | File | Found by | Survives rename, move and edit |
  |---|---|---|
  | App (`.html`) | `app`, its file in the template: the `<meta name="anfra-template" content="<install>/<template file>">` in its `<head>`, read from the text by `repoformat.AppTemplate`, beside `AppDatasets` | Yes |
  | Model, dataset (`.aml`) | `objects`, the models and datasets it declares (`model orders`): the one file that declares them all, read from each AML file's declarations as `Resolve` reads them | Yes. Renaming the object itself is a real change, not a move |
  | DuckDB file | `data_source`: the path its data source's `connection.path` points at, in `data_sources.yml` or its `.example` | Yes, while the data source points at it, inside the repo; a path out of it counts as gone |

  Modeling gets no marker: shared stack files are reused only when byte-identical, and a stack made by `anfra init --example` has none. An app's template file keeps a renamed app (`my-sales.html`) known as the template's `apps/overview.html`, which `map` and future updates need.
- **The record stays current on its own.** `add`, `map` and `remove` find every recorded file (`templates.Locate`) and write moved paths to the record; nobody edits it by hand. `anfra validate` finds them the same way and reports each moved or deleted file as info, but never writes the record: it is a read-only op (an MCP `readOnlyHint`, and on the restricted server's list), which appserve calls on every AML change, so a write there would race `add`, `map` and `remove` and drop an app that is only briefly missing.
  - An app whose marker is found nowhere was deleted on purpose: the record drops it, from its files and its parts, so `map` doesn't write it again unless `--apps` asks for it, and `remove` skips it.
  - An app whose marker the user removed is still found at its recorded path; a file there marked as another's, or none, counts as deleted.
  - Two apps with the same marker (a copy): every command warns, naming both, and uses neither, leaving both files and the entry as they are, until one's marker is removed or changed. They don't guess.
  - A model or dataset whose objects are no longer declared together in one file (renamed or deleted), or data whose data source points out of the repo: `validate`, `add` and `remove` warn and keep it; the next `map` of its install drops it from the record.
  - Data whose data source the repo doesn't list is absent, not gone: a teammate's clone has neither, as a pull brings neither the data nor `data_sources.yml`. Every command keeps it in the record at its path, without a warning, and `map` doesn't write it, so the author's `remove` still deletes the data and its data source after the teammate publishes.
- `mapping` is the whole install's: `datasets` maps each template dataset the apps use to a user dataset, several to the same one if need be, and `fields` and `values` key each field once, by `model.field` or a bare dataset-level name. So a model two template datasets share can't map its field differently per user dataset.
- A field target is AQL text. A bare field name is AQL too; the rewrite puts anything else in parentheses.
- An install with modeling and data has an empty `mapping`.
- An install of a template without modeling has only `listed` in its `mapping`: the user's datasets its apps list, which `add` asked for and `map --datasets` changes. A pick of none is kept as `listed: []`, so `map`'s checklist starts from none ticked; a record with no `listed` starts from every dataset. A `--mapping` file's `listed` is checked against the repo's datasets as `--datasets` is: without a terminal it is the answer, and in a terminal the checklist starts from it. `anfra validate` hints, as info, at each of the repo's datasets such an app doesn't list, naming `anfra template map <install> --datasets all`.
- A file several installs reused is listed under each. `remove` deletes it only once no install lists it.
- `repoformat.Publishable` accepts the file, like `.anfra/config.yml`, so it publishes with the repo. Unlike `config.yml`, changing it needs no Admin-only permission.
- `anfra validate` never fails on the record: it warns of copies and of modeling or data gone, only for the files its globs select and a publish carries (a pull never brings a template's data).

## Commands

| Command | Does |
|---|---|
| `anfra template add <ref>\|<path> [--apps all\|none\|FILE,…] [--modeling] [--data] [--into DIR] [--plan --json] [--dataset …] [--field …] [--value …] [--mapping FILE] [--datasets all\|NAME,…] [--yes]` | Fetch, pick parts, plan, confirm, apply and write. |
| `anfra template map <install> [part and mapping flags]` | Re-plan from the recorded parts and mapping, and re-apply. |
| `anfra template remove <install>` | Delete unedited files no other install lists, and the entry. |
| `anfra template check <dir>` | Check a template before it is published. |
| `anfra template index <repo>` | Build `index.json` for a templates repo. |
| `anfra template init [dir]` | Set up a templates repo. |
| `anfra template new <folder> [--example]` | Add a template to a templates repo. |
| `anfra template release <folder> [<version> \| --bump patch\|minor\|major] [--yes] [--id owner/repo]` | Check, tag, push, upload and index a release. |

`<install>` is the install's name, or, when only one install has it, its template or a folder its apps are in (`apps/ecommerce-overview`).

**add.** In a terminal, it first shows the parts as a checklist. All apps start ticked. Modeling and data start ticked when the repo has no datasets, since there's nothing to map onto. Data needs modeling: unticking modeling unticks data, and the checklist refuses data alone or modeling alone (phase 2). Without a terminal, the part flags pick, and refuse the same selections, naming the flag to change. Then, for apps alone, it asks for the dataset (ranked by coverage), then each field (top three, the best preselected, unmatched fields first, or an AQL expression typed in), then each value. For a template without modeling, it asks instead which of the user's datasets the apps may use: a checklist of the repo's datasets, every one ticked. Without a terminal, `--datasets a,b` names them, or `--datasets all` takes every dataset the repo has then, written out; with `--non-interactive` or no terminal and no `--datasets`, add refuses, naming the flag. `--datasets` is refused for a template with modeling, whose apps list their own.

| Part flag | Default | Notes |
|---|---|---|
| `--apps all\|none\|overview.html,retention.html` | `all` | `none` needs `--modeling` |
| `--modeling` | Off | Copies the template's models and datasets |
| `--data` | Off | Copies its data and adds its data source. Refused without `--modeling` |

`--plan --json` prints the plan and writes nothing. Each app selected in its `parts` has `datasets`: those it will list once installed, so the access it needs is known before the install (the user datasets its template datasets are planned onto, the template's own with modeling, or for a template without modeling those `--datasets` names, else every dataset, as the checklist ticks them). That is the agent's way in: the `anfra-add-template` skill reads the plan, asks whether to try the template on its own data or map it to the user's, settles weak matches with the user, and calls `add` again with flags. `--dataset`, `--field`, `--value` and `--mapping` supply a mapping for apps installed alone. `--yes` accepts every match scoring `ConfidentScore` (50 of 100) or more, tuned on the fixture repos in `shared/templates/testdata/catalogs`, and fails listing what's left: datasets, fields below it, and values with no match among their field's target. A field mapped with `--field` has its values matched among that target's, and an interactive pick of another target than the plan's matches them again.

`--into` picks another install folder, under `apps/`; the install's name stays the template's folder name, with `-2` and on when it is taken. `ANFRA_NO_TEMPLATES_INDEX=1` stops the CLI fetching repos' indexes (it reads only its cached copies).

```sh
anfra template add <owner>/anfra-templates/ecommerce-overview \
  --dataset ecommerce=sales \
  --field revenue=net_revenue \
  --field ecommerce_orders.created_at=orders.placed_at \
  --field 'aov=net_revenue / orders_count' \
  --value ecommerce_orders.status:completed=delivered
```

Trying a template on its own data is `anfra template add <owner>/anfra-templates/ecommerce-overview --modeling --data`. The data is a DuckDB file; `anfra publish` copies it to MotherDuck like any other.

Parts go where [parts](#parts) says, and the rules there hold: nothing overwritten or renamed, identical files reused, clashes refused. The CLI reads the repo for `Resolve`: every `.aml` file outside dot folders and `node_modules`, the files at the changeset's paths, and `data_sources.yml` (its `.example` in a clone without it). A clash refuses the whole install, listing each with its reason. A reused file isn't written. A new data source is added to `data_sources.yml` and its `.example`, each getting the ones it lacks by name, with the rest of each file, comments included, kept as it was.

**map** replays the rewrite. The record keeps the confirmed parts and mapping, so the base can be recomputed instead of stored:

| Side | Files |
|---|---|
| base | `Apply(recorded commit, recorded parts, recorded mapping)` |
| ours | The files in the repo, where `Locate` finds them |
| theirs | `Apply(recorded commit, new parts, new mapping)` |

Both `Apply`s use the install's name, so the markers match, and the folder of its first app (or `apps/<install>`). `Changeset.Placed` then moves each base and theirs file to where the record's file of the same identity is now, so a renamed or moved app is merged in place; a new app goes into that folder. Copies, data absent from the clone and files gone are left out of the merge; the copies and absent data stay in the record, the files gone are dropped from it (`Located.Placed`).

Its part flags pick the parts anew: once any of `--apps`, `--modeling` or `--data` is given, modeling and data are the flags', and the apps are `--apps`', or the recorded ones without it. So `map --apps all` with mapping flags takes a whole-stack install onto the user's datasets, and `map --modeling --data` takes a mapped install back to the template's own data. With no part flag, the recorded parts are kept, or asked again in a terminal. For a template without modeling, `--datasets` changes the datasets the apps list, through the same merge, so an edit to the app is kept; in a terminal the checklist starts with the recorded ones, and without either they are kept. A part dropped is removed by `remove`'s rules. While it plans, a map that drops modeling hides the datasets that modeling declares, and refuses a mapping onto one of them. A part added is resolved against the repo as in `add`, and its data sources added.

`Remap` merges the three with [treemerge](treemerge.md), as `anfra pull` does, and answers each path's content after the merge and the paths in conflict, whose markers name the sides `yours`, `installed` and `re-mapped`. An unedited file (its hash matches the record) is replaced. An edited one is merged, with conflict markers where the edits overlap. Mapped fields never show as user edits, because the base carries the old rewrite too. Updating to a new version, in a later phase, is the same merge with the new commit as theirs.

**remove** finds the install's files where they are now, deletes each whose hash still matches the record and that no other install lists, and the entry. A copied app and modeling gone are left as they are. An edited file is kept, with a warning naming it, and an app kept loses its `anfra-template` meta (as does one `map` keeps when its part is dropped), so it is no longer taken for the install's. A data source goes only with its file: a data source of `data_sources.yml` or its `.example` whose `connection.path`, before its `?`, is a file deleted is removed from both. Folders left empty are removed too, apart from `apps/`, `models/` and `datasets/`. A file the repo had before any install, reused, counts as the install's: removing the last install that lists it deletes it, the Sample project's stack included.

**check** takes one or more template folders, and fails naming the file and line, or the field, of every problem in them. The templates repo is the nearest folder above each with `featured.json` or `.git`. It fails when:

- `manifest.json` doesn't read (an unknown key, such as `demo`, included), has no title, description, release version or known category, lists an app the template doesn't have, or has a non-empty `network`; or `preview.png` is missing;
- the template ships modeling without data, data without modeling, or nothing; or its data source is committed as `.anfra/data_sources.yml.example`, not `.anfra/data_sources.yml`; or, in a git repo, git ignores the `.anfra/data_sources.yml` of a template that ships data and doesn't track it (as `anfra init`'s `.gitignore` has it), so its release, a git tag, would ship the data without it. A data source git doesn't track yet but doesn't ignore passes: `release` refuses uncommitted changes anyway;
- a data source isn't DuckDB, its file isn't a `.duckdb` directly under `example-data/` that the template has, or it isn't opened read-only with external access off (`?access_mode=read_only&enable_external_access=false`);
- a model, dataset or data source has the same name as one in another template of the repo, at another path or with other content;
- an app has a `<meta name="anfra-template">`, which `add` writes;
- in a template with modeling, an app has no `<meta name="anfra-datasets">`, or its list leaves out a dataset an `Anfra.dataset` handle names (at the handle's line), or lists one no handle names (at the meta's line); in one without, an app has no `<meta name="anfra-datasets" content="">`, or lists datasets in it;
- an app has a `<script src>` to a file of the template, or an inline handler whose code names `Anfra` or `aql` ([accepted gaps](#accepted-gaps));
- the parser calls' results break the rules in [what `check` does with the codes](#what-check-does-with-the-codes): in a template with modeling, any problem, no literal `strict: true`, an `aql.raw`, a hole that is a string literal or a const bound to one, a fragment problem, or a fragment whose references differ under v1 and v2; in one without, a problem other than `dynamic_dataset`, an `Anfra.dataset` literal, or a fragment that references a field;
- two of the template's datasets define the same bare dataset-level field name;
- a startup query doesn't compile against the template's own modeling and data, or has an output column named after what it draws (no alias, or an alias that is a field's name). The startup queries come from running each app in the app declaration reader against the template's stack, staged as a repo of its own in anfra's folder, with the SDK the binary embeds; a script that throws there fails too. A column's name is read from the compiled SQL's last `SELECT` (AQL names an unaliased dimension `model->field` and an expression after its function and fields) and from the column descriptions (a bare metric keeps its own name);
- a metric the apps use has no `description` in the manifest's `fields`, or `fields` describes a field no fragment uses.

A template with no app and no modeling fails asking for an app under `apps/`, listed in the manifest's `apps`, which is how a template `new` just made fails. `check` has no version rule: `release` sets the version, on the default branch, so a pull request never changes it, and the templates workflow fails a push to the default branch whose manifest's `version` isn't its latest tag's ([init](#authoring-commands)).

Not built: validating startup queries under v1 as well as v2 (only the staged repo's compiler, v2 by default, compiles them); and the rule that no name a query defines reuses a field's name, which only the alias check covers.

**index** writes `index.json` at the repo's root, so the author runs `anfra template index .` there and commits it, and `add` reads it from there. Template IDs start with `--id`, or the origin remote's `owner/repo` on GitHub. A template is released by a tag `<folder>@<version>` on the history of the checked-out commit (`git tag --merged HEAD`), so a tag on a branch never merged never becomes `latest`. The version is `major.minor.patch`: a tag with a pre-release, build or short version releases nothing, for `index`, `release` and the workflow alike. A template no such tag releases is left out with a warning. A release's tarball is `git archive` of the tag, the template's folder under one top folder with the commit in the global header, as GitHub archives a repo, gzipped with no name or time, so the same commit gives the same bytes. `index` rebuilds it from the tag each run, to work out its SHA-256, and writes it only into the folder `--tarballs` names, for `release` to upload: nothing under `releases/` is committed. The release lists its URL, commit and SHA-256. Its URL is the GitHub Release asset's, `https://github.com/<id>/releases/download/<tag>/<asset>`, with the tag URL-escaped. A GitHub asset's name can't hold `/`, and GitHub renames "special characters" without documenting which, so an asset's name keeps only letters, digits and `. - _`: the asset is the tag with each `_` written `__`, each `/` written `_-`, each `@` written `_v` and each `+` written `_p`, then `.tar.gz`. `retail/ecommerce-overview@1.2.0` is `retail_-ecommerce-overview_v1.2.0.tar.gz`. Every `_` starts a two-character escape, and no escape starts another, so no two tags share an asset name. A tag with another character is refused, and `template new` refuses a folder name that would make one. Every key of an entry describes the template as its latest release's tag holds it, the files its tarball installs, not the checkout. Per template the entry has the manifest's keys but `version` and `fields`, its `featured` rank (from 1), `latest`, `updated_at` (the latest tag's commit time), the files of each part with their sizes, each app with the template datasets its `anfra-datasets` meta lists (empty for a template without modeling), and `portable` (no model is a query model or holds `@sql`). The rest is derived through the same checker as `check`: per template dataset the apps' handles name, the fields they use from it; per field, keyed by identity, its name, label, kind, type, the template datasets that have it, a metric's definition, the grains the AQL puts on it (`| month()`), the literals it is compared with, the values the startup filters set on it (`controls`), the startup queries and the apps that use it, and up to ten of a text dimension's most common values (`samples`), merged with the manifest's `description`, `synonyms` and `values`. Its schema is `shared/templates/index.schema.json`, which the tests validate the output against; `Fetch` reads the same types.

### Authoring commands

An author goes from nothing to a published template with three commands, as `brew tap-new` and `brew create` split setting up a tap from adding a formula.

**init** sets up a templates repo in a folder, the current one by default. It writes `featured.json` (`[]`), which marks a templates repo, a `README.md` for authors, and `.github/workflows/templates.yml`, and runs `git init` with a `main` branch, whatever git's default, when the folder isn't in a git repo. It keeps every file that is there, so running it again adds only what is missing, and its message names the files it kept. The README covers a template's layout, working in a folder with `anfra serve` and `check`, trying a template with `add <local path>`, releasing from the CLI or the Actions button, that the repo must be public, that `.anfra/data_sources.yml` is committed and never holds credentials, and that a protected default branch must let the Actions bot push. The workflow has three jobs:

| Trigger | Job |
|---|---|
| `pull_request` | `anfra template check` on every template (each folder with a `manifest.json`). |
| `push` to the default branch | Each manifest's `version` equals its latest `<folder>@<version>` tag on HEAD's history, or the template has no tag. Only a tag whose version is `major.minor.patch` counts, as for `release` and `index`, so a pre-release or a short tag never makes the two disagree. A version edited by hand fails it. |
| `workflow_dispatch`, with inputs `template` and `bump` | `anfra template release <template> --bump <bump> --yes`, with the job's `GITHUB_TOKEN` (`contents: write`) and a full clone of the default branch's tip, so the tags are there. Releases run one at a time (a `release` concurrency group that cancels nothing), and each checks out the branch as the one before left it, so a queued release isn't refused as behind origin. |

Both jobs that run anfra install it as the install docs say (`curl -fsSL https://anfra.ai/install.sh | bash`). The release button needs an anfra release that has `release`, and the README says so.

**new** adds a template folder in the templates repo, the nearest folder above it with `featured.json`. It refuses outside one, naming `init`, a folder that exists, and a folder name no tag could release (see index's asset names). It writes `manifest.json` (a title from the folder's name, `version` `0.0.0` until the first release, an empty description, `"apps": []` and `"network": []`), a plain 1200×600 `preview.png` and an empty `apps/`, and adds the template's ID to `featured.json`. The ID starts with the origin remote's `owner/repo`. Without an origin on GitHub, `new` leaves `featured.json` alone and warns how to add it.

`new --example` fills the template from the e-commerce sample project that `anfra init --example` downloads: its `models/`, `datasets/` and `example-data/ecommerce.duckdb`, with `.anfra/data_sources.yml` for that file. The sample's dashboard isn't strict, so the binary embeds a strict copy of it (`cmd/anfra/templaterepo/example/overview.html`: `strict: true`, `Anfra.dataset('ecommerce')`, every `aql` and `field` an `aql` fragment, and the `revenue` column renamed `sales`), with a manifest listing it and describing the metrics it uses. `serve` and `check` pass on it as it is. The copy follows the sample's modeling by hand: a change to the sample that renames a field the app uses breaks `new --example` until the copy follows. `TestTemplateNewExampleRunsAsItIs` checks it against the test's copy of the sample, and `TestTemplateNewExamplePassesCheckOnTheLiveSample`, with `ANFRA_TEST_LIVE_SAMPLE` set, against the live sample on GitHub, so a rename fails that test rather than an author.

**release** releases one template, as a version given or the latest release's version with `--bump`'s part raised (from `0.0.0` for a first release, so a first `--bump patch` is `0.0.1` and `--bump minor` is `0.1.0`, never below the version `new` writes). Without either it asks which part to raise, and with `--non-interactive` it refuses. It refuses, before changing anything, when:

- the checkout has uncommitted changes;
- the checkout isn't on the default branch (origin's `HEAD`, from `git ls-remote --symref`);
- the checkout has a release tag of the template that origin doesn't (`git ls-remote --tags`), which a release that stopped before its push leaves: it says to undo it with `git tag -d <tag>` and `git reset --hard origin/<branch>`, rather than that the version is released already;
- after a fetch, the checkout isn't at the same commit as origin's;
- the tag `<folder>@<version>` exists, or the version isn't a release version above the latest such tag;
- there's no GitHub token: `GITHUB_TOKEN`, else what `gh auth token` prints. The token is never printed or written.

It prints its steps and asks to go ahead. `--yes` skips the question, and `--non-interactive` or no terminal without `--yes` refuses. Then, in order, stopping at the first failure with the steps done and the steps left:

1. `check` the template;
2. write the version into `manifest.json` (only the top-level `version` value, so the rest of the file is kept), commit it as `<folder>@<version>`, and tag the commit;
3. build the release's tarball with `index`'s code, and push the commit and the tag, atomically;
4. create the tag's GitHub Release through the REST API and upload the tarball as its asset;
5. build `index.json`, commit it, and push it.

The asset is uploaded before `index.json` lists it, so no client reads a link that 404s. A failed check is the check's own failure, since nothing changed. A failure at the version commit or the push says the commit and the tag are only in the checkout, and how to undo them. A release that fails after its tag is pushed can't run again, since the tag exists: the failure says to finish by hand, with `anfra template index . --tarballs <dir>` writing the tarball to upload. `--id` names the GitHub repo when origin isn't GitHub's. Tests point `templateGitHubAPIURL` at a local server and use a local bare repo as origin.

## Build and release order

The parser calls ship in an anfra-node release before core can use them. A sidecar's wire contract is versioned with anfra ([sidecars](sidecars.md#where-the-binaries-come-from)), so:

1. anfra-node adds `app.extract` and `aql.references` with tagged fragments, dataset handles and fragment mode (in review), and cuts a release.
2. Core adds `AppExtract`, `AQLReferences` and `AQLFragmentReferences` to its client, with tests against the real binary, and bumps `manifest.yml`'s anfra-node pin once the release has them. Until the release, the tests run against a local build through `ANFRA_NODE_BIN` and skip without it. The SDK drift test, which holds the literal arguments `app.extract` refuses to `web/sdk`, is in `internal/appdeclaration`: it runs both fixtures, the plain calls and a strict template's (`Anfra.aql`, `aql.join`, `aql.raw`, `Anfra.dataset`, `strict`), against the SDK's declaration bundle.
3. In parallel, nothing needing the parser: the install record and its `Publishable` change.
4. `shared/templates`: Fetch and Apply with the app handler, then Plan.
5. The commands, then installing the modeling and data parts, then the skill and the user docs.

## Open questions

1. **Template data in cloud.** Whether cloud hosts template data itself, or only receives it through `anfra publish`'s MotherDuck copy, is decided with the demo gallery. Until then, cloud's install doesn't offer data.
2. **Literals in updates.** `app.extract` doesn't yet check `query.update(changes)` or `app.updateQuery(query, changes)` for a literal `aql` or `dataset`, which strict mode throws on at runtime. A follow-up in anfra-node.
