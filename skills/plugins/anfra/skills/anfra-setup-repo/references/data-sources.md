# Data source connections

Each entry in `.anfra/data_sources.yml` is a `type` and a `connection`. Anfra passes `connection`
to the database driver unchanged, so its keys must match exactly:

- **A misspelled key is ignored**, and surfaces only as a missing required key or a refused login.
- **`port` is a number** (`port: 5432`). A quoted `"5432"` fails with `invalid config for dbtype`.
  Host-based types have no default port: always set it.
- **Certificates and keys are the PEM text, not a file path.** Paste them in a YAML `|` block.
- **Names to get right:** `user` (not `username`); `dbname` (not `database`), except Athena
  (`database`) and Oracle (`service_name`); Snowflake's `host` is the full account host (there is
  no `account` key).
- **SSL/TLS:** set `require_ssl` and `verify_ssl` under `settings`. Certificate keys take PEM contents, not a path, and are used only when both settings are true. `postgresql`, `redshift`, `clickhouse` and `prestodb` take `ssl_root_cert`. If a `postgresql` or `redshift` server requires a client certificate, also set `verify_ssl_client: true` under `settings`, with `ssl_cert` and `ssl_key` in `connection`. `mysql` takes `require_ssl` only and never checks the certificate. For `prestodb`, see [Connect your data](https://anfra.ai/docs/connect-your-data#presto-and-trino).

## By type

| `type` | Required | Optional |
|---|---|---|
| `postgresql` | `host`, `port`, `user`, `dbname` | `password` |
| `redshift` | `host`, `port`, `user`, `dbname` | `password` |
| `mysql` | `host`, `port`, `user`, `dbname` | `password` |
| `sqlserver` | `host` (a named instance can go here), `port`, `user`, `dbname` | `password` |
| `oracledb` | `host`, `port`, `user`, `service_name` | `password` |
| `clickhouse` | `host`, `port`, `user`, `dbname` | `password` |
| `prestodb` | `host`, `port`, `user`, `catalog` | `password` |
| `snowflake` | `host`, `port` (443), `user`, `dbname`, `warehouse`, and `password` or `private_key` | `application` |
| `bigquery` | `project_id`, `credentials_json` | |
| `aws_athena` | `region`, `access_key_id`, `secret_access_key`, `result_bucket_url` | `database`, `catalog` (default `AwsDataCatalog`), `work_group` |
| `databricks` | `host`, `port` (443), `http_path`, `catalog` | `access_token` |
| `motherduck` | `token` | `dbname`, `default_dbname` |
| `duckdb` | | `path`  |

The type names are exact: `aws_athena`, `prestodb`, `oracledb` (not `athena`, `presto`, `oracle`).
A Trino cluster is reached as `prestodb` with `use_trino_driver: true` under `settings`.

## Examples

```yaml
data_sources:
  warehouse:
    type: postgresql
    connection:
      host: db.internal
      port: 5432
      user: analyst
      password: <password>
      dbname: analytics
```

**Snowflake.** Key-pair auth takes an unencrypted PKCS#8 key (`-----BEGIN PRIVATE KEY-----`); there
is no passphrase key, and no `role` or `schema` key. With no `private_key`, `password` is used.

```yaml
  snowflake:
    type: snowflake
    connection:
      host: xy12345.ap-southeast-1.snowflakecomputing.com
      port: 443
      user: ANALYST
      dbname: ANALYTICS
      warehouse: COMPUTE_WH
      private_key: |
        -----BEGIN PRIVATE KEY-----
        ...
        -----END PRIVATE KEY-----
```

**BigQuery.** `credentials_json` is a service account key's JSON, as text. A key file path or
application default credentials do not work.

```yaml
  bq:
    type: bigquery
    connection:
      project_id: my-project
      credentials_json: |
        {"type": "service_account", "project_id": "my-project", "private_key": "...", "client_email": "..."}
```

**Athena.** Static access keys only: no profile, role or session token.

```yaml
  athena:
    type: aws_athena
    connection:
      region: ap-southeast-1
      access_key_id: <key id>
      secret_access_key: <secret>
      result_bucket_url: s3://my-bucket/athena-results/
      database: analytics
```

**DuckDB.** Give an absolute `path`: a relative one resolves against the query engine's working
directory, not the repo. An in-memory database (no `path`) fails under `anfra serve`, because it pools
connections.

```yaml
  local:
    type: duckdb
    connection:
      path: /home/me/data/shop.duckdb
```

## Values from the environment

Any value can come from an environment variable, so the file holds no credentials:

```yaml
data_sources:
  prod:
    type: postgresql
    connection: ${PROD_CONNECTION|fromjson}   # the whole connection, as a JSON object
  sales:
    type: mysql
    connection:
      host: ${SALES_HOST}
      port: ${SALES_PORT|fromjson}            # a number, so |fromjson (below)
      user: ${SALES_USER:-analyst}            # analyst when SALES_USER is unset or empty
      password: ${SALES_PASSWORD}
```

| Written | Becomes |
|---|---|
| `${VAR}` | `VAR`'s value, as text |
| `${VAR:-default}` | `VAR`'s value, or `default` when `VAR` is unset or empty |
| `${VAR\|fromjson}` | `VAR`'s value read as JSON (an object, a number, `true`…), in place of the whole value |
| `$${` | A literal `${`. A `$` anywhere else needs no escape. |

anfra reads a variable from its environment first, then from `.env` at the repo's root (the folder
holding `.anfra/`). Put the values in `.env`, one `NAME=value` per line. Put a value holding a `$`
in single quotes, or `$word` is read as another variable:

```sh
SALES_HOST=db.internal
SALES_PORT=3306
SALES_PASSWORD='p@ss$word'
PROD_CONNECTION='{"host": "prod.internal", "port": 5432, "user": "anfra", "password": "...", "dbname": "analytics"}'
```

- **An edit to `.env` needs no restart.** anfra reads `.env` whenever it reads `data_sources.yml`,
  so the edit applies on the next command, even with `anfra serve` running.
- **Keep `.env` out of git.** `anfra init` adds it to `.gitignore`. Check with
  `git check-ignore .env`.
- **Use `|fromjson` for anything that isn't text.** Without it, a value is always text, so
  `port: ${PORT}` fails with `invalid config for dbtype`, because `port` must be a number.
  `port: ${PORT|fromjson}` works.
- **`|fromjson` only works when `${...}` is the whole value.** Don't use it for text: a JSON string
  needs quotes inside the value (`'"db.internal"'`). To pass JSON as text, such as BigQuery's
  `credentials_json`, leave the filter out: `credentials_json: ${BQ_KEY}`.
- **A variable that isn't set fails only the queries on its data source.** Other data sources, and
  commands that don't query, still work.
- **The org doesn't read your environment or `.env`.** When `anfra publish` offers to add a data
  source the org lacks and the user agrees, the org gets a copy of its current values. A later
  change here doesn't reach it.

`data_sources.yml` stays git-ignored by default. Once it holds references only, a team may commit it
in place of `data_sources.yml.example`, by removing its line from `.gitignore`. Ask the user before
you do: committing it is their choice, and a literal credential left in it would be committed too.
