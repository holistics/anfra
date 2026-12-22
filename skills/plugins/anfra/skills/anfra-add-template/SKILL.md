---
name: anfra-add-template
description: Add an app template to the repo with the user — explain its parts, try it on the template's own data or map its apps onto the user's datasets, then install it with `anfra template add`. Use when the user asks to add, install or try a template (such as "Use the anfra plugin to add <owner>/anfra-templates/ecommerce-overview"), or to map an installed template again, or move one from the template's data onto theirs, with `anfra template map`.
---

# Adding a template

A template is a set of Data Apps, shipped with the modeling and data they run on. The user picks
its parts. With the modeling and data, the apps run on the template's own data as they are. With
the apps alone, each template dataset, field and value the apps use maps onto the user's, and anfra
rewrites the apps once, at install.

anfra's mapper recommends the mapping. Your job is to explain it, settle with the user what it
can't, and pass the result to `anfra template add` as flags.

## Rules

1. **Never edit the apps, their AQL, or `.anfra/templates.yml`.** Every install and change goes
   through `anfra template add` or `map`, so the install can be mapped again and updated later. If
   something can't be mapped with the flags, tell the user; don't fix the app by hand.
2. **Install only once the user confirms.** Before that, run only `--plan`, `anfra query` and
   `anfra query validate`, which change nothing.
3. **Pass every target yourself.** Give a `--dataset` for each template dataset, a `--field` for
   each field and a `--value` for each value the plan lists, the matches you accept included,
   rather than `--yes`, so the command shows the whole mapping the user agreed to. Skip a
   `--value` only when its match is the literal itself. Without a terminal, `add` applies only
   the values its flags give: any other keeps the template's literal, with no error, and its
   filter finds no rows in the user's data.
4. **Don't work around a refusal.** When `add` refuses, such as for a folder that exists or a
   model that clashes, its error says what to do. Don't delete or rename the user's files to get
   an install through.

## 1. Read the plan

```sh
anfra template add <template> --plan --json
```

It changes nothing. `<template>` is `<owner>/<repo>[/<path>]`, with `@<version>` or `#<branch>`
after it if the user names one. anfra reads the template from that repo's own `index.json`, on
GitHub, and downloads the release from the repo's GitHub Releases. If `add` says the repo has no
`index.json`, tell the user: the repo must be public, and its author runs `anfra template index` in
it and commits `index.json` at its root (on that branch, for a `#<branch>`). Don't look for the
template anywhere else.

When the user is writing the template, `<template>` is its folder on disk instead: a path that
starts with `.`, `/` or `~`, such as `../anfra-templates/ecommerce-overview`. anfra reads the
folder as it is, so the user sees their latest edits without releasing anything. The install
records the folder, and `map` reads it again from there. This is a development install: only this
machine has the folder, so teammates who pull the repo can't `map` it. Install a release for them. To write, check or release the template
itself, use [](../anfra-author-template/).

Its result:

| Key | What it holds |
|---|---|
| `parts` | Each file of the apps, the modeling and the data, with its size and whether this selection takes it. Each app taken has `datasets`: the datasets it will list once installed, the only ones it can query |
| `datasets` | Per template dataset the apps use: the user's datasets ranked by how many of its fields they cover, and the one `chosen` |
| `fields` | Per field the apps use: its kind, type, description, the top candidates with a `score` out of 100 and a `reason`, and per value the AQL compares it with, the `match` among the user's values |
| `unmatched` | The fields with no candidate |
| `check_after_install` | Values the apps' filter controls set, which no mapping rewrites |

## 2. Explain it, and ask which way to try it

Tell the user, in business terms, what the template shows and what it would take from their data:
"two apps, an overview of revenue and orders over time and a refunds breakdown. To run on your
data, they need your sales and refunds, with an order date, status, amount and refund reason."
Name the plan's weak spots: unmatched fields and low scores.

Then ask how they want to try it:

- **On the template's own data.** Nothing to map. The modeling, the data and its read-only DuckDB
  file are added at the template's paths:

  ```sh
  anfra template add <template> --modeling --data
  ```

  Suggest this when the repo has no datasets, or the plan matches little.
- **On their data.** Map the apps onto their datasets: steps 3 to 5.

A template with no modeling in its `parts`, such as a metric catalog, has nothing to map: its apps
build their queries from whatever datasets they are given. Ask the user which of their datasets
the apps may use, since an app can query only the datasets its
`<meta name="anfra-datasets">` lists. Then install with those, or with every dataset the repo has
now:

```sh
anfra template add <template> --datasets sales,finance
anfra template add <template> --datasets all
```

Without `--datasets`, or a `--mapping` file's `listed`, `add` refuses outside a terminal. `all`
writes out today's datasets: one added later isn't listed until `anfra template map <install>
--datasets all`, which `anfra validate` hints at.

## 3. Pick a dataset for each template dataset

