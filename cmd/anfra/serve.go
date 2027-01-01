package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/holistics/anfra/internal/app"
	"github.com/holistics/anfra/internal/appserve"
	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/command"
	cachecmd "github.com/holistics/anfra/internal/command/cache"
	"github.com/holistics/anfra/internal/command/task"
	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/envflag"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/exports"
	"github.com/holistics/anfra/internal/meta"
	"github.com/holistics/anfra/internal/port"
	"github.com/holistics/anfra/internal/query"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canallake"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/apikit"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/httpkit"
	"github.com/holistics/anfra/shared/mcpapp"
	"github.com/holistics/anfra/shared/routine"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/holistics/anfra/shared/logkit"
)

// defaultAddr is where `anfra serve` listens unless told otherwise, when it is
// free: a stable URL for apps and scripts. When another repo's server holds it,
// the OS picks a port, and the runtime file says which.
const defaultAddr = "127.0.0.1:7878"

// serveOptions are anfra serve's flags. Everything is served unless turned off.
type serveOptions struct {
	addr  string
	noMCP bool
	// noApps leaves out the repo's Data Apps, at /apps/; noWatch, their live reload.
	noApps  bool
	noWatch bool
	// restrictTo is what callers are limited to (--restrict-to), "" for none.
	restrictTo restriction
	idle       time.Duration
	// siteURL is ANFRA_SITE_URL: where callers reach the server, when not at
	// the URL their requests name (behind a proxy). "" when unset.
	siteURL string
	// defaultPoolSettings are for the data sources that don't set their own, and
	// overridePoolSettings win over those that do (poolSettingsFromEnv).
	defaultPoolSettings, overridePoolSettings canalquery.PoolSettings
	// restart is how sidecars that exit are restarted (restartPolicy).
	restart sidecar.RestartPolicy
}

func newServeCmd() *cobra.Command {
	var opts serveOptions
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve the repo over HTTP: the core API, MCP and the Data Apps, with the sidecars kept warm",
		Long: "Serve the repo over HTTP:\n\n" +
			"  /api/core.<command>  every command, as POST; its OpenAPI at /api/openapi.json, the\n" +
			"                       operations to discover at /api/ops\n" +
			"  /mcp                 the same operations as MCP tools (streamable HTTP), and the Data Apps\n" +
			"                       for chat apps that support MCP Apps\n" +
			"  /apps/<path>         the repo's Data Apps (apps/**.html) in a browser, live-reloading as\n" +
			"                       their files or the AML change\n" +
			"  /health\n\n" +
			"CLI calls in this repo use the server while it runs, found through the repo's runtime file,\n" +
			"so they skip starting the sidecars.\n\n" +
			"It listens on " + defaultAddr + ", or on a free port when another repo's server holds that one;\n" +
			"`anfra status` says where. It has no authentication: keep it on a loopback address.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			r, err := restrictTo(cmd.Flags())
			if err != nil {
				return err
			}
			opts.restrictTo = r
			if err := opts.checkRestriction(); err != nil {
				return err
			}
			return runServe(cmd.Context(), opts)
		},
	}
	cmd.Flags().StringVar(&opts.addr, "addr", "", "the address to listen on, host:port (default "+defaultAddr+", or a free port)")
	cmd.Flags().BoolVar(&opts.noMCP, "no-mcp", false, "don't serve the operations as MCP tools")
	cmd.Flags().BoolVar(&opts.noApps, "no-apps", false, "don't serve the repo's Data Apps")
	cmd.Flags().BoolVar(&opts.noWatch, "no-watch", false, "serve the Data Apps without live reload, e.g. to host them for others")
	cmd.Flags().String("restrict-to", "", "limit what callers can do, for a server other people reach. Callers can only look at "+
		"and query datasets, in AQL: SQL queries and SQL passthrough functions (sql_text, agg_number, ...) are refused. "+
		"Nothing they do deletes or overwrites anything on the server.\n"+
		"  "+string(usingDatasets)+"            any dataset\n"+
		"  "+string(usingDataAppDatasets)+"   only the datasets the repo's Data Apps use\n"+
		"Also "+restrictToEnv)
	// For a server someone else started (serve_daemon.md); a foreground one never times out.
	cmd.Flags().DurationVar(&opts.idle, "idle-timeout", 0, "stop after this long without a request; 0 never")
	_ = cmd.Flags().MarkHidden("idle-timeout")
	return cmd
}

