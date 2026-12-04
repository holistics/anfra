# Environment variables in data_sources.yml

> Status: 2026-11-30. Built (`internal/datasource`: `file.go`, `reference.go`, `variables.go`). Not yet: converting types in canal-query, and the warning for a tracked file (see [Later](#later)).

A repo's `.anfra/data_sources.yml` holds each data source's connection, credentials included, so it is git-ignored and every member writes their own. This design lets any value in it come from an environment variable instead:

```yaml
data_sources:
  prod:
    type: postgresql
    connection: ${PROD_CONNECTION|fromjson}
  sales:
    type: mysql
    connection:
      host: ${SALES_HOST}
      port: 3306
      user: ${SALES_USER:-analyst}
      password: ${SALES_PASSWORD}
```

That serves two kinds of user:

- **A deployment** (a container, CI, a service) gets its credentials from its environment or a secret manager, and shouldn't need a file holding them written into the image or onto the disk.
- **A team** can commit one `data_sources.yml` with references only, so every member has the same data sources, and each keeps the values in a git-ignored `.env`. Today they share a `data_sources.yml.example` and copy it by hand.

A repo that doesn't want either keeps writing literal values, and nothing changes for it.

## The syntax

| Written | Becomes |
|---|---|
| `${VAR}` | `VAR`'s value, as text. An error if `VAR` isn't set. |
| `${VAR:-default}` | `VAR`'s value, or `default` when `VAR` is unset or empty. `${VAR:-}` allows an empty value. |
| `${VAR\|fromjson}` | `VAR`'s value read as JSON (an object, a number, `true`…), in place of the whole YAML value. |
| `${VAR:-default\|fromjson}` | The default first, then the filter. |
| `$${` | A literal `${`. |
| `$` anywhere else | Itself. A password with a `$` needs no escape. |

- A variable's name is `[A-Za-z_][A-Za-z0-9_]*`.
- A value may hold several references among other text, as in `postgres://${USER}:${PASSWORD}@db/analytics`. Each one becomes text.
- A default is plain text up to the `}` or `|`, so it can't contain either, nor a reference. A number can be a default of `|fromjson` (`${PORT:-5432|fromjson}`), but an object can't. Write the default's object in the environment, or in `.env`, instead.
- `|fromjson` is the only filter. It is allowed only when `${...}` is the whole value, because a number or an object spliced into text means nothing. The value may be any JSON, and becomes the YAML value it describes:
  - an object becomes a mapping, so `connection: ${PROD_CONNECTION|fromjson}` is the same as writing the connection's keys out
  - a number or `true`/`false` becomes one, so `port: ${PORT|fromjson}` gives the number `5432`
  - a string needs its JSON quotes (`HOST='"db.internal"'`), so plain `${HOST}` is the form for text

  Numbers keep their exact value (read with `UseNumber`).
- References are read in values only, never in keys. They are read anywhere in the file, `type` and `settings` included.

### Why this syntax

`${VAR}` with `:-default` is the shell's grammar, and the one most config files that read the environment use: Docker Compose, Grafana provisioning, Vector, the OpenTelemetry Collector (`${env:VAR}`). Most people writing this file have used one of them.

The escape follows Terraform, which turns only `$${` into `${`. Compose, Grafana and Vector turn every `$$` into `$`, which would silently change an existing password that contains `$$`.

The filter's name says the direction. Plain `json` would be ambiguous, because Jinja's `tojson` encodes. Each tool that reads JSON from text names it as reading: GitHub Actions' `fromJSON()`, Helm's `fromJson`, Ansible's `from_json`, Terraform's `jsondecode()`. It reads JSON rather than YAML because JSON fits on one line of an env file. It takes any JSON value, not only an object, because it is also how a variable gives a number or a true/false (see [Values are text](#values-are-text)). A restriction to objects would catch little: whoever writes `|fromjson` has said the value is JSON, and a value of the wrong type is still refused by canal-query.

## Where values come from

1. The environment of the anfra process that reads the file.
2. `.env` at the repo's root, the folder holding `.anfra/`, for a variable the environment doesn't set.

So a variable set in the environment wins over `.env`, as with Compose, Prisma and dotenv. A container or CI can override a member's file without editing it.

`.env` matters more for anfra than for most tools, because of `anfra serve`. With a server running, CLI commands in the repo run on the server ([CLI and warm server](cli-vs-warm-server.md)), so the variables that count are the server's, set when it started. A variable exported in a shell later doesn't reach it, and the server must be restarted. `.env` is read whenever `data_sources.yml` is, which is on every command, so an edit to it applies on the next command, with or without a server.

The rule is that a reference is resolved when the file holding it is read, from `.env` as it is then. If references later spread to another file, they follow that file's timing. For example, `anfra serve` reads `config.yml`'s `query` settings only when it starts, so a reference there would need a restart too.

`.env` sets nothing else:

- It is read only for references in `data_sources.yml`. It doesn't change anfra's own environment, so an `ANFRA_*` variable in it has no effect. Those variables configure processes (paths, sidecars, telemetry) when they start, and couldn't apply per command anyway. Letting `.env` set them would mean two timings for one file, so it stays out of scope.
- It never reaches the sidecars.
- It is parsed by `github.com/joho/godotenv`. Its dialect covers quotes, `export` lines and multi-line values, so anfra doesn't have its own. Like Compose's `.env`, it expands `$VAR` in an unquoted or double-quoted value, so a value holding a `$` goes in single quotes.
- It is read only when the file has a reference the environment doesn't resolve. So a `.env` anfra can't parse, written for another tool, matters only to a repo that relies on it.

## When a reference is resolved

Today `datasource.Load` reads the whole file, and any mistake in it fails every command. A variable that isn't set is different. It is normal for a member to have only some data sources' variables, such as `dev`'s but not `prod`'s, and that must not stop `anfra validate`, or a query on `dev`. So a reference is resolved only when its value is needed, following the `DataSources` interface's split:

| Asked for | Resolves | Fails |
|---|---|---|
| `Dialects`, to compile | Every data source's `type` | Every command that compiles, so a `type` should rarely be a reference |
| `Connection(name)`, to run a query | That data source's `connection` and `settings` | Only queries on that data source |

Everything that doesn't depend on a variable is still checked by `Load`, for every data source: the YAML, a missing `type`, and the references' syntax (an unclosed `${`, an unknown filter, `|fromjson` inside other text). A mistake in writing the file fails every command, as now, and only a variable's value fails per data source.

`Identity` (the query cache's key, [query cache](query-cache.md#keys)) is computed by `Connection`, from the resolved connection. Today it is computed by `Load`. Another value is another identity, as today.

`Set` stays as it is, for a host that passes data sources it already holds. `Load` returns a `DataSources` over the file, which keeps each data source's YAML until its connection is asked for.

Substitution happens on the parsed YAML, not the file's text. The file is parsed into `yaml.Node`s, each scalar value has its references replaced, and the result is decoded as now. If the text were substituted before parsing, a value holding `: `, `#` or a newline would change the YAML around it, and a password could add keys to the connection.

## Values are text

A reference becomes text, so `port: ${SALES_PORT}` gives canal-query the string `"5432"`. canal-query's connectors declare `port` as a number, and refuse it. `|fromjson` gives the number instead: `port: ${SALES_PORT|fromjson}`.

Guessing types, the way YAML types an unquoted value, isn't an option. A numeric password would become a number, and its login would fail.

`|fromjson` works, but a reader must know that `port` needs it and `host` doesn't. The better fix belongs where a field's type is known. canal-query would convert a string to a number or a true/false only for a field it declares as one, and only when the string is exactly that value (digits with an optional sign, `true` or `false`). `"abc"` is still an error, and can say so plainly. Converting in anfra instead would give the error at load time with the file and key, but anfra would need each type's schema, generated from canal-query's structs and regenerated on every bump. That cost isn't worth it for now. See [Later](#later).

## Errors

Every error names the data source and the file, the way a missing `type` does now. None prints a variable's value, or the JSON a `|fromjson` couldn't read, because either may hold a secret. JSON that can't be read is reported by its position.

| Mistake | When | What the error says |
|---|---|---|
| A variable isn't set and has no default | `Connection`, or `Dialects` for `type` | Every unset variable of that data source at once. How to set one: the environment, `.env`, or a default. Under `anfra serve`, that the server's environment is the one read. |
| `\|fromjson`'s value isn't JSON | Same | The variable, and the position where the JSON stops being valid |
| `\|fromjson` inside other text | `Load` | The key, and that the filter works only on a whole value |
| An unknown filter | `Load` | The filter, and that the only one is `\|fromjson` |
| A `${` with no `}` | `Load` | The key, and that `$${` writes a literal `${` |
| `.env` can't be parsed | The first resolve that needs it | That a line isn't `NAME=value`, or has a quote that isn't closed. Not the parser's error, which quotes the file's text and gives no line |

## Where it applies

- **The CLI and `anfra serve`** read the file, through `Load` (`internal/command/context.go`).
- **A platform embedding the engine** passes its own `DataSources`, and is not affected.
- **`anfra publish`** offers the org the data sources it lacks ([publish](publish.md)), and sends a connection only for one the person agrees to add, as now. It sends that connection resolved, so the org stores a copy of the current values, not the references. A data source whose variables aren't set is skipped with a warning naming them, and the rest are still offered. The prompt already says the connection's credentials are sent.
- **`anfra pull`'s hints** name the data sources the repo uses that `data_sources.yml` lacks. They read names only, so an unset variable doesn't affect them.

## Git and `anfra init`

`anfra init` keeps git-ignoring `data_sources.yml` and writing its `.example`, because most repos hold literal values. It also adds `.env` to `.gitignore`, so a team that moves its values there can't commit them by mistake.

A team that wants a shared, committed file removes the `data_sources.yml` line from `.gitignore` itself. Its `.example` is then redundant, and can be deleted.

The risk moves with it. A literal password left in a committed file is now one `git add` away. A later warning could catch it (see [Later](#later)).

[security](security.md) changes with this design:

- Credentials can come from the environment or `.env`, not only from `data_sources.yml`.
- An image built with the repo copied in carries `.env` too, and is as secret as the credentials in it.
- `.env`'s file mode is up to its owner, because anfra doesn't create it.

## Compatibility

A value already holding a literal `${` changes meaning. It now fails to load, with an error that says to write `$${`. Such a value would be rare, most likely a password. Release notes say so. No setting keeps the old reading.

## Rejected

- **Jinja, as in dbt's `{{ env_var('X') }}`.** `{{` starts a YAML flow mapping, so every use needs quotes, a constant mistake in dbt. A template language also raises the question of `if`, `for` and expressions. Its Go implementations are large dependencies for one lookup and one filter. And it renders text before parsing, which is the injection problem above.
- **Typing a whole-value reference the way YAML types plain text.** A numeric password would become a number.
- **YAML tags, as in `port: !!int ${PORT}` or `!fromjson ${X}`.** They work with yaml.v3, and are standard YAML. But they are a second mechanism beside `${...}`, which most users have never written. `|fromjson` already gives a number or a true/false, and converting types in canal-query will make even that unneeded.
- **`|json` or `|yaml`.** `|json` reads as encoding in Jinja, and YAML is hard to write on one line of an env file.
- **Compose's `$$` escape for every `$`.** It would change existing passwords that contain `$$`.

## Later

- **Converting strings in canal-query** for its fields declared as a number or a true/false, strictly, so that `port: ${PORT}` works without `|fromjson`. It also turns a number into text for a text field, which fixes an unquoted numeric password (`password: 123456`) in a file today.
- **A warning when `data_sources.yml` is tracked by git** and a credential key (`password`, `token`, `private_key` and the like) holds a literal value.
- **Other sources**, such as a file's content (`${file:/run/secrets/pg}`) or a secret manager, in the OpenTelemetry Collector's `${scheme:...}` style. `${VAR}` would stay the short form for `${env:VAR}`.