Each template dataset needs a dataset of the user's. Start from `chosen`, and show its coverage
("`ecommerce` → `sales`: 4 of 4 fields"). Several template datasets may map onto the same user
dataset. When the user picks another, plan again with their picks, since the field candidates
depend on them:

```sh
anfra template add <template> --plan --json --dataset ecommerce=sales --dataset ecommerce_refunds=refunds
```

## 4. Settle the fields and values

Each field maps once for the whole install, keyed as the plan names it: `model.field` or a bare
dataset-level name such as `revenue`.

- **A strong match** (a score of 50 or more, with a reason that fits): take it, and list it for
  the user to glance over.
- **A weak match** (under 50), or one whose reason doesn't fit the field's description: show the
  user the candidates, and ask.
- **A missing field:** propose an AQL expression from the user's fields, such as
  `net_revenue / orders_count` for an average order value. Check it in each user dataset the
  field's template datasets map to, then show it to the user:

  ```sh
  anfra query validate --dataset sales 'net_revenue / orders_count'
  ```

  If nothing in their data stands for the field, say so. The install can't leave it out.
- **Values:** check each `match` against what the literal means, since a match can be wrong:
  `completed` matched to `cancelled` is. List the user's values with [](../anfra-lookup-values/)
  and ask when no value fits. Each value you settle, a match you accept as much as one you
  correct, becomes a `--value field:literal=yours` at install.

When you pick a target other than the plan's for a field with values, plan again with its
`--field`, so its values are matched among the new target's.

## 5. Confirm, then install

Show the user the whole mapping, and the command. Once they confirm, run it:

```sh
anfra template add <template> \
  --dataset ecommerce=sales \
  --dataset ecommerce_refunds=refunds \
  --field revenue=net_revenue \
  --field ecommerce_orders.created_at=orders.placed_at \
  --field 'aov=net_revenue / orders_count' \
  --value ecommerce_orders.status:completed=delivered \
  --value ecommerce_orders.status:pending=awaiting_payment
```

The apps go into `apps/<folder>/`, the template's folder name, such as `apps/ecommerce-overview/`.
Add `--apps overview.html,…` if the user wants only some apps, and `--into apps/<folder>` to
install in another folder, which a second install of the same template needs. Quote a target that
has spaces. The result's `install` is the install's name, by which `map` and `remove` name it:
the template's folder name, then `-2`, `-3` for further installs of it.

## 6. Check the result with the user

- **Key totals.** Run a few of the mapped metrics over a recent period with
  [](../anfra-run-aql/), and show them: "Last 30 days: revenue $1.2M, orders 8,400, AOV $143.
  Look right?" A number the user doesn't recognise points to a wrong target.
- **Filter controls.** Name each `check_after_install` value: the app, the field, and the value
  its filter sets, such as "the overview's status filter starts at `pending`". Say whether the
  user's data has it. Changing the app is a separate request: [](../anfra-build-data-app/).
- **Open the apps** with `anfra serve`.

## Mapping again, or moving onto the user's data

`anfra template map <install>` takes the same part and mapping flags as `add`, and `--plan`.
`<install>` is the install's name, or, when only one install has it, the template or the folder
its apps are in (`apps/ecommerce-overview`). Follow the same steps, starting from the recorded
mapping:

- **To change a mapping:** plan with `map <install> --plan --json`, settle the change, then run
  `map` with the flags.
- **To change the datasets an apps-only template's apps may use:** run
  `map <install> --datasets <names>`, or `--datasets all` after the user adds a dataset.
- **To move a template tried on its own data onto the user's:** plan with
  `map <install> --apps all --plan --json`, map as in steps 3 to 5, then run `map` with
  `--apps all` and the mapping flags. The modeling and data it no longer needs are removed,
  unless the user edited them or another install uses them.

`map` keeps the user's edits to the apps, merged as `anfra pull` merges. If it reports conflicts,
resolve them as [](../anfra-publish/) describes.

## Installed files the user moves

Each installed app carries `<meta name="anfra-template" content="<install>/apps/<file>">`, and
`<meta name="anfra-datasets">`, the datasets it may query, which `add` and `map` write: the user's
datasets its template datasets were mapped onto, or those picked for an apps-only template. The user
may rename, move or edit an installed app, model or dataset, and delete an app they don't want:
`add`, `map` and `remove` find each file again, by the app's meta, a model's or dataset's name, or
the data's data source, and update the paths in `.anfra/templates.yml`; `anfra validate` only
reports the moves. `map`
doesn't bring a deleted app back unless `--apps` names it. Never remove the meta. When a command
warns that two files carry the same meta, the user copied an app: ask which is the install's, and
delete the meta of the other. When it warns that a model or dataset is found nowhere, it was
renamed, and the next `map` stops tracking it.

## Related skills
* [](../anfra-lookup-values/) — list the user's values for a field.
* [](../anfra-validate-aql/) — check a proposed expression.
* [](../anfra-build-data-app/) — change an installed app, once the user asks.
* [](../anfra-author-template/) — make a template of the user's own, or release one.
* `anfra template add --help` and `anfra template map --help` — every flag.
