// Package engine is the anfra engine's public Go API: with the shared packages
// hosts build on (shared/apperr, appstep and apptracing, which classify its
// errors; shared/apikit, httpkit and requestid, the API framework its operations
// are served by), the only packages outside internal/ that another module may
// import.
//
// It exists so that a separate application — a server, a hosted product, a
// different front end — can run anfra commands in-process, with the same
// registry and therefore the same semantics as the `anfra` CLI. Everything
// reaches commands through Dispatch, so the two surfaces cannot drift.
//
// # What this package is for
//
// Keeping the surface small is the point, not an accident. Everything the
// engine knows how to do is reachable through Dispatch, and everything else
// here exists only to build one call: connect to sidecars, open a repo, state
// what the caller may see. The exceptions are what reads a Data App's
// definition: ReadDataApp, for Invocation.LoadDataApp, CompileDataAppQueries,
// which compiles ahead what checking its calls may need, and ReadDeclaredApp, with
// the types that check a page's calls against what it answers. None is a
// command, and nothing serves them. If a symbol below is not needed for that,
// it should not be here — and if something in internal/ is needed and is not
// here, adding it is a deliberate act rather than an import away.
//
// # What this package is NOT for
//
// The engine makes no access decisions. There is no principal, no role and no
// policy anywhere in this API. A host decides whether a caller may run a
// command before it calls Dispatch; what crosses this boundary is the
// consequence of that decision — the data restrictions that apply — and never
// its inputs. The tenant an invocation acts for (TenantID) crosses it too, but
// only to keep tenants apart: their warehouse connections and their cached
// results. The engine decides nothing by it. See DataPerms and Attribution, which look
// alike and are emphatically not the same thing.
//
// # Stability
//
// This package is versioned with the module. Everything under internal/ is not
// part of it and may change in any release; if you find yourself wanting
// something from there, open an issue rather than a fork.
package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/holistics/anfra/internal/app"
	"github.com/holistics/anfra/internal/appdeclaration"
	"github.com/holistics/anfra/internal/attribution"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/command/catalog"
	querycmd "github.com/holistics/anfra/internal/command/query"
	"github.com/holistics/anfra/internal/command/show"
	"github.com/holistics/anfra/internal/dataapp"
	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/query"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/apikit"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/repoformat"
)

