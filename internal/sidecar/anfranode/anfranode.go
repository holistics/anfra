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

// binary is the anfra-node a release embeds.
var binary = sidecar.NewEmbeddedBinary(Name, embedded)

// Config is what only anfra-node's supervisor takes.
type Config struct {
	// URL addresses an anfra-node this process does not own, as in a
	// docker-compose / k8s deployment: the supervisor then resolves no binary,
	// starts no process, and Close is a no-op. Empty means spawn one.
	URL string
	// CompileCachePath is the AML compile cache's folder, per repo, for a spawned
	// anfra-node (ANFRA_COMPILE_CACHE_PATH).
	CompileCachePath string
}

// Sidecar supervises a host-spawned anfra-node. It owns the process lifecycle
// and exposes a Client pointed at it; callers do their RPC through Client()
// (which also works against external sidecars, so consumers don't depend on
// host-spawning).
type Sidecar struct {
	shared            sidecar.Config
	cfg               Config
	processSupervisor *sidecar.ProcessSupervisor // nil for an external one
	client            *Client
}

// New is anfra-node's supervisor, not yet started.
func New(shared sidecar.Config, cfg Config) *Sidecar {
	return &Sidecar{shared: shared, cfg: cfg}
}

// Start connects to the sidecar and waits until it reports healthy: to an
// external one when Config.URL is set, otherwise to one it spawns, which is
// started again if it exits, as sidecar.Config.Restart says.
func (a *Sidecar) Start(ctx context.Context) error {
	// Before binary resolution: a build with no embedded sidecar must still be
	// able to use a remote one.
	if a.cfg.URL != "" {
		a.client = NewClientHTTP(a.cfg.URL)
		if err := a.client.WaitReady(ctx); err != nil {
			return err
		}
		a.shared.Wrap(Name, a.client.http)
		a.shared.Log().InfoContext(ctx, "Sidecar ready", logkit.EventKey, sidecar.EventReady, "name", Name, "url", a.cfg.URL, "owned", false)
		return nil
	}

	processSupervisor, err := sidecar.NewProcessSupervisor(sidecar.ProcessSupervisorSpec{
		Name: Name,
		Proc: a.procSpec,
		Ready: func(ctx context.Context, socketPath string) error {
			return NewClientUnix(socketPath).WaitReady(ctx) // not a.client, whose requests wait for what Ready decides
		},
		Restart: a.shared.Restart,
		Logger:  a.shared.Log(),
	})
	if err != nil {
		return err
	}
	if err := processSupervisor.Start(ctx); err != nil {
		processSupervisor.Close(ctx)
		return err
	}
	a.processSupervisor = processSupervisor
	a.client = NewClientUnix(processSupervisor.Socket()).WithTransport(processSupervisor.Transport())
	a.shared.Wrap(Name, a.client.http)
	return nil
}

// procSpec is how to spawn an anfra-node that listens at socketPath.
func (a *Sidecar) procSpec(ctx context.Context, socketPath string) (sidecar.ProcSpec, error) {
	binPath, err := sidecar.Binary(ctx, a.shared, binary, "ANFRA_NODE_BIN")
	if err != nil {
		return sidecar.ProcSpec{}, fmt.Errorf("resolve anfra-node binary: %w", err)
	}
	env := []string{"ANFRA_REPO_ID=" + a.shared.RepoID}
	if a.cfg.CompileCachePath != "" {
		env = append(env, "ANFRA_COMPILE_CACHE_PATH="+a.cfg.CompileCachePath)
	}
	return sidecar.ProcSpec{
		Name:     Name,
		Path:     binPath,
		Args:     []string{"--socket=" + socketPath},
		ExtraEnv: env,
		// It serves this one repo, so it keeps that repo's compiled program in
		// memory between requests: anfra-node keeps none unless told how many.
		// ANFRA_NODE_ENV_ANFRA_PROGRAM_MEMORY_SIZE=0 turns that off.
		//
		// ANFRA_WORKERS is left unset, so anfra-node runs up to its default:
		// half the CPU cores, at least 1. ANFRA_NODE_ENV_ANFRA_WORKERS changes it.
		DefaultEnv: append([]string{"ANFRA_PROGRAM_MEMORY_SIZE=1"}, a.shared.TraceEnv[Name]...),
		EnvPrefix:  EnvPrefix,
		Stdout:     a.shared.StdoutWriter,
		Stderr:     a.shared.StderrWriter,
		Logger:     a.shared.Logger,
		PipeStdin:  true, // the Node sidecar uses stdin-EOF as a parent-death watchdog
	}, nil
}

// Client returns the RPC client for the spawned sidecar.
func (a *Sidecar) Client() *Client { return a.client }

// Status is how the anfra-node that anfra runs has fared (sidecar.Supervised).
func (a *Sidecar) Status() (sidecar.Status, bool) { return a.processSupervisor.Status() }

// Close stops the sidecar and removes its socket. A no-op for an external
// sidecar, which this process never owned.
//
// ctx carries the trace its log record joins; it is not for cancellation
// (sidecar.ProcessSupervisor.Close).
func (a *Sidecar) Close(ctx context.Context) {
	if a.processSupervisor != nil {
		a.processSupervisor.Close(ctx)
	}
}
