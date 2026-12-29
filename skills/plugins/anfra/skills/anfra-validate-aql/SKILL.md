---
name: anfra-validate-aql
description: Validate an AQL query (or a single expression) without running it. Use to type-check AQL before running or presenting it.
---

# Validating AQL

## Command (swappable per scenario)
Default (Anfra) — type-check without running:

```sh
anfra query validate --dataset <uname> '<query>'
# or
cat query.aql | anfra query validate --dataset <uname>
```

In PowerShell on Windows, pipe the query in rather than passing it as an argument, and set UTF-8
first: Windows PowerShell drops the `"` inside an argument, and sends text that isn't ASCII as `?`.

```powershell
[Console]::OutputEncoding = $OutputEncoding = [Text.UTF8Encoding]::new($false)
@'
<query>
'@ | anfra query validate --dataset <uname>
```

It prints the diagnostics, each with its line and column; it exits 1 when any is
an error.

You can validate a **single expression** (a metric, a filter, one calculation) —
not only a whole `explore`.

> Replace this command for other runtimes if needed.

## Writing valid queries
Use [](../anfra-aql/) (syntax, functions, gotchas) and [](../anfra-write-aql/) (workflow) to
write correct AQL and to fix whatever validation reports.
