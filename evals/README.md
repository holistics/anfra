# Agent evals

`go run ./evals` runs Claude Code, headless, on fixed tasks in a copy of [anfra-sample-ecommerce](https://github.com/holistics/anfra-sample-ecommerce), and scores what it made by running it. No model judges the result.

A run compares arms. An arm is anfra built from a commit, with that commit's skills and `AGENTS.md` block. Two arms whose commits differ in one change show what that change does to the agent: whether it passes more tasks, and what it spends.

The first use is the `anfra docs` MVP (holistics/anfra-cloud's `docs/research/agent-docs/mvp-plan.md`, step 9). The `with` arm has `anfra docs` and the skills and block that point to it. The `without` arm is `main`, whose skills and block point to the websites.

## Running it

From the root of the anfra checkout:

```sh
make sidecars                      # anfra-node and anfra-canal, into .sidecars/
pnpm build:web                     # the SDK and the web app: the scorer reads apps with the SDK, and opens them with the web app
go run ./scripts/docs-corpus       # .docs/docs.gob.gz, with the bundles' folders set (see scripts/docs-corpus)

go run ./evals run -model claude-opus-5-5 \
  -arm with=agent-docs/mvp -arm without=main \
  -trials 3 -fixture ../anfra-sample-ecommerce
```

- `-tasks running-revenue,category-share` runs only those tasks.
- `-max-turns`, `-max-budget` (US dollars) and `-timeout` cap each trial. `-parallel` sets how many trials run at once.
- `go run ./evals report <run folder>` prints a run's report again.
- `go run ./evals score -anfra <anfra> -task <task> <repo>` scores a repo by hand, such as a trial's after you fix it.

Each trial runs `claude -p` in its own copy of the fixture, with the arm's `anfra` first on its `PATH` and the arm's plugin from `--plugin-dir`. It loads no user settings, plugins or MCP servers (`--setting-sources project`, `--strict-mcp-config`). Its tools are the shell, the files, the skills and subagents. It reads the web with `curl` or Claude Code's `web-fetch` subagent, which the results count as web fetches. Its permissions are bypassed, and nothing stops it from reading files outside its repo, so run it on a machine where that's acceptable.

## What a run writes

Into `anfra-evals/<time>/` in the temporary folder, or the folder `-out` names. It must be outside any repo: Claude Code reads the `AGENTS.md` and `CLAUDE.md` of every folder above the one it runs in, so a run inside the anfra checkout would give every agent anfra's own guidelines. `run` refuses such a folder.

| File | What it holds |
|---|---|
| `run.json` | The arms and their commits, the model, and the caps |
| `results.jsonl` | One line per trial: whether it passed, each check, turns, cost, tokens, minutes, tools called, `anfra docs` calls, web fetches and skills loaded |
| `report.md` | The results by arm and by task, and why each failed trial failed |
| `trials/<task>/<arm>-<n>/` | The trial's repo, as a git repo whose `git diff` is the agent's change, its `transcript.jsonl` and its `result.json` |
| `arms/<arm>/` | The arm's source, its anfra and its `AGENTS.md` block |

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
