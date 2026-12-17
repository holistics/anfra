// Package anfranode is the anfra-node sidecar, the AML/AQL engine: its
// supervisor, which spawns one or connects to an external one, and its JSON-RPC
// client.
package anfranode

import (
	"context"
	"fmt"

	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/shared/logkit"
)

// Name is the sidecar's name, in its logs, its errors and its binary's.
const Name = "anfra-node"

// EnvPrefix sets anfra-node's own settings from anfra's environment, for the
// one anfra spawns: ANFRA_NODE_ENV_NODE_OPTIONS=--max-old-space-size=4096 is
// its NODE_OPTIONS (sidecar.ProcSpec.EnvPrefix).
const EnvPrefix = "ANFRA_NODE_ENV_"

// Sidecar supervises a host-spawned anfra-node. It owns the process lifecycle
// and exposes a Client pointed at it; callers do their RPC through Client()
// (which also works against external sidecars, so consumers don't depend on
// host-spawning).
type Sidecar struct {
	cfg        sidecar.Config
	socketPath string
	proc       *sidecar.Process
	client     *Client
}

// New is anfra-node's supervisor, not yet started.
func New(cfg sidecar.Config) *Sidecar {
	return &Sidecar{cfg: cfg}
}

// Start connects to the sidecar and waits until it reports healthy: to an
// external one when Config.NodeURL is set, otherwise to one it spawns.
func (a *Sidecar) Start(ctx context.Context) error {
	// Before binary resolution: a build with no embedded sidecar must still be
	// able to use a remote one.
	if a.cfg.NodeURL != "" {
		a.client = NewClientHTTP(a.cfg.NodeURL)
		if err := a.client.WaitReady(ctx); err != nil {
			return err
		}
		a.cfg.Wrap(Name, a.client.http)
		a.cfg.Log().InfoContext(ctx, "Sidecar ready", logkit.EventKey, sidecar.EventReady, "name", Name, "url", a.cfg.NodeURL, "owned", false)
		return nil
	}

	binPath, err := sidecar.Binary(Name, "ANFRA_NODE_BIN", embedded)
	if err != nil {
		return fmt.Errorf("resolve anfra-node binary: %w", err)
	}

	a.socketPath, err = sidecar.SocketPath(Name)
	if err != nil {
		return err
	}

	env := []string{"ANFRA_REPO_ID=" + a.cfg.RepoID}
	if a.cfg.CompileCachePath != "" {
		env = append(env, "ANFRA_COMPILE_CACHE_PATH="+a.cfg.CompileCachePath)
	}
	proc, err := sidecar.StartProcess(ctx, sidecar.ProcSpec{
		Name:     Name,
		Path:     binPath,
		Args:     []string{"--socket=" + a.socketPath},
		ExtraEnv: env,
		// It serves this one repo, so it keeps that repo's compiled program in
		// memory between requests: anfra-node keeps none unless told how many.
		// ANFRA_NODE_ENV_ANFRA_PROGRAM_MEMORY_SIZE=0 turns that off.
		//
		// One worker process runs its requests: it serves one user, and each
		// worker more would keep its own copy of the program. Unset, it runs up
		// to half the machine's cores. ANFRA_NODE_ENV_ANFRA_WORKERS changes it.
		DefaultEnv: []string{"ANFRA_PROGRAM_MEMORY_SIZE=1", "ANFRA_WORKERS=1"},
		EnvPrefix:  EnvPrefix,
		Stdout:     a.cfg.StdoutWriter,
		Stderr:     a.cfg.StderrWriter,
		Logger:     a.cfg.Logger,
		PipeStdin:  true, // the Node sidecar uses stdin-EOF as a parent-death watchdog
	})
	if err != nil {
		return err
	}
	a.proc = proc
	a.client = NewClientUnix(a.socketPath)

	if err := a.client.WaitReady(ctx); err != nil {
		a.Close(ctx)
		return err
	}
	a.cfg.Wrap(Name, a.client.http)
	a.proc.Logger().InfoContext(ctx, "Sidecar ready", logkit.EventKey, sidecar.EventReady, "name", Name, "socket", a.socketPath)
	return nil
}

// Client returns the RPC client for the spawned sidecar.
func (a *Sidecar) Client() *Client { return a.client }

// Close stops the sidecar and removes its socket. A no-op for an external
// sidecar, which this process never owned.
//
// ctx carries the trace its log record joins; it is not for cancellation
// (sidecar.Process.Close).
func (a *Sidecar) Close(ctx context.Context) {
	if a.proc != nil {
		a.proc.Close(ctx)
	}
	sidecar.RemoveSocket(a.socketPath)
}
