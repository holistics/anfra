---
name: anfra-author-template
description: Write, convert, check or release an app template with the user. Set up a templates repo with `anfra template init`, add a template with `anfra template new`, write its Data Apps so `anfra template add` can map them, fix what `anfra template check` reports, try the install from disk, and publish it with `anfra template release`. Use when the user wants to make a template, turn one of their Data Apps into a template, or check or release one. Not for installing a template into a data repo, which is anfra-add-template.
---

# Authoring a template

A template is a folder in a templates repo: Data Apps, the modeling and DuckDB data they run on,
and a `anfra-template.json`. People install it with `anfra template add`, which rewrites the datasets,
models, fields and values the apps name to their own. `add` reads those names from the app's text,
never from its code, so a template's apps are written so they can be read: declarative by default.
`anfra template check` checks a template the way `add` will read it, naming the file and line of
each problem.

## Rules

1. **`check` is the authority.** Run `anfra template check <folder>` after each change, and fix
   each problem at the line it names, as its message says. An error fails the check, and a
   warning doesn't. The rules below explain the messages. When they disagree with `check`,
   `check` is right.
2. **Never change `version` in `anfra-template.json`.** `anfra template release` sets it.
3. **Never put credentials in `.anfra/data_sources.yml`.** A template commits it, and `check`
   accepts only a DuckDB file under `example-data/`.
4. **The template is public.** Put no data in `example-data/` that the user wouldn't publish.
5. **Release only when the user asks.** `release` pushes to GitHub and publishes a release that
   anyone can install.

## 1. Set up the repo, once

```sh
anfra template init my-templates
```

It writes `featured.json`, a `README.md` for authors and a GitHub workflow, and runs `git init` if
the folder isn't in a git repo. Then ask the user to create a public GitHub repo for it and add it
as the `origin` remote, since `new` names templates after it. In a repo that has `featured.json`,
skip this step.

## 2. Add a template

```sh
anfra template new ecommerce-overview --example
```

Run it in the templates repo. `--example` fills the template with the e-commerce sample's
modeling, data and a declarative dashboard that passes `check`: a reference to start from or read.
Without it, `new` writes an empty template.

## 3. Write the apps

