// Package appserve is anfra serve's Data App component, its backend: the pages a browser opens
// (/apps/<path>, the appserve frontend), the Data Apps under the repo's apps/ (their tree, and the
// files themselves), who reads them, and live reload. It reaches no data: a Data App's queries go
// to the core API, from the browser.
package appserve

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/holistics/anfra/internal/repoconfig"
	"github.com/holistics/anfra/internal/update"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/httpkit"
	"github.com/holistics/anfra/shared/jsonkit"

	"github.com/holistics/anfra/shared/logkit"
)

// eventDevFrontend is a dev frontend URL that cannot be used.
var eventDevFrontend = logkit.DefineEvent("appserve.dev_frontend",
	"The dev frontend URL was ignored, and the built pages are served instead.",
	"error")

// Options configure a Server.
type Options struct {
	// RepoDir is the repo whose Data Apps are served, under its apps/.
	RepoDir string
	// Watch turns live reload on: while a Data App is open, a change in the repo is an event.
	Watch  bool
	Logger *slog.Logger
	// AppLogger is where the Data Apps' reports from the browser go (POST /appserve/log): anfra.log,
	// as "service":"app". Without one (ANFRA_NO_APP_LOGS), the page is told not to send them, and
	// any sent anyway are taken and dropped.
	AppLogger *slog.Logger
	// DevFrontendURL, when set, is a Vite dev server serving the frontend from source (make dev):
	// the pages redirect there, and it proxies the rest back. The built-in frontend, rebuilt only
	// by `pnpm build:web`, would be stale.
	DevFrontendURL string
	// ReleaseNotes reads anfra's releases for the page's What's new. Nil: the page has none, and
	// /appserve/releases and /appserve/releases/reading are not found.
	ReleaseNotes ReleaseNotes
	// Updater runs an update of anfra from the page. Nil: the page offers none, and
	// /appserve/update is not found.
	Updater Updater
}

// Server serves a repo's Data Apps. Mount it for /, /apps/ and /appserve/.
type Server struct {
	opts     Options
	frontend http.Handler // nil: this binary was built without the appserve frontend
	events   *broadcaster
	reports  *limiter
	dev      *url.URL // opts.DevFrontendURL, parsed; nil without a dev frontend
	updating sync.Mutex
	// live is live reload's state: the repo is watched while event streams are open.
	live struct {
		mu      sync.Mutex
		streams int
		stop    context.CancelFunc // the running watcher's; nil while none runs
	}
}

// New is a Server for opts, with the frontend built into this binary.
func New(opts Options) *Server {
	built, _ := frontend()
	return newServer(opts, built)
}

func newServer(opts Options, built fs.FS) *Server {
	s := &Server{opts: opts, events: newBroadcaster()}
	s.reports = newLimiter(time.Now, s.logDropped)
	if opts.DevFrontendURL != "" {
		if u, err := url.Parse(opts.DevFrontendURL); err == nil && u.Scheme != "" && u.Host != "" {
			s.dev = u
		} else if opts.Logger != nil {
			opts.Logger.Warn("Ignoring the dev frontend URL", logkit.EventKey, eventDevFrontend, "error", "not an absolute URL: "+opts.DevFrontendURL)
		}
	}
	if built != nil {
		s.frontend = http.FileServerFS(built)
	}
	return s
}

// FrontendBuilt reports whether the pages have a frontend, built into this binary or a dev server:
// without one, the pages say how to build it, and the backend's routes still work.
func (s *Server) FrontendBuilt() bool { return s.frontend != nil || s.dev != nil }

