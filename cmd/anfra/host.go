package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"go.opentelemetry.io/otel"

	"github.com/holistics/anfra/internal/attribution"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/envflag"
	"github.com/holistics/anfra/internal/exports"
	"github.com/holistics/anfra/internal/logging"
	localquerycache "github.com/holistics/anfra/internal/querycache/local"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/repoconfig"
	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canallake"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/internal/telemetry"

	"github.com/holistics/anfra/shared/logkit"
	sharedtelemetry "github.com/holistics/anfra/shared/telemetry"
)

// commandContext is the CommandContext both surfaces run commands with — the
// one-shot CLI and serve's /call. The local user owns the repo they pointed
// anfra at, so no data restrictions apply. That is stated rather than
// defaulted: a zero dataperm.Set is refused, not treated as permissive.
//
// Its Attribution names the repo, so traces of several repos in one backend
// can be told apart (repoAttribution). One tenant, LocalTenant: there is one
// user, reading their own logs.
//
// Each query is written onto its span (telemetry.QueryRecorder), and the user's data
// recorded as the ANFRA_EXPERIMENTAL_TRACE_* settings say (docs/designs/observability.md).
func (h hostContext) commandContext(clients command.Clients) command.CommandContext {
	cc := command.CommandContext{
		Clients:       clients,
		Exports:       exports.Store{Files: h.exportFiles}, // file:// links; serve links them where it serves them
		Repo:          h.repo.Repo(),
		QueryCache:    h.queryCache,
		QueryDefaults: h.queryDefaults,
		TenantID:      LocalTenant,
		Attribution:   repoAttribution(h.repo),
		DataPerms:     dataperm.Ungoverned(),
		// anfra core serves the directory it was pointed at: the local repo is the
		// point, not a mistake.
		AllowLocalRepo: true,
		Logger:         h.logger,
		Observers:      command.Observers{Queries: telemetry.QueryRecorder{}},
		TraceData:      observabilitySettings.Settings,
		Observability:  observabilityInfo,
	}
	if !updateNotifyDisabled() {
		cc.Update = knownUpdate
		cc.Skills = knownSkills
	}
	return cc
}

// repoAttribution names the repo on every span and log record of a command in
// it (docs/designs/observability.md, caller attributes): its repo id, the folder name and
// a hash of its path, which names its state folder and tells two checkouts
// apart. Never its path, which often holds the user's name. Nothing for a
// folder that isn't a repo.
func repoAttribution(r repo.Local) attribution.Fields {
	if !r.IsRepo() {
		return nil
	}
	return attribution.Fields{sharedtelemetry.RepoID.String(): r.ID}
}

// LocalTenant is the one tenant anfra's CLI and serve run for.
const LocalTenant = "local"

// hostContext carries the per-invocation repo + the sidecars' configs (with the
// host-aggregated log sink) so commands can spawn whichever sidecars they need.
// The context is passed to fn as a parameter (not stored here) so it stays a
// properly-inherited, cancelable value.
type hostContext struct {
	repo repo.Local
	// cfg is what its sidecars share; nodeCfg and canalQueryCfg, each one's own.
	cfg           sidecar.Config
	nodeCfg       anfranode.Config
	canalQueryCfg canalquery.Config
	// exportFiles are this process's exports' files: the one-shot CLI's, or the
	// server's, which closes them when it stops.
	exportFiles *exports.Files
	// logger is the repo's log, anfra.log.
	logger *slog.Logger
	// appLogger is where the repo's Data Apps' reports from the browser go: anfra.log, as
	// "service":"app".
	appLogger *slog.Logger
	// queryCache is the repo's query cache, its store opened at first use.
	queryCache *localquerycache.Cache
	// lake is the query cache's canal-lake; nil when anfra runs none.
	lake *canallake.Sidecar
	// queryDefaults are what the repo's queries get when they set none.
	queryDefaults command.QueryDefaults
}

