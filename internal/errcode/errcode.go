// Package errcode is the engine's namespace, and the error codes no one domain
// owns: what Dispatch can fail with whatever a command does. A code that belongs
// to a domain lives with it, beside the details it carries (query_invalid, with
// its QueryValidation, is the query package's). The engine package re-exports
// every code, and lists them all, by namespace, with engine.ErrorCodes.
//
// The codes carry a scope but no status: the CLI has none, and a host assigns
// its own when it translates an engine error to one of its codes. Args the
// engine refuses are apperr's generic validation_failed, with a violation per
// arg by its canonical name. Anything else Dispatch returns is unclassified,
// and a host treats it as internal_server_error.
package errcode

import "github.com/holistics/anfra/shared/apperr"

// NS is the engine's namespace, for its codes and its steps.
var NS = apperr.DefineNamespace("anfra")

var (
	UnknownCommand     = apperr.DefinePublicCode(NS, "unknown_command", apperr.Client, "No such command.")
	DataPermsMissing   = apperr.DefinePublicCode(NS, "data_perms_missing", apperr.Client, "No data permissions were decided.")
	SidecarUnavailable = apperr.DefinePublicCode(NS, "sidecar_unavailable", apperr.Server, "A sidecar (a process anfra runs to compile AML or run queries) is unavailable.")
	// SidecarExited: a sidecar exited while running the request. It may have done
	// the work before it exited, so, unlike with SidecarUnavailable, sending the
	// request again may do the work twice. Only a sidecar that anfra started is
	// known to have exited: a request that one at a URL was running fails with
	// SidecarUnavailable, though it may have done the work too.
	SidecarExited = apperr.DefinePublicCodeWith[SidecarExit](NS, "sidecar_exited", apperr.Server, "A sidecar (a process anfra runs to compile AML or run queries) exited while running the request.")
	// QueryFailed: the data source did not run the query — the database
	// rejecting it, or the data source unreachable, or its credentials refused:
	// what canal-query scopes "User", without saying which. Each is the user's to
	// fix, the query or the data source, never the server's; so user scope, with
	// the data source's own message. canal-query failing itself ("Server"), or
	// refusing a request the engine built wrong ("Client"), is the server's, and
	// is no query_failed: an internal error.
	//
	// TODO: when canal-query says which of its "User" cases it is, a query the
	// database rejects becomes query_invalid's, and this the data source's.
	QueryFailed = apperr.DefinePublicCode(NS, "query_failed", apperr.User, "The query failed to run on its data source.")
	// DataPermsUnenforceable: the caller's data permissions are governed, and
	// the query cannot be — raw SQL, which no rule is compiled into. A host that
	// decided the caller may run it states that with Ungoverned.
	DataPermsUnenforceable = apperr.DefinePublicCode(NS, "data_perms_unenforceable", apperr.Client,
		"These data permissions cannot be applied to this query.")
	// ExportsUnavailable: the server stores no exports (it provides no
	// command.ExportStore), so an export cannot be made here.
	ExportsUnavailable = apperr.DefinePublicCode(NS, "exports_unavailable", apperr.Server, "This server cannot make exports.")
	// LocalRepoNotAllowed: an invocation on a local repo from a host that did not
	// allow local repos (CommandContext.AllowLocalRepo). A host mistake, as
	// DataPermsMissing is: a platform serving managed repos never builds a local
	// one, and one that serves a directory says so.
	LocalRepoNotAllowed = apperr.DefinePublicCode(NS, "local_repo_not_allowed", apperr.Client, "This host does not allow local repos.")
	// CacheDisabled: the repo, or whoever runs anfra, turned the query cache
	// off, so an operation on it has nothing to act on.
	CacheDisabled = apperr.DefinePublicCode(NS, "cache_disabled", apperr.User, "The query cache is turned off.")
	// CacheMiss: a query asked to be answered from the cache only
	// (cache.cached_only), and its result isn't cached, or is older than its
	// cache.duration accepts. Nothing ran on the warehouse.
	CacheMiss = apperr.DefinePublicCode(NS, "cache_miss", apperr.Client, "The query's result isn't cached.")
	// CacheUnavailable: the query cache isn't working (its store can't be
	// opened). Its cause is in the log, for whoever runs anfra.
	CacheUnavailable = apperr.DefinePublicCode(NS, "cache_unavailable", apperr.Server, "The query cache isn't working.")
	// RepoSettingsInvalid: the repo's settings (.anfra/config.yml) hold a key
	// or a value anfra doesn't take. A query is refused rather than run with
	// defaults the repo may not mean, such as another week start day.
	RepoSettingsInvalid = apperr.DefinePublicCode(NS, "repo_settings_invalid", apperr.User, "The repo's settings can't be used.")
	// DatasetNotListedInApp: a call from a Data App named a dataset that the Data
	// App doesn't list as one it uses (<meta name="anfra-datasets">), or SQL,
	// which names none.
	DatasetNotListedInApp = apperr.DefinePublicCode(NS, "dataset_not_listed_in_app", apperr.User, "The Data App doesn't list that dataset.")
	// NotDeclaredInApp: a query from a Data App that declares its queries, which it
	// doesn't declare, or which changes one in a way its controls don't. No one may
	// run it from the app, whatever they may query elsewhere.
	NotDeclaredInApp = apperr.DefinePublicCode(NS, "not_declared_in_app", apperr.User, "The Data App doesn't declare that query.")
	// ExploratoryQueriesNotAllowed: a query opened from an app that a Data
	// App declares (parent_call_origin), whose declaration doesn't allow such
	// queries.
	ExploratoryQueriesNotAllowed = apperr.DefinePublicCode(NS, "exploratory_queries_not_allowed", apperr.User, "This app doesn't allow exploratory queries.")
	// AppDeclarationInvalid: a query from a Data App whose declaration has
	// mistakes. None of its queries run until its author fixes them.
	AppDeclarationInvalid = apperr.DefinePublicCode(NS, "app_declaration_invalid", apperr.User, "The Data App's declaration has mistakes.")
	// SeedsExpired: a declared query from a Data App, as of a time too long ago for
	// a page to be continuing a result. The page runs the query again, without
	// seeds.
	SeedsExpired = apperr.DefinePublicCode(NS, "seeds_expired", apperr.Client, "The query's results are out of date. Run it again.")
)

// SidecarExit is which sidecar exited, and how. It holds no SQL, path or data, so
// any client may see it. sidecar.Process.ExitCode says what the codes mean on
// Linux, macOS and Windows, with references.
type SidecarExit struct {
	Sidecar  string `json:"sidecar" doc:"the sidecar's name, such as canal-query"`
	ExitCode int    `json:"exit_code" doc:"the exit code of the sidecar's process. If a signal killed the process, 128 plus the signal's number, such as 137 for SIGKILL"`
}
