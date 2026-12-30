// WARNING: unused. Nothing in this file is called by anfra yet: no query is
// checked or refused. When anfra checks a data source is undecided
// (docs/designs/data-source-safety.md#when-anfra-checks-undecided).

package query

import (
	"context"
	"fmt"
	"sync"

	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/jsonkit"
)

// DataSourceSafety decides whether a query may run on its data source
// (docs/designs/data-source-safety.md): a query runs only if Check returns
// nil. A host decides which one an invocation uses: anfra's
// DataSourceSafetyGuard, one of its own, or NoDataSourceSafety, which lets
// every query run.
//
// WARNING: unused. Nothing in anfra calls this yet: when anfra checks a data
// source is undecided (docs/designs/data-source-safety.md#when-anfra-checks-undecided).
type DataSourceSafety interface {
	// Check refuses q when its data source isn't safe to query, with
	// DangerousPrivileges for a login with a dangerous privilege. canal runs
	// whatever SQL the check needs.
	Check(ctx context.Context, canal *canalquery.Client, q DataSourceQuery) error
}

// NoDataSourceSafety lets every query run: a host's decision that it keeps its
// data sources safe itself, or not at all.
//
// WARNING: unused. Nothing in anfra calls this yet: when anfra checks a data
// source is undecided (docs/designs/data-source-safety.md#when-anfra-checks-undecided).
type NoDataSourceSafety struct{}

// Check lets q run.
func (NoDataSourceSafety) Check(context.Context, *canalquery.Client, DataSourceQuery) error {
	return nil
}

// DataSourceSafetyGuard refuses queries on data sources that aren't safe to
// query (docs/designs/data-source-safety.md): today, those whose login has a
// dangerous privilege, one that lets SQL run through it do more than read data,
// such as running commands on the database server, or reading and writing its
// files. It checks each login once, and keeps the outcome for as long as the
// guard lives. Safe for concurrent use.
//
// WARNING: unused. Nothing in anfra calls this yet: when anfra checks a data
// source is undecided (docs/designs/data-source-safety.md#when-anfra-checks-undecided).
type DataSourceSafetyGuard struct {
	report func(context.Context, error)

	mu sync.Mutex
	// privileges are each checked login's dangerous privilege, by its data
	// source's type and identity: "" when it has none, or its check failed.
	privileges map[loginKey]string
}

// loginKey is a login as DataSourceSafetyGuard tells one from another: who its
// data source connects as, on which type of database.
type loginKey struct{ dbType, identity string }

// NewDataSourceSafetyGuard is a guard that has checked no login yet, and
// tells report why a login's check failed. A failed check refuses nothing.
func NewDataSourceSafetyGuard(report func(ctx context.Context, err error)) *DataSourceSafetyGuard {
	return &DataSourceSafetyGuard{report: report, privileges: map[loginKey]string{}}
}

// DangerousPrivileges is a query refused because its data source's login has a
// dangerous privilege, and the data source doesn't accept the danger
// (datasource.DataSource.AllowDangerousPrivileges). Which privilege is in its
// details.
//
// WARNING: no query fails with it yet (see DataSourceSafetyGuard). It's
// defined, so it's listed in the engine's codes (engine.ErrorCodes).
var DangerousPrivileges = apperr.DefinePublicCodeWith[DangerousPrivilege](errcode.NS, "dangerous_privileges", apperr.User,
	"The data source's login has dangerous privileges.")

// DangerousPrivilege is the dangerous privilege a data source's login has.
type DangerousPrivilege struct {
	DataSource string `json:"data_source"`
	Privilege  string `json:"privilege" doc:"as its database names it, such as superuser (Postgres), sysadmin (SQL Server), CREATE EXTERNAL JOB (Oracle), FILE (MySQL), or allow_community_extensions or allow_extension_repositories (DuckDB)"`
}

// Check refuses q, with DangerousPrivileges, when the login its data source
// connects with has a dangerous privilege, unless the data source accepts the
// danger. It lets q run when anfra doesn't check its type of database, or the
// check failed. A login is checked once, unless its data source has no
// identity (datasource.DataSource.Identity), which is then checked each time.
// canal runs the check.
func (g *DataSourceSafetyGuard) Check(ctx context.Context, canal *canalquery.Client, q DataSourceQuery) error {
	if q.ds.AllowDangerousPrivileges {
		return nil
	}
	check, ok := privilegeChecks[q.ds.DBType]
	if !ok {
		return nil
	}
	key := loginKey{dbType: q.ds.DBType, identity: q.ds.Identity}
	g.mu.Lock()
	privilege, checked := g.privileges[key]
	g.mu.Unlock()
	if !checked {
		var err error
		privilege, err = check.privilege(ctx, canal, q)
		if err != nil {
			if ctx.Err() != nil {
				return nil // cut short: check again next time
			}
			g.report(ctx, fmt.Errorf("check the login of data source %q: %w", q.ds.Name, err))
		}
		if key.identity != "" {
			g.mu.Lock()
			g.privileges[key] = privilege
			g.mu.Unlock()
		}
	}
	if privilege == "" {
		return nil
	}
	return apperr.NewWith(DangerousPrivileges, check.message(q.ds.Name, privilege),
		DangerousPrivilege{DataSource: q.ds.Name, Privilege: privilege})
}