// The types below are aliases, not wrappers: an engine.Request IS an
// app.Request. That keeps this package free of conversion code that could drift
// from what it converts, and lets a caller implement or compose these types
// without importing anything internal.
type (
	// Request is a command invocation: a name plus its arguments. It mirrors a
	// CLI invocation, and it is the untrusted half of a call — decode it from a
	// request body if you like.
	Request = app.Request

	// Response is the envelope every command returns: an explicit status plus a
	// result payload.
	Response = app.Response

	// Status is a command's explicit outcome. A command that ran correctly but
	// produced an invalid result (a failed validation, say) reports
	// StatusInvalid, which is not an error.
	Status = app.Status

	// Clients are the sidecar clients commands run against. Build one with
	// Connect.
	Clients = command.Clients

	// Repo is the AML repo an invocation acts on: a directory (OpenRepo), or a
	// managed repo, which the platform keeps and the engine reads at a revision
	// (ManagedRepo). It exposes no directory: a command that needs one (the search
	// catalog) refuses a managed repo, rather than reading an empty path.
	Repo = repo.Repo

	// DataSource is one data source: its name, its type (the SQL dialect), its
	// connection, which never leaves the host, and its settings for the query
	// engine (timeouts, SSL and the like; none for the defaults).
	DataSource = datasource.DataSource
	// Dialect is a data source as compiling needs it: its name and type, no
	// connection.
	Dialect = datasource.Dialect
	// DataSources is how the engine reaches a repo's data sources, as a host
	// supplies them on an Invocation (Invocation.DataSources): every one's
	// dialect, to compile; one connection, only to run a query on the data source
	// it targets; neither, to validate. A host implements it over its own store,
	// where Connection is the one place a data source's connection is retrieved
	// and its use authorized. Required for a managed repo, which has no
	// data_sources.yml, for the commands that compile or run a query.
	DataSources = datasource.DataSources
	// DataPermMode is how the SQL a connection carries reads the data, as the
	// engine states it when it asks DataSources.Connection: governed, compiled
	// from a dataset with the invocation's DataPerms in it; or ungoverned, as
	// written. A host may refuse a mode it did not grant the call on that data
	// source — a second gate, behind its authorization and DataPerms, which must
	// be right on their own.
	DataPermMode = datasource.DataPermMode
	// DataSourceSet is DataSources held in memory, by name: for a host that
	// already holds them all.
	DataSourceSet = datasource.Set

	// Attributes are caller attributes that the repo's data rules are evaluated
	// against — a region, a department, an email. They are decision-bearing: the
	// compiler reads them, and changing one changes which rows come back.
	Attributes = dataperm.Attributes

	// DataPerms is how a caller's queries may read the data, for one
	// invocation: governed, through the semantic layer with the repo's rules
	// applied; or ungoverned, raw SQL included. It cannot be built with a struct
	// literal: use Governed or Ungoverned, so that "ungoverned" is something a
	// host states rather than something it defaults into by leaving a field
	// blank.
	DataPerms = dataperm.Set

	// Attribution names the caller of one invocation for logs, spans and audit
	// records — a tenant, a user, a session, a request id, whatever you can
	// attribute by.
	//
	// It is tracing baggage and nothing else. No command reads it and it never
	// reaches the compiler. If a value must change which rows a query returns,
	// it belongs in Attributes, and the engine enforces that separation rather
	// than trusting this comment.
	Attribution = attribution.Fields

	// Invocation is everything a command runs against other than its arguments.
	// It is the trusted half of a call: build it server-side and never decode it
	// from a request body, or a caller could assert their own permissions.
	Invocation = command.CommandContext

	// QueryLimits bound what a query may cost the host, set on an Invocation as
	// QueryLimits. The zero value is the defaults (a million result rows).
	QueryLimits = query.Limits

	// DangerousPrivilege is the details of DangerousPrivileges: the data source
	// and the dangerous privilege its login has.
	DangerousPrivilege = query.DangerousPrivilege

	// QueryDefaults are what a repo's queries get when they set none (a time
	// zone, a week start day, a cache duration), and which of them a query
	// can't change, set on an Invocation as QueryDefaults. The zero value is
	// anfra's defaults (UTC, Monday, uncached), none locked. Check them when
	// they're saved: a query refuses defaults Check refuses, with
	// RepoSettingsInvalid. See docs/designs/query-settings.md.
	QueryDefaults = command.QueryDefaults

	// ExportStore is where exports go, set on an Invocation as Exports: a file
	// written once, then a link to it that expires. A host provides its own
	// (object storage and presigned URLs, say); without one, an export fails
	// with ExportsUnavailable. See docs/designs/exports.md.
	ExportStore = command.ExportStore
	// Export is one file an ExportStore is writing.
	Export = command.Export
	// ExportLink is an export's answer: where to download its file, until when.
	ExportLink = command.ExportLink

	// Observers are who the engine tells of what a command does as it does it,
	// one per capability, set on an Invocation as Observers; each nil when
	// nobody listens. A host that records them sets the ones it records.
	Observers = command.Observers
	// QueryObserver is told of each query a command runs on a warehouse:
	// compiled, on the warehouse, finished.
	QueryObserver = command.QueryObserver
	// QueryID matches a query's calls to its QueryObserver.
	QueryID = command.QueryID
	// CompiledQuery is a query as it is sent to its data source.
	CompiledQuery = command.CompiledQuery
	// FinishedQuery is how a query ended: its rows, bytes scanned, timings
	// and error.
	FinishedQuery = command.FinishedQuery
	// Timings are a run's timeline: when each of its steps started, and when it
	// ended. A query's are its FinishedQuery's.
	Timings = command.Timings
	// TimedStep is when one step of a run started.
	TimedStep = command.TimedStep
)