// hostOptions is what differs between the hosts withRepo sets up: anfra serve,
// and a one-shot command.
type hostOptions struct {
	// ShouldLogToStderr is whether the log also goes to stderr when
	// ANFRA_LOG_STDERR is unset.
	ShouldLogToStderr bool
	// ShouldCheckBinary and Restart are the sidecars' (sidecar.Config).
	ShouldCheckBinary bool
	Restart           sidecar.RestartPolicy
}

// withRepo resolves the repo and sets up host-aggregated logging, then runs fn
// with the caller's (signal-cancelable) context and the host context. Sidecar
// lifecycle is the command's choice (some need only anfra-node, query execution
// also needs canal-query).
func withRepo(ctx context.Context, opts hostOptions, fn func(ctx context.Context, h hostContext) error) error {
	repoDir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("resolve repo dir: %w", err)
	}
	return withRepoAt(ctx, repoDir, opts, fn)
}

// withRepoAt is withRepo for the repo at repoDir.
func withRepoAt(ctx context.Context, repoDir string, opts hostOptions, fn func(ctx context.Context, h hostContext) error) error {
	repo := repo.Resolve(repoDir)

	lg, err := logging.Setup(repo.LogsDir(), repo.ID, envflag.OnOr(envflag.LogStderr, opts.ShouldLogToStderr))
	if err != nil {
		return fmt.Errorf("set up the repo's log in anfra's folder (ANFRA_HOME): %w", err)
	}
	defer lg.Close()
	// The exporter's failures (a collector down) go to the log, not the terminal.
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) { reportTelemetryFailure(lg.Logger, err) }))

	cfg := sidecar.Config{
		RepoID:        repo.ID,
		StderrWriter:  lg.StderrWriter, // sidecar stderr -> the log stream (anfra.log)
		StdoutWriter:  lg.StdoutWriter, // sidecar stdout -> discarded / host stdout
		Logger:        lg.Logger,
		TraceEnv:      telemetry.SidecarTraceEnv(telemetry.Installed(), observabilitySettings),
		WrapTransport: traceSidecar,

		ShouldCheckBinary: opts.ShouldCheckBinary,
		Restart:           opts.Restart,
	}
	// Point the CLI at sidecars it does not own. Unset (the normal case)
	// means spawn them; set means a compose/k8s deployment already runs
	// them, and this process only dials. Useful for development against
	// `docker compose up` without rebuilding an embedded binary.
	nodeCfg := anfranode.Config{
		URL:              os.Getenv("ANFRA_NODE_URL"),
		CompileCachePath: filepath.Join(repo.CacheDir(), "compile-cache"),
	}
	canalQueryCfg := canalquery.Config{URL: os.Getenv("ANFRA_CANAL_QUERY_URL")}
	// The settings file is read once: a server's at startup.
	settings, settingsErr := repoconfig.Read(repo.Dir)
	if settingsErr != nil {
		lg.Logger.Warn("Repo settings unusable", logkit.EventKey, eventQueryCacheSettingsUnknown, "path", repoconfig.Path(repo.Dir), "error", settingsErr,
			"hint", "queries are refused until the settings file is fixed")
	}
	queryCache := newQueryCache(ctx, repo, cfg, canalQueryCfg.URL, settings, settingsErr)
	// canal-query reaches canal-lake at its socket, chosen before either runs.
	canalQueryCfg.CanalLakeSocket = queryCache.lakeSocket
	defer queryCache.Close(context.WithoutCancel(ctx))

	return fn(ctx, hostContext{
		repo:          repo,
		exportFiles:   exports.New(exportLinkLife),
		logger:        lg.Logger,
		appLogger:     lg.App,
		queryCache:    queryCache.Cache,
		lake:          queryCache.lake,
		queryDefaults: queryDefaults(settings, settingsErr),
		cfg:           cfg,
		nodeCfg:       nodeCfg,
		canalQueryCfg: canalQueryCfg,
	})
}

