---
name: anfra-add-template
description: Add an app template to the repo with the user, and finish it on their data. Explain its parts, try it on the template's own data or map its apps onto the user's datasets with `anfra template add`, then edit the installed apps until `anfra validate` is clean. Use when the user asks to add, install or try a template (such as "Use the anfra plugin to add <owner>/anfra-templates/ecommerce-overview"), to move a template they tried on its own data onto theirs, or to remove one. Not for writing or releasing a template, which is anfra-author-template.
---

# Adding a template

A template is a set of Data Apps, shipped with the modeling and data they run on. The user picks
its parts. With the template's modeling and data, the apps run on the template's own data as they
are. With the apps alone, `anfra template add` rewrites each dataset, model, field and value the
apps name to the user's, once, at install.

`add` recommends a mapping. Your job is to settle with the user, in business terms, what it can't,
install, and then finish by hand what the mapping left: the installed apps are ordinary Data Apps,
and you edit them like any other.

## Rules

1. **Install only once the user confirms.** Before that, run only `--plan`, `anfra show`,
   `anfra query` and `anfra query validate`, which change nothing.
2. **Ask before `--untrusted`.** Only releases of the official templates repo install without it.
   Anything else, a folder or a commit included, runs code the user hasn't read with the access
   of everyone who opens the apps. Tell the user so, and pass `--untrusted` only once they agree.
3. **Don't work around a refusal.** When `add` or `remove` refuses, such as for a folder that
   exists or a model that clashes, its error says what to do. Don't delete or rename the user's
   files to get an install through.
4. **Finish what `add` lists.** An install isn't done until `anfra validate` reports nothing for
   the installed apps, and the user has seen their numbers (step 6).

## 1. Read the plan

```sh
anfra template add <template> --plan --json
```

`<template>` is `<owner>/<repo>/<path>`, with `@<version>` or `#<commit>` after it if the user
names one, or a template's folder on disk, a path that starts with `./`, `../`, `/` or `~`. If
`add` says it can't find the template, show the user its message, and don't look for the
template anywhere else.

The plan lists the template's parts, and for each dataset, model, field and value the apps name,
what `add` recommends among the user's (`target`), the other names that would fit (`choices`),
and what the field means. `unmatched` lists the names with no recommendation. A field marked
`control` is one a filter or date drill uses, so its target must be a field, not an expression.

## 2. Explain it, and ask which way to try it

Tell the user what the template shows and what it needs from their data, in their words: "one
dashboard of revenue, orders and units over time, by category and order status. To run on your
data, it needs your orders, with a date, a status, a category and an amount." Name what `add`
couldn't match.

Then ask how they want to try it:

- **On the template's own data.** Nothing to map. Suggest it when the repo has no datasets, or
  the plan matches little:

  ```sh
  anfra template add <template> --modeling --data
  ```

- **On their data.** Map the apps onto their datasets: steps 3 to 5.

## 3. Settle the matches

Go through the plan with the user, a dataset first, since the fields' recommendations depend on
it. Each template dataset maps onto one of theirs, and several may map onto the same one. When
the user picks another dataset or field than the plan's, plan again with it given, such as
`--dataset ecommerce=sales`, to get the recommendations within it.

- **A recommendation**: list it for the user to glance over, as "Revenue → your Gross Sales".
  Check it against the field's description, since a name can match a field that means something
  else.
- **No recommendation**: read the user's dataset (`anfra show <dataset>`) and propose what stands
  for the field. A field that isn't a filter's may map onto an AQL expression of the user's
  fields, such as `'aov=net_revenue / orders_count'`. Check it first with
  `anfra query validate --dataset <dataset> '<expression>'`.
- **Nothing fits**: say so, and leave it unmapped. You fix it after the install (step 5).
- **A value**: confirm the user's value means the same, such as `completed` for `delivered`. List
  the field's values with [](../anfra-lookup-values/) when the plan has no match.

## 4. Confirm, then install

Show the user the whole mapping and the command, and run it once they confirm. Give every target
you settled as a flag:

```sh
anfra template add <template> \
  --dataset ecommerce=sales \
  --field revenue=gross_sales \
  --field 'aov=net_revenue / orders_count' \
  --value orders.status:completed=delivered
```

Without a terminal, `add` refuses to leave a name unmapped, and lists each one. When the user
agreed to leave some unmapped, add `--yes`, which keeps the template's name for those. Every
dataset must still be mapped. Add `--apps overview.html,…` for only some apps, and
`--into apps/<folder>` for another folder.

`add` prints the install's ID, and ends with `ready` or a list of what to fix, each with its file
and line.

## 5. Fix what add lists

Edit the installed apps, in the order `add` lists, then run `anfra validate`, and repeat until it
reports nothing for them. An installed app is an ordinary Data App: edit its AQL, its controls and
its code as [](../anfra-build-data-app/) describes.

- **A field no filter uses**: replace the template's name at the line given with the user's field,
  or an expression of their fields in parentheses, such as `(net_revenue / orders_count)`.
- **A field a filter or date drill uses**: the app doesn't open until it's fixed. Point the
  control's `field` and each of its `appliesTo` at a field of the user's. When the user's data has
  none that fits, offer to add a dimension to their model with [](../anfra-aml/), such as a status
  worked out from other columns, and use it. If they'd rather not, remove the control.
- **A value**: replace it with the user's value.
- **A name a query defines that the user's dataset also has**: rename it in the query, and every
  place the app's code reads it, such as `row.revenue`.
- **A name in the app's code**: an app with a
  `<script type="application/anfra-template-params">` block takes its names from there, so fix the
  block. Fix any other name in the code at its line.

An imperative app is one with no `<script type="application/anfra-app">` (or a mixed one), and
`add` says to open it. `anfra validate` can't read what its code queries. Open it in `anfra serve`,
use each of its controls once, and read its errors as
[](../anfra-build-data-app/) describes.

## 6. Show the user their numbers

Run a few of the apps' key totals over a recent period with [](../anfra-run-aql/), and show them:
"Last 30 days: revenue $1.2M, 8,400 orders, average order $143. Do these look right?" A number the
user doesn't recognize points to a wrong target. Then open the apps with `anfra serve`.

## Moving onto the user's data, or removing a template

`anfra template remove <install>` takes the install's ID, one of its apps, or the folder of its
apps. It deletes the apps no one edited and names those it keeps. It asks before deleting the
template's modeling and data, and without a terminal deletes them only with `--modeling`, once the
user agrees.

- **To move a template tried on its own data onto the user's**: `remove` it, then `add` it again
  from step 1, mapped onto their data.
- **An app the user changed since**: `remove` keeps it. Convert it by editing: map its names onto
  the user's by hand, as in step 5, and check it with `anfra validate`.

## Related skills
* [](../anfra-lookup-values/): list the user's values for a field.
* [](../anfra-aml/): add a dimension the apps need.
* [](../anfra-build-data-app/): change an installed app.
* [](../anfra-author-template/): make a template of the user's own, or release one.
* `anfra template add --help` and `anfra template remove --help`: every flag.
