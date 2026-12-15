# Who can use the app

What an app published to an org can run depends on whether its reader can query its datasets (that is,
has permission to query them):

| Reader | What the app can run for them |
| --- | --- |
| **Can query the app's datasets**, such as an analyst | Any query on those datasets, whenever the app creates it |
| **Can't query them**, such as an executive the app is shared with | Only what the app **declares**: the queries and controls its scripts create as the page loads, before any result arrives |

"Analyst" and "executive" are only examples of job titles here, not roles in the org. Don't infer what
a reader can query from their title.

Sharing an app with someone who can't query its datasets is how its author says "you may see these
numbers, and narrow them with these controls, but nothing else in the dataset". The org's server can
only hold a reader to that if it knows the queries and controls in advance, so it reads them from
what the page creates as it loads.

So an app doesn't always have to declare everything. Decide by what the app is and who will open it:

- **A dashboard or a report** is usually shared with people who can't query its datasets, and its
  queries are known in advance. Declare them all as the page loads.
- **An app where readers build their own charts or explore freely** needs readers who can query its
  datasets, because each chart they build is a new query. Create queries whenever the reader asks for
  them.
- **A dashboard with a part for exploring** can do both. Declare the dashboard's queries as the page
  loads, and create the exploring part's when the reader asks for them. That part works only for
  readers who can query the datasets, so tell the user which part it is.

Under `anfra serve` everyone can query, so an app that is never published to an org needs none of this.

## When some readers can't query the datasets

- **Create every query, control, mapping and cross-filter as the page loads**, not after a result, in
  a timer, on a click, or for some users only.
- **When a control switches what a chart shows** ("Show by: Region / Product"), create one query for
  each choice and change which one you draw. `query.update({ aql })` makes a query the app didn't
  declare.
- **When a value depends on data,** create the filter and its mappings as the page loads, then call
  `setCondition()` once the data arrives. A period filter can get its range from the first query this
  way.
- **Choose the fields of mapped controls with care.** These readers can filter by a mapped field with
  any value and any operator, whatever the filter's suggested options are, so they can narrow a total
  down to one person's. If that matters, map a field whose values each cover many rows, such as
  `employees.department` instead of `employees.name`.
- **Fix any script that throws as the page loads.** These readers can't run any of the app's queries
  then, even those created before the error.

`anfra serve` warns about what isn't declared, in lines that start with `[anfra-sdk] Users who don't
have permission to query datasets`. If the app is for these readers, fix each one. If it isn't, the
warning is expected.

## For every app

**Take a result column's label from `query.result.columns`**, not from `Anfra.datasets`. Only readers who
can't query the datasets need this, because their `Anfra.datasets` has only the fields that the app's
filters and mappings name. But it works for every reader, so do it in every app.