const (
	// StatusOK reports a command that ran and produced a valid result.
	StatusOK = app.StatusOK
	// StatusInvalid reports a command that ran correctly and produced a result
	// that is not valid — validation diagnostics, typically. It is an outcome,
	// not a failure to run.
	StatusInvalid = app.StatusInvalid
)

// The codes Dispatch fails with, beside apperr.ValidationFailed for args it
// refuses (an arg unknown, missing, malformed, conflicting with another, or not
// applicable; its violations name each one). They carry a scope and no status:
// a host translates them to its own codes where it calls Dispatch
// (apperr.Translate), and treats anything else Dispatch returns as an internal
// error.
var (
	// UnknownCommand: the request names no registered command.
	UnknownCommand = errcode.UnknownCommand
	// DataPermsMissing: the Invocation's DataPerms were never decided.
	DataPermsMissing = errcode.DataPermsMissing
	// DataPermsUnenforceable: the Invocation's DataPerms are Governed, and the
	// query cannot be governed (raw SQL). A host that authorized the caller on
	// the data source states Ungoverned.
	DataPermsUnenforceable = errcode.DataPermsUnenforceable
	// SidecarUnavailable: a sidecar the command needs did not respond, or is
	// not connected.
	SidecarUnavailable = errcode.SidecarUnavailable
	// QueryInvalid: a query that cannot run or compile, with its diagnostics.
	QueryInvalid = query.QueryInvalid
	// QueryFailed: the data source did not run the query — the database
	// rejecting it, the data source unreachable, or its credentials refused —
	// with its own message. User scope: the query or the data source is the
	// user's to fix. Which of these it is is not told apart yet.
	QueryFailed = errcode.QueryFailed
	// ExportsUnavailable: an export, on an Invocation with no Exports store.
	ExportsUnavailable = errcode.ExportsUnavailable
	// ResultTooLarge: a query whose result has more rows than the Invocation's
	// QueryLimits allow; it fails rather than being cut short.
	ResultTooLarge = query.ResultTooLarge
	// PageTooLarge: a page of a query's result, answered whole, larger in bytes
	// than the Invocation's QueryLimits allow; it fails rather than being cut
	// short, so that page numbers stay exact.
	PageTooLarge = query.PageTooLarge
	// DangerousPrivileges: a query on a data source whose login has a dangerous
	// privilege, one that lets SQL run through it do more than read data, while
	// the data source doesn't accept the danger. User scope: the data source is
	// the user's to fix. Its details are DangerousPrivilege. No query fails with
	// it yet: when anfra checks a data source is undecided
	// (docs/designs/data-source-safety.md).
	DangerousPrivileges = query.DangerousPrivileges
	// ErrUnknownDataSource is what DataSources.Connection answers for a name the
	// repo has no data source by.
	ErrUnknownDataSource = datasource.ErrUnknown

	// LocalRepoNotAllowed: an Invocation on a local repo (OpenRepo) without
	// AllowLocalRepo. A host mistake, never declared by an op.
	LocalRepoNotAllowed = errcode.LocalRepoNotAllowed

	// CacheDisabled: an operation on the query cache (core.cache.clean), or a
	// query with cache.cached_only, when the invocation has none, or it is
	// turned off.
	CacheDisabled = errcode.CacheDisabled
	// CacheMiss: a query with cache.cached_only whose result isn't cached, or
	// is older than its cache.duration accepts. Nothing ran on the warehouse.
	CacheMiss = errcode.CacheMiss
	// CacheUnavailable: an operation on the query cache, or a query with
	// cache.cached_only, when the cache can't be used. The cause went to the
	// cache's Report.
	CacheUnavailable = errcode.CacheUnavailable
	// RepoSettingsInvalid: a query, when the Invocation's QueryDefaults carry
	// an Err, or don't pass their Check.
	RepoSettingsInvalid = errcode.RepoSettingsInvalid
	// DatasetNotListedInApp: a call from a Data App named a dataset the Data App
	// doesn't list, or SQL, whoever opened the app (Invocation.LoadDataApp).
	DatasetNotListedInApp = errcode.DatasetNotListedInApp
	// NotDeclaredInApp: a query from an app that a Data App declares, which it
	// doesn't declare, or which changes one in a way the app's controls don't.
	NotDeclaredInApp = errcode.NotDeclaredInApp
	// AppDeclarationInvalid: a query from a Data App whose app declaration has
	// mistakes. None run until they're fixed.
	AppDeclarationInvalid = errcode.AppDeclarationInvalid
	// SeedsExpired: a declared query from a Data App, as of a time more than a day
	// ago.
	SeedsExpired = errcode.SeedsExpired
)

