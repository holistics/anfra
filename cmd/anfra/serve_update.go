package main

import (
	"context"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"

	"github.com/holistics/anfra/internal/appserve"
	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/meta"
	"github.com/holistics/anfra/internal/update"
	"github.com/holistics/anfra/shared/logkit"
	"golang.org/x/mod/semver"
)

// serveListenerFD names the socket a serve restarting on a new anfra hands to the next: the
// address stays the same, and requests made during the restart wait in its queue.
const serveListenerFD = "ANFRA_SERVE_LISTENER_FD"

// serveRestart is a restart an update asked for, run once serve has shut down.
type serveRestart struct {
	mu       sync.Mutex
	exe      string
	listener *os.File // a duplicate of the socket, which outlives the listener's close
}

func (r *serveRestart) ask(exe string, listener *os.File) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.exe, r.listener = exe, listener
}

// binary is the binary to start again on, or "" when no update asked for a restart.
func (r *serveRestart) binary() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.exe
}

type serveUpdater struct {
	logger  *slog.Logger
	exe     string // resolved, so the binary replaced is the one that runs, not a link to it
	ln      net.Listener
	siteURL string
	stop    context.CancelFunc
	restart *serveRestart
	// blocked is checked once, as serve starts: the pages ask on every load, and checking writes
	// beside the binary. An update checks again.
	blocked string
}

func newServeUpdater(logger *slog.Logger, ln net.Listener, siteURL string, stop context.CancelFunc, restart *serveRestart) *serveUpdater {
	u := &serveUpdater{logger: logger, ln: ln, siteURL: siteURL, stop: stop, restart: restart}
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			u.exe = resolved
		}
	}
	u.blocked = u.why()
	return u
}

func (u *serveUpdater) Blocked() string { return u.blocked }

// why says why this serve can't update itself, or "" when it can.
func (u *serveUpdater) why() string {
	host, _, _ := net.SplitHostPort(u.ln.Addr().String())
	switch {
	case !update.IsReleaseVersion(meta.Version):
		return "This anfra isn't a release, so it doesn't update itself: update it the way you built or installed it."
	case runtime.GOOS == "windows":
		return "anfra serve can't restart itself on Windows: run `anfra update`, then restart anfra serve."
	// Restarting would start the console again, not serve.
	case output.inConsole:
		return "anfra serve runs inside anfra console, which it can't restart: run `\\update` in the console, then start serve again."
	// A server others reach is updated the way it was deployed, not by whoever reaches it.
	case !isLoopback(host) || u.siteURL != "":
		return "anfra serve is reached beyond this machine, so it doesn't replace its own binary: update it the way it was deployed."
	case u.exe == "":
		return "anfra serve can't find its own binary to replace: run `anfra update`, then restart anfra serve."
	}
	if err := update.CheckReplaceable(u.exe); err != nil {
		return err.Error()
	}
	return ""
}

func (u *serveUpdater) Update(ctx context.Context, version string, progress appserve.UpdateProgress) error {
	if why := u.why(); why != "" {
		return clierr.Precondition("%s", why)
	}
	if semver.Compare("v"+version, "v"+meta.Version) <= 0 {
		return clierr.Precondition("anfra %s isn't newer than %s, which this server runs.", version, meta.Version)
	}
	u.logger.Info("Updating anfra", logkit.EventKey, eventServeUpdating, "from", meta.Version, "to", version)
	if err := update.Install(ctx, u.exe, version, update.InstallProgress{Downloading: progress.Downloading, Checking: progress.Checking}); err != nil {
		// A reader who left isn't a failure to report.
		if ctx.Err() == nil {
			u.logger.Warn("Couldn't update anfra", logkit.EventKey, eventServeUpdateFailed, "to", version, "error", err.Error())
		}
		return err
	}
	return nil
}

func (u *serveUpdater) Restart() {
	var listener *os.File
	if tcp, ok := u.ln.(*net.TCPListener); ok {
		if f, err := tcp.File(); err == nil {
			listener = f
		}
	}
	u.logger.Info("Restarting on the new anfra", logkit.EventKey, eventServeRestarting, "exe", u.exe)
	u.restart.ask(u.exe, listener)
	u.stop()
}

// takeOverListener takes the socket the serve before this one handed over, when it restarted on
// this anfra, so no later child inherits the variable.
func takeOverListener() (net.Listener, bool) {
	v := os.Getenv(serveListenerFD)
	if v == "" {
		return nil, false
	}
	_ = os.Unsetenv(serveListenerFD)
	fd, err := strconv.Atoi(v)
	if err != nil || fd < 3 {
		return nil, false
	}
	f := os.NewFile(uintptr(fd), "anfra serve's listener")
	defer f.Close()
	ln, err := net.FileListener(f)
	if err != nil {
		return nil, false
	}
	return ln, true
}