// queryCache is the repo's query cache, and its canal-lake with its socket: nil
// and empty when anfra runs no canal-lake, as when the cache is off.
type queryCache struct {
	*localquerycache.Cache
	lake       *canallake.Sidecar
	lakeSocket string
}

// newQueryCache is the repo's query cache, under its folder in anfra's home.
// Its canal-lake is chosen a socket now, and started when first needed. One
// whose socket can't be chosen fails when started, so a command that never
// caches isn't failed by it. Once started, it is restarted until ctx, the
// process's, ends. A canal-query at a URL is a deployment's, which runs its
// canal-lake too: anfra starts none.
func newQueryCache(ctx context.Context, repo repo.Local, cfg sidecar.Config, canalQueryURL string, settings repoconfig.Config, settingsErr error) queryCache {
	dir := filepath.Join(repo.CacheDir(), "query")
	disabled := queryCacheDisabled(settings, settingsErr)
	o := localquerycache.Options{
		Disabled: disabled, MaxDuration: settings.QueryCacheSettings().MaxDuration, Namespace: os.Getenv(localquerycache.NamespaceEnv),
		Report: func(ctx context.Context, err error) {
			cfg.Logger.WarnContext(ctx, "Query ran without the cache", logkit.EventKey, eventQueryCacheUnavailable, "error", err,
				"hint", "the query cache failed, so the query ran on the warehouse, uncached; a sidecar's lines just before this one may say why")
		},
		Notice: func(ctx context.Context, n localquerycache.Notice) {
			cfg.Logger.WarnContext(ctx, "Query cache folder holds orphaned files", logkit.EventKey, eventQueryCacheOrphanedFiles,
				"dir", localquerycache.LakeDir(dir), "hint", n.Message)
		},
	}
	switch {
	case disabled != "":
		return queryCache{Cache: localquerycache.New(dir, o)}
	case canalQueryURL != "":
		o.Lake = deployedLake{}
		return queryCache{Cache: localquerycache.New(dir, o)}
	}
	lake, err := canallake.New(ctx, cfg, localquerycache.LakeDir(dir))
	if err != nil {
		o.Lake = failedLake{err}
		return queryCache{Cache: localquerycache.New(dir, o)}
	}
	o.Lake = lake
	return queryCache{Cache: localquerycache.New(dir, o), lake: lake, lakeSocket: lake.SocketPath()}
}

// deployedLake is the canal-lake a deployment runs beside its canal-query:
// anfra neither starts nor stops it.
type deployedLake struct{}

func (deployedLake) Start(context.Context) error { return nil }
func (deployedLake) Close(context.Context)       {}

// failedLake is a canal-lake that couldn't be set up: starting it fails.
type failedLake struct{ err error }

func (l failedLake) Start(context.Context) error { return l.err }
func (failedLake) Close(context.Context)         {}

// queryCacheDisabled says what turns the repo's query cache off, if anything:
// ANFRA_QUERY_CACHE_ENABLED, whatever the repo sets, or the repo's
// query.cache.enabled, from its settings file as Read returned it. A file that
// can't be used leaves the cache on: queries are refused anyway (queryDefaults).
func queryCacheDisabled(c repoconfig.Config, readErr error) string {
	switch {
	case os.Getenv(envflag.QueryCacheEnabled) != "":
		if !envflag.On(envflag.QueryCacheEnabled) {
			return envflag.QueryCacheEnabled + "=0 turns the query cache off for this process."
		}
	case readErr == nil && !c.QueryCacheEnabled():
		return repoconfig.RelPath + " turns the query cache off (query.cache.enabled: false)."
	}
	return ""
}

// queryDefaults are the repo's query defaults, from its settings file as Read
// returned it: when it can't be used, why, which refuses every query.
func queryDefaults(c repoconfig.Config, readErr error) command.QueryDefaults {
	if readErr != nil {
		return command.QueryDefaults{Err: readErr}
	}
	return c.QueryDefaults()
}