// Namespace is the engine's namespace, for its codes and its steps: anfra.
var Namespace = errcode.NS

// ErrorCodes lists the engine's own codes Dispatch can fail with — every one
// but the generic validation_failed — with its scope and details type: for a
// host to test that it translates each of them, and fail its build on one added
// by an anfra core upgrade.
func ErrorCodes() []apperr.Code { return apperr.Codes(errcode.NS) }

// Ungoverned states that this caller's queries may read the data as written:
// raw SQL runs, and no rule applies. It is an answer, not a default: Dispatch
// refuses an Invocation whose DataPerms nobody set, so a host that has not
// thought about permissions cannot accidentally get ungoverned access.
func Ungoverned() DataPerms { return dataperm.Ungoverned() }

// Governed states that this caller's queries reach the data only through the
// semantic layer, with the repo's rules evaluated against attrs: raw SQL (a SQL
// query, or a SQL passthrough function written in an AQL query) is refused,
// even with no attributes. A rule that reads an attribute attrs lacks grants
// nothing.
func Governed(attrs Attributes) DataPerms { return dataperm.Governed(attrs) }

// OpenRepo resolves an AML repo directory to its identity and state layout. It
// creates no directories and does not validate the contents. A command on it is
// refused unless the Invocation sets AllowLocalRepo: a platform serving managed
// repos (ManagedRepo) leaves it unset, so a directory cannot be served by mistake.
//
// Unlike the CLI, which derives a repo from the working directory, a server has
// no meaningful working directory and must be told.
func OpenRepo(dir string) Repo { return repo.Resolve(dir).Repo() }

// ManagedRepo is a repo the platform manages, read at one revision: id is
// its stable identity, which anfra-node keys its incremental compile cache by and
// which must not change from one revision to the next; revision is
// "<repo>@<sha>", the commit's full sha. anfra-node must be configured to read
// revisions (its git service). It has no directory, so no data_sources.yml: the
// host supplies its data sources on the Invocation.
func ManagedRepo(id, revision string) (Repo, error) { return repo.Managed(id, revision) }

// The command metadata Describe returns: aliases, not wrappers, like the types
// above.
type (
	// CommandSpec is a command as an API caller sees it.
	CommandSpec = app.CommandSpec
	// ArgSpec is one of a command's args as an API caller sees it.
	ArgSpec = app.ArgSpec
	// ArgType is an arg's type: ArgString, ArgBool, ArgStringArray, ArgInt,
	// ArgObject or ArgObjectArray.
	ArgType = command.ArgType
)

const (
	ArgString      = command.ArgString
	ArgBool        = command.ArgBool
	ArgStringArray = command.ArgStringArray
	ArgInt         = command.ArgInt
	ArgObject      = command.ArgObject
	ArgObjectArray = command.ArgObjectArray
)

// Describe returns every registered command, in registry order, in the shape an
// API caller sees: its args with their types, which are required and which are
// closed to a set of values, the groups of which exactly one must be set, the
// type of its answer and whether it can be invalid, and the codes it can fail
// with. A host publishes each as an operation (an OpenAPI
// path, an MCP tool, a usage page) without re-declaring what the engine knows.
//
// It is the API's view, not the CLI's: aliases, shorthands and stdin are left
// out. Dispatch enforces what it says, and every field is derived from the
// command's definition, so it cannot drift from what the command does. The specs
// are copies.
func Describe() []CommandSpec { return app.Describe() }