// checkRestriction refuses a restriction this server can't apply: to the Data
// Apps' datasets with no Data Apps served.
func (opts serveOptions) checkRestriction() error {
	if opts.restrictTo != usingDataAppDatasets {
		return nil
	}
	if opts.noApps {
		return refused("restrict-to", "invalid", "--restrict-to="+string(usingDataAppDatasets)+" and --no-apps can't be used "+
			"together, because with no Data Apps served, the server would serve no datasets either.")
	}
	return nil
}

func runServe(ctx context.Context, opts serveOptions) error {
	site, err := siteURL()
	if err != nil {
		return err
	}
	opts.siteURL = site
	if opts.defaultPoolSettings, err = poolSettingsFromEnv(defaultPoolEnvPrefix); err != nil {
		return err
	}
	if opts.overridePoolSettings, err = poolSettingsFromEnv(overridePoolEnvPrefix); err != nil {
		return err
	}
	if opts.restart, err = restartPolicy(); err != nil {
		return err
	}
	host := hostOptions{
		ShouldLogToStderr: true,
		ShouldCheckBinary: true,
		Restart:           opts.restart,
	}
	return withRepo(ctx, host, func(ctx context.Context, h hostContext) error {
		if f, ok := findServer(ctx, h.repo); ok {
			return clierr.Precondition("anfra serve is already running for this repo, at %s.", f.URL)
		}
		ln, err := listen(h.repo, opts.addr)
		if err != nil {
			return err
		}
		defer ln.Close()
		if host, _, _ := net.SplitHostPort(ln.Addr().String()); !isLoopback(host) {
			h.cfg.Logger.Warn("Server is reachable beyond this machine", logkit.EventKey, eventServeExposed, "addr", ln.Addr().String(),
				"hint", "anfra serve has no authentication: anyone who reaches this address can query your data sources")
		}
		warnRemovedPoolEnvs(h.cfg.Logger)
		stopPprof, err := startPprof(h.cfg.Logger)
		if err != nil {
			return err
		}
		defer stopPprof()

		startedAt := time.Now().UTC()
		// Warm sidecars live for the server's lifetime, so enable canal-query
		// connection pooling: DB connections are reused across requests.
		canalQueryCfg := h.canalQueryCfg
		canalQueryCfg.EnablePooling = true
		canalQueryCfg.DefaultPoolSettings = opts.defaultPoolSettings
		canalQueryCfg.OverridePoolSettings = opts.overridePoolSettings
		node := anfranode.New(h.cfg, h.nodeCfg)
		if err := startSidecar(ctx, anfranode.Name, node.Start); err != nil {
			return err
		}
		defer node.Close(ctx)
		canal := canalquery.New(h.cfg, canalQueryCfg)
		if err := startSidecar(ctx, canalquery.Name, canal.Start); err != nil {
			return err
		}
		defer canal.Close(ctx)

		checkQueryCache(ctx, h)

		info := command.ServerInfo{URL: "http://" + ln.Addr().String(), InstanceID: newInstanceID(), Version: meta.Version,
			StartedAt: startedAt, Sidecars: map[string]sidecar.Supervised{anfranode.Name: node, canalquery.Name: canal}}
		if h.lake != nil {
			info.Sidecars[canallake.Name] = h.lake
		}
		cc := h.commandContext(command.Clients{Node: node.Client(), CanalQuery: canal.Client()})
		cc.Server = &info
		if opts.restrictTo != "" {
			// No attributes, so a data rule that reads one grants nothing: the
			// query is refused.
			// TODO: let the operator give callers' attributes, such as a map of
			// user ids to attributes with a trusted header naming the user, or a
			// trusted header carrying the attributes.
			cc.DataPerms = dataperm.Governed(nil)
		}
		defer h.exportFiles.Close() // the server's exports go with it

		var served *dataAppDatasets
		if opts.restrictTo == usingDataAppDatasets {
			if served, err = readDataAppDatasets(ctx, cc, h.repo.Dir); err != nil {
				return err
			}
		}

		ctx, stop := context.WithCancel(ctx)
		defer stop()
		routines := routine.NewGroup("serve", h.cfg.Logger)
		// The export files sweep themselves once, at the first export: enough for a
		// CLI run, but a server outlives many links, so it sweeps again as they expire.
		routines.Every("serve.export_sweep", exportLinkLife/6, func(context.Context) error {
			h.exportFiles.Sweep(time.Now())
			return nil
		})
		var apps *appserve.Server
		if !opts.noApps {
			apps = appserve.New(appserve.Options{
				RepoDir: h.repo.Dir, Watch: !opts.noWatch, Logger: h.cfg.Logger, AppLogger: appLogger(h.appLogger),
				// make dev's Vite dev server, which serves the frontend from source.
				DevFrontendURL: os.Getenv("ANFRA_APPSERVE_DEV_URL"),
			})
			switch {
			case !apps.FrontendBuilt():
				h.cfg.Logger.Warn("Built without Data App pages", logkit.EventKey, eventServeNoAppPages, "hint", "this anfra was built without its Data App pages; /apps/ says how to build them")
			case !opts.noMCP && apps.ChatPage() == nil:
				h.cfg.Logger.Warn("Built without the page for chat apps", logkit.EventKey, eventServeNoChatPage, "hint", "Data Apps can't be opened in a chat app. Run `pnpm build:web` in the anfra repository, then build anfra again")
			}
		}
		handler := serveHandler(serveConfig{
			logger: h.cfg.Logger, repo: h.repo, context: cc, addr: ln.Addr(),
			exportFiles: h.exportFiles, siteURL: opts.siteURL, serveMCP: !opts.noMCP, apps: apps, restrictTo: opts.restrictTo, served: served,
		})
		if opts.idle > 0 {
			handler = stopWhenIdle(routines, handler, opts.idle, stop)
		}
		srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
		if apps != nil {
			// Open event streams would hold Shutdown for its whole deadline.
			srv.RegisterOnShutdown(apps.Close)
		}

		if err := writeRuntime(h.repo, runtimeFile{
			PID: os.Getpid(), URL: info.URL, RepoID: h.repo.ID, RepoDir: h.repo.Dir, InstanceID: info.InstanceID,
			Version: info.Version, StartedAt: startedAt,
			Config: runtimeConfig{NodeURL: h.nodeCfg.URL, CanalQueryURL: h.canalQueryCfg.URL, NoAppLogs: envflag.On(envflag.NoAppLogs),
				RestrictTo: opts.restrictTo, NoApps: opts.noApps},
		}); err != nil {
			return fmt.Errorf("record the server in %s: %w", runtimePath(h.repo), err)
		}
		defer removeRuntime(h.repo, info.InstanceID)

		go func() {
			<-ctx.Done() // SIGINT/SIGTERM, from the root context in main, or the idle timeout
			// Drain with a fresh deadline: WithoutCancel keeps ctx's values but drops
			// its (already-fired) cancellation, so Shutdown gets the full 5s.
			shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_ = srv.Shutdown(shutdownCtx)
		}()

		h.cfg.Logger.Info("Serving", logkit.EventKey, eventServeListening, "url", info.URL, "restrict_to", string(opts.restrictTo))
		fmt.Printf("anfra serve listening on %s (Ctrl-C to stop)\n", info.URL)
		switch opts.restrictTo {
		case usingDatasets:
			fmt.Println("  Restricted to using datasets: no SQL, and nothing that deletes or overwrites anything on the server")
		case usingDataAppDatasets:
			fmt.Printf("  Restricted to using %s: no SQL, and nothing that deletes or overwrites anything on the server\n", served.summary())
		}
		if apps != nil {
			fmt.Printf("  Data Apps  %s/apps/\n", info.URL)
		}
		if !opts.noMCP {
			fmt.Printf("  MCP        %s/mcp\n", info.URL)
		}
		if !updateNotifyDisabled() {
			routines.Every("serve.update_check", time.Hour, checkUpdates(h.cfg.Logger), routine.Immediately())
		}
		if _, off := h.queryCache.Disabled(); !off {
			routines.Every("serve.query_cache_sweep", queryCacheSweepEvery, sweepQueryCache(h, canal.Client()))
		}
		routines.Start(ctx)
		defer func() {
			// Stop the routines before the deferred closes above: the export sweep
			// must have returned before the export files are closed.
			stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_ = routines.Stop(stopCtx)
		}()
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})
}

