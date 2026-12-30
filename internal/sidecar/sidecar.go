// Package sidecar is the framework anfra's sidecars are run with: the Config a
// host gives them, the lifecycle of one it spawns (Process), how its binary is
// found (Binary), and how a sidecar that does not answer is classified
// (Unreachable). The sidecars themselves live in the packages under this one, a
// package per sidecar — its supervisor, its client and its wire types — so what
// one speaks stays its own.
package sidecar

import (
	"io"
	"log/slog"
	"net/http"
)

// Config is what every sidecar's supervisor takes: how to tag and forward its
// output, restart it, and wrap its client. What only one sidecar takes is in
// its own package's Config.
type Config struct {
	// RepoID is passed to the sidecar as ANFRA_REPO_ID, which tags the sidecar's
	// logs and nothing else. It is deliberately not a cache or isolation identity:
	// a sidecar may serve many repos, so each request names its own repo (see
	// anfranode.CompileToSQLRequest.RepoID) and the sidecar refuses requests that
	// don't.
	RepoID       string
	StderrWriter io.Writer // sidecar stderr sink (the log stream); defaults to os.Stderr
	StdoutWriter io.Writer // sidecar stdout sink (banners/incidental); defaults to io.Discard
	Logger       *slog.Logger

	// TraceEnv is the tracing variables of each sidecar anfra spawns, by the
	// sidecar's name (telemetry.SidecarTraceEnv). One set with the sidecar's
	// prefix wins over it (ProcSpec.DefaultEnv). Empty sets none.
	TraceEnv map[string][]string

	// Restart is how a sidecar that exits is restarted. The zero policy, a
	// one-shot command's, restarts none.
	Restart RestartPolicy

	// ShouldCheckBinary is whether an embedded binary's unpacked file is compared
	// with the embedded one, byte by byte, before each start. Otherwise only their
	// sizes are. A server sets it: it may start a sidecar again weeks after
	// unpacking it. A one-shot command doesn't, as reading the file takes a while.
	ShouldCheckBinary bool

	// WrapTransport, if set, wraps each sidecar client's transport once the
	// sidecar is ready — e.g. with otelhttp, so a host traces the calls and
	// propagates its trace into the sidecar. It receives the client's own
	// transport, so the engine's settings (the Unix socket dialer, pooling) are
	// kept; sidecar names the sidecar ("anfra-node", "canal-query"). Readiness
	// polling is not wrapped: it would trace every poll.
	WrapTransport func(sidecar string, rt http.RoundTripper) http.RoundTripper
}

// Wrap applies WrapTransport to a ready sidecar's client.
func (c Config) Wrap(sidecar string, hc *http.Client) {
	if c.WrapTransport == nil {
		return
	}
	rt := hc.Transport
	if rt == nil {
		rt = http.DefaultTransport
	}
	hc.Transport = c.WrapTransport(sidecar, rt)
}

// Log returns the configured logger, or the default. The spawn path gets one
// from the started process; the external path has no process to ask.
func (c Config) Log() *slog.Logger {
	if c.Logger != nil {
		return c.Logger
	}
	return slog.Default()
}
