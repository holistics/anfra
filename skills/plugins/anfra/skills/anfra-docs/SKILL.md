---
name: anfra-docs
description: Look up the anfra and AMQL docs with `anfra docs` — concepts, guides and reference for AML, AQL, modeling patterns, joins, the anfra CLI, the SDK, Data Apps and the semantic catalog. Use when the other anfra skills don't cover what you need, or to check how something in anfra or AMQL works rather than guessing.
---

# anfra and AMQL docs

`anfra docs` looks up the docs built into this anfra, at its version. Use it instead of the
websites, which describe the latest version.

```sh
anfra docs read running_total ERR-104 Dataset.models              # by the name of a function, an error code or an AML type
anfra docs search "running total by month" "cumulative sum"       # the sections that best match, from each source
anfra docs read amql:/aql/cookbook/cumulative-metrics             # a page, by its id
anfra docs read anfra:/sdk/interactions#mapping-a-cross-filter    # a section, by its id
anfra docs outline                                                # every folder, and its pages
anfra docs outline anfra:/sdk/                                    # the folders and pages under one folder
```

1. **If you know the name** of an AQL function, an error code or an AML type, read it by name and
   skip the search. If several things share the name, you get a list that says what each one is.
   If that doesn't answer the question, read the one you need by its id or its whole name.
2. **If you don't know what to search for,** because the topic is new to you, start with
   `anfra docs outline`, with no arguments. It lists every folder and the pages in it, in about
   2,000 tokens, so it shows what the docs cover and the words they use. Read a page that fits, or
   search with those words.
3. **Otherwise search,** with several queries in one call: the name you expect, a paraphrase, and
   a related term. Quote each query. `--sources amql` or `--sources anfra` searches one source.
4. **Read the hits that fit,** by their ids. A hit's id is a section's. Read it alone when it
   answers the question, and the whole page (the id without its `#…`) when you need the context.
5. **When no hit fits, browse with `anfra docs outline`:** every folder first, then a folder's
   pages, then a page's sections.

The docs have two sources:

| Source | Covers |
|---|---|
| `amql:` | AML and AQL: concepts, modeling patterns, joins, reusability, functions, and the error reference |
| `anfra:` | anfra: setup, data sources, the CLI, the SDK and Data Apps, and the semantic catalog |

## If these commands don't find it: search the docs as files

Do this only after a search with other words and a look at the outline both failed, or when you need
what they can't do, such as matching a regular expression across every page. Files find less on the
first try, and reading whole pages costs more tokens.

```sh
anfra docs extract .anfra/docs              # write every page as a markdown file
rg -n "keep_filters: *false" .anfra/docs    # then use your own search and file tools on the folder
```

- **Run `anfra docs extract .anfra/docs` once per session before you search the folder, even if it
  already has docs.** Those may be another version's, because anfra may have been updated since.
  Extracting takes a moment. It writes the docs of the anfra you run now, and removes the older ones.
- **The folder under `.anfra/docs` is the anfra version that the docs describe,** such as
  `.anfra/docs/0.31.0/`, so every path your search finds shows it.
- **A page's file is its id as a path:** `amql:/aql/cookbook/rank` is
  `.anfra/docs/<version>/amql/aql/cookbook/rank.md`. Links in the files are ids too.
- **Keep the folder out of git.** If the repo's `.gitignore` has no `.anfra/docs/` line, add it.

## If this anfra has no docs

If this anfra has no `docs` command, or it fails with `docs_unavailable`, read the websites instead.
Fetch https://amql.org/llms.txt or https://anfra.ai/docs/llms.txt, which list every page, then
fetch a page with `.md` added to its path, such as https://amql.org/docs/aml/concepts.md.