// baseURLOf is the server's root as r's caller reached it: site
// (ANFRA_SITE_URL) when set, behind a proxy; otherwise r's scheme and Host.
// Not the API's base (/api): links the server hands back start with it, and
// only to r's caller, so a Host it made up misleads only itself.
func baseURLOf(r *http.Request, site string) string {
	if site != "" {
		return site
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// exportsDownloadPath is where the server serves exports' files: a link per
// export below it, its token then its name (serveExport).
const exportsDownloadPath = "/exports/download"

// serveExport serves an export's link: its file, as a download saved under its
// name (whatever name the link ends with), resumable. A link unknown here and one that has expired are the same
// not_found, since a token is all it takes to have the file.
func serveExport(exportFiles *exports.Files) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f, ok := exportFiles.Open(r.PathValue("token"))
		if !ok {
			httpkit.WriteError(w, r, apperr.New(apperr.NotFound, "This export's link is invalid or has expired. Run the export again for a new link."))
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			httpkit.WriteError(w, r, fmt.Errorf("read the export's file: %w", err))
			return
		}
		w.Header().Set("Content-Type", f.ContentType)
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
		w.Header().Set("Cache-Control", "no-store") // per caller, as every answer of this server
		http.ServeContent(w, r, "", info.ModTime(), f)
	}
}

