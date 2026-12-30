//go:build !windows

package sidecar

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/shared/apperr"
)

// fakeSidecarEnv makes this test program a fake sidecar listening at the socket
// it names, or, when the file beside the socket named "broken" exists, one that
// exits as it starts, or, when the one named "http" does, one that answers HTTP
// (serveFakeHTTP).
const fakeSidecarEnv = "ANFRA_TEST_FAKE_SIDECAR"

func TestMain(m *testing.M) {
	if socket := os.Getenv(fakeSidecarEnv); socket != "" {
		runFakeSidecar(socket)
	}
	os.Exit(m.Run())
}

func runFakeSidecar(socket string) {
	dir := filepath.Dir(socket)
	if _, err := os.Stat(filepath.Join(dir, "broken")); err == nil { //nolint:gosec // G703: the test's own folder
		os.Exit(3)
	}
	if _, err := os.Stat(filepath.Join(dir, "with_worker")); err == nil { //nolint:gosec // G703: the test's own folder
		worker := exec.Command("sleep", "60")
		worker.Stderr = os.Stderr // held open, as anfra-node's workers do
		if err := worker.Start(); err != nil {
			os.Exit(4)
		}
	}
	l, err := net.Listen("unix", socket)
	if err != nil {
		os.Exit(5)
	}
	if _, err := os.Stat(filepath.Join(dir, "http")); err == nil { //nolint:gosec // G703: the test's own folder
		serveFakeHTTP(l, dir)
	}
	for {
		conn, err := l.Accept()
		if err != nil {
			os.Exit(6)
		}
		conn.Close()
	}
}

// serveFakeHTTP answers each request, but one for /hang: it creates the file
// "hanging" once it has that one, and never answers it.
func serveFakeHTTP(l net.Listener, dir string) {
	_ = http.Serve(l, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { //nolint:gosec // a test's
		if r.URL.Path == "/hang" {
			_ = os.WriteFile(filepath.Join(dir, "hanging"), nil, 0o600) //nolint:gosec // G703: the test's own folder
			select {}
		}
	}))
	os.Exit(7)
}

// logBuffer is a log that a test reads while the supervisor writes it.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) count(event string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.Count(b.buf.String(), "event="+event+" ")
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type fakeSidecar struct {
	*ProcessSupervisor
	log *logBuffer
}

// startFakeSidecar is a started ProcessSupervisor of a fake sidecar.
func startFakeSidecar(ctx context.Context, t *testing.T, policy RestartPolicy) fakeSidecar {
	t.Helper()
	f := newFakeSidecar(t, policy) //nolint:contextcheck // its Ready gets the supervisor's
	if err := f.Start(ctx); err != nil {
		t.Fatal(err)
	}
	return f
}

// newFakeSidecar is a ProcessSupervisor of a fake sidecar, not yet started.
func newFakeSidecar(t *testing.T, policy RestartPolicy) fakeSidecar {
	t.Helper()
	f := fakeSidecar{log: &logBuffer{}}
	var err error
	f.ProcessSupervisor, err = NewProcessSupervisor(ProcessSupervisorSpec{
		Name: "fake", Restart: policy, Logger: slog.New(slog.NewTextHandler(f.log, nil)),
		Proc: func(_ context.Context, socket string) (ProcSpec, error) {
			return ProcSpec{Name: "fake", Path: os.Args[0], ExtraEnv: []string{fakeSidecarEnv + "=" + socket},
				Stderr: f.log, Logger: slog.New(slog.NewTextHandler(f.log, nil))}, nil
		},
		Ready: func(ctx context.Context, socket string) error {
			for {
				var d net.Dialer
				if conn, err := d.DialContext(ctx, "unix", socket); err == nil {
					return conn.Close()
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(5 * time.Millisecond):
				}
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		f.Close(context.Background())
		if t.Failed() {
			t.Log(f.log.String())
		}
	})
	return f
}

// proc is the process that takes requests, nil while the sidecar is down.
func (f fakeSidecar) proc() *Process {
	st, _ := f.currentState()
	return st.proc
}

func (f fakeSidecar) touch(t *testing.T, name string) {
	t.Helper()
	if err := os.WriteFile(f.file(name), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f fakeSidecar) file(name string) string {
	return filepath.Join(filepath.Dir(f.socket), name)
}

// crash kills the sidecar, and returns once the supervisor knows.
func (f fakeSidecar) crash(t *testing.T) {
	t.Helper()
	st, changed := f.currentState()
	if st.proc == nil {
		t.Fatal("the sidecar is down already")
	}
	_ = st.proc.cmd.Process.Kill()
	select {
	case <-changed:
	case <-time.After(10 * time.Second):
		t.Fatal("the supervisor didn't see the exit")
	}
}

func (f fakeSidecar) eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("not within 10s: %s", what)
		}
	}
}

