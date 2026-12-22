---
name: anfra-author-template
description: Write, convert, check or release an app template with the user — set up a templates repo with `anfra template init`, add a template with `anfra template new`, write its Data Apps to the template rules, fix what `anfra template check` reports, try the install from disk, and publish it with `anfra template release`. Use when the user wants to make a template, turn one of their Data Apps into a template, or check or release one. Not for installing a template into a data repo, which is anfra-add-template.
---

# Authoring a template

A template is a folder in a templates repo: Data Apps, the modeling and DuckDB data they run on,
and a `manifest.json`. People install it with `anfra template add`, which maps the fields the apps
use onto their own datasets and rewrites the apps' AQL. The mapper can rewrite only what it can
read, so a template's apps follow stricter rules than other apps. `anfra template check` enforces
them, naming the file and line of each problem.

## Rules

1. **`check` is the authority.** Run `anfra template check <folder>` after each change. Fix each
   problem at the line it names, as its message says. The rules below explain the messages. When
   they disagree with `check`, `check` is right.
2. **Never change `version` in `manifest.json`.** `anfra template release` sets it. The repo's
   workflow fails a push whose version isn't the latest release's.
3. **Never put credentials in `.anfra/data_sources.yml`.** A template commits it, even where
   `.gitignore` ignores it (`git add -f`). Its data source is a DuckDB file under `example-data/`,
   read-only, with external access off.
4. **Release only when the user asks.** `release` pushes to GitHub and publishes a release that
   anyone can install.

## 1. Set up the repo, once

```sh
anfra template init anfra-templates
```

It writes `featured.json`, a `README.md` for authors, and `.github/workflows/templates.yml`, and
runs `git init` if the folder isn't in a git repo. Running it again adds only the missing files.
Then ask the user to create a public GitHub repo for it and add it as the `origin` remote. It must
be public, because `add` downloads templates without logging in. `new` names templates after
`origin`, so set it before adding one. In an existing templates repo (it has `featured.json`), skip
this step.

## 2. Add a template

```sh
anfra template new ecommerce-overview --example
```

Run it in the templates repo. `--example` fills the template with the e-commerce sample's
modeling, data and dashboard, already written to the rules: a working reference to start from or
read. Without it, `new` writes an empty template: a `manifest.json`, a placeholder `preview.png`
and an empty `apps/`. The manifest's `version` is `0.0.0` until the first release. Name the
folder with letters, digits, and `. - _ /` only: `new` refuses a name a release couldn't use.

## 3. Write the apps