// Close ends every event stream, so a server can shut down without waiting on them.
func (s *Server) Close() { s.events.closeAll() }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
	// The writes, from the appserve page: a Data App's report, the releases whose notes the reader
	// opened, and an update of anfra (anfra serve's guard has already refused another origin's,
	// and a body not JSON).
	case r.Method == http.MethodPost && p == "/appserve/log":
		s.log(w, r)
	case r.Method == http.MethodPost && p == "/appserve/releases/reading" && s.opts.ReleaseNotes != nil:
		s.markRead(w, r)
	case r.Method == http.MethodPost && p == "/appserve/update" && s.opts.Updater != nil:
		s.update(w, r)
	case r.Method != http.MethodGet && r.Method != http.MethodHead:
		httpkit.WriteError(w, r, apperr.New(apperr.NotFound, "No such endpoint."))
	case p == "/" || p == "/apps" || strings.HasPrefix(p, "/apps/"):
		s.page(w, r)
	case strings.HasPrefix(p, "/appserve/assets/"):
		s.asset(w, r)
	case p == "/appserve/apps":
		writeJSON(w, Catalog(s.opts.RepoDir))
	case p == "/appserve/context":
		s.context(w)
	case p == "/appserve/releases" && s.opts.ReleaseNotes != nil:
		s.releases(w, r)
	case p == "/appserve/releases/reading" && s.opts.ReleaseNotes != nil:
		writeJSON(w, update.CurrentReading())
	case p == "/appserve/events" && s.opts.Watch:
		s.listening() //nolint:contextcheck // the watcher outlives this request: it runs while any stream is open
		defer s.unlistening()
		s.events.serve(w, r)
	case strings.HasPrefix(p, "/appserve/files/"):
		s.file(w, r, strings.TrimPrefix(p, "/appserve/files/"))
	default:
		httpkit.WriteError(w, r, apperr.New(apperr.NotFound, "No such endpoint."))
	}
}

// Context is what the frontend starts from: the repo, who reads it, whether it live-reloads, the
// origins its Data Apps may load from beyond the SDK's own (.anfra/config.yml apps.allow_origins),
// the SDK plugins they get beyond core (apps.plugins), and the problems reading those settings,
// which the frontend shows with the repo's others.
type Context struct {
	Repo         RepoInfo `json:"repo"`
	Reader       Reader   `json:"reader"`
	Watch        bool     `json:"watch"`
	AllowOrigins []string `json:"allowOrigins"`
	// Plugins are the names of the SDK plugins the Data Apps get beside core, which they always do:
	// those the settings leave on, config.local.yml's laid over config.yml's.
	Plugins  []string  `json:"plugins"`
	Problems []Problem `json:"problems"`
	// AppLogs says whether the page sends its Data Apps' reports to anfra.log (POST /appserve/log).
	AppLogs bool `json:"appLogs"`
	// CanUpdate says whether the page can update anfra (POST /appserve/update); UpdateBlocked says
	// why it can't, when this server could but doesn't, such as one listening beyond this machine.
	CanUpdate     bool   `json:"canUpdate"`
	UpdateBlocked string `json:"updateBlocked,omitempty"`
}

// Problem is one problem with the repo's settings, as the frontend's problems banner shows it.
type Problem struct {
	Message string `json:"message"`
}

type RepoInfo struct {
	Name string `json:"name"`
}

// context reads the repo's settings on every request, so an edit to them applies at the next load.
// Settings it cannot use are a problem, and leave the Data Apps the SDK's own origins only, and the
// core plugin only.
func (s *Server) context(w http.ResponseWriter) {
	ctx := Context{
		Repo: RepoInfo{Name: filepath.Base(s.opts.RepoDir)}, Reader: LocalReader(), Watch: s.opts.Watch,
		AllowOrigins: []string{}, Plugins: []string{}, Problems: []Problem{}, AppLogs: s.opts.AppLogger != nil,
	}
	if s.opts.Updater != nil {
		ctx.UpdateBlocked = s.opts.Updater.Blocked()
		ctx.CanUpdate = ctx.UpdateBlocked == ""
	}
	conf, err := repoconfig.Read(s.opts.RepoDir)
	if origins := conf.AllowedOrigins(); err == nil && origins != nil {
		ctx.AllowOrigins = origins
	}
	if err == nil {
		ctx.Plugins = conf.EnabledPlugins()
	} else {
		ctx.Problems = append(ctx.Problems, Problem{Message: err.Error()})
	}
	writeJSON(w, ctx)
}

func writeJSON(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = jsonkit.MarshalWrite(w, body)
}