// siteURL is ANFRA_SITE_URL: the URL callers reach the server at when it
// is not the one their requests name, as behind a proxy, for the links it
// makes. "" when unset.
func siteURL() (string, error) {
	raw := strings.TrimSpace(os.Getenv("ANFRA_SITE_URL"))
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return "", refused("ANFRA_SITE_URL", "invalid", fmt.Sprintf("ANFRA_SITE_URL %q is not a URL such as https://anfra.example.com.", raw))
	}
	return strings.TrimSuffix(u.String(), "/"), nil
}

// The variables of the server's pool settings start with these, and end with the
// setting's name: ANFRA_CONNECTION_POOL_DEFAULT_MAX_IDLE.
const (
	defaultPoolEnvPrefix  = "ANFRA_CONNECTION_POOL_DEFAULT_"
	overridePoolEnvPrefix = "ANFRA_CONNECTION_POOL_OVERRIDE_"
)

// poolSettingsFromEnv are the pool settings in the variables that start with
// prefix.
func poolSettingsFromEnv(prefix string) (canalquery.PoolSettings, error) {
	s, name, err := canalquery.PoolSettingsFromEnv(prefix, os.Environ())
	if err != nil {
		return s, refused(name, "invalid", fmt.Sprintf("%s %v.", name, err))
	}
	return s, nil
}

// removedPoolEnvs are the variables only 0.30.0 read, and what replaces each.
var removedPoolEnvs = [][2]string{
	{"ANFRA_CONNECTION_POOL_IDLE_TIMEOUT", defaultPoolEnvPrefix + "IDLE_TIMEOUT_S"},
	{"ANFRA_CONNECTION_POOL_EVICTION_INTERVAL", defaultPoolEnvPrefix + "EVICTION_INTERVAL_S"},
}

// warnRemovedPoolEnvs says which of removedPoolEnvs are still set, since they
// would otherwise do nothing in silence. Drop it a few releases after 0.30.0.
func warnRemovedPoolEnvs(logger *slog.Logger) {
	for _, env := range removedPoolEnvs {
		if os.Getenv(env[0]) != "" {
			logger.Warn("Ignored a removed environment variable", logkit.EventKey, eventServeRemovedEnv, "env", env[0],
				"hint", fmt.Sprintf("%s has no effect anymore. Set %s instead, to a number of seconds, such as 600 for 10 minutes.", env[0], env[1]))
		}
	}
}