// privilegeCheck is how one type of database's logins are checked: SQL that
// answers one row of one column, the dangerous privilege the login has, or
// NULL; and the refusal's message for each privilege, a format taking the data
// source's name.
type privilegeCheck struct {
	sql      string
	messages map[string]string
}

// privilege is the dangerous privilege q's login has, "" for
// none, as c's SQL answers it, run by canal.
func (c privilegeCheck) privilege(ctx context.Context, canal *canalquery.Client, q DataSourceQuery) (string, error) {
	st, err := on(q.ds, canalquery.Statement{SQL: c.sql, DBType: q.ds.DBType, TruncateRows: 1})
	if err != nil {
		return "", err
	}
	res, err := canal.Execute(ctx, st)
	if err != nil {
		return "", err
	}
	if len(res.Rows) == 0 {
		return "", nil
	}
	var row []*string
	if err := jsonkit.Unmarshal(res.Rows[0], &row); err != nil {
		return "", fmt.Errorf("read the check's row: %w", err)
	}
	if len(row) != 1 {
		return "", fmt.Errorf("the check answered %d columns, not 1", len(row))
	}
	if row[0] == nil || *row[0] == "" {
		return "", nil
	}
	if _, known := c.messages[*row[0]]; !known {
		return "", fmt.Errorf("the check answered %q, which isn't a privilege it refuses", *row[0])
	}
	return *row[0], nil
}

// message is the refusal's message for privilege, on the data source named
// dataSource.
func (c privilegeCheck) message(dataSource, privilege string) string {
	return fmt.Sprintf(c.messages[privilege], dataSource)
}

// readOnlyLoginFix ends the refusal of a login that can run commands or
// reach files on its database server.
const readOnlyLoginFix = "Connect with a login that can only read the schemas your models use."

