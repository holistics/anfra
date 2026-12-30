// Package canallake is the canal-lake sidecar, which stores the query cache's
// results as Parquet files: its supervisor. anfra never calls canal-lake
// itself. canal-query writes to it, reads from it and drops its files, at the
// socket anfra gives both (canalquery.Config.CanalLakeSocket). So the supervisor
// has no client: it starts canal-lake (anfra-canal's lake service, see
// anfracanal) when the cache first needs it, and under anfra serve again
// whenever it exits.
// See docs/designs/query-cache.md#canal-lake-as-a-sidecar.
package canallake

import (
	"context"
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/anfracanal"
)

// Name is the sidecar's name, in its logs and its errors.
const Name = "canal-lake"

// EnvPrefix sets canal-lake's own settings from anfra's environment:
// ANFRA_CANAL_LAKE_ENV_PPROF_ADDR=localhost:6062 is its PPROF_ADDR
// (sidecar.ProcSpec.EnvPrefix).
const EnvPrefix = "ANFRA_CANAL_LAKE_ENV_"

// shutdownGrace is how long canal-lake waits for its calls when stopped.
// Its default is 20 minutes; anfra kills a sidecar after 3 seconds anyway
// (sidecar.Process.Close).
const shutdownGrace = "2"

// maxRestartWait is the longest a query waits for a canal-lake that is being
// restarted: waiting longer could take more time than running the query uncached.
const maxRestartWait = time.Second

// Sidecar supervises one canal-lake, spawned at its socket on first Start.
type Sidecar struct {
	serveCtx          context.Context // ends when anfra begins to stop, and the restarts with it
	cfg               sidecar.Config
	storage           string
	processSupervisor *sidecar.ProcessSupervisor

	starting sync.Mutex // held to start canal-lake for the first time, and to close it
}

// New is canal-lake's supervisor, its storage in the folder storage, not yet
// started. Its socket's path is chosen now, so canal-query can be given it
// before canal-lake runs (SocketPath). Once started, canal-lake is restarted
// until serveCtx ends: the server's context, not that of the query that starts it.
func New(serveCtx context.Context, cfg sidecar.Config, storage string) (*Sidecar, error) {
	s := &Sidecar{serveCtx: serveCtx, cfg: cfg, storage: storage}
	restart := cfg.Restart
	restart.MaxWait = min(restart.MaxWait, maxRestartWait)
	processSupervisor, err := sidecar.NewProcessSupervisor(sidecar.ProcessSupervisorSpec{
		Name:    Name,
		Proc:    s.procSpec,
		Ready:   waitListening,
		Restart: restart,
		Logger:  cfg.Log(),
	})
	if err != nil {
		return nil, err
	}
	s.processSupervisor = processSupervisor
	return s, nil
}

// SocketPath is where canal-lake listens, once started.
func (s *Sidecar) SocketPath() string { return s.processSupervisor.Socket() }

// Start makes sure that canal-lake runs. The first call starts it, and waits
// until it listens; if that fails, the next call tries again. From then on
// canal-lake is started again whenever it exits, as sidecar.Config.Restart says,
// and Start only waits for that, up to maxRestartWait.
func (s *Sidecar) Start(ctx context.Context) error {
	if err := s.startFirst(ctx); err != nil {
		return err
	}
	return s.processSupervisor.WaitReady(ctx)
}

// startFirst starts canal-lake, unless an earlier call did. It fails after
// Close, which a query can outlast: nothing would stop a canal-lake started then.
// It is apart from Start so that the lock is released before Start waits for a
// restart.
func (s *Sidecar) startFirst(ctx context.Context) error {
	s.starting.Lock()
	defer s.starting.Unlock()
	return s.processSupervisor.StartOnDemand(ctx, s.serveCtx)
}

// procSpec is how to spawn a canal-lake that listens at socketPath.
func (s *Sidecar) procSpec(ctx context.Context, socketPath string) (sidecar.ProcSpec, error) {
	cmd, err := anfracanal.Lake.Command(ctx, s.cfg)
	if err != nil {
		return sidecar.ProcSpec{}, fmt.Errorf("resolve canal-lake binary: %w", err)
	}
	if err := os.MkdirAll(s.storage, 0o700); err != nil {
		return sidecar.ProcSpec{}, fmt.Errorf("create canal-lake's storage folder: %w", err)
	}
	return sidecar.ProcSpec{
		Name: Name,
		Path: cmd.Path,
		Args: cmd.Args,
		// It loads a .env from the folder it runs in: its own, not the repo's.
		Dir: s.storage,
		ExtraEnv: []string{
			"SOCKET=" + socketPath,
			// canal-lake appends duckdb.tmp/ to it for DuckDB's temporary files, so
			// it must end in a separator.
			"STORAGE_ROOT=" + s.storage + string(os.PathSeparator),
			"SHUTDOWN_GRACE_SECONDS=" + shutdownGrace,
			// Stream each read rather than build its whole result in
			// memory first, outside DuckDB's memory_limit: an export of a
			// large cached result would otherwise cost canal-lake all of it.
			"LAKE_STREAMING_READS=1",
		},
		DefaultEnv: s.cfg.TraceEnv[Name],
		EnvPrefix:  EnvPrefix,
		Stdout:     s.cfg.StdoutWriter,
		Stderr:     s.cfg.StderrWriter,
		Logger:     s.cfg.Logger,
	}, nil
}

// readyWait is how long waitListening waits for canal-lake to listen.
const readyWait = 15 * time.Second

// waitListening dials socket until it accepts a connection. canal-lake opens
// it once its DuckDB pool is up, so a connection accepted is a canal-lake
// ready for calls.
func waitListening(ctx context.Context, socket string) error {
	deadline := time.Now().Add(readyWait)
	for {
		var d net.Dialer
		conn, err := d.DialContext(ctx, "unix", socket)
		if err == nil {
			conn.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("canal-lake didn't start within %s", readyWait)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("canal-lake not ready: %w", ctx.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// Status is how canal-lake has fared (sidecar.Supervised): ok is false until a
// query starts it.
func (s *Sidecar) Status() (sidecar.Status, bool) { return s.processSupervisor.Status() }

// Close stops canal-lake, if it runs, and removes its socket.
//
// ctx carries the trace its log record joins; it is not for cancellation
// (sidecar.ProcessSupervisor.Close).
func (s *Sidecar) Close(ctx context.Context) {
	s.starting.Lock()
	defer s.starting.Unlock()
	s.processSupervisor.Close(ctx)
}