// The settings of restartPolicy.
const (
	restartMaxAttemptsEnv = "ANFRA_SIDECAR_RESTART_MAX_ATTEMPTS"
	restartMaxDelayEnv    = "ANFRA_SIDECAR_RESTART_MAX_DELAY"
	restartMaxWaitEnv     = "ANFRA_SIDECAR_RESTART_MAX_WAIT"
)

// restartPolicy is how the server's sidecars are restarted, as the environment
// says. What is unset is sidecar.DefaultRestartPolicy's. It is the zero policy,
// which restarts none, when envflag.SidecarRestartEnabled is off; the other
// settings are checked all the same.
func restartPolicy() (sidecar.RestartPolicy, error) {
	p := sidecar.DefaultRestartPolicy
	if err := readSetting(restartMaxAttemptsEnv, sidecar.ParseRestartAttempts, &p.MaxAttempts); err != nil {
		return sidecar.RestartPolicy{}, err
	}
	if err := readSetting(restartMaxDelayEnv, sidecar.ParseRestartDelay, &p.MaxDelay); err != nil {
		return sidecar.RestartPolicy{}, err
	}
	if err := readSetting(restartMaxWaitEnv, sidecar.ParseRestartWait, &p.MaxWait); err != nil {
		return sidecar.RestartPolicy{}, err
	}
	if !envflag.OnOr(envflag.SidecarRestartEnabled, true) {
		return sidecar.RestartPolicy{}, nil
	}
	return p, nil
}

// readSetting reads the variable env into setting, which keeps its value when
// env is unset. It refuses a value parse doesn't take, naming env.
func readSetting[T any](env string, parse func(raw string) (T, error), setting *T) error {
	raw := strings.TrimSpace(os.Getenv(env))
	if raw == "" {
		return nil
	}
	v, err := parse(raw)
	if err != nil {
		return refused(env, "invalid", fmt.Sprintf("%s %v.", env, err))
	}
	*setting = v
	return nil
}

// exportLinkLife is how long an export's link works: long enough to download
// it, or retry, short enough that a link passed on soon stops working.
const exportLinkLife = time.Hour

