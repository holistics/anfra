# Data source safety

Proposal. What anfra does so that SQL run through a data source can't easily be turned against the machines it reaches. The most serious way is SQL that runs shell commands: on the machine anfra runs on, through a DuckDB extension, or on a database server, through a powerful enough login. anfra gives safe defaults where it opens a database itself, and refuses the common, serious mistakes it can detect where it can't, unless the data source accepts the danger. This doc says what those are, which databases they cover, and what a user should do beyond them.

## What anfra can and can't protect

Whoever can send SQL through a data source can use everything its login allows. In `anfra serve` that's its one user, who may run raw SQL ([security](security.md#the-engine-makes-no-access-decisions)). On a platform, a governed caller can't send raw SQL, but a model's own SQL, written by whoever edits the repo, still runs. A login that can run commands turns any of that SQL into a shell on the database server.

anfra can only prevent this where it opens the database itself:

- **DuckDB runs inside canal-query**, on the machine anfra runs on, with that machine's user. canal opens the database, so canal chooses its settings, and SQL can make a setting stricter while the database runs, but never looser ([safe defaults](#safe-defaults)).
- **Every other database is a server** that anfra connects to. There, a command runs on the database server, as the server's own OS account, and the database decides whether a login may run one. SQL can undo any session setting anfra applies, and a read-only transaction doesn't help, because Postgres runs `COPY (SELECT …) TO PROGRAM` inside one. The only control that holds is a login without the privilege.

So for server databases, anfra checks the login's privileges, and refuses to query a data source whose login is dangerous. Some people connect to a local database as its admin on purpose, so a data source can accept the danger with a setting.

