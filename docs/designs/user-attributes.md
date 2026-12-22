# User attributes

> Status: 2026-12-21. Proposal, nothing built. It depends on anfra-node applying a dataset's `permission` rules, which it doesn't yet ([what it depends on](#what-it-depends-on)).

A user attribute is a value about whoever runs a query, such as their region or their vendor id. A repo's data rules are written against attribute names: a dataset's `permission` blocks (`operator: 'matches_user_attribute'`), and `H.current_user.<name>` in AQL. The values come from who is asking.

anfra has one user today, the repo's owner, whose queries are ungoverned: no rule applies and raw SQL runs. This design gives anfra a way to know attribute values, for three kinds of user:

- **An author** checks how their Data Apps and queries look to someone else, by running them with that person's attributes: `anfra query --user-attributes.of emea_manager`. That's like impersonating them, with attributes only.
- **An operator** serves anfra as a service behind their own platform or proxy, which knows who is calling. The proxy says whose attributes apply in a header that anfra trusts.
- **A platform embedding the engine** already passes `engine.Governed(attrs)` from its own users ([engine](engine.md#what-the-engine-refuses-to-do)). It takes the repo's declarations from this design, and nothing else.

The last two cases test the design, so each has its own section: [behind a proxy](#behind-a-proxy) and [in a platform](#in-a-platform-embedding-the-engine).

## The files

```yaml
# .anfra/user_attributes.yml: committed
attributes:
  region:    { type: text }
  vendor_id: { type: number }
users:
  emea_manager:
    region: EMEA
  apac_vendor:
    region: [APAC, ANZ]
    vendor_id: ${TEST_VENDOR_ID|fromjson}
  admin:
    region: { all: true }
```

- **`attributes`** declares each attribute's name and semantic type (`text`, `number`, `truefalse`, `date`, `datetime`). The compiler needs a type for each value, and a declared name lets `anfra validate` catch a typo in a rule or in a user.
- **`users`** names sets of values, each usually after a real user or a role. A value is one value, a list, or `{ all: true }`, which matches every row (amql's `__ALL__`).
- **There is no default user.** A query run without one is the owner's, ungoverned, as today ([without a user](#without-a-user)).
- **A user has only the attributes it lists.** A rule that reads an attribute the user lacks refuses the query, so a gap shows up instead of being filled from somewhere else.

### `user_attributes.local.yml`

`.anfra/user_attributes.local.yml` has the same shape, and is the member's own: git-ignored and never published. It's for users whose values shouldn't be committed, such as real people's emails.

- It's laid over the shared file key by key, as `config.local.yml` is over `config.yml`. It can add users, and add or change one attribute of a shared user.
- It can declare attributes of its own. Declaring a shared attribute with another type is an error.
- `anfra init` adds it to `.gitignore`. A repo set up before this has no such line, so anything that writes the file for the member, such as [pulling from the org](#pulling-from-the-org), adds it first.

Whether `user_attributes.yml` is published, and what an org would do with it, is [open](#publishing).

### Environment variables in values

A value may refer to an environment variable, with the syntax, `.env` lookup and `|fromjson` filter of `data_sources.yml` ([environment variables in data sources](data-sources-env.md)). A reference is resolved only for the user being used, so an unset variable of another user breaks nothing. The process that reads the files resolves it: the CLI for a command it runs itself, the server for a request.

## Running as a user

### In the CLI

The commands that read data take `--user-attributes`, in the same format as `anfra serve`'s header ([below](#in-anfra-serve-the-header)): a user from the files (`of`), or the values themselves (`values`). As with any object-valued flag, it's given whole as JSON, or by its fields' paths ([one name per field](commands-and-api.md#one-name-per-field)):

```sh
anfra query --user-attributes.of emea_manager 'explore { ... }'
anfra query --user-attributes.values '{"region":["EMEA"],"vendor_id":42}' 'explore { ... }'
anfra query --user-attributes '{"of":"emea_manager"}' 'explore { ... }'
```

- **It's the CLI's flag, not the op's.** Which user a query runs as isn't part of a command's input (below), so the flag is added by the CLI to the commands that read data, following the naming and parsing rules of the op's own flags, and isn't in their schema.
- **The path stops at `values`.** Its keys are each repo's declarations, not a fixed schema, so there is no `--user-attributes.values.region`.
- **`of` is the form to prefer.** Values typed as arguments stay in shell history and agents' transcripts, and some, such as emails, are personal data.

**Running as a user governs the query.** It reaches the data only through the semantic layer, with the rules evaluated against the user's values (`Governed(attrs)`). Raw SQL is refused, a SQL query and a SQL passthrough function alike, since no rule can be applied to it. The flag's help says so, because its name mentions only attributes.

**Not in a query's `input`.** Which user a query runs as is never part of `input`, so a replayed `input` can't change it ([a query's input](query-input.md#what-it-holds)). It's chosen around the command, which is also why a platform's API, which contains the core API unchanged, needs nothing new: a platform picks its users its own way.

### Without a user

The owner's queries stay ungoverned. `H.current_user.region` then has no value, so a query that reads it fails. The error says how to choose a user:

```text
Error: this query reads the user attribute "region", but no user was chosen, so it has no value.
Help: run it as a user from .anfra/user_attributes.yml with --user-attributes.of <user>. Its users: emea_manager, apac_vendor, admin.
```

A dataset's `permission` blocks don't apply to an ungoverned query, as today.

### In `anfra serve`: the header

`anfra serve` learns whose attributes apply from a header on each request. The operator turns it on by naming it, and there is no default name, so whoever turns it on decides what it's called and who may set it:

```sh
anfra serve --user-attributes-header X-Acme-User-Attributes
```

The header holds JSON, with exactly one of two keys:

```http
X-Acme-User-Attributes: {"of":"emea_manager"}
X-Acme-User-Attributes: {"values":{"region":["EMEA"],"vendor_id":42}}
```

| Key | Means | Suits |
|---|---|---|
| `of` | A user from the repo's files, resolved by the server | An author, an agent, the CLI, a proxy with a few fixed roles |
| `values` | The values themselves | A proxy whose platform has many users, which it won't keep in a file |

The rules:

- **Once on, the header is required.** A request without it is refused, never run as the owner or with no attributes. So every request the server answers is governed, and raw SQL is refused on it, with or without `--restrict-to`. `--restrict-to` keeps its other limits: no writes, and only some datasets.
- **Exactly one key.** Both, neither, an unknown key, JSON that can't be read, or an `of` naming a user the files don't have refuses the request.
- **Values are checked against the repo's declarations.** An undeclared attribute, or a value of the wrong type, refuses the request. A platform's attributes get the same check ([in a platform](#in-a-platform-embedding-the-engine)).
- **`anfra serve` takes no user of its own.** It has no `--user-attributes`: every request says whose attributes apply.
- **Without the flag,** the server is as today: ungoverned, or under `--restrict-to` governed with no attributes. It ignores any such header, since it has no name to look for.

An author who wants every request on their server governed, to see their Data Apps as their readers would, runs `serve` with the header on, and sends it:

- **An agent over MCP:** most MCP clients take fixed headers in the server's config, so a session runs as one user: `{"of":"emea_manager"}`.
- **A Data App's page:** a page can't add a header to its own loading, but the SDK makes the page's API calls, so it can add the header to them. The server gives the page the header's name with its other settings, and a picker in the page chooses the user ([order](#order), later).
- **The CLI:** forwards with `{"of": …}` (below).

To share Data Apps with a team who should all see one region's rows, put a proxy in front that sets `{"of":"emea_team"}` on every request.

### The CLI beside a running server

A command forwarded to `anfra serve` runs there ([CLI and warm server](cli-vs-warm-server.md)). The server records the header's name in its runtime file (`serve.json`, under `config`, beside `restrict_to`), and the CLI forwards like this:

| The server | The CLI with `--user-attributes` | The CLI without it |
|---|---|---|
| Has the header on | Forwards, with the flag's value in the header | Runs the command itself, since the server would refuse it |
| Has it off | Runs the command itself, since the server can't run as a user | Forwards, as today |
| Has `--restrict-to` | Runs the command itself, as today | Runs the command itself, as today |

The CLI forwards `--user-attributes` as it was given, `of` or `values`, for the server to check. A `${VAR}` in a forwarded user's values is resolved by the server, from its environment and `.env`, as `data_sources.yml`'s are.

## Behind a proxy

An operator serves anfra as a service behind their own platform, which knows who is calling:

```sh
anfra serve --restrict-to using-datasets --addr 10.0.0.5:8080 \
  --user-attributes-header X-Acme-User-Attributes
```

The proxy sets the header on every request it forwards: `{"values": …}` from its own user, or `{"of": …}` for a role the repo's files define. Every request reaching `serve` carries it, the Data Apps' pages, the API and MCP alike, since they all go through the proxy. An export's link is a bearer link, so downloading it needs no header ([exports](exports.md)).

### What the operator must do

anfra trusts the header because the operator says it can. That holds only if:

- anfra is reachable from the proxy alone, on a private address or network.
- the proxy removes the header from every incoming request, and sets it itself.

anfra can't check either. `serve --help` and the usage docs say so, beside the flag. They also say that `{"of": …}` reaches every user in the repo's files, test users included, such as an `admin` with `{ all: true }`. That's no wider than the proxy's own trust, which could send those values directly, but an operator might not expect a test user to work in production. A header signed by the proxy (a JWT and its key) would remove the second condition, and is [open](#open).

`serve` with the header is the smallest platform: its identity is a header. The header's values become `engine.Attributes`, checked as a platform's are, so both go through one path.

## In a platform embedding the engine

A platform, such as anfra Cloud, runs the engine in its own server and has its own users. It passes each call's attributes in the invocation, as now:

```go
inv := engine.Invocation{
	Repo:      repo,
	TenantID:  orgID,
	DataPerms: engine.Governed(engine.Attributes{
		"region":    []string{"EMEA"},
		"vendor_id": 42,
		"country":   engine.AllValues(), // new: matches every row
	}),
}
```

What it takes from this design, and what it doesn't:

| | A platform |
|---|---|
| Where values come from | Its own users, such as anfra Cloud's access control. Never the repo's files or anfra's environment. |
| Which user | Its own decision, per call. The engine never sees a name, only the attributes. |
| The repo's declarations | The engine checks the attributes against them, and gives the platform the list. How they reach a platform's repo is [open](#publishing). |
| The repo's `users` | Not used by the engine. What an org does with them is [open](#publishing). |
| `--user-attributes` and the header | Not involved: they're how `anfra serve` and the CLI fill in the invocation. |

The engine checks the attributes as it checks the header's:

- **Values in Go's types:** a string for `text`, a number for `number`, a `bool` for `truefalse`, a `time.Time` for `date` and `datetime`, a slice for a list, and `engine.AllValues()` for every row.
- **An undeclared attribute, or a value of the wrong type,** refuses the call, with a code a platform can translate, since it's the platform's mistake rather than its caller's. So a platform passes only the attributes a repo declares, and the engine gives it the repo's declarations to choose them by.
- **A repo without declarations** takes no attributes, so every rule that reads one refuses the query. `anfra validate` warns about such a rule ([checks](#checks)).

The rest is the engine's as today: `Dispatch` refuses an undecided `DataPerms`, a governed caller's raw SQL is refused, and the query cache keeps tenants and users apart ([what it depends on](#what-it-depends-on)).

A platform's links and impersonation run a query within another member's access: anfra Cloud's link shows only the rows both the link's values and its creator's attributes allow (its access control's L7). With `matches_user_attribute`, the platform can intersect the two sets of values per attribute, and pass the result. That doesn't work for an attribute used in an expression, such as `H.current_user.region == 'EMEA'` ([open](#open)).

## Publishing

Open. `anfra publish` sends only `config.yml` from `.anfra/` today (`repoformat.Publishable`), so neither file reaches an org. What publishing `user_attributes.yml` would mean depends on what an org does with each half.

**The declarations** are the repo's contract: which attributes its rules read, and their types. A platform needs them to check and choose the attributes it passes. Publishing them changes no one's access.

**The users** are where it gets hard. Three things an org could do with them:

| An org's use of `users` | Effects |
|---|---|
| None: users stay on the author's machine, for previewing | Nothing to reconcile. The org's attributes come from its own access control, or an identity provider. |
| Personas, offered by the org's own "view as" | Authors' test users become a preview in the org too, mapped to no member. Personas with `{ all: true }` must not grant anything. |
| Mapped onto the org's members, as their attributes | Publishing changes who sees which rows, so whoever may publish may change any member's access, their own included, and it needs an admin's approval or review. It competes with attributes set in the org, or synced from an identity provider, so one must win. Users must be keyed by real members, such as their emails, which puts personal data in git. Removing a user from the file must remove their attributes. And [pulling from the org](#pulling-from-the-org) runs the other way, so the two could fight. |

Publishing the declarations without the users would need them apart: in `config.yml`, which is published, or in a file of their own, with the users in another. Publishing one half of a file is a rule nobody would guess.

## Pulling from the org

Later, an author whose org holds users' attributes may pull them, if the org allows it: `anfra user-attributes pull`. Real users' attributes are personal data, so they go into a git-ignored file, never into the committed one. Whether that's `user_attributes.local.yml` or a file of their own, so a pull never overwrites what the member wrote by hand, is [open](#open).

## Checks

`anfra validate` checks the files: their YAML, the types, a user's attribute that isn't declared, a value of the wrong type, and the references' syntax. Later, it also checks the repo's rules against the declarations: a `permission` or an `H.current_user` that reads an undeclared attribute.

## What it depends on

- **anfra-node applies a dataset's `permission` blocks.** It takes `userAttributes`, but passes amql no row-level permissions (`rowLevelPermissions: []` in `apps/anfra-node/src/amql-shell/aql/compile.ts`). So a dataset's `permission` blocks seem to be ignored today, even under `--restrict-to`, though [configs](../usage/configs.md#anfra-serve) says such a query is refused. That gap needs fixing first, whatever this design becomes.
- **Core sends the attributes to anfra-node.** `DataPerms.Attributes()` is read nowhere yet. `CompileOptions` gains `UserAttributes` (name, type and values), filled from the invocation's `DataPerms` and the repo's declarations.
- **The query cache keeps users apart.** Core's key takes anfra-node's, which hashes the query with its rules resolved, so two users share an entry only where their attributes change nothing. A test holds it: a rule reading an attribute, two users with different values, two keys ([query cache](query-cache.md#keys)).

## Order

1. anfra-node applies the rules, and core passes the attributes.
2. The declarations, read by the engine, checked against a platform's attributes, and listed for it.
3. The users, and `--user-attributes` in the CLI.
4. `--user-attributes-header` in `anfra serve`, and the CLI forwarding with it.
5. A user picker in a Data App's page.
6. Publishing, once decided, and pulling from the org.

## Alternatives considered

- **A `default` user, used when none is chosen.** It would give `H.current_user` a value in the owner's own queries. But either its rules apply to the owner, whose raw SQL would then be refused or disagree with their AQL, or they don't, and `default` only fills values in queries that ignore the rules. Neither is worth the confusion.
- **Filling a user's missing attributes from another user.** It hides the gap an author impersonates to find. The local file overrides a shared user explicitly, by name, which is different.
- **Two headers:** `Anfra-User-Attributes-Of`, naming a user and honoured only by an unrestricted server, beside the operator's header carrying values and honoured only with it on. Two ways for a request to say whose attributes apply, each allowed on some servers and refused on others, is easy to get wrong. One header with `of` or `values` covers both.
- **One user for the whole server** (`anfra serve --user-attributes`). Changing users means restarting `serve`, a page can't offer a picker, and the CLI must run every command itself whose user isn't the server's. A proxy setting `{"of": …}` serves a team as one user instead.
- **A default header name.** The CLI and the page learn the name from the server, so a default would save nothing there, and requiring one makes whoever turns the header on think about who may set it.
- **Leaving out an undeclared attribute** instead of refusing it. A platform could pass all of a user's attributes without choosing, but a typo in a proxy's or a platform's attribute would only show at the query, as a missing attribute.
- **`--as <user>`, or `--user-attributes-of <user>`.** `--as` reads as acting as a whole user, roles and all, and may collide with other meanings later. `--user-attributes-of` takes only a name, where `--user-attributes` takes what the header takes, so the CLI and `serve` share one format.
- **`{"attributes": …}` for the values.** `--user-attributes.attributes` repeats itself.
- **`ANFRA_USER_ATTRIBUTES_OF`, choosing the user for every command.** It would save an agent or a shell session the flag on each command, but a forgotten `export` would govern later commands without anyone noticing, and `anfra serve` would need a rule for it. `${VAR}` in the files' values stays.
- **One environment variable per attribute** (`ANFRA_USER_ATTRIBUTE_REGION=EMEA`). `${VAR}` in a user's values covers it, and attribute names don't map cleanly to variable names.

## Open

- [Publishing](#publishing): what an org does with the users, and so where the declarations live.
- A header signed by the proxy, so anfra needn't trust the network.
- Running a query within two sets of attributes, such as a link's and its creator's, when an attribute is used in an expression. The engine could take several sets and apply every rule once per set, so a row must pass all of them.
- Whether `Anfra.user`, which a Data App reads, should show the user the header names, or its attributes.
- Where pulled attributes go: `user_attributes.local.yml`, or a file of their own.
- Whether `anfra validate` should type-check `H.current_user` against the declarations. It passes anfra-node no attributes today.
- Column rules, which the engine names but hasn't designed ([engine](engine.md)).
