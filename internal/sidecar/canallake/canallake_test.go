package canallake

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/anfracanal"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/internal/sidecar/sidecartest"
)

var ctx = context.Background()

// fakeLake makes this test program a canal-lake: a script can't run on Windows.
// It is one that listens ("listens"), that never does ("hangs"), or that exits
// as it starts ("exits").
const fakeLake = "CANALLAKE_TEST_FAKE"

func TestMain(m *testing.M) {
	switch os.Getenv(fakeLake) {
	case "":
		os.Exit(m.Run())
	case "listens":
		l, err := net.Listen("unix", os.Getenv("SOCKET"))
		if err != nil {
			os.Exit(2)
		}
		for {
			if conn, err := l.Accept(); err == nil {
				conn.Close()
			}
		}
	case "hangs":
		time.Sleep(time.Minute)
	}
	os.Exit(1)
}

// newFakeLake is a canal-lake of this test program's, not yet started, that
// starts as fakeLake says at the time, for a server whose context is serveCtx.
func newFakeLake(serveCtx context.Context, t *testing.T, policy sidecar.RestartPolicy) (*Sidecar, *sidecartest.Spawned) {
	t.Helper()
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(anfracanal.Lake.BinEnv, bin)
	var spawned sidecartest.Spawned
	s, err := New(serveCtx, sidecar.Config{Logger: spawned.Logger(), Restart: policy}, filepath.Join(t.TempDir(), "lake"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close(ctx) }) //nolint:contextcheck // serveCtx may have ended by then
	return s, &spawned
}

// A canal-lake that exits as it starts fails Start at once, rather than after
// the wait for it to listen, and is tried again at the next Start, at the socket
// canal-query was given.
func TestStartExited(t *testing.T) {
	s, _ := newFakeLake(ctx, t, sidecar.DefaultRestartPolicy)
	t.Setenv(fakeLake, "exits")
	for range 2 {
		start := time.Now()
		if err := s.Start(ctx); err == nil || !strings.Contains(err.Error(), "exited") || time.Since(start) > 5*time.Second {
			t.Errorf("Start: %v after %s, want it to say canal-lake exited, at once", err, time.Since(start))
		}
	}
	t.Setenv(fakeLake, "listens")
	if err := s.Start(ctx); err != nil {
		t.Errorf("Start, once canal-lake can start: %v", err)
	}
}

// The query that starts canal-lake first may be cancelled. That ends the start,
// for the next query to try again, but not the restarts of one that started.
func TestStartCancelled(t *testing.T) {
	s, spawned := newFakeLake(ctx, t, sidecar.DefaultRestartPolicy)
	t.Setenv(fakeLake, "hangs")
	query, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := s.Start(query); err == nil || time.Since(start) > 5*time.Second {
		t.Errorf("Start for a cancelled query: %v after %s, want it to end with the query", err, time.Since(start))
	}

	t.Setenv(fakeLake, "listens")
	query, cancel = context.WithCancel(ctx)
	if err := s.Start(query); err != nil {
		t.Fatal(err)
	}
	cancel()
	time.Sleep(50 * time.Millisecond) // for the restarts to end, if they would
	first := spawned.PID()
	killAndWait(t, s, spawned)
	if err := s.Start(ctx); err != nil || spawned.PID() == first {
		t.Errorf("Start after canal-lake was killed: %v, want it started again", err)
	}
}

// A query waits at most a second for a canal-lake that stays down, then runs
// uncached.
func TestStartWaitsAtMostASecond(t *testing.T) {
	s, spawned := newFakeLake(ctx, t, sidecar.DefaultRestartPolicy)
	t.Setenv(fakeLake, "listens")
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Setenv(fakeLake, "exits")
	killAndWait(t, s, spawned)
	start := time.Now()
	if err := s.Start(ctx); err == nil || time.Since(start) > 3*time.Second {
		t.Errorf("Start: %v after %s, want it to fail within about a second", err, time.Since(start))
	}
}

// A one-shot command's canal-lake isn't started again, nor waited for.
func TestStartWithoutRestarts(t *testing.T) {
	s, spawned := newFakeLake(ctx, t, sidecar.RestartPolicy{})
	t.Setenv(fakeLake, "listens")
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	first := spawned.PID()
	killAndWait(t, s, spawned)
	start := time.Now()
	if err := s.Start(ctx); err == nil || spawned.PID() != first || time.Since(start) > time.Second {
		t.Errorf("Start: %v after %s, want it to fail at once, and start nothing", err, time.Since(start))
	}
}

