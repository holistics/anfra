package command

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holistics/anfra/internal/attribution"
	"github.com/holistics/anfra/internal/dataapp"
	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/query"
	"github.com/holistics/anfra/internal/querycache"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/telemetry"
)

// Clients are the sidecar clients a command runs against. A client is nil when
// the command doesn't need that sidecar (see Def.Needs).
type Clients struct {
	Node       *anfranode.Client
	CanalQuery *canalquery.Client
}

// CommandContext is everything a command runs against, other than its args: the
// sidecars to call, the repo to act on, the data restrictions to apply, and who
// the invocation is for. It is host-constructed and never deserialized —
// Request is the caller-supplied half of an invocation, this is the trusted
// half, and that boundary is why the two are not one struct.
//
// Note what is absent: there is no principal, role or policy. The engine makes
// no access decisions. A host decides whether a caller may run a command before
// it builds one of these; what reaches the engine is the consequence of that
// decision, not its inputs.
type CommandContext struct {
	Clients Clients
	// Exports is where an export's file goes, and how it is reached (see
	// ExportStore). Nil: this server stores no exports, and an export refuses.
	Exports ExportStore
	// DataApps are the repo's Data Apps that the caller may open. Nil: the host
	// supplies none, and listing or reading them fails.
	DataApps DataApps
	Repo     repo.Repo
	// AllowLocalRepo lets a command run on a local repo (a directory). Off by
	// default, so a platform serving managed repos cannot run one on a directory
	// by mistake, reading one directory, and its data_sources.yml, for every
	// caller: a command on a local repo is refused (LocalRepoNotAllowed). anfra's
	// CLI and serve set it; a platform that serves a directory on purpose (a
	// self-hosted install) sets it from its own configuration.
	AllowLocalRepo bool
	// DataSources are how commands reach the repo's data sources, supplied by the
	// host: every one's dialect, to compile, and one connection, to run a query
	// (datasource.DataSources). A managed repo has no data_sources.yml to read, so
	// a host that runs one supplies them (a server keeps them in its own store,
	// never in the repo); for a local repo they override its file. Nil: a local
	// repo's file, and a managed repo has none (see ResolveDataSources).
	DataSources datasource.DataSources
	// LoadDataApp loads the Data App that a call's origin names (CallOrigin), by its id,
	// for the ops to hold the call to the datasets the app lists. A host
	// reads it from the app's definition, in the revision the call runs on
	// (dataapp.Read), and answers apperr.NotFound when there's none. Nil: a local
	// repo's file, and a managed repo refuses calls from a Data App.
	LoadDataApp func(ctx context.Context, id string) (dataapp.App, error)
	// LoadOrCompileDataAppQuery answers what the declared query q compiles to, as
	// the host saved it, or else calls compile and saves what that answers. A call
	// that picked rows filter needs the columns of the query they were picked in,
	// and compiling it may take the reader a second. CompileDataAppQueries compiles
	// them ahead of the calls.
	//
	// It's the same for every caller. It changes with the revision, q's dataset
	// and AQL, and anfra-node's version, so the host saves it under all of these,
	// and only when that anfra-node compiled it (Compiler). An error from
	// compile isn't to save: the query couldn't be compiled this time. Nil: each call
	// that needs one compiles it.
	LoadOrCompileDataAppQuery func(ctx context.Context, q DataAppQuery, compile func(context.Context) (CompiledDataAppQuery, error)) (CompiledDataAppQuery, error)
	// callingApp is the Data App the call is from, once Define has read it
	// (CallingApp).
	callingApp *CallingApp
	// TenantID is the tenant the invocation acts for, as the host identifies it:
	// its org, on a host that serves several. canal-query keys its warehouse
	// connection pools by it, so that tenants never share a connection, and
	// records it on its spans. Required to run a query: a host that serves one
	// tenant (anfra's CLI and serve) names it too, rather than a default that a
	// host serving several could fall into by omission.
	TenantID string
	// Logger is where a command logs what its answer doesn't say. Nil:
	// slog.Default().
	Logger *slog.Logger
	// DataPerms are the restrictions to compile into queries. Required for
	// EVERY invocation, not only the ones that read data — see app.Dispatch.
	DataPerms dataperm.Set
	// QueryLimits bound what a query may cost the host: a result over them fails
	// with query.ResultTooLarge rather than being cut short. An export, which
	// streams to a file, is not bound by them. Zero: the defaults.
	QueryLimits query.Limits
	// Observers are told of what the command does as it does it — each query it
	// runs on a warehouse — for a host that records it. Zero: nobody is.
	Observers Observers
	// Attribution names the caller for logs and audit. Never read by a command,
	// and never by the query layer — see internal/attribution.
	Attribution attribution.Fields
	// TraceData says whether the invocation's spans record the user's data: an
	// op's input and answer, a query's SQL, an error's message
	// (docs/designs/observability.md). Zero: none. A query's rows are never
	// recorded.
	TraceData telemetry.Settings
	// Server is the warm server the command runs in, for status to report: nil
	// one-shot, and in a host that embeds the engine.
	Server *ServerInfo
	// Update reports the newest anfra release the host knows of, for version to
	// report: nil when the host does not check for updates (one that embeds the
	// engine, or a user who opted out), and a nil result when it knows none yet.
	Update func() *UpdateInfo
	// Observability reports where the host sends its traces, for status to report: nil when the host doesn't say (one that embeds the engine).
	Observability func() *ObservabilityInfo
	// Skills reports the latest anfra skills version the host knows of, for
	// version to compare the skills in use with: nil when the host does not
	// check, and a nil result when it knows none yet.
	Skills func() *SkillsInfo
	// QueryCache is the repo's query cache: its state, for status, and its
	// use, for a query. anfra's host's is over the repo's store, a platform's
	// over its own. Nil: the host keeps no query cache, every query runs
	// uncached, and status says nothing of one.
	QueryCache QueryCache
	// QueryDefaults are what a query gets when it sets none, and which of them
	// it can't change (docs/designs/query-settings.md). Zero: anfra's own
	// defaults, none locked. Check them when they're set.
	QueryDefaults QueryDefaults
	// AQLCompiler is the AQL compiler the repo's AQL compiles and type-checks
	// with, "v1" or "v2", as a platform sets it from the repo's settings
	// (aql.compiler.version). Empty: a local repo's settings file says, and a
	// managed repo, which has none here, compiles with v1.
	AQLCompiler string
}

