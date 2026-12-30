# A Data App's declaration

> Status: built. `shared/repoformat` and `internal/appdeclaration` read an app declaration, and the `query` and `query.export` ops hold the app's calls to it (`internal/command/query/fromapp.go`).

A Data App's **declaration** is what it declares: its title and settings, its queries, controls and mappings. It is what `App.toJSON()` returns in a running page, as plain data, with no state and no results. An app is made in one of two ways:

- **Declarative.** The page has its declaration as data, in one `<script type="application/anfra-app">`, the **app declaration**, and `Anfra.loadApp()` loads it. anfra reads it from the text and runs nothing ([Written as data](#written-as-data)). `anfra validate` checks it.
- **Imperative.** The page's code creates it, with `Anfra.createApp()` and the calls on what it returns. anfra doesn't read what such an app declares. Its code could declare one thing where it's checked and another in a reader's page, so no permission can rest on that.

What a page's queries may run depends on the page's **mode**, which the server reads from the file, never from the call:

| Mode | The file has | Its queries may run |
|---|---|---|
| **Imperative** | No app declaration | Any AQL |
| **Declarative** | An app declaration | Only what it declares ([Checking a call](#checking-a-call)) |
| **Mixed** | An app declaration, and `<meta name="anfra-app-mode" content="mixed">` | From the declared app, only what it declares. From an app its code makes, any AQL |

Core holds a query to this when its call says it's from the app (`call_origin.data_app`), whoever opened the app, and only on the datasets the app lists. That is a guardrail, not access control ([Who is responsible for what](#who-is-responsible-for-what)).

- **`mixed` is the only value to write.** The other two modes follow from whether there's an app declaration. Any other value does nothing, and `anfra validate` warns about it.
- **In a mixed page, which app a query is from is the page's word** (`call_origin.data_app.app`). So a platform that lets someone use an app without access to its datasets must still ask for that access on a query that isn't held to the declaration. Then a page that lies about it gains nothing. A declarative page isn't asked: all its queries are held to the declaration.
- **A mistake in the app declaration stops all of the page's queries,** in a mixed page too, with `app_declaration_invalid`, until it's fixed.

The datasets an app may use don't come from its declaration: the app's HTML lists them ([data-apps.md](data-apps.md#the-datasets-an-app-uses)).

Listing apps doesn't need the declaration. `Catalog` keeps reading a definition's path and `<title>` only, and a caller asks for the declaration when it needs one.

## Who is responsible for what

**Core checks that a call conforms to what the app declares. That's a guardrail, not access control by itself.** A platform (such as anfra cloud) turns it into access control, by letting someone without access to a dataset run only the calls that core holds to the declaration. **Separately, an app's code can never reach a dataset that the app doesn't list, in any mode.**

- **A guardrail** keeps an app to what its author wrote: the datasets it lists, and the queries it declares. It doesn't ask whether anyone may have the data:
  - **It catches mistakes,** such as an app that uses a dataset its author didn't mean to, or a query they forgot to declare.
  - **It keeps the app consistent.** Its calls are held to the same rules whoever opens it, and on every platform. So an author sees a call refused for breaking them before their readers do.
- **Access control** decides whether a person may have the data. It protects the data, from mistakes and from people who mean harm.

The list of datasets is a guardrail that [also protects](#the-list-of-datasets), since the app's code can't get around it.

| Layer | Responsibility | Freedom | Restriction kind |
|---|---|---|---|
| **The app's author,** through the app's declaration and code | Lists the datasets the app uses, and declares its queries | Chooses the mode: declare every query, some, or none | None |
| **The frame runtime:** the SDK and the plugins' frame halves, which the app's code runs beside | Runs what the app declares, and offers the reader only what will work | Chooses what to offer the reader, including what the app doesn't declare, such as "View underlying data" | None |
| **The host runtime:** the SDK and the plugins' host halves, in the page around the frame | Says which app each call is from, and keeps the frame to the listed datasets | Can run a plugin's query [outside the declaration](#exploratory-queries) | **Guardrail** on the **frame** |
| **Core** | Checks each call that names an app against the app's datasets and declaration | Takes the caller's word for which app a call is from, if any | **Guardrail** on the **call** |
| **A platform** (such as anfra cloud) | Decides what each person may run, whatever the call says about its origin | Everything about people, which core leaves out: who they are, how apps are shared with them, and what access to an app gives them | **Access control** on the **person** |

`anfra serve` is a platform with one user, who may query everything. So there, a declaration is only a guardrail.

**Hiding something in the frame protects nothing.** The app's code runs in the same frame as the SDK, so it can send the host runtime the same requests, such as the query behind a menu entry that the SDK hides. The host runtime and the server have to refuse what isn't allowed.

**Why core's check isn't access control by itself:**

- **A person can call the API without `call_origin`.** Core then holds the call to nothing, and can't tell who built the query. A platform doesn't need to know: it checks what the person may query.
- **An author can choose another mode.** An imperative or mixed app runs any AQL on the datasets it lists.

**Why it's enough for a platform to build on:** someone without access to the dataset gains nothing by leaving the origin out, since the platform then asks for that access. With the origin, core holds them to the declaration.

### The list of datasets

**The list is a guardrail too, since the author writes it.** But the app's code can't get around it, as it reaches the server only through the host page. So it does two things that matter because the code runs with the access of whoever opens the app:

- **It contains code the author didn't write,** such as an injected script or a tampered library.
- **A platform can build access control on it,** by checking that whoever publishes the app may query every dataset it lists. Otherwise, an author who can't query `hr` could list it, and read it when an Admin opens the app.

### Exploratory queries

A plugin may offer the reader something that the app doesn't declare, such as the rows behind a point. That is an **exploratory query**. The plugin's host half **ejects** it from the app: the call goes out with `parent_call_origin` in place of `call_origin`, and core doesn't check it against the declared queries.

**`parent_call_origin` can only limit a call, never widen it.** Anyone who calls the API can write any parent, so:

- **The person needs the same access to the dataset as if the call named no app.** Someone who may only use the app is refused.
- **Core refuses more because of it:** a dataset the parent app doesn't list, SQL, any query while its declaration has a mistake, and every exploratory query, unless the app allows them.

**Only a plugin's host half can eject a query.** The runtime takes no such request from the frame, where the app's code could make it too. The host's page writes the parent, so the frame can't leave it out. [SDK plugins](sdk-plugins.md#exploratory-queries) says how a plugin makes one. A call with both `call_origin` and `parent_call_origin` is refused.

**A declared app doesn't allow them unless its app declaration says so:**

```json
"guardrails": { "allowPluginExploratoryQueries": true }
```

- **It's a guardrail, not access control.** It says what the app is meant to do. What a person may query is still the platform's to decide.
- **It's `false` by default,** since allowing them [gives something up](#what-exploratory-queries-give-up).
- **An injected script can't change it,** since core reads it from the file's text.
- **It isn't for the app's own queries,** such as a query builder's. Those need a mixed page, and `createQuery()` is still refused without one.
- **In a mixed page it protects nothing when it's `false`,** as the page's code can run other queries anyway. It still decides whether plugins offer them in the declared app.
- **An imperative app always allows them,** since it has no declaration to go outside of.
- **A repo or an org can turn off a plugin,** for all its apps (`apps.plugins.<name>.enabled`).

**The reader is told when the app doesn't allow them.** "View underlying data" shows greyed out, once for the point, with the reason "This app doesn't allow exploratory queries". Core's refusal, `exploratory_queries_not_allowed`, says the same, and names the setting for the author. For someone who can't query the dataset, the entry is hidden instead, whatever the app allows. Otherwise, everyone who may only use the app would see it greyed out on every chart.

#### What exploratory queries give up

In a declarative app, code in the page can run only the declared queries. Once the app allows exploratory queries, that code can use the plugin's call too, and read anything in the listed datasets that the reader can query. That includes an injected script, such as one in a customer's name that the app shows as HTML. It could send the rows out in an image's address. Imperative and mixed apps have always been open to this.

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

This is a current limit, and no security rests on it: the server refuses what the app declaration doesn't say, whatever the page's code adds. It's there to tell the author at once, at the line that did it. Allowing code to add queries later breaks no app, while forbidding it later would. So the refusal is one guard (`App.assertChangeable`) and the returned type, and the format says nothing of the mode.

A page that needs both creates two apps: `loadApp()` for the shared dashboard, and `createApp()` for the builder beside it. One of them needs a [name](data-apps.md), and the page has to be mixed. A control can't reach across them.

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

`engine.ReadDataApp(definition)` reads all that a call is held to: the listed datasets, the app declaration or its mistakes, and the mode. It needs no datasets, repo or anfra-node. A host can save what it answers as JSON, for the anfra version that wrote it.

**The app declaration never adds a dataset.** The app may use those on its `anfra-datasets` list and no other, in both modes ([data-apps.md](data-apps.md#the-datasets-an-app-uses)), so a page with an app declaration names its datasets twice. The list is what a publish checks. Text that is broken or unknown to today's reader can become a good declaration after an upgrade, with no publish in between, and it must not bring a dataset with it.

### What validate checks

`anfra validate`, and `anfra publish` before it publishes, report what's wrong with an app declaration as `data_app` warnings, each with its line in the file: what the reader refuses, a dataset the list or the repo lacks, a field its dataset lacks, AQL that fails the check `anfra query validate` makes, an unknown mode, and a script that calls `Anfra.loadApp()` above it, or with none on the page. They are warnings, as all of an app's are, since a copy may hold only part of the repo. What needs the repo is checked only when it compiles. The app's own JavaScript isn't checked, such as a chart that reads a column its query lacks.

**A tool can edit the strings in place.** The Go reader also gives the bytes of the file each string takes up, and whether it's between backticks (`AppDeclaration.Span`). A tool can replace a name and leave the rest of the file as it was.

## The template params block

An imperative app has its names in its code, which anfra doesn't read. Its page can list them as data instead, as the params a template's install fills in with the repo's own names, in one `<script type="application/anfra-template-params">`, and use them through `Anfra.templateParams()`:

```html
<script type="application/anfra-template-params">
{
  "datasets": { "shop": "ecommerce" },
  "models": { "orders": "orders" },
  "fields": { "revenue": "revenue", "status": "orders.status" },
  "values": { "done": { "field": "status", "value": "completed" } }
}
</script>
<script>
  const { datasets: D, models: M, fields: F, values: V } = Anfra.templateParams();
  const app = Anfra.createApp();
  app.createQuery('orders', { dataset: D.shop, aql: `explore { measures { n: count(${M.orders}.id), revenue: ${F.revenue} } }` });
  app.createFilter('status', { dataset: D.shop, field: F.status, default: { operator: 'is', values: [V.done] } });
</script>
```

**It's optional, and an ordinary app doesn't need one.** It's for an app whose names a tool has to find or change without reading its code, such as to point the app at another dataset. It works beside an app declaration. As on any such page, the page has to be mixed for an app its code makes to run queries.

- **The keys are the author's, and the strings are the repo's names.** A tool changes only the strings, so the code that reads the keys goes on working. A value's `field` is a key of `fields`: it says which field the value is stored in.
- **A field can be an AQL expression,** since the code decides where it goes. A filter or a date drill takes only a real field.
- **It gives the app access to nothing.** `anfra-datasets` alone says which datasets the app may use, and a dataset that only the block names is refused.
- **Nothing makes the code use it.** A name the code writes itself is one no tool finds.

It follows the app declaration's rules for text: JSON whose strings may be between backticks, no `null`, no unknown or repeated key, one per page, above the script that uses it, and keys of up to 100 characters. An empty dataset, model or field is an error too. An empty value isn't, since a field can hold one. The two readers share the app declaration's scan, and run the cases in `shared/repoformat/testdata/templateparams.json`.

`Anfra.templateParams()` answers read-only maps of strings, with a value's `value` alone. It throws a `ValidationError` for a block that's missing or broken, and so does reading a key the block lacks, which would otherwise put `undefined` in a query. As with an app declaration, a repeated key is reported by the Go reader only.

`anfra validate` warns, with the line, about a block that's broken, a dataset the app doesn't list or the repo lacks, and a model or field that none of the block's datasets has. **It doesn't check an expression in `fields`,** only a name alone, such as `revenue` or `orders.status`. When one of the block's datasets can't be read, or it names none, its models and fields aren't checked.

A broken block doesn't stop the page's queries on the server, as a broken app declaration does, since no query is held to it.

## Checking a call

A query held to an app declaration has to be one that the declared app's own controls could have made. The op checks it before it runs, with `App.Check`: the query's name, as the call's origin says, the dataset, the AQL and the Query Input. The name only finds the declared query to compare against, and what the call runs is what's checked. A call departs in one of these ways:

| Departure | When |
|---|---|
| `query_not_declared` | The app declares no query of that name. The check stops there |
| `dataset_differs`, `aql_differs` | The dataset or AQL isn't the declared query's, compared exactly |
| `aql_condition_added` | The input adds an AQL condition (`conditions`). No control makes one. A condition on a field, written as a filter, is checked as a filter |
| `filter_not_mapped` | A filter that neither a filter control nor picked rows make. A control makes one on a field it's mapped to in the query, with its aggregation or without one, and takes any operator, values and modifier. Picked rows make the ones [below](#filters-from-picked-rows). Each filter in an `or` filter is checked on its own, as a picked row's |
| `date_drill_not_mapped` | A date drill whose field matches no mapping from a date drill control into the query. Any grain |
| `timezone_differs`, `week_start_day_differs` | One other than the app's (`query.default.input`'s, else its own), or one where the app sets none |
| `seeds_given` | Any seed |

Sorts and pages are never departures: a page sorts by any result column and turns any page. Nor is how the query uses the cache.

**The check reports, and the query op decides** (`allows`, in `internal/command/query/fromapp.go`). It allows these, and refuses any other:

- **Another time zone or week start,** since an app may let its reader pick them.
- **A reference time (`seeds`) within the last day.** A page sends one back only to continue a result. Any other would show data of a period the app doesn't, so it's refused with `seeds_expired`.

The rest are refused with `not_declared_in_app`, whose message names the query and the field. A query that names an app other than the declared one, on a declarative page, is told how to make the page mixed.

**An [exploratory query](#exploratory-queries) isn't checked this way,** such as "View underlying data" makes. Core checks only that the app allows such queries.

**It's kept in step with what the SDK sends.** The SDK's test `web/sdk/src/app/execution/conformance.test.ts` records the calls a page with one control of each kind makes, with its declaration, in `internal/appdeclaration/testdata/conformance.json`, and fails when what it sends changes until the file is written again (`UPDATE_CONFORMANCE=1`). The Go test requires every recorded call to conform. Another Go test lists each part of the Query Input, a filter, a date drill and the seeds, and fails when anfra adds one, so the check decides about it before a call can use it.

### What a call that conforms can still ask

A platform that lets someone use an app without access to its datasets gives them more than the page shows:

- **On a mapped field, any operator and value, and any date grain,** the ones the page doesn't offer included. A filter's `suggestedOptions` limit nothing.
- **Through a cross-filter, any value of the source's dimension,** one the source never showed included, such as a row its `limit` cut off.
- **From a filter's suggestions, every value of its field.** A filter on employees' names lists all of them.
- **AQL can call a database function by name,** which on some warehouses can read past the dataset. A declared query's AQL is fixed, so a reader can't add one, but its author can write one.

### Filters from picked rows

When a query cross-filters another, rows a reader picks in the first filter the second. The app's declaration says which queries are joined so, but not which fields a pick filters on: that depends on the columns of the source query. So the op looks at the columns the source query compiles to that can cross-filter. It does so only for a filter that no control makes, and compiling runs nothing in the warehouse. A filter on a column's field is then allowed by what the column shows:

| The source's column shows | Filters allowed |
|---|---|
| The field itself | `is` with any values, and `is_null` |
| The field truncated to a date grain (`transform`) | `is_null`, and one range of whole buckets of that grain, written `start until end` as the SDK writes it |
| Either, with a date drill mapped to the field in the source | Also a range between any two minutes, since the drill can show any grain |
| A measure, an expression of the query's own, or a function of the field the check doesn't know | None |

**A host can save the compiled columns,** since a compile can take a reader a second. The op asks it for the compiled query (`Invocation.LoadOrCompileDataAppQuery`), and compiles only when it has none. `engine.CompileDataAppQueries` compiles them ahead, for the host to save, such as after a publish. Without a host that saves them, as in `anfra serve`, each call that needs them compiles.

- **What's saved is what the compiler answers.** Which of the columns can cross-filter is decided on each call, so changing that rule makes nothing saved out of date.
- **They're the same for every caller,** so they're compiled without the caller's data permissions. No caller is shown them, and the query the call runs keeps its permissions.
- **They change with** the repo's revision, the query's dataset and AQL, and anfra-node's version. Each answer says which anfra-node compiled it (`Compiler`), so that during an upgrade a host doesn't save one version's answer as another's. If the op starts asking the compiler for something else, that has to be in what the host saves them under too.

A source that doesn't compile makes no filter, and the log says so. A week starts on the call's `weekStartDay`, else the app's. When neither sets one, the repo's applies, which the check doesn't know, so it takes whole weeks from any day.

**A filter's suggestions** are checked the same way (`CheckSuggestion`). The page sends them as a
query on the filter's dataset, whose AQL is the field's distinct values (`SuggestionAQL`), with at
most one `contains` filter on that field: what the reader typed. Anything else departs, as a query's
input does. The SDK's conformance test records these calls too, so a change to what the SDK sends
fails the Go test until the check takes it.

**Cutting a dataset down** (`DataApp.PartialDataset`) is the other use of a declaration a host has. For a reader
who may run an app's queries without querying a dataset, a host shows that dataset as the app names
it: the fields and metrics its filters and control mappings name, with their labels and types, and
none of how anything is defined. It's marked in the dataset's `permissions` (`read: partial`,
`can_query: false`), so the page's plugins offer nothing the reader can't run. When the filters
name none of its fields, it comes with no models, and the SDK's `loadDatasets` keeps it by its mark:
a dataset without models and without the mark is one shown only in outline, which it leaves out.

## Where it lives

```txt
engine/                       ReadDataApp, for a platform's Invocation.LoadDataApp, and CompileDataAppQueries.
shared/repoformat/            ReadAppDeclaration and ReadTemplateParams: each script's text, read and checked, with the place of each value.
internal/appdeclaration/      ReadText: the App a definition writes out. App and Check: a call checked against an app.
internal/dataapp/             App: the listed datasets, the declared app, and which queries are held to it.
internal/command/query/       fromapp.go: the query ops' refusals.
web/sdk/src/app/loadApp.ts    The page's reader of an app declaration, behind Anfra.loadApp().
web/sdk/src/app/templateParams.ts  The page's reader of a template params block, behind Anfra.templateParams().
```