// Once the server begins to stop, canal-lake isn't started again, though Close
// comes later.
func TestStartAsTheServerStops(t *testing.T) {
	serveCtx, stop := context.WithCancel(ctx)
	defer stop()
	s, spawned := newFakeLake(serveCtx, t, sidecar.DefaultRestartPolicy)
	t.Setenv(fakeLake, "listens")
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	stop()
	time.Sleep(50 * time.Millisecond) // for the restarts to end
	if err := s.Start(ctx); err != nil {
		t.Errorf("Start, while canal-lake still runs: %v", err)
	}
	first := spawned.PID()
	killAndWait(t, s, spawned)
	if err := s.Start(ctx); err == nil || spawned.PID() != first {
		t.Errorf("Start after canal-lake was killed: %v, want it to fail, and start nothing", err)
	}
}

// A query still running as anfra stops may ask for canal-lake after Close.
func TestStartAfterClose(t *testing.T) {
	s, spawned := newFakeLake(ctx, t, sidecar.DefaultRestartPolicy)
	t.Setenv(fakeLake, "listens")
	s.Close(ctx)
	if err := s.Start(ctx); err == nil || spawned.PID() != 0 {
		t.Errorf("Start after Close: %v, want it refused", err)
	}
}

// killAndWait kills canal-lake, and returns once it no longer listens, or
// another one does.
func killAndWait(t *testing.T, s *Sidecar, spawned *sidecartest.Spawned) {
	t.Helper()
	first := spawned.PID()
	spawned.Kill(t)
	for deadline := time.Now().Add(5 * time.Second); spawned.PID() == first; time.Sleep(5 * time.Millisecond) {
		conn, err := net.Dial("unix", s.SocketPath())
		if err != nil {
			break
		}
		conn.Close()
		if time.Now().After(deadline) {
			t.Fatal("canal-lake still listens after the kill")
		}
	}
	time.Sleep(50 * time.Millisecond) // for the supervisor to see the exit
}

// canal-query writes a result to the canal-lake anfra started, as a Parquet
// file under the folder anfra gave it; and a canal-lake that exited is started
// again. It needs anfra-canal's binary, or both services', and is skipped
// without them.
func TestAgainstRealBinary(t *testing.T) {
	sidecartest.NeedCanal(t, anfracanal.Query, anfracanal.Lake)
	storage := filepath.Join(t.TempDir(), "lake")
	var lakeSpawned sidecartest.Spawned
	cfg := sidecar.Config{StderrWriter: testWriter{t}, Logger: lakeSpawned.Logger(), Restart: sidecar.DefaultRestartPolicy}
	lake, err := New(ctx, cfg, storage)
	if err != nil {
		t.Fatal(err)
	}
	defer lake.Close(ctx)
	if err := lake.Start(ctx); err != nil {
		t.Fatal(err)
	}

	cfg.Logger = nil // canal-query's processes aren't canal-lake's
	query := canalquery.New(cfg, canalquery.Config{CanalLakeSocket: lake.SocketPath()})
	if err := query.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer query.Close(ctx)
	run := func(key string) {
		t.Helper()
		res, err := query.Client().ForTenant("t").Execute(ctx, canalquery.Statement{
			SQL: "SELECT 42 AS answer", DBType: "duckdb", DBConfig: map[string]any{}, TruncateRows: -1, LakeKey: key,
		})
		if err != nil || len(res.Rows) != 1 {
			t.Fatalf("query: %+v, %v", res, err)
		}
		if _, err := os.Stat(filepath.Join(storage, key+".parquet")); err != nil {
			t.Errorf("canal-lake's file: %v", err)
		}
	}
	run("1")

	// Exited, it is started again, at the same socket.
	killAndWait(t, lake, &lakeSpawned)
	if err := lake.Start(ctx); err != nil {
		t.Fatal(err)
	}
	run("2")

	lake.Close(ctx)
	if _, err := os.Stat(filepath.Dir(lake.SocketPath())); !os.IsNotExist(err) {
		t.Errorf("the socket's folder is left: %v", err)
	}
}

// testWriter is the sidecars' output, in the test's log.
type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}
