# `anfra docs`

`anfra docs` gives a coding agent the anfra, AML and AQL docs from the anfra it's already using, at the version that anfra was built with. An agent lists what exists, searches it, and reads only the sections it needs. It works offline, needs no repo and no sidecar, and works the same at the CLI, over HTTP and over MCP. When that isn't enough, [`anfra docs extract`](#extracting-the-docs) writes the docs as files, for an agent to search with its own tools.

This doc covers what the commands do, where the docs come from, and how they're indexed and searched.

## What it is for

- **One place to look.** The docs are on two websites, [anfra.ai/docs](https://anfra.ai/docs) and [amql.org/docs](https://amql.org/docs). An agent that doesn't know they exist guesses instead.
- **Docs that don't run ahead of anfra.** The websites describe the latest version. An agent that learns a new function there may write a query that the user's anfra rejects.
- **Few tokens per lookup.** Fetching a page costs the whole page. A search and a section or two cost about 1,000 to 3,000 tokens.
- **No silent wrong answers.** A lookup never guesses which page was meant, and every text says which page it came from.

Not for:

- **Searching the repo's data.** `anfra search` finds datasets, models and fields. `anfra docs search` finds docs.
- **Docs of another version,** or docs fetched while anfra runs. The docs change only with anfra.

## The commands

| Command | Returns | Op |
|---|---|---|
| `anfra docs outline [<id or name>...]` | What exists, without its text: every folder with its pages, the pages under one folder, or the sections of a page | `core.docs.outline` |
| `anfra docs search <query>...` | The sections that best match, from each source, with their ids and a snippet | `core.docs.search` |
| `anfra docs read <id or name>...` | Pages or sections, as markdown | `core.docs.read` |

| `anfra docs extract <folder>` | Every page as a markdown file in a folder ([below](#extracting-the-docs)) | None: CLI-only |

The first three are core commands ([commands and API](commands-and-api.md)), in `internal/command/docs`. `--help` and the API contract list their arguments.

An agent uses them like this:

```mermaid
flowchart LR
    Need["The agent needs to know<br/>how something works"] --> Q{"Does it know the<br/>page or the name?"}
    Q -- yes --> R["docs read"]
    Q -- no --> S["docs search<br/>a name, a paraphrase,<br/>a related term"]
    S --> H{"Does a hit fit?"}
    H -- yes --> R
    H -- no --> B["docs outline"]
    B --> R
```

- **Several queries in one search.** A section that one phrasing misses is often found by another, and the agent is better at rephrasing than a built-in synonym list would be. The help, the MCP instructions and the `AGENTS.md` block all ask for several.
- **`outline` is for when search misses, or when the agent doesn't know what to search for.** It shows what exists, under names the agent didn't think of. All the folders and pages take about 2,000 tokens. The `anfra-docs` skill tells an agent new to a topic to start there. It names the command rather than holding a copy of its output, because skills are updated apart from anfra, and a copy would list another version's pages.

### How agents find the commands

Each place where an agent already looks names them:

- **The `AGENTS.md` block** in the user's repo ([agent setup](agent-setup.md#agentsmd)).
- **The skills.** `anfra-docs` says how to look things up, and `anfra-build-data-app` names the pages it needs.
- **The MCP server's instructions,** for an agent without the skills. They name the three tools, and list the docs' sources with the releases they were built from.

### Ids and names

Every page, section and folder has an id:

```
<source>:<path>[#<anchor>]

amql:/reference/aql/functions/time/running_total#definition
anfra:/data-apps/interactions
amql:/aql/cookbook/                        a folder's id ends with /
```

- **The source is a website.** `amql:` is amql.org/docs, and `anfra:` is anfra.ai/docs. An id names the website and not the repo, so a page keeps its id if it moves to another repo.
- **The path is the page's path under `/docs`,** in lowercase.
- **The anchor is a section's.** `#top` is a page's text before its first section. A section too long for one chunk goes on in `#<anchor>~2`, `#<anchor>~3` and so on.
- **Links in the docs' text are ids too,** so an agent can pass one to `read`.

`outline` and `read` also take a **name**: an AQL function (`running_total`), an error code (`ERR-104`), an AML type (`Dataset`) or one of its fields (`Dataset.models`). Case doesn't matter. A field's name works without its type too: `models` for `Dataset.models`. A name never contains `:`, so it can't be mistaken for an id.

### Resolving an id or a name

`read` and `outline` try these in order, and stop at the first that finds something (`internal/docs/resolve.go`):

1. **The exact id.** The anchor of a heading inside a longer section finds that section.
2. **A name,** for an argument without a source: a whole name, or else the last part of one, such as `models`. If several pages or sections share it, the answer is `ambiguous` and lists them all.
3. **A page's old path,** from its website's redirects.
4. **Candidates:** up to 5 pages or names that resemble what was asked. Their last part or title is the same, or within 2 edits of it. The answer is `ambiguous`, even when there's only one candidate, because the agent should see that it asked for something else.
5. **Otherwise `not_found`,** with what to try next.

```
$ anfra docs read amql:/reference/aql/functions/rank
amql:/reference/aql/functions/rank isn't a page. It may mean one of these candidates. Read the one you need with: anfra docs read <id>...
- amql:/reference/aql/functions/window/ranking/rank: rank
- amql:/aql/cookbook/rank: Ranking
```

Things may share a name. The list gives each one's whole name, its id and what it is, so that an agent can choose without reading them all, and sometimes needs to read none. What it is comes from the field's row in its type's table, or else the page's description, or the section's page and headings. When two whole names are the same, only their ids tell them apart, so the list asks for an id.

```
$ anfra docs read format
format names 3 things. Read the one you need with: anfra docs read <id or name>...
- Dimension.format (field, amql:/reference/aml/objects/model/field#parameter-definition): Display format for the dimension's value. See Number Format and Date Format.
- Measure.format (field, amql:/reference/aml/objects/model/field#parameter-definition-1): Display format for the measure's value. See Number Format and Date Format.
- Metric.format (field, amql:/reference/aml/objects/metric#parameter-definition): Display format for the metric's value. See Number Format and Date Format.
```

The list leaves out each page's outline, which made it up to 4 times as long and rarely showed which page to choose. A name takes no source, as in `amql:filter`, because an id already says it.

One bad id doesn't lose the others: `read` returns an answer for each. The command exits non-zero when any id was `not_found`. `ambiguous` isn't a failure, because the agent picks a candidate and goes on.

### Output

The docs commands print markdown by default, where other core commands print YAML. Most of what they return is markdown already, and YAML would have to indent every line of it. In a test, agents were as accurate with markdown as with YAML or JSON, for 11% fewer tokens. `--yaml` and `--json` print the structured result. Over MCP, a result carries both: the markdown as its text, and the JSON as its structured content.

```
$ anfra docs search running_total --source amql --limit 1
## amql
- amql:/reference/aql/functions/time/running_total#definition: running_total › Definition
  running_total(measure) running_total(measure, running_dimension, ...) …

Read any hit with: anfra docs read <id>...
```

`read` puts each page or section between `<doc id="…" title="…" url="…">` and `</doc>`, so that its end is clear whatever headings it holds. The `url` is the page on its website, for a person to open. It has an anchor only if the website has that heading.

An anfra built without its docs fails all three commands with `docs_unavailable`.

## Extracting the docs

`anfra docs extract .anfra/docs` writes every page as a markdown file to a folder named after the version, such as `.anfra/docs/0.31.0/`, for an agent to search with `rg` and its file reader. It's a fallback: in a test, those found less on the first try than `docs search`, and cost more tokens ([alternatives considered](#alternatives-considered)). So only the `anfra-docs` skill names it, for when search and the outline have both failed. The code is `internal/docs/extract.go`, and `cmd/anfra/docs.go` for the command.

It's a CLI-only command, because it writes to this machine's disk, which a server must not do for its callers. It writes this anfra's own docs, whichever version of `anfra serve` is running.

A page's file is its id as a path: `amql:/aql/cookbook/rank` is `amql/aql/cookbook/rank.md`. Its frontmatter has the page's id, title, description and URL. The links in the text stay ids, which `docs read` takes.

### Which version the files describe

The commands above can't serve another version's docs, but files stay on disk when anfra is updated. Two things keep an agent from trusting old ones:

- **Extracting again is always right, so nobody compares versions.** Each run writes the docs of the anfra that runs, in under 0.1 s, and removes the other versions' docs that it wrote to the folder. The skill, the folder's `AGENTS.md` and the command's own hint all say to run it before the docs are searched in a new session.
- **The version is in the path.** Every line that `rg` finds shows it, even to an agent that opens no file. A path from an older version fails, instead of opening another version's page. The path to search stays `.anfra/docs`, which holds one version, so the skill can name it.

Each version's folder has an `AGENTS.md`, which gives the version, how to refresh the docs, and how an id maps to a file. It has that name because some agents read a folder's `AGENTS.md` by themselves, but nothing depends on that. By their docs on 2026-12-30, Claude Code does so only when it opens a file there, and by default only in a repo with no `CLAUDE.md`. Codex reads only those from the project's root down to its working directory.

The command's result gives the version it wrote, and the ones it removed (`removed`).

anfra doesn't check extracted folders on its other commands, or refresh them in `anfra update`. A folder can be anywhere, so anfra would have to keep a list of them, for a fallback that few sessions use.

Other tools that put docs on disk for agents, checked on 2026-12-30, don't ask the agent to compare versions either:

- **[Extension.js](https://extension.js.org/docs/commands/docs)** is the closest. `extension docs` stamps its folder with the CLI's version, swaps the whole folder, and refuses one without its stamp. It skips the work when the version is the same and the copy is recent. anfra always writes, because it's as quick as checking, and it also repairs a folder that someone edited.
- **[opensrc](https://github.com/vercel-labs/opensrc)** puts the version in the folder's name. Old versions stay beside the new one, where a search of the parent folder finds both. anfra names its folder the same way, and removes the old ones.
- **[Next.js](https://nextjs.org/docs/app/guides/ai-agents)** ships its docs inside the installed package, so an upgrade replaces them. anfra is one binary, with no such folder.

### What it won't replace

It replaces or removes only a version's folder that it wrote, which has `anfra_version` in its `AGENTS.md`'s frontmatter. When `<folder>/<version>` holds anything else, it fails with `precondition_failed`. It leaves everything else in the folder as it is, including a version's folder that someone renamed to keep.

Each version's folder is written under another name, then renamed into its place, so a search never reads half of it. A lock file, `.anfra-extract.lock`, has agents that share a repo extract one at a time.

The folder doesn't ignore itself with a `.gitignore` of `*`, as `.anfra/publish/` does. Search tools follow that file too: ripgrep, and the `grep` that Claude Code gives its agent, found nothing in such a folder, without an error. They do search a folder that the repo's own `.gitignore` names, when they're given its path. So `anfra init` adds `.anfra/docs/` there, and the skill has the agent add it in an older repo.

## Where the docs come from

The docs are written in the websites' repos, holistics/amql-landing and holistics/anfra-docs. Each repo exports its docs as a **bundle**, and releases it on every merge that changes them. anfra pins one release of each, and builds the docs from the two:

```mermaid
flowchart LR
    AL["amql-landing's release<br/>amql-guides.tar.gz"] --> M["manifest.yml<br/>docs: pins a release of each"]
    AD["anfra-docs' release<br/>anfra-docs.tar.gz"] --> M
    M --> S["scripts/docs.sh<br/>downloads them"]
    S --> B["scripts/docs-corpus<br/>checks, cuts into chunks, indexes"]
    B --> A["docs.gob.gz"]
    A -- "release" --> E["embedded in the binary"]
    A -- "source build" --> D["read from .docs/"]
```

Each repo does its own export, because only it knows its website's components. anfra reads plain markdown, and knows nothing about either website.

How the pins move is in [releases](release.md#the-docs-pins). Building the docs in a checkout, and trying a docs change before it's released, are in [DEVELOPMENT.md](../../DEVELOPMENT.md#the-docs).

### What a bundle holds

| File | Holds |
|---|---|
| `bundle.json` | The format's version, the bundle's name and source, the paths it owns (`mounts`), and its release and commit |
| `folders.json` | Each folder's path, title and description |
| `pages/**/*.md` | The pages: frontmatter, then markdown with no JSX. A page's path in `pages/` is its path in its id |
| `docs-report.json` | The pages the export left out, each with why, and the export's warnings |

A page's frontmatter has its `title`, `description`, `web_url` and `web_anchors` (the headings on the website), and may have `keywords` and `aliases` (its old paths). The export leaves out drafts and pages meant only for people, so a bundle that holds one is refused.

A change to the format gets a new `format` number. A build refuses a number it doesn't know, so anfra has to release support for a new format before a docs repo starts writing it.

### What the build checks

`scripts/docs-corpus` fails, and writes nothing, when:

- it can't read a bundle, or a bundle isn't the one it should be;
- two pages have the same id, or two bundles of a source own the same path;
- two headings of a page have the same anchor;
- a link points to a page that doesn't exist, or to a page's old path.

A link to a heading that doesn't exist is only a warning, because the page it opens is still the right one. The build lists every page and warning in `.docs/docs-report.json`, and writes what it built in a form a person can read, `.docs/corpus.json`.

### The names

The build makes the table of names from the docs themselves (`scripts/docs-corpus/names.go`):

- **Functions** are the pages under `amql:/reference/aql/functions/`. On a page that holds many functions, they're its `h3`s.
- **Error codes** are the headings of the error reference.
- **AML types** are listed by hand in `amlTypes`, because no folder holds only them. Their fields come from the parameter table on each type's page. The build warns when a listed type's page is gone.

## The index

### Chunks

A **chunk** is what search ranks and what a section's id reads. The build cuts each page into chunks (`internal/docs/chunk.go`):

1. The text before the first `h2` is `#top`, and each `h2` section is a chunk.
2. A section over about 600 tokens is cut at its `h3`s. So each function on a page of many is a chunk of its own, and reading one costs about 100 tokens instead of 1,100.
3. A chunk still over about 1,200 tokens is split at the best place before that size, and never inside a code block.
4. A heading with no text of its own joins the chunk after it, and so does a very short introduction. On their own, they'd be hits with nothing to read.

Chunks don't overlap, because an agent would read the overlap twice. The docs of 23 December 2026 are 254 pages in 1,490 chunks. The median chunk is about 156 tokens.

### SQLite FTS5

The index is a SQLite database with one FTS5 table, which has a row per chunk. SQLite is linked into anfra already, and FTS5 brings the ranking, the tokenizer, the stemmer and the snippets.

Every row carries its page's title, description, keywords and path, so that a chunk doesn't lose its page's context. A match counts by where it is:

| Column | Holds | Weight |
|---|---|---|
| `title` | The page's title | 4 |
| `headings` | The chunk's headings | 3 |
| `about` | The page's description and keywords | 3 |
| `path` | The page's path | 1.5 |
| `prose` | The chunk's text, without markup or link targets | 1 |
| `code` | The chunk's code blocks | 1 |

The tokenizer, `porter unicode61`, ignores case and diacritics, and matches `totals` with `total`. It splits at `_`, `-` and `.`, so `running_total` is two words next to each other. A second table, `words`, has every word before stemming, for [typos](#ranking).

### The asset

The pages, their chunks, the names and the index are in one file, `docs.gob.gz`: Go's `gob` encoding, gzipped. The code that writes it and the code that reads it are always from the same commit, so it needs no format version and no migration. The same bundles always give the same bytes.

- **A release embeds it** (the `embed_docs` build tag, `internal/docs/embed_release.go`), and doesn't build without it. The code that only builds the docs, with its markdown parser, is left out of a release.
- **A build from source reads it** from `.docs/` in the checkout, or from the file that `ANFRA_DOCS_ASSET` names.

The first docs command in a process loads the asset, in about 18 ms, and `anfra serve` keeps it loaded. SQLite opens the index from memory, as a read-only file. Nothing is written to disk, and any number of searches run at once. The asset is 1.2 MB of a release.

## Search

### Ranking

For each query (`internal/docs/query.go`, `search.go`):

- **Any word may match.** Requiring every word fails the sentences that agents write. Sections that match more words, and rarer ones, rank higher (BM25).
- **A name is a phrase.** `running_total` matches only where the two words are next to each other.
- **`"…"` must appear, and `-word` must not.** anfra reads this syntax itself, and passes FTS5 only quoted words, so no query can be a syntax error.
- **Common words are left out,** such as `the` and `by`, unless the query has no others. `where` and `in` are AQL functions, so they can be searched for on their own.
- **A typo is corrected.** A word of 4 letters or more that isn't in the docs is replaced by up to 3 that are, within 1 edit, or 2 for a word of 8 letters or more. Words in quotes are left as they are.
- **The exact title of a page, or the exact text of an `h3`, doubles the score.** So `rank` finds the page on `rank` before `dense_rank`.

Then, for the whole search:

1. **The queries' rankings are merged** by reciprocal rank, with the first query counting double. A section that several queries found rises above one that only one found.
2. **A query that is exactly a name puts its section first,** whatever the other queries found. An agent that gives a name wants what it names.
3. **The hits are grouped by source,** with at most 3 per source (`--limit`) and 2 per page.

### Snippets

A snippet is about 200 characters around the words that matched, from FTS5's `snippet()`. It comes from the prose, or from the code when only the code matched. When a query is exactly a function's name, the snippet is the function's syntax instead, which is usually what the agent wants to know.

### Checking that search works

`make ci-docs` runs two tests on the docs that `manifest.yml` pins, and so does CI's `docs` job:

- **`TestNames`** checks every name. A search for it must put its section first, and `read` must find it.
- **`TestQuerySet`** runs queries that an agent might write, each with the pages that should answer it (`internal/docs/testdata/queries.yml`). It counts a query as found when one of those pages is in the first 3. Each kind of query has a floor a little below its score, so a docs release that moves a query or two passes, and one that breaks search doesn't. The file is edited by hand, and leaves names to `TestNames`.

| Kind | Example | Found | Floor |
|---|---|---|---|
| An error's message, pasted | `Field not found in model` | 0.88 (35 of 40) | 0.80 |
| An AML or AQL page, in other words | `Running total / cumulative metric over time.` | 0.53 (17 of 32) | 0.50 |
| A question about someone's data | `Top 3 most expensive products` | 0.57 (27 of 47) | 0.50 |
| A question about anfra itself | `download the results as CSV` | 0.75 (15 of 20) | 0.65 |

Keyword search is good at names and weak at vague questions. That's why agents are asked for several phrasings, and why `outline` exists. The two low scores are what to look at before adding embeddings.

## Alternatives considered

| Alternative | Why not |
|---|---|
| Point agents at the websites | They describe the latest version, need a network, and return whole pages. |
| Write the docs into the repo, for `rg`, as the main way to look things up | In a test, an agent's first try found less, above all for vague questions (0.30 against 0.60), and a lookup cost 1.4 to 4.5 times the tokens. The files also go out of date when anfra is updated. [`docs extract`](#extracting-the-docs) does it as a fallback. |
| A command per kind, such as `docs function` | Every command is also an MCP tool, whose description every session pays for. The agent would have to know the kind, too: `where` is a function and a common word. |
| A separate command for the catalog | The folders, a folder's pages and a page's sections are one idea at three depths. `outline` picks the depth from its argument. |
| Fuse.js, a fuzzy matcher | It found less (0.90 against 0.98 on exact names, 0.20 against 0.50 on vague questions), and was about 500 times slower. |
| An index written in Go | It was built, and ranked the same. It searched faster, but a search takes well under a millisecond either way, and anfra would own a tokenizer, a stemmer, scoring and snippets. |
| Bleve, a search library for Go | It found the least, adds 12.9 MB to the binary, and has to build its index at startup. |
| Embeddings, or a reranking model | They need a model in the binary, or a key and a network. The query set will show whether they're worth it. |
| Chunks of a fixed size | They mix sections, so an agent reads about twice as much, and error codes lose the first place. |

## Limits

- **A platform that embeds the engine has no docs.** It takes anfra as a Go module, and the asset is in releases, not in the module. The docs ops fail there with `docs_unavailable`.
- **The AQL reference isn't tied to the compiler.** It comes from the pinned amql-landing release, and anfra-node has a pin of its own. Moving one pin without the other can leave docs for a function the compiler doesn't have yet. The build refuses pages that say which version they need (`requires`), because it can't apply that yet.
- **A diagnostic doesn't name its doc.** anfra-node returns an error's message without its code, so an agent finds the code in the message or searches for the text.
- **`read` finds only the names in the docs.** A function without a page isn't found, and a new AML type has to be added to `amlTypes`.