// The modes a connection is asked for in (DataPermMode).
const (
	DataPermModeGoverned   = datasource.DataPermModeGoverned
	DataPermModeUngoverned = datasource.DataPermModeUngoverned
)

// The input types of the ops a host authorizes on, as Ops' handlers receive
// them: decoded, then prepared — defaults applied, normalized and checked — so
// a host derives its permissions from the input the op runs on.
type (
	// QueryDefinition is a query: its text, its language, and what it runs
	// against. core.query.validate's input, and part of the others'.
	QueryDefinition = querycmd.QueryDefinition
	// QueryInput is a query's input: everything a caller chooses about running
	// it other than its text (its Query Input, page, time zone and seeds), the
	// input field of core.query's, core.query.compile's and core.query.export's.
	QueryInput = querycmd.QueryInput
	// QueryRequestParams is core.query's input: a query, its input, and how
	// the query cache answers it.
	QueryRequestParams = querycmd.QueryRequestParams
	// QueryCompileRequestParams is core.query.compile's input: a query and
	// its input, as core.query takes them, without the cache.
	QueryCompileRequestParams = querycmd.QueryCompileRequestParams
	// CacheOptions are how the query cache answers a core.query or
	// core.query.export request.
	CacheOptions = querycmd.CacheOptions
	// QueryExportRequestParams is core.query.export's input.
	QueryExportRequestParams = querycmd.QueryExportRequestParams

	// Deprecated: QueryRunInput is QueryRequestParams, its former name.
	QueryRunInput = QueryRequestParams
	// Deprecated: QueryExportInput is QueryExportRequestParams, its former name.
	QueryExportInput = QueryExportRequestParams

	// CallOrigin is where a call to core.query, core.query.export, core.show or
	// core.lineage started, as its caller says it: their call_origin. A host may
	// read it to decide how to authorize the call, never to change what runs.
	CallOrigin = command.CallOrigin
	// DataAppCall is a CallOrigin's Data App, and which of its queries or filter
	// controls the call is for.
	DataAppCall = command.DataAppCall
	// ShowInput is core.show's input.
	ShowInput = show.ShowInput
	// LineageInput is core.lineage's input.
	LineageInput = catalog.LineageInput
	// LineageTarget is a field or parent that LineageInput asks to trace.
	LineageTarget = anfranode.LineageTarget
	// QueryResult is core.query's page: what a host narrows when it reads the
	// run as a page (apikit.AnswerRunWith).
	QueryResult = querycmd.QueryResult
	// QueryCompileResult is core.query.compile's answer, with the SQL the
	// query compiles to: what a host narrows (apikit.AnswerWith).
	QueryCompileResult = querycmd.CompiledQuery
	// QueryResultColumn is a column of a query's result: QueryResult's, or as QueryCompileResult
	// describes it before the query runs.
	QueryResultColumn = querycmd.QueryResultColumn
	// ColumnTransform is the function of its field a QueryResultColumn shows.
	ColumnTransform = anfranode.ColumnTransform
	// QueryCompiled is core.query's compiled event, with the SQL that runs:
	// what a host narrows when it streams the run (apikit.AnswerRunWith).
	QueryCompiled = querycmd.QueryCompiled
	// ShowResult is core.show's answer: what Dispatch gives as a show's Data.
	ShowResult = anfranode.ShowResult
	// ShowDataset is a dataset in ShowResult: what a host may show a caller cut down (PartialDataset).
	ShowDataset = anfranode.ShowDataset
	// ShowDigests is what tells two revisions of a repo apart, in ShowResult. A host that shows a
	// caller only part of the repo must leave it out.
	ShowDigests = anfranode.ShowDigests
	// ShowPermissions is what a caller may do with a ShowDataset, when a host shows it cut down.
	ShowPermissions = anfranode.ShowPermissions
)