// QueryCache is the invocation's query cache, as commands use it.
type QueryCache interface {
	querycache.Summarizer
	// Settings are the cache's rules for the repo.
	Settings() QueryCacheSettings
	// Manager is the cache's manager: its store open, its files under its
	// namespace. An error is why the cache can't be used now: a query runs
	// without it.
	Manager(ctx context.Context) (*querycache.Manager, error)
	// StartLake starts the canal-lake a write needs, unless it runs already
	// or something else runs it.
	StartLake(ctx context.Context) error
	// Contents are what the cache holds, and where, for cache.status: read
	// without creating, changing or migrating anything.
	Contents(ctx context.Context) (QueryCacheContents, error)
	// Report tells whoever runs anfra why a query ran without the cache: an
	// error of Manager's, of a write, or a key that couldn't be made. The
	// query's answer only says that it did.
	Report(ctx context.Context, err error)
}

// QueryCacheSettings are the query cache's rules for a repo (query.cache in
// .anfra/config.yml). A query's default cache.duration is one of the repo's
// QueryDefaults.
type QueryCacheSettings struct {
	// Disabled says why the cache is off for the repo; empty, it is on.
	Disabled string
	// MaxDuration is the longest a query's result may be cached, from 1s to
	// querycache.MaxDuration: zero, querycache.MaxDuration. A query that asks
	// for longer is refused. Check it, and the repo's default duration against
	// it (CheckDefault), when it's set.
	MaxDuration time.Duration
	// Namespace is the subfolder of canal-lake's storage the cache's files
	// go in, as whoever runs anfra set it (ANFRA_CACHE_QUERY_NAMESPACE):
	// empty, the storage's top level.
	Namespace string
}