// listen opens the server's listener: addr when given — refusing a taken one,
// and naming the repo whose server holds it — and otherwise defaultAddr, or a
// free loopback port when that one is taken.
func listen(r repo.Local, addr string) (net.Listener, error) {
	explicit := addr != ""
	if !explicit {
		addr = defaultAddr
	}
	ln, err := net.Listen("tcp", addr)
	if err == nil {
		return ln, nil
	}
	if !port.InUse(err) {
		return nil, clierr.Precondition("Can't listen on %s: %v.", addr, err)
	}
	if explicit {
		if holder := holderOf(r, addr); holder != "" {
			return nil, clierr.Precondition("Can't listen on %s, because anfra serve for %s is already using it. Pass another address with --addr.", addr, holder)
		}
		return nil, clierr.Precondition("Can't listen on %s, because another program is already using it. Pass another address with --addr.", addr)
	}
	return net.Listen("tcp", "127.0.0.1:0")
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// serveConfig is what serveHandler serves, and how.
type serveConfig struct {
	logger *slog.Logger
	repo   repo.Local
	// context is the CommandContext every request runs with, except that each
	// request's exports are linked where its caller reached the server.
	context command.CommandContext
	// addr is the address the server listens on.
	addr net.Addr
	// exportFiles holds the files of the exports the server makes. When nil,
	// the server makes no exports and serves no downloads.
	exportFiles *exports.Files
	// siteURL is where callers reach the server (ANFRA_SITE_URL). When empty,
	// each request's own base URL is used instead (baseURLOf).
	siteURL string
	// serveMCP, when true, also serves every op as an MCP tool, at /mcp.
	serveMCP bool
	// apps serves the repo's Data Apps. When nil, the server serves none.
	apps *appserve.Server
	// restrictTo is what callers are limited to, "" for none; served, the Data
	// Apps' datasets when it's to those.
	restrictTo restriction
	served     *dataAppDatasets
}

// serveHandler is the whole HTTP surface: /health, the core API under /api with
// its OpenAPI and discovery, exports' downloads, MCP and the repo's Data Apps
// (/, /apps/, /appserve/) as c says — behind the request id, root span, log line
// and recovery, and the guards that keep a web page from using it (guard).
func serveHandler(c serveConfig) http.Handler {
	// On loopback, a caller is this machine's user, whose CLI or agent sends its
	// trace along: continue it. Exposed, a caller's trace is only linked. From
	// any caller, the baggage members the settings allow get in.
	host, _, _ := net.SplitHostPort(c.addr.String())
	trusted := isLoopback(host)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		id := ""
		if c.context.Server != nil {
			id = c.context.Server.InstanceID
		}
		httpkit.WriteJSON(w, http.StatusOK, health{Status: "ok", RepoID: c.repo.ID, InstanceID: id, Version: meta.Version})
	})
	rt := app.NewRuntime()
	reg := servedRegistry(app.NewRegistry(), c.restrictTo, c.apps == nil, c.served)
	// The CommandContext a request runs with: the server's, its exports linked
	// where the request's caller reaches the server.
	contextFor := func(r *http.Request) command.CommandContext {
		cc := c.context
		if c.exportFiles != nil {
			cc.Exports = exports.Store{Files: c.exportFiles, ServedAt: baseURLOf(r, c.siteURL) + exportsDownloadPath}
		}
		return cc
	}
	mux.Handle("/api/", coreAPI(contextFor).Handler(rt, reg))
	// An export's link: a plain GET, outside the API, since a browser downloads a
	// file only by following one.
	if c.exportFiles != nil {
		// The name after the token decides nothing: a link works with any, or none.
		mux.HandleFunc("GET "+exportsDownloadPath+"/{token}", serveExport(c.exportFiles))
		mux.HandleFunc("GET "+exportsDownloadPath+"/{token}/{name}", serveExport(c.exportFiles))
	}
	if c.serveMCP {
		m := apikit.MCP[command.CommandContext]{
			Name: "anfra", Version: meta.Version, Codes: codes, TrustMeta: trusted, TraceSettings: observabilitySettings.Settings, MetaCaller: metaSession,
			CallArgs: []apikit.CallArg{{Name: task.Flag, Description: task.FlagUsage, Fields: mcpTask}},
			Request:  func(r *http.Request) (command.CommandContext, error) { return contextFor(r), nil },
		}
		if c.apps != nil && c.apps.ChatPage() != nil {
			m.PageOps = mcpapp.PageOps
			m.AddTools = func(s *mcp.Server, r *http.Request, _ command.CommandContext) {
				mcpapp.Tools{Codes: codes, Page: c.apps.ChatPage(), Source: c.apps.ChatSource(baseURLOf(r, c.siteURL))}.AddTo(s)
			}
		}
		mux.Handle("/mcp", m.Handler(rt, reg))
	}
	if c.apps != nil {
		mux.Handle("/{$}", c.apps)
		mux.Handle("/apps", c.apps)
		mux.Handle("/apps/", c.apps)
		mux.Handle("/appserve/", c.apps)
	}
	return httpkit.Wrap(guard(mux, c.addr), httpkit.Config{Logger: c.logger, Codes: codes, TrustTraceparent: trusted, TraceSettings: observabilitySettings.Settings})
}

// coreAPI is the core API over HTTP, every op run with the server's one
// CommandContext (this repo, the warm sidecars, no data restrictions), as
// contextFor gives it for the request.
func coreAPI(contextFor func(*http.Request) command.CommandContext) apikit.HTTP[command.CommandContext] {
	return apikit.HTTP[command.CommandContext]{
		Codes: codes,
		Title: "anfra",
		// The contract's version, not the binary's: the committed document must
		// not change with every release.
		Version: "0",
		Request: func(_ http.ResponseWriter, r *http.Request) (command.CommandContext, error) {
			return contextFor(r), nil
		},
	}
}