// Refs to the ops a host authorizes on, with their input types: what a host
// mounts them by (apikit.Mount), so that a derivation for another type does
// not compile.
var (
	QueryOp         = apikit.OpRef[QueryRequestParams]{Name: "core.query"}
	QueryCompileOp  = apikit.OpRef[QueryCompileRequestParams]{Name: "core.query.compile"}
	QueryValidateOp = apikit.OpRef[QueryDefinition]{Name: "core.query.validate"}
	QueryExportOp   = apikit.OpRef[QueryExportRequestParams]{Name: "core.query.export"}
	ShowOp          = apikit.OpRef[ShowInput]{Name: "core.show"}
	LineageOp       = apikit.OpRef[LineageInput]{Name: "core.lineage"}
)

// Ops is every command as an apikit op, core.<command>, admitted from an
// Invocation: the core API, for a host to serve as it is. A host mounts each op
// it serves (apikit.Mount, by its ref above or apikit.Untyped) under its own
// admission, building the Invocation for the caller it admitted; the ops'
// names, schemas, handlers and codes are anfra core's, so a client of the core
// API meets the same contract on every host. Each call returns a new registry.
func Ops() *apikit.Registry[Invocation, Invocation] { return app.NewRegistry() }

// Commands returns the names of every registered command, in registry order.
//
// Names only: what a command *requires* of a caller is not the engine's
// question, so no permission vocabulary crosses this boundary. This exists so a
// host that maintains its own command-to-permission mapping can test that the
// mapping still covers the registry after an anfra core upgrade — and fail its
// build rather than silently exposing a new command.
func Commands() []string { return app.Names() }

// Connect dials sidecars that something else is running — the compose or
// Kubernetes topology, where anfra-node and canal-query are separate
// containers. Both URLs are required; this never starts a process.
//
// The returned Closer releases the clients. It does not stop the sidecars,
// because this process does not own them.
//
// Spawning sidecars is deliberately not exposed. It is how the local CLI works,
// where one short-lived process owns its children, and it is the wrong shape for
// a server: a long-lived host wants sidecars with their own lifecycle, restart
// policy and scaling.
func Connect(ctx context.Context, nodeURL, canalQueryURL string, opts ...ConnectOption) (Clients, io.Closer, error) {
	if nodeURL == "" || canalQueryURL == "" {
		return Clients{}, nil, errors.New("engine.Connect: both nodeURL and canalQueryURL are required")
	}
	var opt connectConfig
	for _, o := range opts {
		o(&opt)
	}
	if err := opt.poolEviction.Check(); err != nil {
		return Clients{}, nil, fmt.Errorf("engine.Connect: %w", err)
	}
	shared := sidecar.Config{WrapTransport: opt.wrap}

	node := anfranode.New(shared, anfranode.Config{URL: nodeURL})
	if err := node.Start(ctx); err != nil {
		return Clients{}, nil, fmt.Errorf("engine.Connect: %w", err)
	}
	canal := canalquery.New(shared, canalquery.Config{
		URL: canalQueryURL,
		// Long-lived host: canal reuses warehouse connections across requests.
		EnablePooling: true,
		PoolEviction:  opt.poolEviction,
	})
	if err := canal.Start(ctx); err != nil {
		node.Close(ctx)
		return Clients{}, nil, fmt.Errorf("engine.Connect: %w", err)
	}

	clients := Clients{Node: node.Client(), CanalQuery: canal.Client()}
	return clients, closerFunc(func() error {
		// External sidecars: closing stops no process, and logs nothing.
		canal.Close(context.WithoutCancel(ctx))
		node.Close(context.WithoutCancel(ctx))
		return nil
	}), nil
}

// ConnectOption configures Connect.
type ConnectOption func(*connectConfig)

type connectConfig struct {
	wrap         func(sidecar string, rt http.RoundTripper) http.RoundTripper
	poolEviction PoolEviction
}

// PoolEviction is when canal-query closes the idle warehouse connections in
// its pools: those unused for IdleTimeout (default 1 hour), which it looks for
// every Interval (default 15 minutes). Both are whole seconds. WithPoolEviction
// sets it for every data source, and a data source's Settings for one
// (pool_idle_timeout_s and pool_eviction_interval_s).
type PoolEviction = canalquery.PoolEviction