// QueryCacheContents are what a query cache holds, and where.
type QueryCacheContents struct {
	// Folder is the cache's folder on this machine: its store, and the
	// results of the canal-lake anfra starts. Empty when the host keeps its
	// cache elsewhere.
	Folder string
	querycache.Contents
}

// SkillsInfo is the latest anfra skills version the host knows of, and when it
// checked.
type SkillsInfo struct {
	Latest    string
	CheckedAt time.Time
}

// ResolveDataSources is how the invocation reaches the repo's data sources: the
// host's (DataSources) when it supplies them, a local repo's data_sources.yml
// otherwise. A managed repo without the host's has none, which is refused here
// rather than read as an empty directory.
func (cc CommandContext) ResolveDataSources() (datasource.DataSources, error) {
	if cc.DataSources != nil {
		return cc.DataSources, nil
	}
	local, ok := cc.Repo.Local()
	if !ok {
		return nil, fmt.Errorf("repo %s keeps no data_sources.yml: its host supplies its data sources (Invocation.DataSources)", cc.Repo)
	}
	sources, err := datasource.Load(local)
	if err != nil {
		return nil, fmt.Errorf("load data sources: %w", err)
	}
	return sources, nil
}

// ServerInfo is a running `anfra serve`, as status reports it.
type ServerInfo struct {
	// URL is where the server listens, for a CLI on this machine to reach it:
	// http://0.0.0.0:7878 in a container. Not where a caller elsewhere reaches
	// it, nor a base for links (see baseURLOf in cmd/anfra).
	URL        string `json:"url"`
	InstanceID string `json:"instance_id"`
	Version    string `json:"version"`
	// StartedAt is when the server started, just before its sidecars.
	StartedAt time.Time `json:"started_at"`
	// Sidecars are the server's sidecars by name, for status to say how the ones
	// that anfra runs have fared.
	Sidecars map[string]sidecar.Supervised `json:"-"`
}

// ObservabilityInfo is where the host records what its commands do: the user's own
// endpoint, never Holistics (docs/designs/observability.md).
type ObservabilityInfo struct {
	State    ObservabilityState `json:"state" enum:"off,on,failing" doc:"\"off\": observability isn't turned on, no endpoint is set, or the user hasn't allowed the one a settings file sets, so nothing is sent. \"on\": traces are sent to the endpoint, which accepts connections. That doesn't prove it stores them. \"failing\": an endpoint is set but doesn't accept connections, so traces are lost."`
	Endpoint string             `json:"endpoint,omitempty" doc:"the OpenTelemetry endpoint traces are sent to. Absent when off."`
	SetBy    string             `json:"set_by,omitempty" doc:"what set the endpoint: an OTEL_* variable, or the setting and its file, such as 'experimental.observability.endpoint in .anfra/config.local.yml'. When off, OTEL_SDK_DISABLED if that turned observability off, otherwise absent."`
	// Enabled is the switch that turns observability on.
	Enabled *ObservabilitySwitch `json:"enabled,omitempty" doc:"whether observability is turned on, and what set it. Off by default. On, it still needs an endpoint."`
	Data    *ObservabilityData   `json:"data,omitempty" doc:"whether your data reaches a span, and what set it."`
	// PayloadLimit is how many bytes of each payload a span records.
	PayloadLimit *ObservabilityLimit `json:"payload_limit,omitempty" doc:"how many bytes of each input, result and query a span records, at most. A longer one is cut, and marked as cut."`
	// AgentTracing is whether a call names the agent's session and task.
	AgentTracing *ObservabilityAgentTracing `json:"agent_tracing,omitempty" doc:"whether traces name the coding agent's session and task each command ran for, and what set it. Off by default, and while observability isn't turned on."`
	// Baggage is the members of a caller's baggage anfra lets in.
	Baggage *ObservabilityBaggage `json:"baggage,omitempty" doc:"which members of a caller's W3C baggage anfra lets in, and what set it. What it lets in, each span records as the caller's ids, and anfra sends on to its sidecars."`
	// Hints are what the host says to check about where traces go, which
	// status adds to its own hints. Not part of the answer: status has said
	// them by then.
	Hints []string `json:"-"`
}

