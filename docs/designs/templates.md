# App templates

> Status: proposed, not built. Phase 1: templates of HTML Data Apps with their modeling and data, installed from the CLI, with apps installed alone mapped onto the user's datasets. This is core's side: the `shared/templates` package, the parser calls it needs from anfra-node, the install record and the `anfra template` commands. The gallery, the cloud Templates page and the templates repo's CI are designed elsewhere.

A template is a set of ready-made Data Apps, shipped with the modeling and data they run on. A user installs the parts they want. With the modeling and data, the apps run on the template's own data as they are. With the apps alone, the user maps the fields the apps use to fields of their own datasets, and the installer rewrites the apps' AQL once, at install, into plain apps that query the user's data. Nothing is rewritten when a query runs.

The mapping is deterministic. A mapper recommends a target for each field, and the user or their agent confirms it. The same template, version and mapping always give the same files, byte for byte. That is what lets an install be re-mapped later, and updated to a new version, with a three-way merge over the user's own edits.

## Concepts

| Term | Meaning |
|---|---|
| Template | A folder with a `manifest.json`, a `preview.png` and its parts. |
| Part | Apps (`apps/*.html`), modeling (`models/`, `datasets/`) or data (`example-data/*.duckdb` and its data source). Each depends on the one below it. A template whose apps reference fields ships all three; one whose apps reference none ships apps only. Parts are detected from the files, never declared. The user picks which to install ([parts](#parts)). |
| Template ID | `<owner>/<repo>[/<path>]`, for example `<owner>/anfra-templates/ecommerce-overview`, or `<owner>/cohort-retention` for a template at a repo's root. |
| Version | Set in `manifest.json`. Each release is a git tag, `<path>@<version>`, for example `ecommerce-overview@1.2.0`. |
| Interface | The references the installed parts make that no installed part satisfies. For apps installed alone, that is the dataset fields their AQL and SDK calls name. It is computed from the code, never declared. |
| Mapping | A target for each reference in the interface: a dataset for each template dataset, an AQL expression for each field, and a value for each mapped literal. |
| Mapper | The deterministic code that recommends a mapping (`Plan`) and rewrites a template with one (`Apply`). |
| Install record | `.anfra/templates.yml` in the user's repo: one entry per install, with its source, version, commit, parts, mapping and file hashes. |
| Index | `index.json`, built by `anfra template index`. Every client reads it to find templates, their releases and the fields they need. |

## Where it lives

```txt
shared/templates/       Fetch, Plan, Apply, the record, the app handler. No I/O of its own.
cmd/anfra/template*.go  anfra template add | map | remove | check | index
internal/sidecar/anfranode/  AppExtract and AQLReferences, the Go side of the parser calls
```

`shared/templates` is outside `internal/` so a platform that embeds anfra can import it and run the same install from its own UI. It reaches nothing directly. Each caller supplies four things:

```go
// Fetcher returns a template's files and metadata at a version or commit.
type Fetcher interface {
	Fetch(ctx context.Context, ref Ref) (Template, error)
}

// Catalog is the user's datasets and fields, read as the user, for Plan.
type Catalog interface {
	Datasets(ctx context.Context) ([]Dataset, error)
	DistinctValues(ctx context.Context, dataset, field string, limit int) ([]string, error)
}

// Parser is the parser process: extraction, references and validation.
type Parser interface {
	AppExtract(ctx context.Context, html string) (Extraction, error)
	AQLReferences(ctx context.Context, aql string, v2 bool) (References, error)
	ValidateAQL(ctx context.Context, dataset, aql string) ([]Diagnostic, error)
}
```

The fourth is the writer: the CLI writes the changeset to disk, and a platform commits it as the member. `Apply` itself writes nothing.

The `Parser` interface is why the package can live outside `internal/`. anfra's anfra-node client is internal, so the CLI wraps it, and an embedding platform wraps the clients it gets from `engine.Connect`.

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
    .anfra/data_sources.yml.example            # its data source, no credentials
  cohort-retention/           # the same ecommerce stack, other apps
  metric-catalog/             # apps only: references no fields
```

Any folder with a `manifest.json` is a template, and its ID is the folder's path. Files sit in the same folders as in an anfra repo (`apps/`, `models/`, `datasets/`), and the parts are detected from them. Templates that share a stack hold identical copies of it, which git stores once. The template's data source is DuckDB, its file is under `example-data/`, and it is opened read-only.

`manifest.json` holds only what authors know and the code can't say: title, description, version, `min_anfra_version`, category, tags, authors, the `apps` list, and per field of the template's datasets a `description` (required for metrics), `synonyms` and the meaning of each literal value that can be mapped (`values`). `network` lists extra origins the apps load from, and must be empty in phase 1, since in a published repo only an Admin can change `apps.allow_origins`. Names, kinds and types are derived from the apps and the template's own modeling and data by `anfra template index`, never restated by the author.

### What authors may write

Extraction is static, so apps follow these rules. `anfra template check` enforces each one.

- Every query is a `createQuery(name, { dataset, aql, ... })` call whose `dataset` and `aql` are literals. A template literal may not contain `${}`.
- `createFilter` and `mapControl` take literal field names.
- No SDK call changes a query's AQL after it is created, and no code wraps or rebinds SDK methods. SDK methods are called on the app (`app.createQuery(…)`), not destructured from it.
- An AQL literal contains no escape sequences, so its source text is its value. Use a backtick literal for AQL with quotes or line breaks.
- Every output column has an alias, so the row keys the app's JS reads survive the rewrite.
- A field is compared with a literal, not with a `const` holding one (`orders.status == 'completed'`, not `orders.status == k`). A value reached through a const isn't listed, so it can't be mapped.
- No name the query defines (an alias, a `select` column, a `const`, a function parameter, a declaration) reuses the name of a field of the template's dataset. The rewrite tells a defined name from a field by scope, and a shared name is read differently by the v1 and v2 compilers, sometimes as the field.
- A query gives the same references under both AQL compilers ([v1 and v2](#v1-and-v2)), so it installs into a repo on either.
- Date ranges are relative to the template data's latest date, not today.
- Each app queries one dataset. A `mapControl` field belongs to its target query's dataset, which static extraction can't follow through variables.

These rules apply to a template that ships modeling. A template without it follows the opposite rule ([below](#apps-that-need-no-mapping)).

### Apps that need no mapping

Some apps name no field of the template's at all. A data explorer or a metric explorer lists the reader's datasets and fields at runtime (`Anfra.datasets`) and builds its queries from what the reader picks. Its interface is empty, so there is nothing to map, and installing it is a copy. A template made only of such apps, like `metric-catalog`, ships no modeling or data.

Static extraction can't tell such an app from one that meant to use literals and didn't, so the template's parts decide which it is. Nothing is declared:

- **A template with modeling** has fields to reference, so its apps are mapped: every app follows the literal rules above.
- **A template without modeling** has no fields to reference, so its apps are dynamic. `check` skips the literal rules, and fails instead if `app.extract` finds any literal `dataset`, `field` or `aql` argument, since that would be a field nothing satisfies. `add` copies the apps byte for byte, with no Plan, and records them with an empty mapping, so `remove` and updates treat them like any other install.

An author who meant to write a mapped app and used a variable still gets the non-literal problem with its line, because their template ships modeling. The cost is that one template can't mix the two kinds: an explorer beside mapped dashboards ships as a template of its own. An app that mixes literal queries with queries built at runtime isn't supported either ([open questions](#open-questions)).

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
| Apps | The install folder: the template ID under `apps/`, for example `apps/<owner>/anfra-templates/ecommerce-overview/` | Picks another folder |
| Modeling | The template's own paths, for example `models/ecommerce/orders.model.aml` | Doesn't apply |
| Data | The template's own path, for example `example-data/ecommerce.duckdb`. Its data source is added to `.anfra/data_sources.yml` and its `.example`, with a relative, read-only path, as `anfra init --example` does | Doesn't apply |

Modeling and data keep their paths so templates that share a stack share its files:

- Nothing is overwritten or renamed. An existing install folder refuses the install, with a hint to use `--into`.
- A model, dataset or data source already in the repo with the same path and the same bytes is **reused**. The record lists it under both installs.
- One with the same name but different content is a **clash**. The install is refused, naming each clash. Renaming becomes a mapping entry in phase 2.
- The same template can be installed more than once, in different folders.

So two ecommerce templates installed whole share one stack, and so does a repo made with `anfra init --example`, since the ecommerce templates use the Sample project's paths and contents.

## Fetch

A reference is written three ways:

| Reference | Installs |
|---|---|
| `<id>` | The latest release tag. |
| `<id>@1.2.0` | That released version. |
| `<id>#<ref>` | A commit or branch, fetched from the repo directly. The escape hatch for authors. |

The default fetcher reads the index from a configurable URL (`https://anfra.ai/templates/index.json` by default). It caches the index under the anfra home folder and refetches it at most once a day. Offline, it uses the cached copy without complaint. One setting turns the fetch off, next to `ANFRA_NO_UPDATE_NOTIFIER`.

A release is a tarball whose URL and SHA-256 the index lists. The fetcher checks the checksum and refuses a mismatch. Neither path calls the GitHub API, so none hits its rate limits. A platform supplies its own fetcher: from its own cache, or from an offline bundle on premise.

A template's `min_anfra_version` newer than the running anfra fails the fetch, with a hint to run `anfra update`.

## Extraction and rewrite

This is the part the parser process provides. anfra-node already parses AQL, and runs in a JavaScript runtime that can parse JS, so it gets two read-only calls. Go splices their results.

1. `app.extract` lists each SDK call's literal arguments in an app, with their spans.
2. `aql.references` lists each field reference and compared literal in one query, with their spans.
3. Go replaces each referenced span with its target, from the end of the file backwards so earlier offsets stay valid.
4. Go validates each rewritten query against the user's dataset with `aql.validate`. Any failure fails the whole install.

Only referenced spans change, so the installed app keeps the template's formatting and comments.

### The parser calls

Both calls are pure functions of their input. They take no repo, read no files, keep no cache and generate no seeds, so they behave the same in every build and on every host, and need no repo id.

**Spans.** A span is `{ "start": n, "end": m }`: byte offsets into the input as UTF-8, start inclusive and end exclusive. Byte offsets, not JavaScript string indexes, because Go slices bytes. Input with any character outside ASCII would otherwise splice at the wrong place. Splicing every returned span with its own text must reproduce the input byte for byte. The spans are only valid if the text anfra-node receives encodes back to the file's bytes, so Go refuses an app that isn't valid UTF-8 (`utf8.Valid`) before calling `app.extract`: JSON would turn each invalid byte into U+FFFD and shift every later span.

**Problems.** Neither call fails on input it can't fully handle. It returns what it found, plus a `problems` list in source order, each `{ "code", "message", "line", "column" }` with 1-based positions. A column counts UTF-16 code units, as amql's diagnostics do. `code` is a stable string from the tables below, for Go to branch on; `message` is for people and may change. A JSON-RPC error means the call itself failed (bad params, a crash), never that the app or query was wrong.

#### `app.extract`

```json
// params
{ "html": "<!doctype html>…" }

// result (offsets illustrative)
{
  "calls": [
    {
      "method": "createQuery",
      "name": "revenue_by_month",
      "line": 42,
      "args": [
        { "arg": "dataset", "value": "ecommerce", "span": { "start": 1530, "end": 1539 } },
        { "arg": "aql", "value": "explore { … }", "span": { "start": 1558, "end": 1702 } }
      ]
    },
    {
      "method": "mapControl",
      "line": 60,
      "args": [
        { "arg": "field", "value": "ecommerce_orders.status", "span": { "start": 2101, "end": 2124 } }
      ]
    }
  ],
  "problems": [
    { "code": "dynamic_argument", "message": "createQuery 'top_products': aql is not a literal", "line": 51, "column": 9 }
  ]
}
```

- It reads every inline `<script>` in the HTML, classic or module, finding them as a browser's HTML parser does. Nothing inside a comment or a raw-text element (`style`, `textarea`, `title`, `xmp`, `iframe`, `noembed`, `noframes`, `noscript`) is a script. Inside a script, a nested `<!--<script>…</script>` doesn't end it.
- A `<script src>` (or an SVG script with `href`), and a data script (`application/json`, `application/ld+json`, `importmap`, `speculationrules`), are skipped without a problem. A script of any other non-JS type, such as `text/babel`, is a problem. The type comes from `type`, or from `language` when `type` is absent.
- An SVG `<script>` is read when its text is plain. One holding markup, character references or CDATA is a problem. So is a `<script>` inside a `<template>`, which the browser never runs.
- A script that doesn't parse is a problem, and the others are still read. A comment, a script, or any other element whose content is text (`<plaintext>` included) that is never closed is a problem. So is input that ends inside a tag. Nothing after an unclosed comment is read.
- A call is recognized by its method name and the number of its arguments, whatever the receiver is called: `app.createQuery(…)`, `a?.createQuery(…)`, `a['createQuery'](…)`. A call with the wrong number of arguments for the SDK's signature isn't the SDK's, and is skipped. A bare `createQuery(…)` isn't recognized, which the authoring rules cover.

| Method | Arguments returned |
|---|---|
| `createQuery(name, { dataset, aql })` | `dataset`, `aql` |
| `createFilter(name, { field, dataset? })` | `field`, and `dataset` when given |
| `mapControl(from, to, { field })` | `field` |
| `createDateDrill`, `mapCrossFilter` | None. Listed so a check can count them, and so a later version can add arguments without a new method. |

- `name` is the first argument when it is a string literal.
- A `span` covers the literal's contents, without its quotes or backticks.
- `value` is the spanned source text. Under the authoring rules it is also the literal's value, except that JS reads a CRLF in a template literal as LF. Keeping the source text keeps `aql.references`' offsets valid inside it.
- An argument the table names that is not a literal is a problem with its line, never silently skipped. That covers a variable, a call, a template literal with `${}`, and a literal containing any backslash, a line continuation included.
- A declaration that isn't an object literal is a problem. So is a spread, in the call's arguments or in the declaration; in the declaration, its explicit literal properties are still returned. A missing required key (`dataset` or `aql` in `createQuery`, `field` in `mapControl`) is a problem.
- A computed key (`{ ['field']: … }`) is a problem. So is a repeated key, and the last one is returned, since that is the one JS uses.
- More arguments than the method takes is a problem. So is fewer, when one of them is an object literal. Otherwise a call with too few arguments isn't the SDK's, and is skipped.
- A `createFilter` without `field` is a manual filter. It is listed with no arguments and no problem.
- Filter `default` and `options` values are not returned. `check` refuses them on a field that has mapped literals.

| Code | Problem |
|---|---|
| `dynamic_argument` | A recognized call's arguments are built at runtime: an argument the table names is a variable, a call or a template literal with `${}`; the declaration isn't an object literal, or has a spread or a computed key; or a required key is missing. |
| `escaped_literal` | A literal argument contains a backslash, a line continuation included. |
| `call_shape` | A recognized call has more arguments than the method takes, or fewer when one is an object literal, or repeats a key. |
| `unreadable_script` | A script the browser would run can't be read: it doesn't parse, its type isn't JS, it is an SVG script holding markup, character references or CDATA, or it sits inside a `<template>`. An unclosed comment or text element, or input that ends inside a tag, too. |

`dynamic_argument` is the one problem a dynamic app is expected to have ([apps that need no mapping](#apps-that-need-no-mapping)). Every other code fails `check` in any template, since what can't be read could hide a literal.

#### `aql.references`

```json
// params (options may be left out; a non-object options, or a non-boolean useV2Compiler, is an invalid_input error)
{ "options": { "useV2Compiler": true }, "aql": "explore {\n  dimensions { m: ecommerce_orders.created_at | month() }\n  measures { revenue }\n  filters { ecommerce_orders.status == 'completed' }\n}" }

// result
{
  "references": [
    { "kind": "field", "model": "ecommerce_orders", "name": "created_at", "span": { "start": 28, "end": 55 } },
    { "kind": "field", "name": "revenue", "span": { "start": 81, "end": 88 } },
    { "kind": "field", "model": "ecommerce_orders", "name": "status", "span": { "start": 103, "end": 126 } },
    { "kind": "literal", "value": "completed", "field": "ecommerce_orders.status", "span": { "start": 130, "end": 141 } }
  ],
  "problems": []
}
```

- A `field` reference is any name the query reads from its dataset: `model.field` (with `model` set), or a bare name, such as a dataset metric. Its span covers the whole reference, `ecommerce_orders.created_at`, so Go replaces it in one piece.
- A name the query itself defines, where the compiler can see it, is not a reference. That covers an alias, a `select` column, and a declaration (`metric`, `dimension`, `const`, `function`). When such a name is also a dataset field's, the compilers disagree on which one a later read means, so the authoring rules forbid it. An unaliased dimension binds no name: after `dimensions { orders.status }`, a bare `status` is read from the dataset, so it is a field. Names in `sorts` and query options are never references, since they name output columns and options.
- Function names, grains (`month()`, `interval(1 month)`, `'week'`) and keywords (`true`, `null`) are never references.
- A name read from the global module (`::revenue`, `::orders.status`) is a problem, and is never listed, nor is a literal compared with it. A template mapping can't rewrite it.
- A bare model name looks like a bare field. When the same name also qualifies a field in the query (`orders.status`), it is a problem rather than a reference. Anywhere else it is listed as a field, and `check` and `index` refuse it against the template's dataset. The call doesn't guess which function arguments are models: guessing wrong drops a real reference, as in `exclude(revenue, orders.status)`, where the first argument is a measure.
- A `literal` is a string literal compared with a field reference by `==`, `!=`, `is`, `is not`, `in` or `not in`, with either side first, in an expression or a filter's params. `is null` and `is true` compare no string. Its `field` is that reference's full name, followed through an alias of a plain field (`s == 'a'` where `s: orders.status` gives `orders.status`). Its span includes the quotes, since Go writes a whole new literal.
- The call is syntactic. It does not resolve names against a dataset, because when apps are installed alone the template's dataset is not in the user's repo, and a platform reads repos by revision. Whether a bare name is a metric or a dimension, and its type, comes from the index, which is built where the template's dataset exists.
- AQL that doesn't parse returns no references and one problem. The parser has no error recovery.

| Code | Problem |
|---|---|
| `global_module` | A name read from the global module. |
| `ambiguous_model` | A bare model name where the same name also qualifies a field. |
| `parse_error` | The AQL doesn't parse. |

A metric reference is told from a dimension by the index, not by this call. The difference matters only to the mapper's hard filter, which reads the index.

#### v1 and v2

A repo picks its AQL compiler in `.anfra/config.yml` (`aql.compiler.version`). Both compilers use the same parser, but their scopes differ:

- **v1 only:** an alias can be read by a later sibling in the same block, in `dimensions` (and from pivot `rows` into `columns`) and in `measures`. `measures { n: count(orders.id), m: n * 2 }` is valid in v1, and v2 reports that `n` is not defined.
- **Name clashes:** when an alias has the same name as a dataset metric, v2's `having` reads the metric and v1's reads the alias.
- **Constants:** a `const` body sees later metrics in v1, and only earlier declarations in v2.
- **Result filters:** a measure alias is visible only in a filter on the result, one that compares the bare alias. v2 looks for it through `and`, `or` and `not(…)`. v1 looks only at the filter's top.
- **Both:** a dimension alias is visible in measures, every filter and having, and a measure alias in having. An alias is never visible in its own definition, so in `revenue: revenue * 2` the inner `revenue` is the metric. A metric, dimension or function body sees every declaration in its program, consts included, and the query itself sees only those above it. A `select` column is visible to later pipe stages only. Params see no aliases.
- **Sort keys:** v1 resolves a `sorts` key that isn't an output column against the dataset, and v2 refuses it. The call never lists sort keys, which is safe because every template query must validate under v2.

So `aql.references` takes `options.useV2Compiler` (default `true`), as `aql.validate` does, and scopes as that compiler does. The installer passes the user's repo's setting. `check` runs every query under both and fails where the references differ, which with the alias rule keeps a template installable into a repo on either compiler.

### The rewrite

| Reference | Replaced with |
|---|---|
| A `dataset` argument | The mapped dataset's name. |
| A field reference, in AQL or a `field` argument | The target, as AQL text. A bare field name is written as it is. Anything else is wrapped in parentheses, `(net_revenue / orders_count)`. A `field` argument only takes a field name, so an expression target there is refused at `Apply`. |
| A literal | The mapped value, as an AQL string literal in the template's quote style. An unmapped literal is left as it is. |

The rewrite runs in two passes. First Go rewrites each AQL value from its own references. Then it splices the rewritten values and the other arguments into the HTML. Both passes splice from the last span to the first.

## Plan

`Plan(template, parts, catalog)` recommends a mapping for the layer above the cut. In phase 1 that is apps installed alone: their fields onto the user's datasets. With modeling and data selected, there is nothing to map. It is deterministic and uses no LLM.

1. **Datasets first.** Each user dataset is ranked by how many of the chosen apps' fields it can cover, for example "`sales`: 9 of 11 fields".
2. **Hard filter.** Kind and type must agree: a metric maps to a metric, a date dimension to a date or datetime dimension, text to text, number to number.
3. **Score each candidate** on its name and label tokens against the field's name and `synonyms`, on a metric's aggregation and column type, on description and `ai_context` overlap, and, for a field with mapped literals, on how many of the user's top distinct values match.
4. **Compose derived metrics.** A template metric defined in the template's dataset as `revenue / total_orders` is recommended as `(net_revenue) / (orders_count)` once both are mapped. The user's own field wins if it scores well.
5. **Match values** by string similarity and the authored meaning. An unmatched literal is flagged, never guessed.

The result lists, per field, the top three candidates with their scores and the reason for each ("synonym match: net sales"), and the fields left unmatched. It also lists, for the selected modeling and data, the files the repo already has (reused) and the names that clash. It serializes as the `--plan --json` output, with the parts and their sizes. The weights are tuned on a set of realistic user datasets kept with the tests.

## Apply

`Apply(template, parts, mapping)` returns a changeset: the selected parts' files, the apps rewritten when they are installed alone, the data source to add when data is selected, and the record entry. It writes nothing.

- Every typed artifact has a handler that extracts its references and rewrites them. Phase 1 ships the app handler. Phase 2 adds AML, with an `aml.references` call.
- The interface is the references the selected parts make that no selected part satisfies. Apps installed with the template's modeling have none.
- Every field in the interface needs a target. A missing one fails `Apply` and names the field.
- A clash fails `Apply`, naming each one. A reused file is not rewritten.
- The apps of a template without modeling are copied as they are, whatever the mapping.
- A rewritten query that fails `aql.validate` fails `Apply`, naming the app, the query and the mapped fields it uses.
- Same template, commit, parts and mapping give the same bytes. The record's file hashes depend on it, and so does re-mapping.

## Install record

`.anfra/templates.yml`, written by the installer:

```yaml
installs:
  apps/<owner>/anfra-templates/ecommerce-overview:
    template: <owner>/anfra-templates/ecommerce-overview
    version: 1.2.0
    commit: 3f2a9c1
    parts:
      apps: [overview.html, retention.html]
      modeling: false
      data: false
    mapping:
      ecommerce:
        dataset: sales
        fields:
          ecommerce_orders.created_at: orders.placed_at
          revenue: net_revenue
          aov: net_revenue / orders_count
        values:
          ecommerce_orders.status:
            completed: delivered
    files:
      apps/<owner>/anfra-templates/ecommerce-overview/overview.html: sha256:9c41e0b7…
      apps/<owner>/anfra-templates/ecommerce-overview/retention.html: sha256:51d2a8f0…
  apps/<owner>/cohort-retention:
    template: <owner>/cohort-retention
    version: 1.0.0
    commit: 8be02d4
    parts:
      apps: [cohorts.html]
      modeling: true
      data: true
    mapping: {}
    files:
      apps/<owner>/cohort-retention/cohorts.html: sha256:0a7f3c21…
      models/ecommerce/orders.model.aml: sha256:e4b19d06…
      datasets/ecommerce/ecommerce.dataset.aml: sha256:77c2f5a9…
      example-data/ecommerce.duckdb: sha256:d18e6b40…
```

- Entries are keyed by install folder, so one template can be installed twice. The writer keeps entries and keys in a stable order, so `anfra pull` merges two members' installs as text.
- A field target is AQL text. A bare field name is AQL too; the rewrite puts anything else in parentheses.
- An install with modeling and data has an empty `mapping`.
- A file several installs reused is listed under each. `remove` deletes it only once no install lists it.
- `repoformat.Publishable` accepts the file, like `.anfra/config.yml`, so it publishes with the repo. Unlike `config.yml`, changing it needs no Admin-only permission.
- `anfra validate` warns, without failing, on an entry whose files are missing or moved.

## Commands

| Command | Does |
|---|---|
| `anfra template add <ref> [--apps all\|none\|FILE,…] [--modeling] [--data] [--into DIR] [--plan --json] [--dataset …] [--field …] [--value …] [--mapping FILE] [--yes]` | Fetch, pick parts, plan, confirm, apply and write. |
| `anfra template map <install> [part and mapping flags]` | Re-plan from the recorded parts and mapping, and re-apply. |
| `anfra template remove <install>` | Delete unedited files no other install lists, and the entry. |
| `anfra template check <dir>` | Check a template before it is published. |
| `anfra template index <repo>` | Build `index.json` for a templates repo. |

**add.** In a terminal, it first shows the parts as a checklist. All apps start ticked. Modeling and data start ticked when the repo has no datasets, since there's nothing to map onto, and data stays greyed until modeling is ticked. Then, for apps alone, it asks for the dataset (ranked by coverage), then each field (top three, the best preselected, unmatched fields first, or an AQL expression typed in), then each value.

| Part flag | Default | Notes |
|---|---|---|
| `--apps all\|none\|overview.html,retention.html` | `all` | `none` needs `--modeling` |
| `--modeling` | Off | Copies the template's models and datasets |
| `--data` | Off | Copies its data and adds its data source. Refused without `--modeling` |

`--plan --json` prints the plan and writes nothing. That is the agent's way in: the `anfra-add-template` skill reads the plan, asks whether to try the template on its own data or map it to the user's, settles weak matches with the user, and calls `add` again with flags. `--dataset`, `--field`, `--value` and `--mapping` supply a mapping for apps installed alone. `--yes` accepts every match above a confidence threshold, and fails listing the fields below it.

```sh
anfra template add <owner>/anfra-templates/ecommerce-overview \
  --dataset ecommerce=sales \
  --field revenue=net_revenue \
  --field ecommerce_orders.created_at=orders.placed_at \
  --field 'aov=net_revenue / orders_count' \
  --value ecommerce_orders.status:completed=delivered
```

Trying a template on its own data is `anfra template add <owner>/anfra-templates/ecommerce-overview --modeling --data`. The data is a DuckDB file; `anfra publish` copies it to MotherDuck like any other.

Parts go where [parts](#parts) says, and the rules there hold: nothing overwritten or renamed, identical files reused, clashes refused.

**map** replays the rewrite. The record keeps the confirmed parts and mapping, so the base can be recomputed instead of stored:

| Side | Files |
|---|---|
| base | `Apply(recorded commit, recorded parts, recorded mapping)` |
| ours | The files in the repo |
| theirs | `Apply(recorded commit, new parts, new mapping)` |

[treemerge](treemerge.md) merges the three, as `anfra pull` does. An unedited file (its hash matches the record) is replaced. An edited one is merged, with conflict markers where the edits overlap. Mapped fields never show as user edits, because the base carries the old rewrite too. Updating to a new version, in a later phase, is the same merge with the new commit as theirs.

**remove** deletes each file whose hash still matches the record and that no other install lists, and the entry. An edited file is kept, with a warning naming it.

**check** fails, naming the file and line or the field, when:

- `manifest.json` is invalid or lists missing files, or `preview.png` is missing;
- the template ships modeling without data, or data without modeling;
- a data source isn't DuckDB, its file isn't under `example-data/`, or it isn't opened read-only;
- a model, dataset or data source has the same name as one in another template of the repo, but different content;
- `network` isn't empty;
- in a template with modeling, `app.extract` returns a problem; in one without, it returns any literal `dataset`, `field` or `aql` argument, or a problem other than `dynamic_argument`;
- `aql.references` gives different references under v1 and v2, a name the query defines reuses the name of a field of the template's dataset, or a bare name it lists is a model of that dataset;
- a query has an output column without an alias, or doesn't validate against the template's own modeling and data under both v1 and v2;
- a metric the apps use has no `description`, or `fields` describes a field no query uses;
- in a pull request, the template's files changed but `version` didn't, or `version` isn't greater than its latest tag.

**index** writes `index.json`: each template's manifest keys, its `featured` rank, latest tag, `updated_at`, and a tarball URL and checksum per release. Per template it lists the parts it ships, their files and sizes, and whether its models are portable (no raw SQL), for phase 2. Per field it derives the name, kind, type, a metric's definition in the template's dataset, the time grains used, the literals filtered on, the queries and apps that use it, and sample values from the template's data, then merges in the authored meaning. A JSON schema for it is committed with its tests.

## Build and release order

The parser calls ship in an anfra-node release before core can use them. A sidecar's wire contract is versioned with anfra ([sidecars](sidecars.md#where-the-binaries-come-from)), so:

1. anfra-node adds `app.extract` and `aql.references` (in review), and cuts a release.
2. Core bumps `manifest.yml`'s anfra-node pin, and adds `AppExtract` and `AQLReferences` to its client, with tests against the real binary. Until the release, those tests run against a local build through `ANFRA_NODE_BIN`.
3. In parallel, nothing needing the parser: the install record and its `Publishable` change.
4. `shared/templates`: Fetch and Apply with the app handler, then Plan.
5. The commands, then installing the modeling and data parts, then the skill and the user docs.

## Open questions

1. **Apps that mix literal and runtime-built queries.** A marker for AQL fragments (``Anfra.aql`revenue` ``) would let an app compose queries in JS while still telling the installer which strings are AQL. `app.extract` would return each marked fragment, and `aql.references` would parse it as an expression. Wait for a template that needs it.
2. **Mapper weights and the `--yes` threshold.** These need a set of realistic user datasets to tune on.
3. **Template data in cloud.** Whether cloud hosts template data itself, or only receives it through `anfra publish`'s MotherDuck copy, is decided with the demo gallery. Until then, cloud's install doesn't offer data.