// WithPoolEviction sets when canal-query closes idle warehouse connections, for
// data sources that don't set it. A duration left at zero keeps its default. canal-query applies it to the pools
// it creates from then on: one it already has keeps the durations it was
// created with until canal-query restarts.
func WithPoolEviction(eviction PoolEviction) ConnectOption {
	return func(c *connectConfig) { c.poolEviction = eviction }
}

// WithTransport wraps each sidecar client's HTTP transport, e.g. with
// otelhttp.NewTransport, so a host traces calls to the sidecars and propagates
// its trace context into them. wrap receives the engine's own transport, so its
// settings (timeouts, pooling) are kept, and the sidecar's name ("anfra-node",
// "canal-query") to label spans by. It applies once a sidecar is ready:
// readiness polling is not wrapped.
//
// The engine takes no tracing dependency for this: the host brings the wrapper.
func WithTransport(wrap func(sidecar string, rt http.RoundTripper) http.RoundTripper) ConnectOption {
	return func(c *connectConfig) { c.wrap = wrap }
}

type closerFunc func() error

func (f closerFunc) Close() error { return f() }

// Dispatch runs one command and returns its Response.
//
// It refuses an Invocation whose DataPerms nobody decided — every command, with
// no exemptions. That is not an authorization decision: the engine does not
// know who is calling or what they are entitled to. It is the guarantee that
// nothing runs until the host has said what the caller may see.
func Dispatch(ctx context.Context, inv Invocation, req Request) (Response, error) {
	return app.Dispatch(ctx, inv, req)
}

// DataApp is what a Data App may ask of its repo, read from its definition: the datasets it lists,
// and the app it declares. The ops hold every call whose origin names the app to it, whoever opened it, so a host only
// decides who may use the app.
//
// A host may keep it for a definition that hasn't changed, or save it as JSON. The JSON is for the
// anfra version that wrote it: after an upgrade, read the definition again.
type DataApp = dataapp.App

// DataAppQuery is a query that a Data App declares, as Invocation.LoadOrCompileDataAppQuery is asked for
// what it compiles to.
type DataAppQuery = command.DataAppQuery

// CompiledDataAppQuery is what a DataAppQuery compiles to, whoever runs it, for a host to save.
// When a release adds a field to it, what a host saved before lacks it: compile that again.
type CompiledDataAppQuery = command.CompiledDataAppQuery

// CompiledColumn is a column of a CompiledDataAppQuery. A host can save it as JSON.
type CompiledColumn = anfranode.ExploreColumn

// Compiler is the build of anfra-node that compiled a CompiledDataAppQuery.
type Compiler = anfranode.Compiler

// CompilerVersions are a Compiler's versions: anfra-node's own, which covers the others, and those of
// its AML and AMQL packages.
type CompilerVersions = anfranode.CompilerVersions

// CompileDataAppQueries compiles the declared queries of the Data App id that a call from it may
// need compiled, for a host that saves them (Invocation.LoadOrCompileDataAppQuery): after a publish, say,
// so that no reader waits for it. No call depends on it. It runs nothing on a data source. With an
// error, which says that a query couldn't be compiled now, it answers those compiled before it.
func CompileDataAppQueries(ctx context.Context, inv Invocation, id string) (map[DataAppQuery]CompiledDataAppQuery, error) {
	return querycmd.CompileDataAppQueries(ctx, inv, id)
}

// ReadDataApp reads a Data App's definition, its HTML, for Invocation.LoadDataApp. It runs none of it,
// and needs no repo or anfra-node. It takes time and memory in proportion to the definition, so cap
// its size. It doesn't check that the datasets exist.
func ReadDataApp(definition []byte) DataApp { return dataapp.Read(definition) }

// DeclaredApp is the app a Data App definition declares as data (ReadDeclaredApp), for checking the
// calls a page sends from it (DeclaredApp.Check).
type DeclaredApp = appdeclaration.App