// ObservabilitySwitch is whether observability is turned on, and what set it.
type ObservabilitySwitch struct {
	On    bool   `json:"on" doc:"whether observability is turned on."`
	SetBy string `json:"set_by" doc:"what set it: ANFRA_EXPERIMENTAL_OBSERVABILITY, the setting and its file, such as \"experimental.observability.enabled in .anfra/config.local.yml\", or \"default\"."`
}

// ObservabilityData is whether spans record the user's data, and what set it.
type ObservabilityData struct {
	On    bool   `json:"on" doc:"whether a span records your data: what a command asked for, the SQL it ran, what came back (never a query's rows), and an error's message and stack."`
	SetBy string `json:"set_by" doc:"what set it: ANFRA_EXPERIMENTAL_TRACE_DATA, the setting and its file, such as \"experimental.observability.data in .anfra/config.local.yml\", or \"default\"."`
}

// ObservabilityLimit is the payload limit, and what set it.
type ObservabilityLimit struct {
	Value int    `json:"value" doc:"the limit, in bytes."`
	SetBy string `json:"set_by" doc:"what set it: ANFRA_EXPERIMENTAL_TRACE_PAYLOAD_LIMIT, the setting and its file, such as \"experimental.observability.payload_limit in .anfra/config.local.yml\", or \"default\"."`
}

// ObservabilityAgentTracing is whether what a call records names the agent's
// session and task it was made for, and what set it.
type ObservabilityAgentTracing struct {
	On    bool   `json:"on" doc:"whether each command's trace is labelled with the coding agent's session, and the task the agent ran it for."`
	SetBy string `json:"set_by" doc:"what set it: ANFRA_EXPERIMENTAL_AGENT_TRACING, the setting and its file, such as \"experimental.observability.agent_tracing in .anfra/config.local.yml\", or \"default\"."`
}

// ObservabilityBaggage is the members of a caller's baggage anfra lets in, and
// what set them.
type ObservabilityBaggage struct {
	Include []string `json:"include" doc:"the keys let in, or patterns with * and ? as wildcards, such as gen_ai.conversation.id or user.*. Empty when no baggage gets in: the default while agent_tracing is off, or when ANFRA_EXPERIMENTAL_TRACE_BAGGAGE_INCLUDE is none."`
	SetBy   string   `json:"set_by" doc:"what set it: ANFRA_EXPERIMENTAL_TRACE_BAGGAGE_INCLUDE, the setting and its file, such as \"experimental.observability.baggage_include in .anfra/config.local.yml\", or \"default\"."`
}

// TransformSchema describes ObservabilityInfo wherever it appears, so what it is and
// that it is experimental are said once, on the type.
func (ObservabilityInfo) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	s.Description = "Where anfra records each command's trace: the user's own endpoint, never Holistics. " +
		"Under anfra serve, the server's settings, since its commands run there. Absent when the host doesn't say. " +
		"Experimental: its fields may change in a minor release."
	return s
}

// ObservabilityState is what happens to the host's traces.
type ObservabilityState string

const (
	// ObservabilityOff: not turned on, or no endpoint is set, so nothing is sent.
	ObservabilityOff ObservabilityState = "off"
	// ObservabilityOn: traces are sent to an endpoint that accepts connections.
	ObservabilityOn ObservabilityState = "on"
	// ObservabilityFailing: an endpoint is set but doesn't accept connections, so
	// traces are lost: the observability stack has stopped, after a restart say.
	ObservabilityFailing ObservabilityState = "failing"
)

// UpdateInfo is the newest anfra release the host knows of, as version reports it.
type UpdateInfo struct {
	Latest    string `json:"latest"`
	Available bool   `json:"available"`
}

// Sidecars declares which sidecars a command needs (so the one-shot CLI knows
// what to spawn; under `serve` they're all warm regardless).
type Sidecars struct {
	Node       bool
	CanalQuery bool
}

// Log is the invocation's logger.
func (cc CommandContext) Log() *slog.Logger {
	if cc.Logger != nil {
		return cc.Logger
	}
	return slog.Default()
}
