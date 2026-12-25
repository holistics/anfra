// Package canalquery is the canal-query sidecar, the SQL execution engine: its
// supervisor, which spawns one (anfra-canal's query service, see anfracanal),
// and starts it again if it has exited, or connects to an external one, and its
// client.
package canalquery

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/anfracanal"
	"github.com/holistics/anfra/shared/logkit"
)

// Name is the sidecar's name, in its logs, its errors and its binary's.
const Name = "canal-query"

// EnvPrefix sets canal-query's own settings from anfra's environment, for the
// one anfra spawns: ANFRA_CANAL_QUERY_ENV_PPROF_ADDR=localhost:6061 is its
// PPROF_ADDR (sidecar.ProcSpec.EnvPrefix).
const EnvPrefix = "ANFRA_CANAL_QUERY_ENV_"

// Config is what only canal-query's supervisor takes.
type Config struct {
	// URL addresses a canal-query this process does not own, as in a
	// docker-compose / k8s deployment: the supervisor then resolves no binary,
	// starts no process, and Close is a no-op. Empty means spawn one.
	URL string
	// EnablePooling turns on connection pooling. Only useful when canal-query is
	// long-lived: the pool is reused across requests under `anfra serve`.
	EnablePooling bool
	// PoolEviction is when a pooled connection left idle is closed, for the data
	// sources that don't set it themselves. Only used with EnablePooling.
	PoolEviction PoolEviction
	// CanalLakeSocket is where canal-lake listens, for a spawned canal-query to
	// reach it (CANAL_LAKE_SOCKET); empty, when the query cache is off. canal-lake
	// may start later: canal-query connects for each query.
	CanalLakeSocket string
}

// Sidecar supervises a host-spawned canal-query and exposes a Client pointed at
// it. Consumers talk to the client (which also works against an external
// canal-query).
type Sidecar struct {
	shared     sidecar.Config
	cfg        Config
	socketPath string
	client     *Client

	mu     sync.Mutex // guards proc and closed once Start has returned
	proc   *sidecar.Process
	closed bool
}

// New is canal-query's supervisor, not yet started.
func New(shared sidecar.Config, cfg Config) *Sidecar {
	return &Sidecar{shared: shared, cfg: cfg}
}

// Start connects to canal-query and waits until it's healthy: to an external one
// when Config.URL is set, otherwise to one it spawns on a Unix
// socket.
func (c *Sidecar) Start(ctx context.Context) error {
	// Before binary resolution: a build with no embedded sidecar must still be
	// able to use a remote one.
	if c.cfg.URL != "" {
		c.client = NewClient(c.cfg.URL, c.cfg.EnablePooling).WithPoolEviction(c.cfg.PoolEviction)
		if err := c.client.WaitReady(ctx); err != nil {
			return err
		}
		c.shared.Wrap(Name, c.client.http)
		c.shared.Log().InfoContext(ctx, "Sidecar ready", logkit.EventKey, sidecar.EventReady, "name", Name, "url", c.cfg.URL, "owned", false)
		return nil
	}

	var err error
	c.socketPath, err = sidecar.SocketPath(Name)
	if err != nil {
		return err
	}
	if err := c.spawn(ctx); err != nil {
		c.Close(ctx)
		return err
	}
	c.client = NewClientUnix(c.socketPath, c.cfg.EnablePooling).WithPoolEviction(c.cfg.PoolEviction)
	c.client.revive = c.revive
	c.shared.Wrap(Name, c.client.http)
	return nil
}

// revive starts canal-query again if it has exited, such as one the kernel's
// out-of-memory killer took. The client runs it before each call, so a
// canal-query that won't start is tried again at the next one. Close ends this.
//
// A caller that gives up returns at once, whether the restart it waits for is
// its own or another's. That restart goes on, for later calls.
func (c *Sidecar) revive(ctx context.Context) error {
	done := make(chan error, 1)
	go func() { done <- c.restartIfExited(ctx) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// restartIfExited is revive's check and restart, one at a time.
func (c *Sidecar) restartIfExited(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	// A caller that gave up while it waited for another's restart starts none.
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.closed {
		return nil
	}
	select {
	case <-c.proc.Done():
	default:
		return nil
	}
	_ = os.Remove(c.socketPath) // one the exited canal-query left
	// The new one serves every later call, so a caller giving up doesn't stop it.
	return c.spawn(context.WithoutCancel(ctx))
}

// spawn starts canal-query on the socket and waits until it's healthy.
func (c *Sidecar) spawn(ctx context.Context) error {
	cmd, err := anfracanal.Query.Command()
	if err != nil {
		return fmt.Errorf("resolve canal-query binary: %w", err)
	}

	proc, err := sidecar.StartProcess(ctx, sidecar.ProcSpec{
		Name: Name,
		Path: cmd.Path,
		Args: cmd.Args,
		ExtraEnv: []string{
			"SOCKET=" + c.socketPath,
			"SKIP_HOLISTICS_DB=1",       // standalone: no monolith DB / job ops
			"ENABLE_DUCKDB_CONNECTOR=1", // duckdb connector on by default under anfra
			"ANFRA_REPO_ID=" + c.shared.RepoID,
			// Its failures' causes, for anfra to log, and to show its clients
			// unless ANFRA_HIDE_ERROR_CAUSES. Never in their message.
			"EXPOSE_ERROR_CAUSES=1",
			// canal-lake's socket, read for each query; empty, it has none.
			"CANAL_LAKE_SOCKET=" + c.cfg.CanalLakeSocket,
		},
		DefaultEnv: c.shared.TraceEnv[Name],
		EnvPrefix:  EnvPrefix,
		Stdout:     c.shared.StdoutWriter,
		Stderr:     c.shared.StderrWriter,
		Logger:     c.shared.Logger,
		PipeStdin:  false, // canal-query relies on Pdeathsig/process-group, not a stdin watchdog
	})
	if err != nil {
		return err
	}
	if err := waitReady(ctx, c.socketPath, proc.Done()); err != nil {
		proc.Close(ctx)
		return err
	}
	c.proc = proc
	proc.Logger().InfoContext(ctx, "Sidecar ready", logkit.EventKey, sidecar.EventReady, "name", Name, "socket", c.socketPath)
	return nil
}

// waitReady is Client.WaitReady for a spawned canal-query, giving up when exited
// closes: it failed to start, and its output, in the log, says why.
func waitReady(ctx context.Context, socket string, exited <-chan struct{}) error {
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-exited:
			cancel()
		case <-wctx.Done():
		}
	}()
	// A client of its own, so that polling isn't traced.
	err := NewClientUnix(socket, false).WaitReady(wctx)
	if err != nil {
		select {
		case <-exited:
			return errors.New("canal-query exited as it started")
		default:
		}
	}
	return err
}

// Client returns the query client for the spawned canal-query.
func (c *Sidecar) Client() *Client { return c.client }

// Close stops canal-query and removes its socket, which one killed before it
// could leaves. A no-op for an external one, which this process never owned.
//
// ctx carries the trace its log record joins; it is not for cancellation
// (sidecar.Process.Close).
func (c *Sidecar) Close(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	if c.proc != nil {
		c.proc.Close(ctx)
	}
	sidecar.RemoveSocket(c.socketPath)
}
