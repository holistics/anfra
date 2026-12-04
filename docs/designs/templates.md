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
| Interface | The references the installed parts make that no installed part satisfies. For apps installed alone, that is the datasets their handles name and the fields their AQL fragments use. It is computed from the code, never declared. |
| Mapping | A target for each reference in the interface: a dataset for each template dataset, an AQL expression for each field, and a value for each mapped literal. |
| Mapper | The deterministic code that recommends a mapping (`Plan`) and rewrites a template with one (`Apply`). |
| Install record | `.anfra/templates.yml` in the user's repo: one entry per install, with its source, version, commit, parts, mapping and file hashes. |
| Index | `index.json`, built by `anfra template index`. Every client reads it to find templates, their releases and the fields they need. |

## Where it lives

```txt
shared/templates/       Fetch, Plan, Apply, the record, the app handler. No I/O of its own.
cmd/anfra/template*.go  anfra template add | map | remove | check | index
internal/sidecar/anfranode/  AppExtract, AQLReferences and AQLFragmentReferences, the Go side of the parser calls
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

// Parser is the parser process: extraction, references and validation. Its result types are
// the ones of the Go client below, which a package outside internal/ can't import,
// so the CLI's wrapper converts them.
type Parser interface {
	AppExtract(ctx context.Context, html string) (Extraction, error)
	AQLReferences(ctx context.Context, aql string, v2 bool) (References, error)
	AQLFragmentReferences(ctx context.Context, aql string, holes []Span, v2 bool) (References, error)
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

Apps are normal apps: consts, helpers, field tables, runtime values, several datasets. What the mapper must rewrite sits in two places only, a tagged AQL literal and a dataset handle, so extraction needs no data-flow analysis. The SDK's strict mode enforces that when the app runs. `anfra template check` enforces the rest, each rule with its line.

A template with modeling is strict:

- The app calls `Anfra.createApp({ strict: true })`, with `strict: true` a literal.
- AQL is written in `Anfra.aql` tagged literals, each a fragment. A hole takes another fragment, spliced as AQL, or a JS value that the SDK writes as a quoted AQL literal (`aql.date`, `aql.datetime` and `aql.dateRange` for dates). `aql.join(list, sep)` combines fragments.
- A dataset is a handle, `Anfra.dataset('ecommerce')`, with a literal name.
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
- **A template without modeling** has no fields to reference, so its apps are dynamic. Strict mode is not required, and fragments and `aql.raw` are allowed for structure. `check` fails instead if extraction finds a literal `dataset`, `aql` or `field` argument, an `Anfra.dataset` with a literal name, or a tagged fragment that references a field, since that would be a field nothing satisfies. `add` copies the apps byte for byte, with no Plan, and records them with an empty mapping, so `remove` and updates treat them like any other install.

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

1. `app.extract` lists, in an app's inline scripts, every `Anfra.aql` tagged literal (its chunks and holes), every `Anfra.dataset('<literal>')`, every `aql.raw`, whether `createApp` is strict, and each recognized SDK call's literal arguments, all with their spans.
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
  "calls": [
    { "method": "createDateDrill", "name": "grain", "line": 40, "args": [] },
    { "method": "mapControl", "line": 60,
      "args": [{ "arg": "field", "value": "ecommerce_orders.status", "span": { "start": 2101, "end": 2124 } }] }
  ],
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
    { "code": "dynamic_argument", "message": "createQuery 'top': aql is not a literal", "line": 51, "column": 9 }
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

**`calls`.** Each recognized SDK call is found by its method name and the number of its arguments, whatever the receiver is called: `app.createQuery(…)`, `a?.createQuery(…)`, `a['createQuery'](…)`. A call with the wrong number of arguments for the SDK's signature isn't the SDK's, and is skipped. A bare `createQuery(…)` isn't recognized. The literal arguments serve the apps-only check ([apps that need no mapping](#apps-that-need-no-mapping)): a strict app passes handles and fragments, which are not literals, and has no use for them.

| Method | Arguments returned |
|---|---|
| `createQuery(name, { dataset, aql })` | `dataset`, `aql` |
| `createFilter(name, { field, dataset? })` | `field`, and `dataset` when given |
| `mapControl(from, to, { field })` | `field` |
| `createDateDrill(name, declaration?)`, `mapCrossFilter(from, to)` | None. Listed so a check can count them, and so a later version can add arguments without a new method. |

- `name` is the first argument when it is a string literal. It is absent otherwise, which an empty literal is not.
- A `span` covers the literal's contents, without its quotes or backticks. `value` is that source text.
- An argument the table names that is not a literal is a problem with its line, never silently skipped: a variable, a call, a handle, a fragment, a template literal with `${}`. A literal containing any backslash, a line continuation included, is another problem.
- A declaration that isn't an object literal is a problem. So is a spread, in the call's arguments or in the declaration; in the declaration, its explicit literal properties are still returned. A missing required key (`dataset` or `aql` in `createQuery`, `field` in `mapControl`) is a problem. A computed key (`{ ['field']: … }`) is a problem. So is a repeated key, and the last one is returned, since that is the one JS uses.
- More arguments than the method takes is a problem. So is fewer, when one of them is an object literal. Otherwise a call with too few arguments isn't the SDK's, and is skipped.
- A `createFilter` without `field` is a manual filter. It is listed with no arguments and no problem. Filter `default` and `options` values are not returned.

| Code | Problem |
|---|---|
| `dynamic_argument` | A recognized call's arguments are built at runtime: an argument the table names is a variable, a call, a handle, a fragment or a template literal with `${}`; the declaration isn't an object literal, or has a spread or a computed key; or a required key is missing. |
| `dynamic_dataset` | An `Anfra.dataset` name that isn't a literal, so the dataset isn't listed. |
| `escaped_literal` | A literal argument, dataset name or tagged literal contains a backslash, a line continuation included. |
| `call_shape` | A recognized call has more arguments than the method takes, or fewer when one is an object literal, or repeats a key. |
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
	Calls     []ExtractedCall
	Fragments []ExtractedFragment
	Datasets  []ExtractedDataset
	Raws      []ExtractedRaw
	Strict    bool
	Problems  []Problem[AppExtractProblemCode]
}

type ExtractedCall struct {
	Method SDKMethod
	Name   *string // nil when the first argument is not a string literal; "" is a literal
	Line   int
	Args   []ExtractedArg // Arg is ArgDataset, ArgAQL or ArgField; Value; Span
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

The problem codes are typed constants: `ProblemDynamicArgument`, `ProblemDynamicDataset`, `ProblemEscapedLiteral`, `ProblemCallShape`, `ProblemUnreadableScript` and `ProblemAliasedSDKName` for `app.extract`; `ProblemGlobalModule`, `ProblemAmbiguousModel`, `ProblemParseError`, `ProblemUnparsableFragment`, `ProblemMisplacedHole` and `ProblemHoleInName` for `aql.references`.

**Composing the calls.** For each fragment `f` of `html`, as the mapper does:

1. The fragment's text is `f.Span.Of(html)`: the HTML's bytes at the fragment's span.
2. Its holes are `f.HoleSpans()`: each hole's span moved by `-f.Span.Start`, so they are relative to that text.
3. `AQLFragmentReferences` answers spans relative to the text. Move each by `+f.Span.Start` to have its place in the HTML.
4. Splice from the last span to the first. A fragment's references never overlap its holes, and a nested fragment is a hole of the outer one, so no two spans overlap.

The tests hold this: against a real anfra-node, splicing every span (dataset names, field references, literals, and the fragment's own) with its own text gives the HTML back byte for byte, on an app with non-ASCII text before every span, and a rewrite that renames every dataset and model leaves none of the template's names.

### What `check` does with the codes

`dynamic_argument` is the one problem a template is expected to have. In a strict app every `createQuery` and `createFilter` is built from a handle or a fragment, so each reports it. Everything else fails `check` in a template with modeling, because what can't be read could hide a name the mapper must rewrite. In a template without modeling a name nothing satisfies is the failure, so the codes that only say what the app builds at runtime are expected there too.

| Result | With modeling | Without modeling |
|---|---|---|
| `dynamic_argument` | Ignored. The declaration reader validates each startup query. | Ignored. |
| `dynamic_dataset` | Fails: a handle whose name is not a literal can't be mapped. | Ignored: a runtime handle is what an explorer builds. |
| `escaped_literal`, `call_shape`, `unreadable_script`, `aliased_sdk_name` | Fails. | Fails: the unread part could hold a field. |
| `strict` is false | Fails. | Not required. |
| A `raws` entry | Fails. | Allowed. |
| A hole of kind `string_literal` or `const_string` | Fails: write the value in the AQL text, so it can be mapped. | Allowed. |
| `unparsable_fragment`, `misplaced_hole`, `hole_in_name` | Fails. | Fails: an unread fragment could hold a field. |
| `global_module`, `ambiguous_model` | Fails. | Fails. |
| A field reference or literal in a fragment | Mapped. | Fails: a field nothing satisfies. |
| A literal `dataset`, `aql` or `field` argument in `calls` | Fails: strict mode refuses it, so it is never mapped. | Fails: a field nothing satisfies. |
| An `Anfra.dataset('<literal>')` in `datasets` | Mapped, to the user's dataset. | Fails: a dataset nothing satisfies. |

`check` also runs each fragment's references under v1 and v2 ([v1 and v2](#v1-and-v2)), and the rules in [what authors may write](#what-authors-may-write).

### Accepted gaps

Extraction follows the SDK's own names and does no data-flow analysis. It reports what it can see and not follow. These are not followed, by design, and not reported: they are not honest mistakes, templates are written in-house until the community phase (4), and strict mode at runtime is the backstop for what a running app builds:

- `eval`, `new Function`, and any code built from strings.
- A computed name, `window['Anf' + 'ra']`.
- An aliased global object, `const w = window; w.aql`.
- ES module imports.
- A sloppy function's `this`, read as the global object.

Two gaps are known and open, decided in `template check` (#74): `<script src>` and inline event handler attributes are skipped without a problem, so a fragment built there is invisible. `check` is to refuse a local `src` script, and a handler attribute that touches `Anfra`. And `const H = window.Anfra` reports `aliased_sdk_name`, which `check` treats as failing in any template until it decides whether an apps-only template may alias the global.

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
- A field target that doesn't validate in a user dataset it must work in, or a rewritten fragment that no longer reads, fails `Apply`, naming the app, the fragment and the mapped fields it uses. `Apply` runs no whole query.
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
- the parser calls' results break the rules in [what `check` does with the codes](#what-check-does-with-the-codes): in a template with modeling, a problem other than `dynamic_argument`, no literal `strict: true`, an `aql.raw`, a hole that is a string literal or a const bound to one, or a fragment that reads in no form; in one without, a field reference, a literal `dataset`, `field` or `aql` argument or an `Anfra.dataset` literal, or a problem other than `dynamic_argument` and `dynamic_dataset`;
- `aql.references` gives different references under v1 and v2, a name the query defines reuses the name of a field of the template's dataset, a bare name it lists is a model of that dataset, or two of the template's datasets define the same bare dataset-level field name;
- a startup query has an output column without an alias, or doesn't validate against the template's own modeling and data under both v1 and v2, as the app declaration reader collects them;
- a metric the apps use has no `description`, or `fields` describes a field no query uses;
- in a pull request, the template's files changed but `version` didn't, or `version` isn't greater than its latest tag.

**index** writes `index.json`: each template's manifest keys, its `featured` rank, latest tag, `updated_at`, and a tarball URL and checksum per release. Per template it lists the parts it ships, their files and sizes, and whether its models are portable (no raw SQL), for phase 2. Per field it derives the name, kind, type, a metric's definition in the template's dataset, the time grains used, the literals filtered on, the queries and apps that use it, and sample values from the template's data, then merges in the authored meaning. A JSON schema for it is committed with its tests.

## Build and release order

The parser calls ship in an anfra-node release before core can use them. A sidecar's wire contract is versioned with anfra ([sidecars](sidecars.md#where-the-binaries-come-from)), so:

1. anfra-node adds `app.extract` and `aql.references` with tagged fragments, dataset handles and fragment mode (in review), and cuts a release.
2. Core adds `AppExtract`, `AQLReferences` and `AQLFragmentReferences` to its client, with tests against the real binary, and bumps `manifest.yml`'s anfra-node pin once the release has them. Until the release, the tests run against a local build through `ANFRA_NODE_BIN` and skip without it. The SDK drift test, which holds the calls `app.extract` recognizes to `web/sdk`, is in `internal/appdeclaration`: it checks the calls the SDK has today, and the strict-mode fixture waits for the SDK to gain `Anfra.aql`, `aql.join`, `aql.raw`, `Anfra.dataset` and `strict` (its test fails when it does, until its switch is set).
3. In parallel, nothing needing the parser: the install record and its `Publishable` change.
4. `shared/templates`: Fetch and Apply with the app handler, then Plan.
5. The commands, then installing the modeling and data parts, then the skill and the user docs.

## Open questions

1. **Apps-only templates and `aliased_sdk_name`.** `check` fails on it in any template today. Whether an apps-only template may alias the global (`const H = window.Anfra`), and whether `check` refuses `<script src>` and handler attributes that touch `Anfra`, is decided with `check`.
2. **Mapper weights and the `--yes` threshold.** These need a set of realistic user datasets to tune on.
3. **Template data in cloud.** Whether cloud hosts template data itself, or only receives it through `anfra publish`'s MotherDuck copy, is decided with the demo gallery. Until then, cloud's install doesn't offer data.
