# `anfra cloudapi`

`anfra cloudapi <op>` calls an op of an org's anfra-cloud server, signed with the login `anfra auth login` saved, and prints the server's answer. It is to anfra-cloud's API what `gh api` is to GitHub's.

It's for whatever the CLI has no command for yet: listing the org's data sources, inviting a member, checking a job, running a query against what the org has published. A person, a script or an agent reaches the whole API without writing an HTTP client or handling tokens.

*Proposal. Step 1 is built: see [steps](#steps).*

```
anfra cloudapi                       # the org's op groups
anfra cloudapi <group>               # a group's ops
anfra cloudapi <op> [input flags]    # call an op
anfra cloudapi <op> --schema         # an op's input and output
```

## Where it sits

- **It's a CLI-only command.** It acts with this machine's login, so `anfra serve` never serves it, and it's no MCP tool ([philosophy](philosophy.md#what-core-is)).
- **It calls org ops only**, at `POST <origin>/api/o/<org>/<op>`, the same address `anfra publish` calls. A login's token, an OAuth bearer, is accepted only there. Installation-wide ops (`orgs.*`, `sessions.*`, `oauth.*`) take only a browser's session, so `cloudapi` refuses them before calling.
- **It sends no `Anfra-Client-Compat`.** That header asks the server to refuse a client built against another version of the contract. `cloudapi`'s caller writes the input, not the CLI, so the check would protect nothing, and the server skips it when the header is absent.

## Which ops it calls

The ops come from **anfra-cloud's contract as this anfra was built with it**: the copy vendored at `internal/cloudapi/openapi.yaml` ([publishing's contract](commands-and-api.md#publishing-anfra-clouds-contract-vendored)), now embedded in the binary. It is the set of ops this anfra supports, and it says what `cloudapi` needs to know about each op before calling it, without a request:

- whether the op takes a login's token (its `security` lists `oauthBearer`),
- whether it may delete or overwrite (`x-destructive`), so the call needs confirming ([below](#ops-that-delete-or-overwrite)),
- which of its fields are secret (`x-anfra-secret`, not in the contract yet), so they can't be given as arguments ([below](#secrets-never-in-arguments)).

An op newer than this anfra isn't in the copy. For one, `cloudapi` asks the server's discovery about it (`GET <origin>/api/o/<org>/ops/<name>`), which says the same three things and lists only ops the caller may call. The server's answer decides:

- **It describes the op:** `cloudapi` calls it, by those marks.
- **It says there's no such op** (`not_found`), or none this login may call, which discovery doesn't tell apart: refused, saying neither this anfra nor the org knows the op, and how to list the ones there are.
- **It fails with another error of its own,** such as `unauthenticated`: that error, as the call would have failed with it.
- **It can't describe the op,** as a server older than discovery answers a plain 404: the op is taken as the safe side of each mark, destructive, and every field possibly secret, and called.

The copy can be behind the server for an op it knows: the server may have marked a field secret since. That's rare, and updating anfra fixes it. Asking the server before every call would close the gap, at one request per call; the copy is kept as the first source because it's the set of ops this anfra supports, and costs nothing.

## Which org

The most specific setting wins:

1. `--org <address>`;
2. the org this repo publishes to, `org.url` in `.anfra/config.yml`, found as `anfra auth status` finds it, walking up from the current folder;
3. the one org signed in to, when there's exactly one saved login.

With none of these, it refuses with `org_not_set`: with no login, it says to run `anfra auth login`; with several, it lists them and says to pass `--org`.

**An address may leave out `https://`:** `bi.example.com/o/acme` is `https://bi.example.com/o/acme`. This holds for every command that takes an address a person types (`auth login`, `auth logout`, `publish --set-org`, `publish check --set-org`, `cloudapi --org`), so the change is in `cloudapi.ParseAddress`, which reads them. `http://` is never assumed: it's allowed only for a server on this machine (`127.0.0.1`, `[::1]`), and must be typed. What anfra keeps, `org.url` and the saved logins, is always the full address, so it reads the same for everyone.

## The input

An op's input is a JSON object, its request body. With no input flags it is `{}`.

| Flag | Sets |
|---|---|
| `--input <file>`, `--input -` | the whole input, as YAML or JSON, from a file or from stdin |
| `-f`, `--raw-field <path>=<text>` | a field, to the text, as a string |
| `-F`, `--field <path>=<value>` | a field, to a typed value: JSON if it parses (`10`, `true`, `null`, `["a"]`), else the text as a string. `@<file>` reads the value from a file, as YAML or JSON, and `@-` from stdin |

- **A field is named by its path,** with dots, as anfra's other flags name an object's fields (`--format-options.header`): `-F connection.port=5432`. The objects on the way are added.
- **Fields are set over `--input`,** so a file can hold the bulk and a flag the part that changes.
- **A path given twice is refused,** rather than one silently winning, and so is a path through a field that isn't an object.
- **stdin is read once:** only one of `--input -` and `@-` may use it.

The flags are the same for every op, `gh api`'s, rather than flags made from each op's schema (`--name warehouse`). The CLI learns the op only when the command runs, after its flags are parsed, and generic flags need no request to describe the op first. Commands with their own flags, such as a future `anfra datasources list`, are for the ops people use most.

## Secrets never in arguments

No command takes a secret as an argument, where shell histories, `ps`, CI logs and agents' transcripts keep it ([secrets never in arguments](commands-and-api.md#secrets-never-in-arguments)). A raw caller could break that rule: `-f connection.password=hunter2`. So `cloudapi` refuses a secret field, or any field under one, given as text in `-f` or `-F`, before calling. It may come from a file (`-F connection=@conn.yml`) or stdin (`--input -`, `-F connection=@-`).

```
$ anfra cloudapi data_sources.create -f name=wh -f type=postgres -f connection.password=hunter2
error:
  code: validation_failed
  message: "connection is secret, so it can't be given as an argument. Give it from a file (-F connection=@conn.yml) or give the whole input on stdin (--input -)."
  details:
    violations:
      - field: connection.password
        code: secret_in_argument
```

**The contract has to say which fields are secret.** Today it says so only in prose ("Write-only.", on `data_sources.create`, `.update` and `.test`'s `connection`). It needs a mark, `x-anfra-secret: true`, on each such field, carried into discovery's usage of the op.

`x-anfra-secret`, an extension of our own, rather than a standard keyword:

- **JSON Schema's `writeOnly`** marks a field a client sends and a server never sends back. A secret usually is one, which is why `connection`'s descriptions say "Write-only". But the two aren't the same: a field can be write-only without being secret, such as a one-off instruction, and a secret could be shown back masked. A rule that protects secrets should name secrets, so the next reader of the contract sees why the mark is there. A secret field may carry `writeOnly` too.
- **OpenAPI's `format: password`** tells a form to mask what's typed, and fits only a string. `connection` is an object, whose keys depend on its type, so the mark goes on the whole object: every key under it comes from a file or stdin.

Until anfra-cloud adds the mark, `cloudapi` reads it but finds none, and refuses nothing.

## Ops that delete or overwrite

The contract marks each op `x-destructive` when it may delete or overwrite, as discovery's `destructive` and MCP's `destructiveHint` do. `cloudapi` confirms such a call before making it:

| The run | A destructive op | Any other |
|---|---|---|
| at a terminal | asks, defaulting to no | runs |
| `--yes`, `-y` | runs | runs |
| without a terminal, or `--non-interactive` | refused, `confirmation_required`, saying to pass `--yes` | runs |

```
$ anfra cloudapi data_sources.delete -f name=warehouse
? data_sources.delete may delete or overwrite data in https://bi.example.com/o/acme. Run it? [y]es / [n]o (default: no)

$ anfra cloudapi data_sources.delete -f name=warehouse --non-interactive
error:
  code: confirmation_required
  message: "data_sources.delete may delete or overwrite data in https://bi.example.com/o/acme, so it needs your confirmation, and there's no terminal to ask at. Pass --yes to run it."
```

A "no" fails with `interrupted`, as a refused question does elsewhere.

**anfra-cloud marks too many ops destructive today.** `apikit` counts an op that changes things as destructive unless it's declared `NonDestructive` (MCP's meaning), and anfra-cloud declares almost none: `repos.create_blobs`, `data_sources.create`, `invitations.create` and `onboarding.mark` only add, yet are marked. Each would ask for nothing. Declaring them `NonDestructive` fixes `cloudapi` and the warnings MCP clients show alike.

## The answer, and failures

- **The answer is the op's,** as the server sent it: YAML by default, JSON with `--json`, filtered with `--jq`, as a core command's answer is ([CLI output](commands-and-api.md#cli-output)). It has no `message` or `hints` of the CLI's, since it isn't the CLI's result.
- **A failure is the server's error,** its code, message and details, written to stderr as an `error` document like any other, and the exit code is non-zero. A failure before the call, such as a refused input, is the CLI's own, with the same shape.
- **A call the server asked to wait for** (`rate_limited`, or `unavailable` saying how long) is tried again, up to three times, as `anfra publish`'s calls are: the server answers those before acting, so any op is safe to repeat. A person at a terminal is told why nothing moves.

## Listing ops, and `--schema`

- **`anfra cloudapi`** lists the org's op groups, and **`anfra cloudapi <group>`** a group's ops with their summaries: the server's discovery (`GET …/ops`, `?group=`), which lists only what the caller may call. The list is the server's answer, as it sent it. A server that can't list fails: the list says what this login may call on this org, which the copy can't say.
- **`anfra cloudapi <op> --schema`** is the op's input and output as JSON Schema, from the copy, with no request, or from the server's usage for an op the copy lacks. The copy's schemas refer to each other (`$ref`); each reference is inlined, as discovery inlines them, except a schema that contains itself, such as an app folder's entries, which is kept once in `$defs`. The contract is read as plain YAML, not with an OpenAPI library: `cloudapi` needs a few fields of each op and the inlining, and of the libraries, only a large one reads OpenAPI 3.1, which the contract is. Its `input` lists the op's fields, each settable with `-f` or `-F` by its path, with `x-anfra-secret` where it applies.

An op's name always has a dot (`repos.status`), and a group's never does, so the one argument can name either.

`anfra cloudapi --schema`, without an op, describes the command itself: its flags.

## Logging

Each call writes one record to the repo's log, `cloudapi.called`, with `op`, `org`, `code` (`ok`, or the code it failed with) and `took`. The input and the answer are never logged, since either may hold a secret. Retries already log `cloudapi.retry`.

## Steps

1. **Call ops in the copy.** *Built:* the embedded contract (`cloudapi.KnownOp`), a raw call (`cloudapi.Client.Call`), the command, the org's chain, the input flags, confirmation from `x-destructive`, and `cloudapi.called`.
2. **`https://` optional** in `cloudapi.ParseAddress`, for every command that reads an address. *Built.*
3. **Discovery:** listing groups and ops, `--schema` per op, and the server's usage for an op the copy lacks. *Built:* `cloudapi.Client.Ops` and `.DescribeOp`, and the copy's schemas inlined.
4. **Secret fields:** reading `x-anfra-secret`, from the copy and from discovery, and refusing them as text.

anfra-cloud's part, which needs none of these to land first:

- mark secret fields `x-anfra-secret: true`, and keep the mark in discovery's usage;
- declare the ops that only add `NonDestructive`;
- then sync the copy here (`scripts/cloudapi.sh sync`).

## Considered

- **Asking the server before every call,** for its current marks. Always current, but one more request per call, and the copy already is the set of ops this anfra supports. Kept for ops the copy lacks.
- **The copy only, refusing every other op.** Simplest, and a clear "supported" line. But a new op would wait for an anfra release, though the server serves it and describes it.
- **Flags made from each op's schema** (`--name`, `--connection.host`), as core commands have. Consistent with the rest of the CLI, but the op is known only once the command runs, and every op's flags would have to be parsed by hand. A dedicated command does this better for ops people use often.
- **Naming it `anfra api`.** Shorter, but read as `anfra serve`'s API, the core API, which it doesn't call. `anfra org api` would say what it addresses; `cloudapi` was named first ([publish](publish.md#later)) and matches its package.
