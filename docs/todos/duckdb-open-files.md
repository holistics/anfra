# DuckDB files held open by `anfra serve`

A server whose DuckDB data source moves to a new file at every refresh runs out of memory, because canal-query keeps the old files open ([#231](https://github.com/holistics/anfra/issues/231)). When the kernel then kills canal-query, the queries that canal-query was running fail ([#229](https://github.com/holistics/anfra/issues/229)), and anfra [restarts canal-query](../designs/sidecar-restarts.md).

## Cause

- **An unused file stays open for 60 to 75 minutes.** anfra tells canal-query to close connections idle for an hour (`poolOptions`, `internal/sidecar/canalquery/client.go`), and canal-query looks for them every 15 minutes, its default.
- **Changing `data_sources.yml` doesn't close the old file.** canal-query keeps a pool for each tenant, connection and settings. A new path gets a new pool, and nothing tells canal-query that the old one is no longer needed.
- **Each open file has its own memory.** DuckDB's `memory_limit` applies to one file, so it doesn't limit the total.

A one-off CLI command isn't affected: it doesn't pool connections, and its canal-query stops with it.

In the reporter's test, a container with 1,796 MiB went from 511 MiB with one file open to 1,463 MiB with four, and canal-query was killed at the fifth.

Closing the files does free the memory. With a 5-second timeout and a check every 2 seconds, canal-query 2.26.1 went from 754 MiB with three files open to 20 MiB with none, 6 seconds after the last query.

## Improvements, in order

| # | Improvement | Where | Tracked in |
|---|---|---|---|
| 1 | [Configurable idle timeout](#1-configurable-idle-timeout) | anfra | [#235](https://github.com/holistics/anfra/pull/235) |
| 2 | [Close the old file when its data source changes](#2-close-the-old-file-when-its-data-source-changes) | anfra, canal | [#231](https://github.com/holistics/anfra/issues/231) |
| 3 | [Open files in `anfra status`](#3-open-files-in-anfra-status) | anfra, canal | |
| 4 | [Limit on open DuckDB files](#4-limit-on-open-duckdb-files) | canal | |

### 1. Configurable idle timeout

Let a data source's settings, or the server's environment, choose how long an idle connection stays open and how often canal-query checks.

Its docs should cover DuckDB as well as warehouse connection limits: an example with a short timeout, and that `memory_limit` in a `path` applies to each file, so the container needs room for every file open at once.

Files still pile up if refreshes come faster than the timeout plus the check interval.

### 2. Close the old file when its data source changes

Close a data source's old connections once `data_sources.yml` no longer names them. The current file can then stay open between queries, which a short timeout doesn't allow.

- **canal:** an endpoint that closes one connection's pool after its running queries finish.
- **anfra:** remember each data source's last connection, and call the endpoint when that connection changes or the data source is removed. Don't close a connection that another data source still uses.

### 3. Open files in `anfra status`

Show which DuckDB files canal-query has open, how long each has been idle, and how much memory it uses, so a pileup is visible before a crash.

### 4. Limit on open DuckDB files

Close the least recently used idle file when too many are open. With the old files closed on change, this matters only for a server that queries many DuckDB data sources at once, so build it only if memory problems continue.

## Left out: a shorter default for DuckDB files

Closing every idle DuckDB file after about 5 minutes would avoid the pileup without setup. But memory runs out only when several large files are queried within about an hour, and every other server would pay for it: the first query after a quiet period reads from disk again.

Reconsider it if:

- more users run out of memory with the configurable timeout available, or
- reopening a file of several GB, not measured yet, turns out to be fast.

## Workaround

Restart `anfra serve` after each refresh. Don't replace the file at the same path instead, because open connections can keep reading the old one.
