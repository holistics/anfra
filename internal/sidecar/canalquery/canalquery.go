// Package canalquery is the canal-query sidecar, the SQL execution engine: its
// supervisor, which spawns one (anfra-canal's query service, see anfracanal)
// or connects to an external one, and its client.
package canalquery

import (
	"context"
	"fmt"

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
	// DefaultPoolSettings are for what a data source's settings don't say of its
	// pool, and OverridePoolSettings win over what they do. Only used with
	// EnablePooling.
	DefaultPoolSettings, OverridePoolSettings PoolSettings
	// CanalLakeSocket is where canal-lake listens, for a spawned canal-query to
	// reach it (CANAL_LAKE_SOCKET); empty, when the query cache is off. canal-lake
	// may start later: canal-query connects for each query.
	CanalLakeSocket string
}

// Sidecar supervises a host-spawned canal-query and exposes a Client pointed at
// it. Consumers talk to the client (which also works against an external
// canal-query).
type Sidecar struct {
	shared            sidecar.Config
	cfg               Config
	processSupervisor *sidecar.ProcessSupervisor // nil with Config.URL: anfra doesn't run that one's process
	client            *Client
}

// New is canal-query's supervisor, not yet started.
func New(shared sidecar.Config, cfg Config) *Sidecar {
	return &Sidecar{shared: shared, cfg: cfg}
}

// Start connects to canal-query and waits until it's healthy: to an external one
// when Config.URL is set, otherwise to one it spawns on a Unix socket, which is
// started again if it exits, as Config.Restart says.
func (c *Sidecar) Start(ctx context.Context) error {
	// Before binary resolution: a build with no embedded sidecar must still be
	// able to use a remote one.
	if c.cfg.URL != "" {
		c.client = NewClient(c.cfg.URL, c.cfg.EnablePooling).WithPoolSettings(c.cfg.DefaultPoolSettings, c.cfg.OverridePoolSettings)
		if err := c.client.WaitReady(ctx); err != nil {
			return err
		}
		c.shared.Wrap(Name, c.client.http)
		c.shared.Log().InfoContext(ctx, "Sidecar ready", logkit.EventKey, sidecar.EventReady, "name", Name, "url", c.cfg.URL, "owned", false)
		return nil
	}

	processSupervisor, err := sidecar.NewProcessSupervisor(sidecar.ProcessSupervisorSpec{
		Name: Name,
		Proc: c.procSpec,
		Ready: func(ctx context.Context, socketPath string) error {
			return NewClientUnix(socketPath, false).WaitReady(ctx) // not c.client, whose requests wait for what Ready decides
		},
		Restart: c.shared.Restart,
		Logger:  c.shared.Log(),
	})
	if err != nil {
		return err
	}
	if err := processSupervisor.Start(ctx); err != nil {
		processSupervisor.Close(ctx)
		return err
	}
	c.processSupervisor = processSupervisor
	c.client = NewClientUnix(processSupervisor.Socket(), c.cfg.EnablePooling).WithTransport(processSupervisor.Transport()).WithPoolSettings(c.cfg.DefaultPoolSettings, c.cfg.OverridePoolSettings)
	c.shared.Wrap(Name, c.client.http)
	return nil
}

// procSpec is how to spawn a canal-query that listens at socketPath.
func (c *Sidecar) procSpec(ctx context.Context, socketPath string) (sidecar.ProcSpec, error) {
	cmd, err := anfracanal.Query.Command(ctx, c.shared)
	if err != nil {
		return sidecar.ProcSpec{}, fmt.Errorf("resolve canal-query binary: %w", err)
	}
	return sidecar.ProcSpec{
		Name: Name,
		Path: cmd.Path,
		Args: cmd.Args,
		ExtraEnv: []string{
			"SOCKET=" + socketPath,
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
	}, nil
}

// Client returns the query client for the spawned canal-query.
func (c *Sidecar) Client() *Client { return c.client }

// Status is how the canal-query that anfra runs has fared (sidecar.Supervised).
func (c *Sidecar) Status() (sidecar.Status, bool) { return c.processSupervisor.Status() }

// Close stops canal-query and removes its socket, which one killed before it
// could leaves. A no-op for an external one, which this process never owned.
//
// ctx carries the trace its log record joins; it is not for cancellation
// (sidecar.ProcessSupervisor.Close).
func (c *Sidecar) Close(ctx context.Context) {
	if c.processSupervisor != nil {
		c.processSupervisor.Close(ctx)
	}
}