// codes are what `anfra serve` answers with: the engine's codes, besides
// apperr's generic ones, and the HTTP status of each.
var codes = httpkit.Codes{
	Namespaces: []apperr.Namespace{errcode.NS},
	// The CLI's code an op answers with: a dataset no Data App uses, on a server
	// restricted to theirs.
	Imported: []apperr.Code{clierr.DatasetNotServed},
	Status: map[apperr.Code]int{
		query.QueryInvalid.Code(): http.StatusUnprocessableEntity,
		// A result over the maximum: the caller narrows the query.
		query.ResultTooLarge.Code(): http.StatusUnprocessableEntity,
		query.PageTooLarge.Code():   http.StatusUnprocessableEntity,
		// The data source not running a query: the query or the data source is
		// the user's to fix (canal-query's own failures are internal errors).
		errcode.QueryFailed:        http.StatusUnprocessableEntity,
		errcode.SidecarUnavailable: http.StatusServiceUnavailable,
		// Not 503, which invites sending the request again: the sidecar may have
		// run it.
		errcode.SidecarExited.Code(): http.StatusBadGateway,
		// Unreachable here, since this server states its own context; kept so
		// every code has a status.
		errcode.UnknownCommand:         http.StatusNotFound,
		errcode.DataPermsMissing:       http.StatusInternalServerError,
		errcode.DataPermsUnenforceable: http.StatusInternalServerError,
		// Unreachable here too: this server stores exports.
		errcode.ExportsUnavailable:           http.StatusNotImplemented,
		clierr.DatasetNotServed:              http.StatusForbidden,
		errcode.DatasetNotListedInApp:        http.StatusForbidden,
		errcode.NotDeclaredInApp:             http.StatusForbidden,
		errcode.ExploratoryQueriesNotAllowed: http.StatusForbidden,
		errcode.AppDeclarationInvalid:        http.StatusForbidden,
		// The page runs the query again as of now.
		errcode.SeedsExpired: http.StatusUnprocessableEntity,
	},
}

// guard refuses what a web page could make a browser send to this server:
//
//   - a Host other than the address it listens on or a loopback name, which is
//     DNS rebinding — a page whose host resolves to 127.0.0.1, reading answers
//     as if same-origin. Unchecked when it listens on every interface, where any
//     host name may reach it; that is the operator's warned choice.
//   - a cross-origin request that changes anything (http.CrossOriginProtection),
//     or one whose body is not JSON — a form can only send what needs no
//     preflight, and this server grants none. An MCP session's DELETE, which
//     ends it, has no body.
func guard(next http.Handler, addr net.Addr) http.Handler {
	host, _, _ := net.SplitHostPort(addr.String())
	anyHost := net.ParseIP(host) != nil && net.ParseIP(host).IsUnspecified()
	cop := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !anyHost {
			h, _, err := net.SplitHostPort(r.Host)
			if err != nil {
				h = r.Host
			}
			if h != host && !isLoopback(h) {
				httpkit.WriteError(w, r, apperr.New(apperr.InvalidRequest, fmt.Sprintf("This server only accepts requests addressed to %s or localhost, not %s.", host, r.Host)))
				return
			}
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if err := cop.Check(r); err != nil {
				httpkit.WriteError(w, r, apperr.Encapsulate(err, apperr.InvalidRequest, "Cross-origin request refused."))
				return
			}
			mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if r.Method != http.MethodDelete && (err != nil || mt != "application/json") {
				httpkit.WriteError(w, r, apperr.New(apperr.InvalidRequest, "Requests must be application/json."))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// stopWhenIdle calls stop once no request has started or been in flight for
// idle, checking on a routine of g.
func stopWhenIdle(g *routine.Group, next http.Handler, idle time.Duration, stop func()) http.Handler {
	var inFlight atomic.Int64
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	g.Every("serve.idle", min(idle/4, time.Minute), func(context.Context) error {
		if inFlight.Load() == 0 && time.Since(time.Unix(0, last.Load())) >= idle {
			stop()
		}
		return nil
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inFlight.Add(1)
		defer func() {
			last.Store(time.Now().UnixNano())
			inFlight.Add(-1)
		}()
		next.ServeHTTP(w, r)
	})
}

// newOpenAPICmd prints the core API's OpenAPI document, built from the
// registry with no repo or sidecars: for a client generated without a running
// server, and the committed api/openapi.yaml (scripts/openapi.sh).
func newOpenAPICmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "openapi",
		Short: "Print the core API's OpenAPI document (the contract `anfra serve` serves)",
		Long: "Print the core API's OpenAPI document, in YAML or with --json in JSON: the contract `anfra serve` serves at\n" +
			"/api/openapi.json, here without a repo or a running server — to generate a client, or to\n" +
			"give an agent the API.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			none := func(*http.Request) command.CommandContext { return command.CommandContext{} }
			api := coreAPI(none)
			build := api.Spec
			if output.json {
				build = api.SpecJSON
			}
			spec, err := build(app.NewRuntime(), app.NewRegistry())
			if err != nil {
				return err
			}
			if output.json {
				spec = append(spec, '\n')
			}
			_, err = cmd.OutOrStdout().Write(spec)
			return err
		},
	}
	markStructuredOutput(cmd)
	return cmd
}