Write each app in the template's `apps/` as [](../anfra-build-data-app/) describes, following the
rules in [Template rules](#template-rules), and list it in the manifest's `apps`. In
`manifest.json`, also fill in:

- `title`, `description` and `category`;
- under `fields`, a `description` of each metric the apps use, and `synonyms` for other names the
  user's data may give it. The mapper matches the user's fields on them.

Replace `preview.png` with a 2:1 screenshot of the main app.

To see the apps, run `anfra serve` in the template's folder. It works there as in any anfra repo,
because the template commits its data source.

## 4. Check it

```sh
anfra template check ecommerce-overview
```

Run it from the templates repo, and repeat until it passes.

## 5. Try the install

From a data repo, add the template from its folder on disk, so the user sees the latest edits
without releasing anything:

```sh
anfra template add ../anfra-templates/ecommerce-overview --modeling --data
```

Try it both ways: with `--modeling --data` on its own data, and with the apps alone mapped onto
the repo's datasets. Follow [](../anfra-add-template/) for both. A field the mapper matches
poorly needs a better `description` or more `synonyms` in the manifest.

## 6. Release it

Once the user asks, commit the template and push it to the default branch. Tell the user the
version it will release, and once they confirm, run:

```sh
anfra template release ecommerce-overview --bump minor --yes
```

Without `--yes`, `release` asks at the terminal before it releases, and refuses when there is none
to ask at. `--bump` takes `patch`, `minor` or `major`, or give a version instead (`release
ecommerce-overview 1.0.0`). A first release raises `0.0.0`, so `--bump minor` releases `0.1.0` and
`--bump patch` `0.0.1`. `release` checks the template, sets its version, tags it, uploads it to a
GitHub Release and updates `index.json`. It needs a GitHub token, from `GITHUB_TOKEN` or
`gh auth login`. If it refuses, its error says what to fix. If it stops partway, it lists the
steps done and the steps left, and what to do: before the push, how to undo the local commit and
tag and release again; after it, how to finish by hand. Show them to the user and do as its
message says. Once the tag is pushed, running `release` again is refused, because the tag exists.

The user can also release from GitHub: the **templates** workflow in **Actions** has a **Run
workflow** button that takes the folder and the part of the version to raise.

## Template rules

These rules apply to a template with modeling. A template without modeling holds apps that build
their queries from `Anfra.datasets` at runtime, such as a metric explorer: it may name no dataset
or field at all, and `check` says where one does. Each of its apps has an empty dataset list,
`<meta name="anfra-datasets" content="">`, in its `<head>`, because the template can't know the
user's datasets: `add` asks which the app may use, and lists them there.

**Strict mode.** Call `createApp` with `strict: true`, written as a literal. The SDK then refuses
plain-string AQL and dataset names.

```js
const app = Anfra.createApp({ title: 'Shop' });                // before
const app = Anfra.createApp({ title: 'Shop', strict: true });  // after
```

**Fragments and handles, by their own names.** Write AQL in `aql` tagged literals and name each
dataset with an `Anfra.dataset` handle. Use `aql`, `Anfra.aql` or `const { aql } = Anfra`, never
another name for them.

```js
// before
const q = Anfra.aql;
app.createQuery('byCategory', { dataset: 'ecommerce', aql: 'explore { … }' });
// after
const { aql } = Anfra;
const sales = Anfra.dataset('ecommerce');
app.createQuery('byCategory', { dataset: sales, aql: aql`explore { … }` });
```

**The datasets it uses, listed.** An app can query only the datasets its
`<meta name="anfra-datasets">` lists. List exactly those its `Anfra.dataset` handles name, none
missing and none extra, in its `<head>`. `add` rewrites the list to the user's datasets they map
onto.

```html
<meta name="anfra-datasets" content="ecommerce ecommerce_refunds">
```

**Holes for runtime values only.** Write a value the query always uses in the AQL text, so the
mapper can map it onto the user's value. A hole (`${…}`) is for a value the page works out while
it runs, such as what the reader picked. Never pass a string literal, or a `const` bound to one,
through a hole.

```js
// before
const DONE = 'delivered';
aql`explore { … filters { orders.status == ${DONE} } }`
// after
aql`explore { … filters { orders.status == 'delivered' } }`
aql`explore { … filters { orders.status in ${pickedStatuses} } }`  // a runtime value
```

**`aql.join` separators.** Join with `', '`, `' and '` or `' or '`, written as a string, or with
a fragment that holds only an operator, such as `` aql` + ` ``.

```js
aql.join(conditions, ' && ')     // before
aql.join(conditions, ' and ')    // after
aql.join(terms, aql` + `)        // a fragment separator
```

**No `aql.raw`.** Raw text hides names from the mapper. Write a fragment.

```js
const dim = aql.raw('products.category');  // before
const dim = aql`products.category`;        // after
```

**An alias for every output column, never a field's name.** Mapping renames a field, and a column
named after it would rename the row key the app reads. Rename the column, and every row key the
app's code reads with it.

```js
// before
aql`explore { dimensions { products.category } measures { revenue: revenue } }`
row.revenue
// after
aql`explore { dimensions { category: products.category } measures { sales: revenue } }`
row.sales
```

The same goes for any other name the AQL defines, such as a `select` column or a `const`. `check`
catches only the output columns of the queries the app makes as it starts. Look over the rest
yourself, and the queries it makes later, such as when the reader clicks.

**Dates relative to the data's latest date.** The template's data ends on a fixed day, so a range
that ends today empties out as time passes. Start at all time, or end the range at the latest date
the data holds. `check` can't see this one.

```js
// before
const range = app.createFilter('range', {
  type: 'date', default: { operator: 'last', values: [90], modifier: 'day' },
});
// after
const range = app.createFilter('range', { type: 'date' });
const latest = app.createQuery('latest', {
  dataset: sales, aql: aql`explore { measures { last_order: max(orders.ordered_at) } }`,
});
latest.execute().then(() => {
  const end = latest.result.rows[0].last_order.slice(0, 10);
  const start = new Date(`${end}T00:00:00Z`);
  start.setUTCDate(start.getUTCDate() - 90);
  range.update({ default: { operator: 'between', values: [start.toISOString().slice(0, 10), end] } });
  range.reset();
  app.execute();
});
```

**A description of each metric** the apps use, in the manifest's `fields`:

```json
"fields": { "revenue": { "description": "Gross revenue: quantity × price over order items" } }
```

**All the code in inline scripts.** Don't load a file of the template with `<script src>`, and
don't use the SDK in an inline handler attribute. A `<script src>` to a library works only from
jsDelivr (`https://cdn.jsdelivr.net`) or cdnjs (`https://cdnjs.cloudflare.com`), and a stylesheet
or font also from Google Fonts. A template can't allow other origins: its manifest's `network`
must stay empty.

```html
<!-- before -->
<script src="helpers.js"></script>
<button onclick="Anfra.render({ format: 'png' })">Save</button>
<!-- after -->
<button id="save">Save</button>
<script>
  document.getElementById('save').addEventListener('click', () => Anfra.render({ format: 'png' }));
</script>
```

## Converting an app from a data repo

1. Add a template with `anfra template new <folder>`.
2. Copy the app into its `apps/`, and the models and datasets the app's queries use into its
   `models/` and `datasets/`. A template keeps its modeling only there, so put each file under
   `models/` or `datasets/` even if the data repo keeps it elsewhere.
   If the app was installed from a template, delete its `<meta name="anfra-template">`: `add`
   writes its own, and `check` refuses a template app that has one. Set its
   `<meta name="anfra-datasets">` to the template's dataset names its handles use.
3. Give it data. If the repo's data source is DuckDB, copy its file into `example-data/`.
   Otherwise, export a small sample of the tables the models read into a DuckDB file under
   `example-data/`, such as with the `duckdb` CLI, keeping the schema and table names the models
   use. Don't copy anything the user wouldn't publish: the template is public.
4. Write `.anfra/data_sources.yml` with one DuckDB data source for that file, named as the models'
   `data_source_name`:

   ```yaml
   data_sources:
     ecommerce_duckdb:
       type: duckdb
       connection:
         path: example-data/ecommerce.duckdb?access_mode=read_only&enable_external_access=false
   ```

5. Convert the app to the [template rules](#template-rules), and fill in the manifest.
6. Run `check` and fix each problem at its line. Then continue from [step 5](#5-try-the-install).

## Related skills
* [](../anfra-build-data-app/) — write an app, and the SDK's fragments and handles.
* [](../anfra-add-template/) — install a template, and try its mapping.
* [](../anfra-aml/) — change the template's modeling.
* `anfra template init --help`, `new --help`, `check --help` and `release --help` — every flag.