> [!IMPORTANT]
> **anfra can't fully protect a data source.** Configuring and isolating it safely stays in the user's hands ([best practices](#best-practices)). What anfra can do is set safe defaults where it opens a database itself, and refuse the common, serious mistakes it can detect, such as connecting with a login that can run commands on the database server. A user who needs such a login accepts the danger explicitly.

## Safety affordance provided by anfra

anfra provides two kinds: safe defaults, where it opens a database itself, and refusals, where it can't.

### Safe defaults

- **DuckDB community extensions are off.** canal opens every DuckDB database with `allow_community_extensions=false`, so SQL can't install a community extension such as shellfs, which runs shell commands (`read_csv('cmd |')`). Core extensions, signed by DuckDB, still load. A data source turns community extensions back on by setting `allow_community_extensions=true` in its `path`, and anfra then also refuses it unless it accepts the danger ([below](#refusing-data-source-connections-with-dangerous-privileges)). MotherDuck data sources and canal-lake, the query cache's DuckDB, always have them off. (Since anfra-canal 1.2.0: canal-query 2.28.1 and canal-lake 2.10.1.)
- **DuckDB extension repositories are forbidden.** From DuckDB 2.0, SQL can register a repository by its host (`CREATE EXTENSION REPOSITORY extensions.example.org`). DuckDB then trusts the signing keys that host gives, so its extensions load even with community extensions off. canal opens every DuckDB database with `allow_extension_repositories=forbidden`, which refuses this, and SQL can't loosen it. Core extensions still load. A data source allows repositories again by setting `allow_extension_repositories` to `hosts` or `allowed` in its `path`, and anfra then also refuses it unless it accepts the danger, as for community extensions. (Since anfra-canal 1.4.0, the first with DuckDB 2.0: canal-query 2.29.0 and canal-lake 2.11.0.)

### Refusing data source connections with dangerous privileges

anfra refuses a data source whose login can run commands on its database server, or read and write its files, unless the data source's settings accept the danger. Whether that refuses its queries or is reported by a command depends on when anfra checks, which is [undecided](#when-anfra-checks-undecided):

```yaml
data_sources:
  warehouse:
    type: postgresql
    connection: …
    settings:
      allow_dangerous_privileges: true
```

| Database | Refuses when the login | Because SQL run through it can | How anfra checks |
|---|---|---|---|
| Postgres | is a superuser, or can switch to a superuser role (`SET ROLE`); is a member of `pg_execute_server_program`; has `CREATEROLE` on Postgres before 16, which can grant itself that role; or is a member of `pg_write_server_files` or `pg_read_server_files` | run commands on the database server, with `COPY … PROGRAM` (and, as a superuser, with untrusted languages such as `plpython3u`), or read and write its files | `rolsuper` and `rolcreaterole` in `pg_roles`, and `pg_has_role(current_user, …, 'MEMBER')`, which counts every role the login can `SET ROLE` to, inherited or not |
| SQL Server | is a sysadmin; has `CONTROL SERVER`; has `IMPERSONATE ANY LOGIN`, which can act as a sysadmin; or may execute `xp_cmdshell` | run commands on the database server, with `xp_cmdshell`. A sysadmin can turn `xp_cmdshell` on, even though it's off by default. | `IS_SRVROLEMEMBER('sysadmin')`, and `HAS_PERMS_BY_NAME` for the server permissions and for `master.sys.xp_cmdshell` |
| Oracle | has `CREATE EXTERNAL JOB` or `CREATE ANY JOB`, directly or through a role, enabled or not. The DBA role has both. | run commands on the database server, with a `DBMS_SCHEDULER` external job | `session_privs`, `user_sys_privs` and `role_sys_privs`, so a role the login can `SET ROLE` to counts too |
| MySQL | has the `FILE` privilege | read and write files on the database server (`LOAD_FILE`, `SELECT … INTO OUTFILE`), within the folders `secure_file_priv` allows | `information_schema.user_privileges`, the current account's global privileges |
| DuckDB | allows community extensions, or extension repositories other than DuckDB's own | install an extension that runs commands on the machine anfra runs on | `current_setting('allow_community_extensions')`, and `allow_extension_repositories` in `duckdb_settings()`, which has no such row before DuckDB 2.0 |

MySQL's `FILE`, like Postgres's file roles, is about files rather than commands. With `FILE`, SQL reads any file the MySQL server's OS user can read, and creates new files, as far as `secure_file_priv` allows: nothing when it's `NULL`, one folder when it names one (the default in MySQL's own packages), everywhere when it's empty. A file it writes can lead to commands: a script in a web server's folder, or a function library (a UDF, such as `sys_exec`) in the server's plugin folder. anfra refuses `FILE` whatever `secure_file_priv` says, so the refusal tells every such user. One who needs MySQL to read files narrows `secure_file_priv` to a folder, and accepts the danger.

DuckDB is checked by asking the database rather than reading the `path`, so the refusal is true whatever canal-query does: an older canal-query, which leaves community extensions on, is refused too. A DuckDB data source that needs a community extension sets both: `allow_community_extensions=true` in its `path`, and `allow_dangerous_privileges`. The first lets DuckDB load one, and the second accepts that anfra queries it. One that needs another extension repository does the same with `allow_extension_repositories`.

#### What the checks can't see

Every check reads what any login may read about itself, so a check never needs a privilege of its own. The checks catch the direct ways a login has a dangerous privilege, and the common ways it can switch one on. They don't catch every way a login can gain one:

- **MySQL roles.** A privilege granted to a MySQL 8 or MariaDB role is listed under the role, not the account, and expanding the account's roles takes more than one SELECT. A login that gets `FILE` through a role isn't refused.
- **SQL Server impersonation of one login,** with `IMPERSONATE` on a sysadmin's login rather than on any login, and longer chains, such as a TRUSTWORTHY database a sysadmin owns.
- **Oracle Java.** Java stored procedures granted file or OS permissions (`JAVASYSPRIV`, `DBMS_JAVA`) aren't checked.
- **Anything a database adds later,** or a server-side extension installed to run commands.

A login the checks can't see through runs, as one whose check fails does. That's why the [best practices](#best-practices) come first.

#### The setting

- **`allow_dangerous_privileges: true`** in a data source's `settings` accepts every danger anfra refuses: those of today, and any rule added later. Whoever sets it has accepted a very powerful login, so later rules don't ask again. If finer control is needed, the setting can later also take a list of the dangers it accepts, with `true` still meaning all of them.
- **It lives in `settings`,** where a data source's other options are, so a user has one place to look. `settings` was canal-query's options alone ([sidecars](sidecars.md)). anfra now reads this one key, and removes it before passing the rest to canal-query. A distinctive name keeps it from clashing with a key canal-query adds later.
- **A platform's data sources** carry it the same way. A platform that never allows dangerous privileges ignores it, or doesn't offer it.

#### The databases anfra doesn't check

On these, no login, however powerful, can make SQL run a command on a machine of the user's:

- **Redshift.** It has no `COPY … PROGRAM`, and no untrusted languages. Its Lambda UDFs call an AWS Lambda function that an AWS admin created and granted. The code runs in Lambda, not on a database server.
- **ClickHouse.** Its `executable()` table function and executable UDFs run only scripts in the server's `user_scripts` folder, which the server's admin puts there. SQL can't add a script. (`file()` reads only the server's `user_files` folder.)
- **Snowflake, BigQuery, Athena and Databricks.** These are managed services. Their UDFs run sandboxed on the provider's machines, and their external functions call endpoints that an admin set up beforehand.
- **Presto and Trino.** SQL has no way to run a command. What a query can reach is the connectors configured on the server.
- **MotherDuck.** canal always opens it with community extensions off and extension repositories forbidden, and a data source can't change either.

#### The refusal

Where anfra refuses a query (options 2 and 3 [below](#when-anfra-checks-undecided)), the query fails, as an error with a code, a message and details ([errors](errors.md)), and sends no SQL of its own. An explicit command (option 1) reports the same message for each dangerous data source. At the terminal:

```yaml
error:
  code: dangerous_privileges
  scope: user
  message: Data source "warehouse" connects as a Postgres superuser, so SQL run through it can run commands on the database server. Connect with a login that can only read the schemas your models use.
  details:
    data_source: warehouse
    privilege: superuser
  help: To query it anyway, accepting the danger, add allow_dangerous_privileges: true to the data source's settings in .anfra/data_sources.yml.
```

The messages, one for each reason:

| Reason | Message |
|---|---|
| Postgres superuser | Data source "warehouse" connects as a Postgres superuser, so SQL run through it can run commands on the database server. Connect with a login that can only read the schemas your models use. |
| Postgres superuser role | Data source "warehouse" connects as a member of a Postgres superuser role, which it can switch to, so SQL run through it can run commands on the database server. Connect with a login that can only read the schemas your models use. |
| Postgres role | Data source "warehouse" connects as a member of pg_execute_server_program, so SQL run through it can run commands on the database server. Connect with a login that can only read the schemas your models use. |
| Postgres `CREATEROLE` | Data source "warehouse" connects with the Postgres CREATEROLE attribute, which before Postgres 16 can grant itself pg_execute_server_program, so SQL run through it can run commands on the database server. Connect with a login that can only read the schemas your models use. |
| Postgres file roles | Data source "warehouse" connects as a member of pg_write_server_files, so SQL run through it can write files on the database server. Connect with a login that can only read the schemas your models use. (pg_read_server_files: "can read files".) |
| SQL Server sysadmin | Data source "warehouse" connects as a SQL Server sysadmin, so SQL run through it can run commands on the database server. Connect with a login that can only read the schemas your models use. |
| SQL Server `CONTROL SERVER` | Data source "warehouse" connects with the SQL Server CONTROL SERVER permission, so SQL run through it can run commands on the database server. Connect with a login that can only read the schemas your models use. |
| SQL Server `IMPERSONATE ANY LOGIN` | Data source "warehouse" connects with the SQL Server IMPERSONATE ANY LOGIN permission, which can act as a sysadmin, so SQL run through it can run commands on the database server. Connect with a login that can only read the schemas your models use. |
| SQL Server `xp_cmdshell` | Data source "warehouse" connects with permission to run xp_cmdshell, so SQL run through it can run commands on the database server. Connect with a login that can only read the schemas your models use. |
| Oracle | Data source "warehouse" connects with the Oracle CREATE EXTERNAL JOB privilege, so SQL run through it can run commands on the database server. Connect with a login that can only read the schemas your models use. |
| MySQL | Data source "warehouse" connects with the MySQL FILE privilege, so SQL run through it can read and write files on the database server. Connect with a login without FILE that can only read the schemas your models use. |
| DuckDB | Data source "shop" allows DuckDB community extensions, so SQL run through it can install one that runs commands on the machine anfra runs on. Remove allow_community_extensions=true from its path, unless your models need a community extension. |
| DuckDB extension repositories | Data source "shop" allows DuckDB extension repositories other than DuckDB's own, so SQL run through it can install an extension from one that runs commands on the machine anfra runs on. Remove allow_extension_repositories from its path, unless your models need an extension from such a repository. |

The Oracle message names the privilege the login has, `CREATE EXTERNAL JOB` when it has both. `CREATE ANY JOB` alone reaches commands too, because it can create a job in a schema that has `CREATE EXTERNAL JOB`, such as SYS.

The DuckDB community extensions message tells the reader to remove the setting from the path, which is the only way a released anfra turns community extensions on. A development build running an older canal-query has them on with nothing in the path. It's refused the same way, and its fix is a newer canal-query.

The messages stay host-neutral: they reach every host's callers, anfra Cloud's included. "The machine anfra runs on" is the user's laptop under `anfra serve`, and a platform's server under a platform. Only the CLI knows `.anfra/data_sources.yml`, so the CLI adds the `help` line, by the error's code, as it does for others.

#### When anfra checks: undecided

Where the check runs decides how much it protects and what it costs. **The trade-off between the safety it adds and the overhead it costs is the decision that blocks this design.** Three options follow, then what holds for any of them.

**1. An explicit command,** such as `anfra validate --data-sources`, or a platform's "test connection" when a user saves a data source.

- **Safety.** A login is checked only when someone runs the command. It reports a dangerous login, but refuses no query: a query never checks. CI can run it on every change to `data_sources.yml`, but it can't see a login's grants changing on the database server, or a variable in `.env`, unless it's run again.
- **Overhead.** None on queries. The command itself connects to every data source it checks.

**2. Pivotal commands,** such as `anfra serve` when it starts.

- **Safety.** A server checks its data sources once, and refuses to query the dangerous ones. A one-off CLI query, with no server running, isn't checked. Neither is a change while the server runs: an edit to `data_sources.yml` or `.env`, or a login's grants changing on the database server.
- **Overhead.** None on queries. The server's start connects to every data source, including ones no query uses, and is slower for it, or fails or waits when a warehouse is unreachable, unless that's tolerated.

**3. Every query,** before its SQL is sent, at the one place a statement meets its data source's connection, with each login's outcome kept for a while.

- **Safety.** No SQL runs on a login that hasn't been checked, from any command or host. A changed `data_sources.yml` or `.env` is a new login, checked when first used. A login's grants changing on the database server are seen once its outcome expires. A query answered from the cache sends no SQL, so it's neither checked nor refused.
- **Overhead.** One more statement before the query, for each login whose outcome isn't kept. Measured with a local Postgres, the check takes 0.6 ms on a pooled connection and 9 ms on a new one. A warm server, which pools connections, pays it once per login per expiry. A one-off CLI run pools nothing and keeps nothing between runs, so each of its queries pays a new connection: tens to hundreds of milliseconds against a remote warehouse (an estimate). Pooling within a one-off run would cut that to one round trip, and keeping outcomes on disk to one check per expiry.
- **How long an outcome is kept** sets how long a login that became dangerous on the server is still queried. A refusal kept would keep refusing a login that has since been fixed, so refusals might not be kept at all.
- **How a host takes part.** A host decides how data sources are kept safe, on every invocation that queries one (`query.DataSourceSafety`, as `CommandContext.DataSourceSafety`): anfra's guard (`query.DataSourceSafetyGuard`), one of its own, or `query.NoDataSourceSafety`, which lets every query run. An invocation without one is refused as the host's mistake, as one without data permissions is (`data_source_safety_missing`). A platform can then check a login once, when a user saves the data source, keep the outcome in its own store, and answer from it.

**Whatever the option:**

- **A data source that accepts the danger** isn't checked.
- **A check that fails isn't a refusal.** If the check's own SQL fails (an old Postgres without `pg_execute_server_program`, a login that can't read `session_privs`), anfra logs it and goes on. A database anfra doesn't check is never queried for it.
- **The check is its own small statement,** sent through canal-query like a query, keyed by the data source's type and who it connects as: its identity, as the query cache's key holds it ([query cache](query-cache.md#keys)).

#### What it costs

- **New users meet it early.** A Postgres in Docker, or Postgres.app, connects as a superuser by default, and many MySQL logins have `ALL PRIVILEGES ON *.*`, which includes `FILE`. Their first query is refused, or their first check reports it. The message says how to fix it, and the setup-repo skill creates a reader login, or offers the setting for a local database.
- **anfra's own fixtures connect as a superuser.** The dev warehouse (`docker-compose.dev.yml`) and the real-sidecar tests' repo connect as `anfra`. Their data source sets `allow_dangerous_privileges`, or `dev/seed.sql` creates a reader login for them.

## Best practices

anfra's defaults and refusals catch some mistakes, not all of them. These are what keep a data source safe, and they're the user's to do:

- **Connect with a least-privilege login.** Give anfra a login of its own that can only read the schemas your models use. Never connect as a superuser, sysadmin, DBA or root. In Postgres, for example:

  ```sql
  CREATE ROLE anfra_reader LOGIN PASSWORD '…';
  GRANT USAGE ON SCHEMA analytics TO anfra_reader;
  GRANT SELECT ON ALL TABLES IN SCHEMA analytics TO anfra_reader;
  ALTER DEFAULT PRIVILEGES IN SCHEMA analytics GRANT SELECT ON TABLES TO anfra_reader;
  ```

- **Run anfra and local databases in containers.** A shell command that gets through then reaches only the container: not your home folder, your SSH keys, or other projects. Run as a user other than root, which anfra's Docker image does, and mount only the files anfra needs, read-only where you can. Keep a database server you run yourself away from machines that hold anything sensitive.
- **Protect who can send SQL.** Whoever can reach `anfra serve` can send raw SQL through every data source. Keep it on `127.0.0.1`, its default. To serve other people, put it behind your own sign-in (an SSO proxy), or use a platform that controls access ([security](security.md#the-server-has-no-authentication)).
- **Limit what MySQL's `FILE` reaches,** if a login needs it. Set `secure_file_priv` to the one folder your models read from, then accept the danger in the data source's settings.
- **Open DuckDB files read-only, and keep them in.** Add `access_mode=read_only` to a DuckDB data source's `path`, and `enable_external_access=false` when its models read only the database file, so SQL can't read or write other files. `anfra init --example` sets both for its sample database. Don't turn community extensions or extension repositories back on unless a model needs one.
- **Keep credentials out of the repo's history** ([security](security.md#credentials)).

## Open questions

- **Accepting dangers one by one.** `allow_dangerous_privileges` accepts every danger, later ones included. A list of the dangers a data source accepts would let a later rule still refuse it.
- **When anfra checks** ([above](#when-anfra-checks-undecided)), which blocks the rest.

Related: [security](security.md), [environment variables in data sources](data-sources-env.md), [errors](errors.md), [query cache](query-cache.md), [sidecars](sidecars.md).
