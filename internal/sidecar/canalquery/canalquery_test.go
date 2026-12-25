package canalquery

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/anfracanal"
	"github.com/holistics/anfra/shared/apperr"
)

// serveFake makes this test program a canal-query that answers every query with
// one row.
const serveFake = "CANALQUERY_TEST_SERVE_FAKE"

// exitAtOnce makes that fake exit as it starts.
const exitAtOnce = "CANALQUERY_TEST_EXIT_AT_ONCE"

// startWhen makes that fake start only once the file it names exists.
const startWhen = "CANALQUERY_TEST_START_WHEN"

func TestMain(m *testing.M) {
	if os.Getenv(serveFake) != "" {
		os.Exit(fakeCanalQuery())
	}
	os.Exit(m.Run())
}

// fakeCanalQuery serves at SOCKET until killed. Its /health says its pid, for a
// test to kill it by.
func fakeCanalQuery() int {
	if os.Getenv(exitAtOnce) != "" {
		return 1
	}
	if file := os.Getenv(startWhen); file != "" {
		for {
			if _, err := os.Stat(file); err == nil { //nolint:gosec // G703: the test names the file
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	l, err := net.Listen("unix", os.Getenv("SOCKET"))
	if err != nil {
		return 1
	}
	_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { //nolint:gosec // G114: a test's fake
		w.Header().Set("pid", strconv.Itoa(os.Getpid()))
		if r.URL.Path == "/query" {
			_, _ = io.WriteString(w, `{"__holistics_header__":true,"fields":["n"],"types":["int4"]}`+"\n[1]\n"+`{"__holistics_trailer__":true}`+"\n")
		}
	}))
	return 0
}

// pid is the running canal-query's, asked at its socket so that asking doesn't
// go through the client under test.
func pid(t *testing.T, c *Sidecar) int {
	t.Helper()
	hc := NewClientUnix(c.socketPath, false).http
	defer hc.CloseIdleConnections()
	resp, err := hc.Get("http://unix/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	n, err := strconv.Atoi(resp.Header.Get("pid"))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// kill kills the running canal-query, as the kernel's out-of-memory killer
// does, and waits until anfra has seen it exit.
func kill(t *testing.T, c *Sidecar) {
	t.Helper()
	p, err := os.FindProcess(pid(t, c))
	if err != nil {
		t.Fatal(err)
	}
	done := c.proc.Done()
	if err := p.Kill(); err != nil {
		t.Fatal(err)
	}
	<-done
}

func startFake(t *testing.T) *Sidecar {
	t.Helper()
	// This test program, started again, as a fake canal-query: a script can't
	// run on Windows.
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(serveFake, "1")
	t.Setenv(anfracanal.BinEnv, "")
	t.Setenv(anfracanal.Query.BinEnv, bin)
	c := New(sidecar.Config{}, Config{})
	if err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close(context.Background()) })
	return c
}

// A canal-query that died is started again by the next call that needs it.
func TestRestartsOneThatDied(t *testing.T) {
	ctx := context.Background()
	c := startFake(t)
	client := c.Client().ForTenant("t")
	query := func() error {
		_, err := client.Execute(ctx, Statement{SQL: "select 1", DBType: "duckdb", TruncateRows: -1})
		return err
	}
	for name, call := range map[string]func() error{
		"a query":      query,
		"a health":     func() error { return client.Health(ctx) },
		"a lake drop":  func() error { return client.DropLakeKeys(ctx, []string{"k"}) },
		"its base URL": func() error { client.BaseURL(ctx); return NewClientUnix(c.socketPath, false).Health(ctx) },
	} {
		kill(t, c)
		if err := call(); err != nil {
			t.Errorf("%s, after canal-query died: %v", name, err)
			if err := query(); err != nil {
				t.Fatalf("a query after it: %v", err)
			}
		}
	}
}

// A canal-query that won't start fails the call as unavailable, at once, and is
// tried again at the next one. A closed one isn't started again.
func TestRestartThatFails(t *testing.T) {
	ctx := context.Background()
	c := startFake(t)
	client := c.Client()
	kill(t, c)

	t.Setenv(exitAtOnce, "1")
	for range 2 {
		start := time.Now()
		err := client.Health(ctx)
		if err == nil || !strings.Contains(err.Error(), "exited as it started") || time.Since(start) > 5*time.Second {
			t.Errorf("Health: %v after %s, want it to say canal-query exited, at once", err, time.Since(start))
		}
	}
	err := client.DropLakeKeys(ctx, []string{"k"})
	if e, ok := errors.AsType[*apperr.Error](err); !ok || e.Code != errcode.SidecarUnavailable {
		t.Errorf("DropLakeKeys: %v, want sidecar_unavailable", err)
	}

	t.Setenv(exitAtOnce, "")
	if err := client.Health(ctx); err != nil {
		t.Fatalf("Health once it starts again: %v", err)
	}

	c.Close(ctx)
	if err := client.Health(ctx); err == nil {
		t.Error("Health after Close: no error, want canal-query to stay stopped")
	}
}

// Calls made together after canal-query died start one between them.
func TestRestartsOnce(t *testing.T) {
	c := startFake(t)
	kill(t, c)
	var spawned atomic.Int32
	c.shared.Logger = slog.New(countSpawns{slog.DiscardHandler, &spawned})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if err := c.Client().Health(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := spawned.Load(); n != 1 {
		t.Errorf("started %d canal-queries, want 1", n)
	}
}

// A caller that gives up doesn't wait for the restart, its own or another's, and
// doesn't stop it.
func TestGivingUpOnARestart(t *testing.T) {
	c := startFake(t)
	kill(t, c)
	var spawned atomic.Int32
	c.shared.Logger = slog.New(countSpawns{slog.DiscardHandler, &spawned})
	file := filepath.Join(t.TempDir(), "start")
	t.Setenv(startWhen, file)
	for _, whose := range []string{"its own", "another's"} {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		start := time.Now()
		err := c.Client().Health(ctx)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
			t.Errorf("giving up on %s restart: %v after %s, want its deadline, at once", whose, err, time.Since(start))
		}
	}

	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.Client().Health(context.Background()); err != nil {
		t.Fatalf("Health once it has started: %v", err)
	}
	if n := spawned.Load(); n != 1 {
		t.Errorf("started %d canal-queries, want 1", n)
	}
}

// countSpawns counts the sidecars started, by their log records.
type countSpawns struct {
	slog.Handler
	n *atomic.Int32
}

func (countSpawns) Enabled(context.Context, slog.Level) bool { return true }

func (h countSpawns) Handle(_ context.Context, r slog.Record) error {
	if r.Message == "Sidecar started" {
		h.n.Add(1)
	}
	return nil
}
