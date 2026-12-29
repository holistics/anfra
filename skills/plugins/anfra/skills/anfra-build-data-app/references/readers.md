# Datasets and who can use the app

## List the datasets the app uses

An app can use only the datasets that its file lists, in a `<meta>` in its `<head>`:

```html
<meta name="anfra-datasets" content="ecommerce finance">
```

- **List the fqn of every dataset the app uses**, separated by spaces. That covers its queries, its
  filters, its exports and its lineage.
- **Every app needs it, whichever way it is made.** An app declaration
  ([api.md](api.md#declarative-anfraloadapp)) names a dataset on each query and filter, and that
  doesn't list it.
- **Write it in the HTML.** anfra reads the file's text and doesn't run its scripts, so a tag that a
  script adds doesn't count.
- **List only what the app uses.** The list tells whoever shares the app which datasets its readers
  need access to. It also limits what a script can read, if one the app loads is ever tampered with.
- **Change it together with the queries.** When a change makes the app use another dataset, tell the
  user, since its readers then need access to that dataset too.
- **Keep it even when the app queries nothing,** with an empty `content=""`. `anfra validate` warns
  about an app with no list, about each name on it that isn't a dataset in the repo, and about each
  dataset an app declaration uses that isn't on it.

Everyone is held to the list, the author and Admins included, in `anfra serve` and in an org.
`Anfra.datasets` has only the listed datasets. Creating a query or filter on another one throws
"Unknown dataset", and a call to the server that names one fails with `dataset_not_listed_in_app`.

## What a reader needs

The list gives nobody access. In an org, a reader sees results only from the listed datasets they can
query, with any query the app creates, whenever it creates it. Under `anfra serve` everyone can query
every dataset.

A reader may have access to some of an app's datasets and not to others. The app still opens for them,
and only the parts on the other datasets fail. To keep the rest working:

- **Handle each query's error in its own block**, as the recipe in [api.md](api.md#errors) does. Don't
  replace the whole page because one query failed, and don't wait for every query before drawing.
- **Don't count on a dataset's fields being in `Anfra.datasets`.** When a reader can't see what a
  dataset holds, its `permissions.read` is `'none'` and it has no models and no metrics. Check before
  you read into it, because code that throws as the page loads stops the parts that would have worked.
- **Take a result column's label from `query.result.columns`**, not from `Anfra.datasets`, for the same
  reason.
- **Give a filter its `type`** when its field isn't text. The type otherwise comes from the dataset's
  fields, which such a reader doesn't have.