// --- the client: a CLI call routed to the repo's running server ---

// serveClient calls the repo's running server, carrying the CLI's trace into it.
var serveClient = &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport,
	otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
		return "anfra serve " + r.Method + " " + r.URL.Path
	}))}

// callServe runs a command on the server at url, and returns its answer's body.
// An error answer is returned as a remoteError, carrying the server's body.
func callServe(ctx context.Context, url, name string, input []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url+"/api/"+command.OpName(name), bytes.NewReader(input))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := serveClient.Do(req)
	if err != nil {
		return nil, clierr.Unreachablef(clierr.AnfraServe, err, "call anfra serve at %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, clierr.Unreachablef(clierr.AnfraServe, err, "read anfra serve's answer: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		if re, ok := remoteErrorFrom(body); ok {
			return nil, re
		}
		return nil, clierr.Unreachablef(clierr.AnfraServe, nil, "anfra serve answered %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return body, nil
}

// appLogger is where the Data Apps' reports go: anfra.log, unless ANFRA_NO_APP_LOGS opts out of
// writing what they report (their errors and console lines, which can hold their data) to it.
func appLogger(logger *slog.Logger) *slog.Logger {
	if envflag.On(envflag.NoAppLogs) {
		return nil
	}
	return logger
}

// checkQueryCache opens the repo's query cache's store at startup, creating it
// or bringing it up to date, unless the cache is disabled: a failure is a
// warning before the server serves, rather than found later in the log. The
// server runs either way, its queries uncached until the store opens.
// queryCacheSweepEvery is how often anfra serve sweeps the query cache.
const queryCacheSweepEvery = 5 * time.Minute

// sweepQueryCache removes the query cache's entries expired for longer than
// the read grace, and their files through canal-query: what the server owns,
// its sweep runs. It logs what it freed, and a failure, which the next run
// tries again; a cache that isn't working is left to the startup check's
// report and anfra status.
func sweepQueryCache(h hostContext, canal *canalquery.Client) func(context.Context) error {
	return func(ctx context.Context) error {
		m, err := h.queryCache.Manager(ctx)
		if err != nil {
			return nil //nolint:nilerr // reported by the startup check and anfra status, not every five minutes
		}
		start := time.Now()
		swept, err := cachecmd.Sweep(ctx, m, cachecmd.LakeOf(h.queryCache, canal))
		if swept.Entries > 0 {
			h.cfg.Logger.InfoContext(ctx, "Query cache swept", logkit.EventKey, eventQueryCacheSwept,
				"entries", swept.Entries, "bytes", swept.Bytes, "took", time.Since(start).Round(time.Millisecond).String())
		}
		if err != nil && ctx.Err() == nil {
			h.cfg.Logger.WarnContext(ctx, "Query cache sweep failed", logkit.EventKey, eventQueryCacheSweepFailed, "error", err,
				"hint", "the expired results' files stay until the next sweep, in five minutes, deletes them")
		}
		return nil
	}
}

func checkQueryCache(ctx context.Context, h hostContext) {
	c := h.queryCache
	if _, off := c.Disabled(); off {
		return
	}
	_, notices, err := c.Open(ctx)
	if err != nil {
		problem, hint := c.Explain(err)
		h.cfg.Logger.Warn("Query cache unavailable", logkit.EventKey, eventServeQueryCacheUnavailable, "store", c.StorePath(), "error", err, "hint", problem+" "+hint)
		return
	}
	for _, n := range notices {
		h.cfg.Logger.Warn("Query cache folder holds orphaned files", logkit.EventKey, eventQueryCacheOrphanedFiles, "dir", c.LakeDir(), "hint", n.Message)
	}
}
