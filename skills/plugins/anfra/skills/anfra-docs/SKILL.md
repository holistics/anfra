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
   skip the search.
2. **Otherwise search,** with several queries in one call: the name you expect, a paraphrase, and
   a related term. Quote each query. `--sources amql` or `--sources anfra` searches one source.
3. **Read the hits that fit,** by their ids. A hit's id is a section's. Read it alone when it
   answers the question, and the whole page (the id without its `#…`) when you need the context.
4. **When no hit fits, browse with `anfra docs outline`:** every folder first, then a folder's
   pages, then a page's sections.

The docs have two sources:

| Source | Covers |
|---|---|
| `amql:` | AML and AQL: concepts, modeling patterns, joins, reusability, functions, and the error reference |
| `anfra:` | anfra: setup, data sources, the CLI, the SDK and Data Apps, and the semantic catalog |

If this anfra has no `docs` command, or it fails with `docs_unavailable`, read the websites instead.
Fetch https://amql.org/llms.txt or https://anfra.ai/docs/llms.txt, which list every page, then
fetch a page with `.md` added to its path, such as https://amql.org/docs/aml/concepts.md.