Write each app in the template's `apps/` as [](../anfra-build-data-app/) describes, following the
[template rules](#template-rules), and list it in the manifest's `apps`. In `anfra-template.json`, also
fill in `title`, `description` and `category`, and under `fields` a `description` of each metric
the apps use, with `synonyms` for other names a user's data may give it. `add` recommends a user's
field by its name, label or a synonym. Replace `preview.png` with a 2:1 screenshot of the main app.

To see the apps, run `anfra serve` in the template's folder, which works as in any anfra repo.

## 4. Check it

```sh
anfra template check ecommerce-overview
```

Run it from the templates repo, and repeat until it reports no error.

## 5. Try the install

From a data repo, add the template from its folder on disk, so the user sees their latest edits
without releasing anything:

```sh
anfra template add ../my-templates/ecommerce-overview --untrusted --plan --json
```

Try it both ways, with `--modeling --data` on its own data, and with the apps alone mapped onto
the repo's datasets, as [](../anfra-add-template/) describes. A field `add` doesn't recommend a
match for needs a clearer `description` or more `synonyms` in the manifest.

## 6. Release it

Once the user asks, commit the template, push it to the default branch, and run:

```sh
anfra template release ecommerce-overview --bump minor
```

`release` checks the template, sets its version, tags it, uploads it to a GitHub Release and
updates `index.json`. Without a terminal it needs `--yes`, once the user has confirmed. If it
refuses, or stops partway, its message says what to do. Show it to the user and finish as it
says.

## Template rules

These are `check`'s rules for a template with modeling, each with an app that breaks it and the
fix. Write queries in AQL v2, which `check` reads them with. A user's repo may compile with v1, so
the rules keep a query reading the same under both.

**An app declaration, not code.** Write the queries and controls in a
`<script type="application/anfra-app">`, and load it with `Anfra.loadApp()`. `check` warns about
an app with neither an app declaration nor a template params block, which `add` can't map.

```html
<!-- before -->
<script>
  const app = Anfra.createApp();
  app.createQuery('kpis', { dataset: 'ecommerce', aql: 'explore { measures { revenue: revenue } }' });
</script>
<!-- after -->
<script type="application/anfra-app">
{ "queries": { "kpis": { "dataset": "ecommerce", "aql": `explore { measures { revenue: revenue } }` } } }
</script>
<script>const app = Anfra.loadApp();</script>
```

**AQL between backticks.** In quotes, `add` can't line its rewrites up with the file.

```json
"aql": "explore { measures { revenue: revenue } }"
"aql": `explore { measures { revenue: revenue } }`
```

**An alias for every column.**

```aql
explore { dimensions { products.category } measures { revenue: revenue } }
explore { dimensions { category: products.category } measures { revenue: revenue } }
```

**No name the query defines that is a field's of its dataset**, unless it's a column that is that
field. This covers a column, a const, a metric, a dimension, a function and its parameters.
`add` renames the field, and a compiler can read one in place of the other. Rename the column, and
the row key the app's code reads with it.

```aql
explore { measures { revenue: net_revenue } }
explore { measures { net: net_revenue } }
```

**`anfra-datasets` lists exactly the datasets the app names.**

```html
<meta name="anfra-datasets" content="ecommerce sessions">
<meta name="anfra-datasets" content="ecommerce">
```

**No model named like a dataset-level metric or dimension.** A bare name in AQL can't tell one
from the other. Rename the metric in the dataset.

```aml
metric orders { label: 'Orders' type: 'number' definition: @aql count(orders.id) ;; }
metric order_count { label: 'Orders' type: 'number' definition: @aql count(orders.id) ;; }
```

**No template block.** An app installed by `add` has a `<script type="application/anfra-template">`
holding its install's mapping. Delete it before you make that app part of a template.

**A template params block for an app whose code builds its queries.** Keep it imperative, such as a
builder whose reader picks what it shows, and list its names above the script, in a
`<script type="application/anfra-template-params">`. Read them with `Anfra.templateParams()`. `add`
rewrites the block's strings, and the keys stay yours. `check` warns about a `model.field` or
`dataset: '…'` in the code, which `add` doesn't rewrite. It can't see a bare name, such as
`revenue`, so take each one from the block too.

```html
<!-- before -->
<script>
  const app = Anfra.createApp();
  app.createQuery('top', { dataset: 'ecommerce', aql: `explore { dimensions { status: orders.status } measures { n: order_count } }` });
</script>
<!-- after -->
<script type="application/anfra-template-params">
{ "datasets": { "shop": "ecommerce" }, "fields": { "status": "orders.status", "orders": "order_count" } }
</script>
<script>
  const { datasets: D, fields: F } = Anfra.templateParams();
  const app = Anfra.createApp();
  app.createQuery('top', { dataset: D.shop, aql: `explore { dimensions { status: ${F.status} } measures { n: ${F.orders} } }` });
</script>
```

**A description of each metric the apps use**, in the manifest's `fields`. `check` warns about one
without, since the user can't tell what to map it onto.

```json
"fields": { "revenue": { "description": "Gross revenue: quantity × price over order items", "synonyms": ["sales"] } }
```

A template without modeling holds apps that use whatever datasets the user gives them, such as a
metric explorer. Its apps have no app declaration or template params block, and `anfra-datasets` is
`content=""`.

## Converting an app from a data repo

1. Add a template with `anfra template new <folder>`.
2. Copy the app into its `apps/`, and the models and datasets its queries use into its `models/`
   and `datasets/`.
3. Give it data. If the repo's data source is DuckDB, copy its file into `example-data/`.
   Otherwise, export a small sample of the tables the models read into a DuckDB file under
   `example-data/`, keeping the schema and table names the models use.
4. Write `.anfra/data_sources.yml` with one DuckDB data source for that file, named as the models'
   `data_source_name`:

   ```yaml
   data_sources:
     ecommerce_duckdb:
       type: duckdb
       connection:
         path: example-data/ecommerce.duckdb?access_mode=read_only&enable_external_access=false
   ```

5. Move the app's queries into an app declaration, or its names into a template params block, as the
   [template rules](#template-rules) show, and fill in the manifest.
6. Run `check`, and fix each problem at its line. Then continue from
   [step 5](#5-try-the-install).

## Related skills
* [](../anfra-build-data-app/): write an app, declarative or imperative.
* [](../anfra-add-template/): install a template, and try its mapping.
* [](../anfra-aml/): change the template's modeling.
* `anfra template init --help`, `new --help`, `check --help` and `release --help`: every flag.