// AppDeclarationIssue is something wrong in the app declaration a definition writes out: the line of
// the definition it's on, and what to do about it.
type AppDeclarationIssue = repoformat.AppIssue

// ReadDeclaredApp reads the app that a Data App definition writes out in its
// <script type="application/anfra-app">, from the definition's text. It runs nothing, and needs no
// datasets, repo or anfra-node. It answers one of three things:
//
//   - nil and no issues: the definition has no app declaration, and its code creates its app.
//   - nil and issues: it has one that isn't right. None of it is answered, so a caller treats it
//     as one that has none, and fails closed.
//   - the app, whose DeclaredApp.Check and CheckSuggestion check the calls its page sends.
//
// It doesn't check that the datasets, fields or AQL exist, or that the definition lists its datasets
// (<meta name="anfra-datasets">), which alone says what the app may use. An app the definition's code
// creates beside this one isn't in the answer.
//
// The page can draw something else than it declares, so show a person who decides who may use the
// app this answer, not the page. Reading takes time and memory in proportion to the definition: cap
// its size, and keep the answer for a definition that hasn't changed.
func ReadDeclaredApp(definition []byte) (*DeclaredApp, []AppDeclarationIssue) {
	return appdeclaration.ReadText(definition)
}

// The parts of a DeclaredApp.
type (
	DeclaredQuery     = appdeclaration.Query
	DeclaredFilter    = appdeclaration.Filter
	DeclaredDateDrill = appdeclaration.DateDrill
	DeclaredMapping   = appdeclaration.Mapping
)

// CrossFilterColumn is a column of a query that picking its rows can filter other queries by.
type CrossFilterColumn = appdeclaration.CrossFilterColumn

// AppQueryCall is a query a page sends from one of its apps, checked against the app's declaration.
type AppQueryCall = appdeclaration.QueryCall

// AppQueryDeparture is one way an AppQueryCall departs from what its app's declaration makes the page
// send. A host decides which it allows: the engine knows nothing of who may call.
type AppQueryDeparture = appdeclaration.Departure

// AppQueryDepartureKind is what kind of departure an AppQueryDeparture is.
type AppQueryDepartureKind = appdeclaration.DepartureKind

// The kinds of AppQueryDeparture.
const (
	AppQueryNotDeclared         = appdeclaration.QueryNotDeclared
	AppQueryDatasetDiffers      = appdeclaration.DatasetDiffers
	AppQueryAQLDiffers          = appdeclaration.AQLDiffers
	AppQueryAQLConditionAdded   = appdeclaration.AQLConditionAdded
	AppQueryFilterNotMapped     = appdeclaration.FilterNotMapped
	AppQueryDateDrillNotMapped  = appdeclaration.DateDrillNotMapped
	AppQueryTimezoneDiffers     = appdeclaration.TimezoneDiffers
	AppQueryWeekStartDayDiffers = appdeclaration.WeekStartDayDiffers
	AppQuerySeedsGiven          = appdeclaration.SeedsGiven
	// AppFilterNotDeclared is an AppSuggestionCall's: the app declares no filter of its name, or
	// one with no field.
	AppFilterNotDeclared = appdeclaration.FilterNotDeclared
)

// AppSuggestionCall is the query a page sends for a filter's suggestions, checked against the app's
// declaration (DeclaredApp.CheckSuggestion). It departs in the kinds AppQueryCall does, and in
// AppFilterNotDeclared.
type AppSuggestionCall = appdeclaration.SuggestionCall

// AppSuggestionAQL is the query of a filter's suggestions on field, as the SDK sends it.
func AppSuggestionAQL(field string) string { return appdeclaration.SuggestionAQL(field) }

// PartialDataset is d as apps name it, for a reader who may run the apps' queries without querying
// d: only the fields and metrics their filters and control mappings name, marked partial and not
// for the reader's own queries (ShowPermissions). ok is false when the apps don't use d.
func PartialDataset(apps []DeclaredApp, d ShowDataset) (cut ShowDataset, ok bool) {
	return appdeclaration.PartialDataset(apps, d)
}
