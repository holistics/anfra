# Agent evals

`go run ./evals` runs [pi](https://pi.dev), headless, on fixed tasks in a copy of [anfra-sample-ecommerce](https://github.com/holistics/anfra-sample-ecommerce), and scores what it made by running it. No model judges the result.

A run compares arms, with one or more models. An arm is anfra built from a commit, with that commit's skills and `AGENTS.md` block. Two arms whose commits differ in one change show what that change does to the agent: whether it passes more tasks, and what it spends.

The first use is the `anfra docs` MVP (holistics/anfra-cloud's `docs/research/agent-docs/mvp-plan.md`, step 9). The `with` arm has `anfra docs` and the skills and block that point to it. The `without` arm is `agent-docs/without`: the release of `main` that the other arms start from, whose skills and block point to the websites.

## Running it

From the root of the anfra checkout:

```sh
make sidecars                      # anfra-node and anfra-canal, into .sidecars/
pnpm build:web                     # the SDK and the web app: the scorer reads apps with the SDK, and opens them with the web app
go run ./scripts/docs-corpus       # .docs/docs.gob.gz, with the bundles' folders set (see scripts/docs-corpus)

go run ./evals run \
  -model deepseek/deepseek-flash:max -model opencode/claude-opus-5-5:medium \
  -arm with=agent-docs/mvp -arm without=agent-docs/without \
  -trials 3 -fixture ../anfra-sample-ecommerce
```

- `-model` names a model as pi does: `provider/id`, then `:` and its thinking level (`off`, `minimal`, `low`, `medium`, `high`, `xhigh` or `max`). `pi --list-models <words>` lists the models you can use. Each model runs every task in every arm.
- `-extension <path>` loads an extension into every trial's pi. Use it only for an extension that adds a model's provider or a tool you mean to give every arm, because an extension can change the agent's tools and prompt, and then the results measure the extension too. Give it once for each extension.
- `-tool <name>` lets the agent use a tool that an extension adds, besides pi's built-in tools. pi's `--tools` list hides any tool it doesn't name.
- `-tasks running-revenue,category-share` runs only those tasks.
- `-max-turns`, `-max-budget` (US dollars, as pi prices the model's tokens) and `-timeout` cap each trial. pi has no caps of its own, so the run stops the agent when it starts a turn past the cap, or its cost passes the budget. `-parallel` sets how many trials run at once.
- `go run ./evals report <run folder>` prints a run's report again.
- `go run ./evals score -anfra <anfra> -task <task> <repo>` scores a repo by hand, such as a trial's after you fix it.

Each trial runs `pi -p --mode json` in a workspace of its own, in the temporary folder: a copy of the fixture with the arm's `AGENTS.md`, a copy of the arm's skills, and the arm's `anfra` first on its `PATH`. Nothing in the workspace's path names the arm, the model or the run.

Nothing the agent's `anfra` shows it leads to anfra's source, the run folder or your `~/.anfra` either:

- Its sidecars and docs are copies in a folder of the temporary folder (`anfra-tools-*`), made once per run and removed when it ends. The arms' own `anfra`, which scores the trials, uses the sidecars in the checkout, whose source and skills an agent in the `slim` arm mustn't read.
- Each arm's binary is built with `-trimpath`, so it holds no path of the run.
- Its anfra folder (`ANFRA_HOME`) is the workspace's own, instead of `~/.anfra`, which holds your credentials and the logs of every repo, other trials' included.

The agent runs with only anfra's skills, its `AGENTS.md` block and its CLI, so that the results measure the model rather than your setup:

- pi runs with an agent folder of the run's own (`pi/` in the run folder), which links only your `auth.json` and `models.json`, from `-pi-agent-dir` (`~/.pi/agent` by default). Your settings, `AGENTS.md`, `APPEND_SYSTEM.md`, extensions, skills, prompts and MCP servers don't reach it.
- `--no-extensions` with `--extension` for each `-extension`, `--no-mcp`, `--no-skills` with `--skill` for the arm's skills, `--no-prompt-templates`, `--no-themes` and `--no-approve` keep out anything else pi would discover, in the workspace or above it. `PI_` variables of a pi that runs the evals are removed.
- Its tools are pi's `read`, `bash`, `edit`, `write`, `grep`, `find` and `ls`, and the tools that `-tool` names. It loads a skill by reading its `SKILL.md`, and reads the web with `curl`, or with web tools if you give it some ([Web tools](#web-tools)). The results count each page it fetches from another machine as a web fetch, and each query it searches the web for as a web search. pi has no subagents, so the plugin's `aql-writer` isn't available, and no hooks, so the plugin's hook that validates AML after an edit doesn't run.

Its permissions aren't limited, and nothing stops it from reading files outside its workspace, so run it on a machine where that's acceptable. The results list each tool call that reached another trial's workspace, the run folder or the anfra checkout (`strays`), and the report counts the trials that did. Such a trial may have seen another agent's work, or what its arm doesn't give it, so read its transcript before you count it.

### Claude models on a subscription

[pi-claude-cli](https://github.com/dmmulroy/pi-claude-cli) runs Claude models through Claude Code, on a Pro or Max plan instead of an API key. pi adds its provider, `pi-claude-cli`, only with its extension:

```sh
go run ./evals run \
  -model pi-claude-cli/claude-opus-5-5:medium \
  -extension ~/.pi/agent/git/github.com/dmmulroy/pi-claude-cli \
  -arm with=agent-docs/mvp -arm without=agent-docs/without -trials 3
```

It starts `claude -p` with no tools of its own (`--tools ""`), none of your Claude Code settings, hooks, `CLAUDE.md` or MCP servers, and pi's system prompt. The model gets only pi's tools. Three things still differ from a model that pi calls directly:

- **Claude Code adds context of its own:** the working folder, the date, the OS, and your account's email address. It's the same in every arm.
- **Cost is the API's price for the tokens,** as pi computes it, not what the plan charges. `-max-budget` caps that price.
- **The thinking level is mapped:** pi's model list maps each level to a Claude Code effort, so `:medium` runs at effort `high`. The transcripts don't record it, so name the level the same way in every run you compare.

`PI_` variables don't reach the agent, so the extension runs with its defaults: it runs the `claude` on your `PATH`, signs in from `~/.claude`, and never charges usage credits. Trials share your plan's rate limits, so keep `-parallel` low.

### Web tools

A user's agent can usually search and read the web, and the `without` arm's skills send the agent to the docs websites. To give every arm the same web tools, load [webfox](https://github.com/mavam/webfox) and name its tools:

```sh
go run ./evals run -model deepseek/deepseek-flash:max \
  -extension ~/.pi/agent/npm/node_modules/webfox -tool web_search -tool web_contents \
  -arm with=agent-docs/mvp -arm without=agent-docs/without -arm slim=agent-docs/slim
```

webfox reads its providers from `~/.config/webfox/config.yaml`, and their API keys from your environment, which reaches the agent. Set only the `search` and `contents` defaults: `answer` and `research` add tools that call another model, and research runs for minutes and costs more. What the providers charge isn't in the cost column.

## What a run writes

Into `anfra-evals/<time>/` in the temporary folder, or the folder `-out` names. It must be outside any repo: pi reads the `AGENTS.md` and `CLAUDE.md` of every folder above the one it runs in, so a run inside the anfra checkout would give every agent anfra's own guidelines. `run` refuses such a folder.

| File | What it holds |
|---|---|
| `run.json` | The arms and their commits, the models, pi's version, and the caps |
| `results.jsonl` | One line per trial: its model and arm, whether it passed, each check, turns, cost, tokens, minutes, tools called, `anfra docs` calls, web fetches, skills loaded and strays |
| `report.md` | The results by model and arm, which tasks each passed, the results by task, and why each failed trial failed |
| `trials/<task>/<model>/<arm>-<n>/` | The trial's repo, moved here from its workspace, as a git repo whose `git diff` is the agent's change. pi's JSON stream as `transcript.jsonl`, `result.json`, and `anfra-home/`, the agent's anfra folder with its logs. The model's folder is its name with `/` and `:` as `_` |
| `arms/<arm>/` | The arm's source, its anfra and its `AGENTS.md` block |
| `pi/` | The agent folder every trial's pi runs with |

## Tasks

A task is a folder of `tasks/`:

- `task.yml`: the prompt, the doc the task needs, and its checks.
- `setup/`: files copied over the fixture before the agent starts, such as a broken model. Each is a whole file.
- `expected.json`: the rows that a check expects, with the reference query that returned them.

Every task gets three checks: `anfra validate` passes with no warning about a Data App, the app's declaration (what the SDK reads from it without a browser) is complete, and each query it declares runs. A task adds its own:

| Check | Passes when |
|---|---|
| `rows` | The named query returns the expected rows, at the grains its date drills open on. Columns are matched by their values, so the agent may name them as it likes, and add more. With `percent`, a share may be a fraction or a percentage |
| `cross_filter` | The app maps a cross-filter from one query to each of the others |
| `date_drill` | A date drill that opens on the grain is mapped to the query, and with `only`, to it alone |
| `click` | In a browser, a click on `target` (a CSS selector in the app's page, at the fractions `at` of its box) makes at least `filtered` queries run again with a condition or a filter |

A `click` check runs `anfra serve` on the trial's repo and opens the app with [agent-browser](https://github.com/vercel-labs/agent-browser), which must be on the `PATH`. It reads the queries the app sends to anfra, so it catches a cross-filter that the app declares but that a click doesn't set. Each arm's anfra serves the web app of this checkout, because `pnpm build:web` writes it outside git.

The checks can't see whether the app looks right. Look at that by hand, in `anfra serve` on the trial's repo.