func dial(ctx context.Context, f fakeSidecar) error {
	conn, err := f.dial(ctx)
	if err == nil {
		conn.Close()
	}
	return err
}

var testPolicy = RestartPolicy{MaxAttempts: 3, MaxDelay: MinRestartDelay, MaxWait: 10 * time.Second}

func TestProcessSupervisorRestartsASidecarThatExits(t *testing.T) {
	f := startFakeSidecar(t.Context(), t, testPolicy)
	old := f.proc()
	f.crash(t)
	if err := dial(t.Context(), f); err != nil {
		t.Fatalf("a request that arrived while the sidecar was down: %v", err)
	}
	if now := f.proc(); now == nil || now == old {
		t.Error("the sidecar wasn't started again")
	}
	if got := f.log.count("sidecar.exited"); got != 1 {
		t.Errorf("%d sidecar.exited, want 1", got)
	}
	// The supervisor lets requests through before it logs that it did.
	for _, want := range []string{`exit_status="signal: killed"`, "down_for=", "attempt=1"} {
		f.eventually(t, "the log has "+want, func() bool { return strings.Contains(f.log.String(), want) })
	}
}

// A request may find the sidecar gone before the supervisor does.
func TestProcessSupervisorDialRightAfterTheKill(t *testing.T) {
	f := startFakeSidecar(t.Context(), t, testPolicy)
	_ = f.proc().cmd.Process.Kill()
	for range 20 {
		if err := dial(t.Context(), f); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProcessSupervisorRetriesAFailedAttempt(t *testing.T) {
	f := startFakeSidecar(t.Context(), t, testPolicy)
	f.touch(t, "broken")
	f.crash(t)
	f.eventually(t, "a failed attempt", func() bool { return f.log.count("sidecar.restart_failed") > 0 })
	if err := os.Remove(f.file("broken")); err != nil {
		t.Fatal(err)
	}
	if err := dial(t.Context(), f); err != nil {
		t.Fatal(err)
	}
	if log := f.log.String(); !strings.Contains(log, `error="fake exited as it started: exit status 3"`) || !strings.Contains(log, "retry_in=") {
		t.Error("the failed attempt's record doesn't say why it failed and when the next one comes")
	}
}

func TestProcessSupervisorGivesUp(t *testing.T) {
	f := startFakeSidecar(t.Context(), t, testPolicy)
	f.touch(t, "broken")
	f.crash(t)
	err := dial(t.Context(), f)
	if err == nil || !strings.Contains(err.Error(), "gave up after 3 failed attempts") {
		t.Fatalf("a request waiting as the supervisor gave up: %v", err)
	}
	if failed, stopped := f.log.count("sidecar.restart_failed"), f.log.count("sidecar.stopped"); failed != 3 || stopped != 1 {
		t.Errorf("%d sidecar.restart_failed and %d sidecar.stopped, want 3 and 1", failed, stopped)
	}
	start := time.Now()
	if err := dial(t.Context(), f); err == nil || time.Since(start) > time.Second {
		t.Errorf("a later request: %v after %s, want it to fail at once", err, time.Since(start))
	}
}

// A sidecar that starts but soon exits, each time, is given up on too.
func TestProcessSupervisorCountsAnEarlyExitAsAFailure(t *testing.T) {
	f := startFakeSidecar(t.Context(), t, testPolicy)
	for range 4 { // the first exit isn't a restart's
		if err := dial(t.Context(), f); err != nil {
			t.Fatal(err)
		}
		f.crash(t)
	}
	f.eventually(t, "giving up", func() bool { return f.log.count("sidecar.stopped") == 1 })
}

// An early exit of the first process is no failed restart, so it uses up none of
// the attempts.
func TestProcessSupervisorRestartsOnceWithOneAttempt(t *testing.T) {
	policy := testPolicy
	policy.MaxAttempts = 1
	f := startFakeSidecar(t.Context(), t, policy)
	f.crash(t)
	if err := dial(t.Context(), f); err != nil {
		t.Fatalf("after the first process exited: %v", err)
	}
	f.crash(t)
	if err := dial(t.Context(), f); err == nil || !strings.Contains(err.Error(), "gave up after 1 failed attempts") {
		t.Errorf("after the restarted one exited: %v, want it given up on", err)
	}
}

func TestProcessSupervisorReportsASocketItCannotRemove(t *testing.T) {
	f := newFakeSidecar(t, testPolicy)
	// A folder with a file in it can't be removed as a socket file is.
	if err := os.MkdirAll(filepath.Join(f.socket, "file"), 0o700); err != nil {
		t.Fatal(err)
	}
	err := f.Start(t.Context())
	if err == nil || !strings.Contains(err.Error(), "remove the old socket of fake") {
		t.Fatalf("Start = %v, want the failed removal", err)
	}
	f.Close(t.Context())
	if _, err := os.Stat(filepath.Dir(f.socket)); !os.IsNotExist(err) {
		t.Errorf("the socket's folder after Close: %v, want it removed, though Start failed", err)
	}
}

func TestProcessSupervisorResetsAttemptsAfterALongRun(t *testing.T) {
	f := newFakeSidecar(t, testPolicy)
	f.spec.ResetAttemptsAfter = time.Nanosecond
	if err := f.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		if err := dial(t.Context(), f); err != nil {
			t.Fatal(err)
		}
		f.crash(t)
	}
	if err := dial(t.Context(), f); err != nil {
		t.Fatal(err)
	}
}

func TestProcessSupervisorWaitsAtMostMaxWait(t *testing.T) {
	policy := testPolicy
	policy.MaxAttempts, policy.MaxDelay, policy.MaxWait = 1000, time.Minute, 300*time.Millisecond
	f := startFakeSidecar(t.Context(), t, policy)
	f.touch(t, "broken")
	f.crash(t)
	start := time.Now()
	if err := dial(t.Context(), f); err == nil || time.Since(start) < 100*time.Millisecond || time.Since(start) > 5*time.Second {
		t.Errorf("%v after %s, want a failure after about 300ms", err, time.Since(start))
	}
	// The wait counts from the exit, so the next request has none left.
	start = time.Now()
	if err := dial(t.Context(), f); err == nil || time.Since(start) > 100*time.Millisecond {
		t.Errorf("the next request: %v after %s, want it to fail at once", err, time.Since(start))
	}
}

func TestProcessSupervisorDialStopsWaiting(t *testing.T) {
	policy := testPolicy
	policy.MaxAttempts, policy.MaxDelay = 1000, time.Minute
	f := startFakeSidecar(t.Context(), t, policy)
	f.touch(t, "broken")
	f.crash(t)

	start := time.Now()
	if err := dial(WithoutWait(t.Context()), f); err == nil || time.Since(start) > time.Second {
		t.Errorf("a health check: %v after %s, want it to fail at once", err, time.Since(start))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := dial(ctx, f); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a request whose command timed out: %v", err)
	}
	waiting := make(chan error, 1)
	go func() { waiting <- dial(t.Context(), f) }()
	time.Sleep(50 * time.Millisecond)
	f.Close(t.Context())
	select {
	case err := <-waiting:
		if err == nil || !strings.Contains(err.Error(), "anfra is stopping") {
			t.Errorf("a request waiting as anfra stopped: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("a request still waits after Close")
	}
}

func TestProcessSupervisorCloseIsNoCrash(t *testing.T) {
	f := startFakeSidecar(t.Context(), t, testPolicy)
	proc := f.proc()
	f.Close(t.Context())
	select {
	case <-proc.Done():
	default:
		t.Error("the sidecar still runs")
	}
	if f.log.count("sidecar.exited") != 0 || f.log.count("sidecar.spawned") != 1 {
		t.Error("the stop was taken for a crash")
	}
}

// Once the server is asked to stop, a sidecar still takes requests, but stays
// down if it exits, and requests then fail at once.
func TestProcessSupervisorDoesNotRestartAsTheServerStops(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	f := startFakeSidecar(ctx, t, testPolicy)
	proc := f.proc()
	stop()
	f.eventually(t, "the restarts end", func() bool { st, _ := f.currentState(); return st.stopped != nil })
	if err := dial(t.Context(), f); err != nil {
		t.Errorf("a request to the sidecar still running: %v", err)
	}
	_ = proc.cmd.Process.Kill()
	<-proc.Done()
	start := time.Now()
	if err := dial(t.Context(), f); err == nil || !strings.Contains(err.Error(), "anfra is stopping") || time.Since(start) > time.Second {
		t.Errorf("%v after %s, want it to fail at once", err, time.Since(start))
	}
	time.Sleep(200 * time.Millisecond)
	if f.log.count("sidecar.exited") != 0 || f.log.count("sidecar.spawned") != 1 {
		t.Error("the sidecar was restarted")
	}
	if strings.Contains(f.log.String(), "routine.failed") {
		t.Error("the restarts' end was logged as a failure")
	}
}

// With restarts off, WaitReady fails at once too, whatever the longest wait is:
// there is no restart to wait for.
func TestProcessSupervisorWaitsForNoRestart(t *testing.T) {
	f := startFakeSidecar(t.Context(), t, RestartPolicy{MaxWait: 10 * time.Second})
	if err := f.WaitReady(t.Context()); err != nil {
		t.Errorf("while it runs: %v", err)
	}
	proc := f.proc()
	_ = proc.cmd.Process.Kill()
	<-proc.Done()
	start := time.Now()
	if err := f.WaitReady(t.Context()); err == nil || time.Since(start) > time.Second {
		t.Errorf("%v after %s, want it to fail at once", err, time.Since(start))
	}
}

func TestProcessSupervisorStatus(t *testing.T) {
	f := newFakeSidecar(t, RestartPolicy{MaxAttempts: 3, MaxDelay: 10 * time.Second, MaxWait: 10 * time.Second})
	check := func(when string, want status) {
		t.Helper()
		if st, _ := f.currentState(); st.status() != want {
			t.Errorf("%s: status %d, want %d", when, st.status(), want)
		}
	}
	check("before the start", statusNotStarted)
	if err := f.StartOnDemand(t.Context(), t.Context()); err != nil {
		t.Fatal(err)
	}
	check("once started", statusRunning)

	broken := filepath.Join(filepath.Dir(f.socket), "broken")
	if err := os.WriteFile(broken, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	proc := f.proc()
	_ = proc.cmd.Process.Kill()
	<-proc.Done()
	check("after a crash", statusRestarting)
	f.Close(t.Context())
	check("after Close", statusStopped)
	if err := f.StartOnDemand(t.Context(), t.Context()); err == nil {
		t.Error("StartOnDemand after Close: want it refused")
	}
}

// The zero policy, a one-shot command's, restarts nothing and holds no request.
func TestProcessSupervisorWithoutAPolicy(t *testing.T) {
	f := startFakeSidecar(t.Context(), t, RestartPolicy{})
	proc := f.proc()
	_ = proc.cmd.Process.Kill()
	<-proc.Done()
	start := time.Now()
	if err := dial(t.Context(), f); err == nil || time.Since(start) > time.Second {
		t.Errorf("%v after %s, want it to fail at once", err, time.Since(start))
	}
	if f.log.count("sidecar.spawned") != 1 {
		t.Error("the sidecar was restarted")
	}
	f.eventually(t, "the crash is logged", func() bool { return f.log.count("sidecar.exited") == 1 })
	if f.log.count("sidecar.stopped") != 0 {
		t.Error("the log says that anfra gave up on the sidecar, which it never tried to restart")
	}
}

func TestProcessSupervisorCloseWithoutAPolicyIsNoCrash(t *testing.T) {
	f := startFakeSidecar(t.Context(), t, RestartPolicy{})
	f.Close(t.Context())
	if f.log.count("sidecar.exited") != 0 {
		t.Error("Close was logged as a crash")
	}
}

// What a killed sidecar left running is ended before the sidecar starts again,
// and doesn't hide its exit by holding its output open.
func TestProcessSupervisorEndsWhatTheSidecarLeft(t *testing.T) {
	f := newFakeSidecar(t, testPolicy)
	f.touch(t, "with_worker")
	if err := f.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	group := f.proc().cmd.Process.Pid
	f.crash(t)
	if err := dial(t.Context(), f); err != nil {
		t.Fatal(err)
	}
	f.eventually(t, "the worker ends", func() bool { return errors.Is(syscall.Kill(-group, 0), syscall.ESRCH) })
}

// The request that was running fails with the exit's code, though the sidecar's
// worker delays the report of the exit.
func TestProcessSupervisorFailsTheRunningRequest(t *testing.T) {
	f := newFakeSidecar(t, testPolicy)
	f.touch(t, "http")
	f.touch(t, "with_worker")
	if err := f.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: f.Transport()}
	post := func(path string) error {
		ctx := t.Context()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://unix"+path, strings.NewReader("{}"))
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err != nil {
			return Unreachable(ctx, "fake", err)
		}
		return resp.Body.Close()
	}
	failed := make(chan error, 1)
	go func() { failed <- post("/hang") }()
	f.eventually(t, "the request reaches the sidecar", func() bool { _, err := os.Stat(f.file("hanging")); return err == nil })
	f.crash(t)

	err := <-failed
	if e := apperr.From(err); e.Code != errcode.SidecarExited.Code() || e.Details != (errcode.SidecarExit{Sidecar: "fake", ExitCode: 137}) {
		t.Errorf("the running request: %v, details %+v, want sidecar_exited", err, e.Details)
	}
	if err := post("/"); err != nil {
		t.Errorf("a request after the exit: %v", err)
	}
}

func TestProcessSupervisorStatusAfterExits(t *testing.T) {
	f := newFakeSidecar(t, testPolicy)
	if r, ok := f.Status(); ok {
		t.Errorf("before the start: %+v, want none", r)
	}
	if err := f.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r, ok := f.Status(); !ok || r != (Status{Health: HealthOK}) {
		t.Errorf("before any exit: %+v", r)
	}

	before := time.Now()
	f.crash(t)
	if err := dial(t.Context(), f); err != nil {
		t.Fatal(err)
	}
	r, _ := f.Status()
	if r.Health != HealthOK || r.Restarts != 1 || r.LastExit == nil || r.LastExit.Code != 137 || r.LastExit.At.Before(before) {
		t.Errorf("once restarted: %+v, last exit %+v, want the exit kept", r, r.LastExit)
	}

	f.touch(t, "broken")
	f.crash(t)
	f.eventually(t, "giving up", func() bool { r, _ = f.Status(); return r.Health == HealthStopped })
	// The first restart, soon followed by an exit, counts among the 3 attempts.
	if r.Restarts != 3 {
		t.Errorf("once given up on: %+v", r)
	}
}

// With restarts off, the exit is reported too, and no restart is coming.
func TestProcessSupervisorStatusWithoutAPolicy(t *testing.T) {
	f := startFakeSidecar(t.Context(), t, RestartPolicy{})
	proc := f.proc()
	_ = proc.cmd.Process.Kill()
	<-proc.Done()
	if r, ok := f.Status(); !ok || r.Health != HealthStopped || r.Restarts != 0 || r.LastExit == nil || r.LastExit.Code != 137 {
		t.Errorf("after the exit: %+v", r)
	}
}