// privilegeChecks are the checks of each type of database whose logins anfra
// checks, by canal-query's name for the type.
var privilegeChecks = map[string]privilegeCheck{
	"postgresql": {
		// pg_has_role(…, 'MEMBER') counts every role the login can SET ROLE to,
		// inherited or not, and is true of every role for a superuser. Before
		// Postgres 16, CREATEROLE can grant any role but superuser, its own login
		// included.
		sql: `SELECT CASE ` +
			`WHEN (SELECT rolsuper FROM pg_roles WHERE rolname = current_user) THEN 'superuser' ` +
			`WHEN EXISTS (SELECT 1 FROM pg_roles WHERE rolsuper AND pg_has_role(current_user, oid, 'MEMBER')) THEN 'superuser role' ` +
			`WHEN pg_has_role(current_user, 'pg_execute_server_program', 'MEMBER') THEN 'pg_execute_server_program' ` +
			`WHEN current_setting('server_version_num')::int < 160000 ` +
			`AND (SELECT rolcreaterole FROM pg_roles WHERE rolname = current_user) THEN 'CREATEROLE' ` +
			`WHEN pg_has_role(current_user, 'pg_write_server_files', 'MEMBER') THEN 'pg_write_server_files' ` +
			`WHEN pg_has_role(current_user, 'pg_read_server_files', 'MEMBER') THEN 'pg_read_server_files' END`,
		messages: map[string]string{
			"superuser":                 "Data source %q connects as a Postgres superuser, so SQL run through it can run commands on the database server. " + readOnlyLoginFix,
			"superuser role":            "Data source %q connects as a member of a Postgres superuser role, which it can switch to, so SQL run through it can run commands on the database server. " + readOnlyLoginFix,
			"pg_execute_server_program": "Data source %q connects as a member of pg_execute_server_program, so SQL run through it can run commands on the database server. " + readOnlyLoginFix,
			"CREATEROLE":                "Data source %q connects with the Postgres CREATEROLE attribute, which before Postgres 16 can grant itself pg_execute_server_program, so SQL run through it can run commands on the database server. " + readOnlyLoginFix,
			"pg_write_server_files":     "Data source %q connects as a member of pg_write_server_files, so SQL run through it can write files on the database server. " + readOnlyLoginFix,
			"pg_read_server_files":      "Data source %q connects as a member of pg_read_server_files, so SQL run through it can read files on the database server. " + readOnlyLoginFix,
		},
	},
	"sqlserver": {
		sql: `SELECT CASE WHEN IS_SRVROLEMEMBER('sysadmin') = 1 THEN 'sysadmin' ` +
			`WHEN HAS_PERMS_BY_NAME(NULL, NULL, 'CONTROL SERVER') = 1 THEN 'CONTROL SERVER' ` +
			`WHEN HAS_PERMS_BY_NAME(NULL, NULL, 'IMPERSONATE ANY LOGIN') = 1 THEN 'IMPERSONATE ANY LOGIN' ` +
			`WHEN HAS_PERMS_BY_NAME('master.sys.xp_cmdshell', 'OBJECT', 'EXECUTE') = 1 THEN 'xp_cmdshell' END`,
		messages: map[string]string{
			"sysadmin":              "Data source %q connects as a SQL Server sysadmin, so SQL run through it can run commands on the database server. " + readOnlyLoginFix,
			"CONTROL SERVER":        "Data source %q connects with the SQL Server CONTROL SERVER permission, so SQL run through it can run commands on the database server. " + readOnlyLoginFix,
			"IMPERSONATE ANY LOGIN": "Data source %q connects with the SQL Server IMPERSONATE ANY LOGIN permission, which can act as a sysadmin, so SQL run through it can run commands on the database server. " + readOnlyLoginFix,
			"xp_cmdshell":           "Data source %q connects with permission to run xp_cmdshell, so SQL run through it can run commands on the database server. " + readOnlyLoginFix,
		},
	},
	"oracledb": {
		// session_privs holds the roles enabled now; user_sys_privs and
		// role_sys_privs, what is granted directly and to every role granted, so a
		// role the login can SET ROLE to counts too. MAX prefers CREATE EXTERNAL
		// JOB, which the refusal then names, to CREATE ANY JOB.
		sql: `SELECT MAX(privilege) FROM (` +
			`SELECT privilege FROM session_privs UNION ALL ` +
			`SELECT privilege FROM user_sys_privs UNION ALL ` +
			`SELECT privilege FROM role_sys_privs` +
			`) WHERE privilege IN ('CREATE EXTERNAL JOB', 'CREATE ANY JOB')`,
		messages: map[string]string{
			"CREATE EXTERNAL JOB": "Data source %q connects with the Oracle CREATE EXTERNAL JOB privilege, so SQL run through it can run commands on the database server. " + readOnlyLoginFix,
			"CREATE ANY JOB":      "Data source %q connects with the Oracle CREATE ANY JOB privilege, so SQL run through it can run commands on the database server. " + readOnlyLoginFix,
		},
	},
	"mysql": {
		// USER_PRIVILEGES holds the current account's global privileges, not its
		// roles'. GRANTEE is quoted, as 'user'@'host'.
		sql: `SELECT MAX(privilege_type) FROM information_schema.user_privileges ` +
			`WHERE privilege_type = 'FILE' AND grantee = CONCAT('''', SUBSTRING_INDEX(CURRENT_USER(), '@', 1), '''@''', SUBSTRING_INDEX(CURRENT_USER(), '@', -1), '''')`,
		messages: map[string]string{
			"FILE": "Data source %q connects with the MySQL FILE privilege, so SQL run through it can read and write files on the database server. Connect with a login without FILE that can only read the schemas your models use.",
		},
	},
	"duckdb": {
		// DuckDB before 2.0 has no allow_extension_repositories, nor what it
		// allows. current_setting fails on a setting it doesn't know, which would
		// let the query run, so duckdb_settings() is read instead.
		sql: `SELECT CASE WHEN current_setting('allow_community_extensions') THEN 'allow_community_extensions' ` +
			`WHEN EXISTS (SELECT 1 FROM duckdb_settings() ` +
			`WHERE name = 'allow_extension_repositories' AND lower(value) <> 'forbidden') THEN 'allow_extension_repositories' END`,
		messages: map[string]string{
			"allow_community_extensions":   "Data source %q allows DuckDB community extensions, so SQL run through it can install one that runs commands on the machine anfra runs on. Remove allow_community_extensions=true from its path, unless your models need a community extension.",
			"allow_extension_repositories": "Data source %q allows DuckDB extension repositories other than DuckDB's own, so SQL run through it can install an extension from one that runs commands on the machine anfra runs on. Remove allow_extension_repositories from its path, unless your models need an extension from such a repository.",
		},
	},
}
