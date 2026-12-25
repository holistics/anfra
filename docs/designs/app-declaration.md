# A Data App's declaration

> Status: built. `engine.ReadDeclaredApp` reads an app that writes its declaration out, in `shared/repoformat` and `internal/appdeclaration`.

A Data App's **declaration** is what it declares: its title and settings, its queries, controls and mappings. It is what `App.toJSON()` returns in a running page, as plain data, with no state and no results. A platform uses it to check the calls an app's page sends. An app is made in one of two ways, its **mode**:

- **Declarative.** The page has its declaration as data, in one `<script type="application/anfra-app">`, the **app declaration**, and `Anfra.loadApp()` loads it. anfra reads it from the text and runs nothing ([Written as data](#written-as-data)). `anfra validate` checks it.
- **Imperative.** The page's code creates it, with `Anfra.createApp()` and the calls on what it returns. anfra doesn't read what such an app declares. Its code could declare one thing where it's checked and another in a reader's page, so no permission can rest on that.

The datasets an app may use don't come from its declaration: the app's HTML lists them ([data-apps.md](data-apps.md#the-datasets-an-app-uses)).

Listing apps doesn't need the declaration. `Catalog` keeps reading a definition's path and `<title>` only, and a caller asks for the declaration when it needs one.

## Written as data

```html
<script type="application/anfra-app">
{
  "title": "Sales",
  "queries": {
    "trend": {
      "dataset": "ecommerce",
      "aql": `
        explore {
          dimensions { period: orders.ordered_at | month() }
          measures { revenue: revenue }
        }
      `
    }
  },
  "filters": {
    "status": { "dataset": "ecommerce", "field": "orders.status", "appliesTo": { "trend": "orders.status" } }
  },
  "dateDrills": { "grain": { "default": "month", "appliesTo": { "trend": "orders.ordered_at" } } },
  "crossFilters": {}
}
</script>
<script>
  const app = Anfra.loadApp();
</script>
```

**It is JSON plus one rule: text between backticks is a string, kept exactly as written.** AQL stays readable over several lines, and each query is whole and in one place. There are no escapes and no `${}`: `${` between backticks is an error, and so is a key in backticks. Nothing else is added to JSON.

- **What a query, filter and date drill take** is what `createQuery`, `createFilter` and `createDateDrill` take, less the deprecated `options`. A filter that names a field names its dataset too, since the text alone doesn't say which datasets there are.
- **`appliesTo`** is a control's mappings: for each query, a field, or `{ "field", "aggregation" }` for a filter. Mappings are written because a server allows a filter on a query only when a mapping makes it. One made in code would work for the author and be refused for a reader who may only run the app.
- **`crossFilters`** is a source, then a target, then `true`, which means every dimension the source shows. A list of columns is an error, and set aside for limiting a cross-filter to some of them, so nobody relies on a limit that isn't enforced.
- **`pageSize` is the size a page starts at,** not a restriction. The reader's page changes it with `query.setPageSize(n)`, and no check counts paging as a departure. An author caps the rows with `limit` in the AQL.

### One app is in one mode

`loadApp()` returns a `DeclaredApp`: an `App` whose type has no `create…`, `map…`, `update` or `remove`, and which throws `declaration_invalid` when one is called. What a reader does (`setCondition`, `setGrain`, `setSort`, `setPageSize`, `select`, `fetchMore`) works as in any app.

This is a current limit, and no security rests on it: a server grants only what the app declaration says, whatever the page's code adds. It's there because an author can query everything, and so never sees the query made in code that fails for a reader who can't. Allowing code to add queries later breaks no app, while forbidding it later would. So the refusal is one guard (`App.assertChangeable`) and the returned type, and the format says nothing of the mode.

A page that needs both creates two apps: `loadApp()` for the shared dashboard, and `createApp()` for the builder beside it. One of them needs a [name](data-apps.md). A control can't reach across them.

A chart with variants declares a query for each, and `app.execute()` runs them all, the hidden ones included.

### How it's read

There are two readers, one in Go and one in the SDK (`web/sdk/src/app/loadApp.ts`). Each turns the backtick strings into JSON strings with the same small scan, passes the rest to its platform's JSON parser, and then checks what JSON doesn't: keys, types and names. The Go one is in two parts. `repoformat.ReadAppDeclaration` finds the script with an HTML tokenizer and reads it, with the line of each value. It also builds the document as a browser would, and refuses the script when the two disagree on it, or when it is in an `<svg>` or a `<math>`. It tells at most 20 mistakes at once. `appdeclaration.ReadText` turns that into the `App` that `toJSON()` would give. Both readers refuse:

- a second app declaration. One in a comment or a `<template>` doesn't count;
- an unknown key, or a known one in another case;
- `null`, a broken Unicode escape, and a number too large to hold, which `JSON.parse` takes;
- a name that isn't declared, and a cross-filter between queries on two datasets;
- an app's name, or the name of a query, filter or date drill, that [isn't one it can have](data-apps.md), and any key longer than 100 characters.

A key repeated in one object is refused by the Go reader only: `JSON.parse` keeps the last and says nothing, so `anfra validate` is what reports it. The text of a query is the same on both sides to the byte, since `Check` compares it: the Go reader turns CRLF into LF, as a browser does.

`internal/appdeclaration/testdata/text.json` has a case for each rule, and the tests of both readers run it. If they ever disagree, the server's reading decides, and the page's query is refused.

`engine.ReadDeclaredApp(definition)` needs no datasets, repo or anfra-node, and has three answers:

| Answer | What a host does with it |
|---|---|
| No app and no issues: there is no app declaration | The app is imperative, or queries nothing |
| Issues, each with its line, and no app | Fails closed, as if there were none. It never gets part of one |
| The app, as `engine.DeclaredApp` | Checks each call ([Checking a call](#checking-a-call)) |

A page may have an app from `createApp()` beside the one it loads, which this answer doesn't have. Nothing more is needed for it: `Check` compares what a call runs, so that app's calls depart.

**The app declaration never adds a dataset.** The app may use those on its `anfra-datasets` list and no other, in both modes ([data-apps.md](data-apps.md#the-datasets-an-app-uses)), so a declarative app names its datasets twice. The list is what a publish checks. Text that is broken or unknown to today's reader can become a good declaration after an upgrade, with no publish in between, and it must not bring a dataset with it.

### What validate checks

`anfra validate`, and `anfra publish` before it publishes, report what's wrong with an app declaration as `data_app` warnings, each with its line in the file: what the reader refuses, a dataset the list or the repo lacks, a field its dataset lacks, AQL that fails the check `anfra query validate` makes, and a script that calls `Anfra.loadApp()` above it, or with none on the page. They are warnings, as all of an app's are, since a copy may hold only part of the repo. What needs the repo is checked only when it compiles. The app's own JavaScript isn't checked, such as a chart that reads a column its query lacks.

## Checking a call

A host that lets a reader run an app's queries without running any query they like needs to know whether a call is one the page's own controls could have made. `DeclaredApp.Check` answers that. A host has the `engine.DeclaredApp` from `ReadDeclaredApp`, and passes each query the page sends: its name, as its stamp says, the dataset, the AQL and the Query Input. The name only finds the declared query to compare against, and what the call runs is what's checked. A stamp's variant isn't taken, since it's the page's word and a page can leave it out. Check returns how the call departs from what the declaration makes the page send, each named for the part of the call and what the call does to it:

| Departure | When |
|---|---|
| `query_not_declared` | The app declares no query of that name. The check stops there |
| `dataset_differs`, `aql_differs` | The dataset or AQL isn't the declared query's, compared exactly |
| `aql_condition_added` | The input adds an AQL condition (`conditions`). No control makes one. A condition on a field, written as a filter, is checked as a filter |
| `filter_not_mapped` | A filter that neither a filter control nor picked rows make. A control makes one on a field it's mapped to in the query, with its aggregation or without one, and takes any operator, values and modifier. Picked rows make the ones [below](#filters-from-picked-rows). Each filter in an `or` filter is checked on its own, as a picked row's |
| `date_drill_not_mapped` | A date drill whose field matches no mapping from a date drill control into the query. Any grain |
| `timezone_differs`, `week_start_day_differs` | One other than the app's (`query.default.input`'s, else its own), or one where the app sets none |
| `seeds_given` | Any seed. A page sends seeds only to continue a result, with what the server answered |

Sorts and pages are never departures: a page sorts by any result column and turns any page.

**The check reports, and the host decides.** The engine knows nothing of who may call, so it doesn't refuse. A host may let some departures through, such as a time zone an app lets the reader pick, or seeds from a recent result.

**It's kept in step with what the SDK sends.** The SDK's test `web/sdk/src/app/execution/conformance.test.ts` records the calls a page with one control of each kind makes, with its declaration, in `internal/appdeclaration/testdata/conformance.json`, and fails when what it sends changes until the file is written again (`UPDATE_CONFORMANCE=1`). The Go test requires every recorded call to conform. Another Go test lists each part of the Query Input, a filter, a date drill and the seeds, and fails when anfra adds one, so the check decides about it before a host lets it through.

### What a call that conforms can still ask

A host that lets a reader run an app's queries without querying the dataset gives them more than the page shows:

- **On a mapped field, any operator and value, and any date grain,** the ones the page doesn't offer included. A filter's `suggestedOptions` limit nothing.
- **Through a cross-filter, any value of the source's dimension,** one the source never showed included, such as a row its `limit` cut off.
- **From a filter's suggestions, every value of its field.** A filter on employees' names lists all of them.
- **A call in SQL isn't the check's to refuse.** A `QueryCall` has no `lang`, so the host refuses SQL itself.
- **AQL can call a database function by name,** which on some warehouses can read past the dataset. A declared query's AQL is fixed, so a reader can't add one, but its author can write one.

### Filters from picked rows

When a query cross-filters another, rows a reader picks in the first filter the second. The app's declaration says which queries are joined so, but not which fields a pick filters on: that depends on the columns of the source query. So a host compiles each source query (`CrossFilterSources`), keeps the columns that can cross-filter (`CrossFilterColumnsOf`), and passes them to Check. Compiling runs nothing in the warehouse. A filter on a column's field is then allowed by what the column shows:

| The source's column shows | Filters allowed |
|---|---|
| The field itself | `is` with any values, and `is_null` |
| The field truncated to a date grain (`transform`) | `is_null`, and one range of whole buckets of that grain, written `start until end` as the SDK writes it |
| Either, with a date drill mapped to the field in the source | Also a range between any two minutes, since the drill can show any grain |
| A measure, an expression of the query's own, or a function of the field the check doesn't know | None |

A source the host has no columns for, such as one that doesn't compile, makes no filter. A week starts on the call's `weekStartDay`, else the app's. When neither sets one, the repo's applies, which the check doesn't know, so it takes whole weeks from any day.

**A filter's suggestions** are checked the same way (`CheckSuggestion`). The page sends them as a
query on the filter's dataset, whose AQL is the field's distinct values (`SuggestionAQL`), with at
most one `contains` filter on that field: what the reader typed. Anything else departs, as a query's
input does. The SDK's conformance test records these calls too, so a change to what the SDK sends
fails the Go test until the check takes it.

**Cutting a dataset down** (`PartialDataset`) is the other use of a declaration a host has. For a reader
who may run an app's queries without querying a dataset, a host shows that dataset as the apps name
it: the fields and metrics their filters and control mappings name, with their labels and types, and
none of how anything is defined. It's marked in the dataset's `permissions` (`read: partial`,
`can_query: false`), so the page's plugins offer nothing the reader can't run. When the filters
name none of its fields, it comes with no models, and the SDK's `loadDatasets` keeps it by its mark:
a dataset without models and without the mark is one shown only in outline, which it leaves out.

## Where it lives

```txt
engine/                       ReadDeclaredApp, the public entry, and the aliases of its types.
shared/repoformat/            ReadAppDeclaration: an app declaration's text, read and checked, with the line of each value.
internal/appdeclaration/      ReadText: the App a definition writes out. App and Check: a call checked against an app.
web/sdk/src/app/loadApp.ts    The page's reader of an app declaration, behind Anfra.loadApp().
```
