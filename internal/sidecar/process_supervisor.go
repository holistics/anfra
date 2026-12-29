package sidecar

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"sync"
	"time"

	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/shared/appstep"
	"github.com/holistics/anfra/shared/apptracing"
	"github.com/holistics/anfra/shared/logkit"
	"github.com/holistics/anfra/shared/routine"
)

// A restart's log events (docs/designs/logs.md). They are the server's, not a
// request's, so they carry no trace.
var (
	eventExited        = logkit.DefineEvent("sidecar.exited", "A sidecar exited, and anfra didn't stop it.", "name", "child_pid", "exit_status", "uptime")
	eventRestartFailed = logkit.DefineEvent("sidecar.restart_failed", "An attempt to start a sidecar again failed.", "name", "attempt", "error", "retry_in")
	eventStopped       = logkit.DefineEvent("sidecar.stopped", "anfra gave up on a sidecar: it stays down until anfra serve is restarted.", "name", "attempts", "error")
)

// waitStep is a request that finds a sidecar down: it waits, or fails at once
// when no wait would help.
var waitStep = appstep.Define(errcode.NS, "wait_for_sidecar")

// ProcessSupervisorSpec is what a ProcessSupervisor runs, and how.
type ProcessSupervisorSpec struct {
	Name string
	// Proc is how to spawn a sidecar that listens at socket. It is asked before
	// each start.
	Proc func(ctx context.Context, socket string) (ProcSpec, error)
	// Ready waits until the sidecar just spawned takes requests at socket. Its
	// context ends if the sidecar exits first. It must not connect through
	// Transport, whose requests wait for what Ready decides.
	Ready func(ctx context.Context, socket string) error
	// Restart is how the sidecar is restarted. The zero policy never does, and
	// Transport's requests then never wait.
	Restart RestartPolicy
	// ResetAttemptsAfter is how long the sidecar must run for its next exit to be
	// a new problem, with the failed attempts counted from zero again. 30 seconds
	// when zero.
	ResetAttemptsAfter time.Duration
	Logger             *slog.Logger
}

// ProcessSupervisor keeps the process of one spawned sidecar running: it starts
// the process, starts another whenever it exits, and holds the requests that
// arrive meanwhile (docs/designs/sidecar-restarts.md). Each sidecar's package
// has one in its Sidecar, unless the sidecar is an external one.
type ProcessSupervisor struct {
	spec     ProcessSupervisorSpec
	socket   string // where every process of the sidecar listens
	routines *routine.Group

	mu           sync.Mutex
	state        state
	stateChanged chan struct{} // closed, and replaced, each time state changes
}

// state is what the supervisor knows of the sidecar; status says what it adds up
// to. The zero state is a sidecar not started yet.
type state struct {
	proc   *Process  // the process that takes requests; nil while the sidecar is down
	downAt time.Time // when it went down, while proc is nil
	// stopped is why the sidecar won't be started again; nil while it may be. It
	// may be set while proc still runs: proc then takes requests until it exits.
	stopped      error
	restartStats restartStats
}

// restartStats are the sidecar's restarts since its first start, for Status.
type restartStats struct {
	restarts int   // attempts to start it again
	lastExit *Exit // nil if it never exited
}

// status is what a request finds the sidecar to be.
type status int

const (
	statusNotStarted status = iota
	statusRunning
	statusRestarting // down, and a restart is coming
	statusStopped    // down, and no restart is coming: state.stopped says why
)

// status is computed, never stored, so that it can't disagree with st.
func (st state) status() status {
	switch {
	case st.ready():
		return statusRunning
	case st.stopped != nil:
		return statusStopped
	case st.proc == nil && st.downAt.IsZero():
		return statusNotStarted
	default:
		return statusRestarting
	}
}

// NewProcessSupervisor is spec's ProcessSupervisor, not yet started. It makes the
// folder of the sidecar's socket, which Close removes: call Close even if the
// sidecar never started.
func NewProcessSupervisor(spec ProcessSupervisorSpec) (*ProcessSupervisor, error) {
	socket, err := createSocketPath(spec.Name)
	if err != nil {
		return nil, err
	}
	if spec.ResetAttemptsAfter == 0 {
		spec.ResetAttemptsAfter = 30 * time.Second
	}
	return &ProcessSupervisor{
		spec:         spec,
		socket:       socket,
		routines:     routine.NewGroup("sidecar", spec.Logger),
		stateChanged: make(chan struct{}),
	}, nil
}

// Socket is where the sidecar listens, once started.
func (s *ProcessSupervisor) Socket() string { return s.socket }

// Start starts the sidecar and waits until it's ready. From then on, unless the
// policy is zero, the sidecar is started again whenever it exits, until ctx
// ends or Close. A failed Start isn't retried.
func (s *ProcessSupervisor) Start(ctx context.Context) error {
	return s.startAndKeepRestarting(ctx, ctx)
}

// StartOnDemand is Start for a sidecar that requests start: each request that
// needs it calls this, and only the first starts it. ctx, the request's, ends
// only the start; the restarts go on until serveCtx, the server's, ends, or
// Close. After a failed start, the next call tries again, at the same socket.
// Once the sidecar is stopped for good, it fails.
//
// The caller makes sure that no two calls, nor a call and Close, run at once.
func (s *ProcessSupervisor) StartOnDemand(ctx, serveCtx context.Context) error {
	st, _ := s.currentState()
	switch st.status() {
	case statusRunning, statusRestarting:
		return nil
	case statusStopped:
		return st.stopped
	case statusNotStarted:
	}
	return s.startAndKeepRestarting(ctx, serveCtx)
}

// startAndKeepRestarting starts the sidecar on ctx, then restarts it whenever it
// exits, until serveCtx ends or Close.
func (s *ProcessSupervisor) startAndKeepRestarting(ctx, serveCtx context.Context) error {
	proc, err := s.start(ctx)
	if err != nil {
		return err
	}
	st := state{proc: proc}
	shouldRestart := s.spec.Restart.MaxAttempts > 0
	if !shouldRestart {
		st.stopped = fmt.Errorf("%s is down, and restarts are off", s.spec.Name)
	}
	s.setState(st)
	s.spec.Logger.InfoContext(ctx, "Sidecar ready", logkit.EventKey, EventReady, "name", s.spec.Name, "socket", s.socket)

	s.routines.Loop("sidecar.restart", func(loopCtx context.Context) error {
		// loopCtx ends at Close. Restarts end sooner if serveCtx ends first: anfra
		// is then stopping, and an exit of the sidecar is no crash.
		restartCtx, cancel := context.WithCancel(loopCtx)
		defer cancel()
		undo := context.AfterFunc(serveCtx, cancel)
		defer undo()

		// Blocks until restartCtx ends, or no restart is coming.
		if shouldRestart {
			s.restartProcessWheneverItExits(restartCtx, proc)
		} else if waitForCrash(restartCtx, proc) {
			s.cleanUpCrash(restartCtx, proc)
		}

		// No restart will come, so a request fails at once if the sidecar is down,
		// or goes down before Close. If it was given up on, that error says more.
		if st, _ := s.currentState(); st.stopped == nil {
			st.stopped = fmt.Errorf("%s is down, and anfra is stopping", s.spec.Name)
			s.setState(st)
		}

		// Then wait for Close: routines.Loop takes an earlier return for a failure,
		// and would run this function again.
		<-loopCtx.Done()
		return nil
	})

	// Not ctx: its trace is the start's, and a restart is no part of that.
	s.routines.Start(context.Background()) //nolint:contextcheck // see above
	return nil
}

// Close ends the restarts, then stops the sidecar and removes its socket.
//
// ctx carries the trace its log record joins; it is not for cancellation
// (Process.Close).
func (s *ProcessSupervisor) Close(ctx context.Context) {
	_ = s.routines.Stop(context.WithoutCancel(ctx))
	st, _ := s.currentState()
	if st.stopped == nil { // it was never started, and must not be from now on
		st.stopped = fmt.Errorf("%s is down, and anfra is stopping", s.spec.Name)
		s.setState(st)
	}
	if st.proc != nil {
		st.proc.Close(ctx)
	}
	removeSocket(s.socket)
}

// start spawns the sidecar and waits until it's ready. When it fails, nothing
// is left running.
func (s *ProcessSupervisor) start(ctx context.Context) (*Process, error) {
	spec, err := s.spec.Proc(ctx, s.socket)
	if err != nil {
		return nil, err
	}
	// A sidecar that was killed leaves its socket file behind, and the next one
	// can't listen while the file exists. No other process uses this path: its
	// folder was made for this supervisor (createSocketPath).
	if err := os.Remove(s.socket); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("remove the old socket of %s: %w", s.spec.Name, err)
	}
	proc, err := StartProcess(ctx, spec)
	if err != nil {
		return nil, err
	}

	readyCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-proc.Done():
			cancel()
		case <-readyCtx.Done():
		}
	}()
	err = s.spec.Ready(readyCtx, s.socket)
	if err == nil {
		return proc, nil
	}
	select {
	case <-proc.Done():
		proc.group.kill() // the child processes it left running
		return nil, fmt.Errorf("%s exited as it started: %s", s.spec.Name, proc.ExitStatus())
	default:
		proc.Close(ctx)
		return nil, err
	}
}

// restartProcessWheneverItExits waits for the sidecar's process to exit, starts
// another, and repeats, proc being the first. It blocks until ctx ends, or until
// it gives up, after the policy's most attempts.
func (s *ProcessSupervisor) restartProcessWheneverItExits(ctx context.Context, proc *Process) {
	log := s.spec.Logger
	maxAttempts := s.spec.Restart.MaxAttempts
	attempts := restartAttempts{backoff: routine.NewBackoff(MinRestartDelay, s.spec.Restart.MaxDelay)}
	readyAt := time.Now()
	down := false // proc runs at first
	var downAt time.Time
	var lastErr error // why the last attempt failed
	var stats restartStats
	for attempts.count < maxAttempts {
		if down {
			// No delay, unless the attempt before this one failed.
			select {
			case <-ctx.Done():
				return
			case <-time.After(attempts.delay):
			}
			attempts.add()
			stats.restarts++
			s.setState(state{downAt: downAt, restartStats: stats})

			started, err := s.start(ctx)
			if err != nil {
				if ctx.Err() != nil {
					return // anfra is stopping, which is why the start failed
				}
				lastErr = err
				attrs := []any{logkit.EventKey, eventRestartFailed, "name", s.spec.Name, "attempt", attempts.count, "error", err}
				if attempts.count < maxAttempts {
					attrs = append(attrs, "retry_in", rounded(attempts.delay))
				}
				log.ErrorContext(ctx, "Sidecar failed to restart", attrs...)
				continue // still down
			}

			// The waiting requests go on.
			proc, readyAt = started, time.Now()
			down = false //nolint:ineffassign,wastedassign // not read until the next exit sets it, but it must not say a running proc is down
			s.setState(state{proc: proc, restartStats: stats})
			log.InfoContext(ctx, "Sidecar ready", logkit.EventKey, EventReady, "name", s.spec.Name, "socket", s.socket,
				"down_for", rounded(readyAt.Sub(downAt)), "attempt", attempts.count)
		}

		if !waitForCrash(ctx, proc) {
			return
		}

		// From here on, requests wait.
		down, downAt = true, time.Now()
		stats.lastExit = proc.exit()
		s.setState(state{downAt: downAt, restartStats: stats})
		s.cleanUpCrash(ctx, proc)

		// An exit after a long run is a new problem. One soon after a restart
		// means that the restart failed, and its attempt stays counted.
		ran := downAt.Sub(readyAt)
		lastErr = fmt.Errorf("%s exited %s after it was ready: %s", s.spec.Name, rounded(ran), proc.ExitStatus())
		if ran >= s.spec.ResetAttemptsAfter {
			attempts.reset()
		}
	}

	// Give up: from here on, requests fail at once.
	log.ErrorContext(ctx, "Gave up on a sidecar", logkit.EventKey, eventStopped, "name", s.spec.Name, "attempts", attempts.count, "error", lastErr,
		"hint", "the sidecar stays down until anfra serve is restarted")
	s.setState(state{
		stopped:      fmt.Errorf("%s is down, and anfra gave up after %d failed attempts to restart it: %w", s.spec.Name, attempts.count, lastErr),
		restartStats: stats,
	})
}

// waitForCrash waits for proc to exit. It reports false once ctx ends: anfra is
// then stopping, and an exit is no crash.
func waitForCrash(ctx context.Context, proc *Process) bool {
	select {
	case <-ctx.Done():
	case <-proc.Done():
	}
	return ctx.Err() == nil
}

// cleanUpCrash kills the child processes that proc, which crashed, left running,
// such as anfra-node's workers, and logs the crash. Call it right away, as proc's
// process group's id may be given to another once the group is empty.
func (s *ProcessSupervisor) cleanUpCrash(ctx context.Context, proc *Process) {
	proc.group.kill()
	s.spec.Logger.ErrorContext(ctx, "Sidecar exited", logkit.EventKey, eventExited, "name", s.spec.Name, "child_pid", proc.cmd.Process.Pid,
		"exit_status", proc.ExitStatus(), "uptime", rounded(proc.exitedAt.Sub(proc.start)))
}

// restartAttempts counts the attempts to restart a sidecar since it last ran
// for long, and spaces them out.
type restartAttempts struct {
	backoff *routine.Backoff
	count   int
	delay   time.Duration // before the next attempt: none before the first
}

// add counts an attempt that starts now.
func (a *restartAttempts) add() {
	a.count++
	a.delay = a.backoff.Next()
}

func (a *restartAttempts) reset() {
	a.backoff.Reset()
	a.count, a.delay = 0, 0
}

// noWait marks a context whose request dial doesn't hold.
type noWait struct{}

// WithoutWait is ctx for a request that fails at once when the sidecar is down,
// such as a health check.
func WithoutWait(ctx context.Context) context.Context {
	return context.WithValue(ctx, noWait{}, true)
}

// dial connects to the sidecar, once it's ready (WaitReady). Nothing has been
// sent when it fails.
func (s *ProcessSupervisor) dial(ctx context.Context) (net.Conn, error) {
	for {
		shouldWait := s.spec.Restart.MaxAttempts > 0 && ctx.Value(noWait{}) == nil
		if shouldWait {
			if err := s.WaitReady(ctx); err != nil {
				return nil, err
			}
		}
		st, _ := s.currentState()
		var d net.Dialer
		conn, err := d.DialContext(ctx, "unix", s.socket)
		if err == nil && st.proc != nil {
			return &processConn{Conn: conn, proc: st.proc}, nil
		}
		if err == nil || !shouldWait {
			return conn, err
		}
		if st.proc == nil {
			continue // it went down since WaitReady
		}
		// It may have exited, and the supervisor not know yet.
		if !st.proc.waitForExit(ctx) {
			return nil, err
		}
	}
}

// WaitReady waits until the sidecar is ready. It fails once the sidecar has
// been down for the policy's MaxWait, or when it won't be started again.
func (s *ProcessSupervisor) WaitReady(ctx context.Context) (err error) {
	st, changed := s.currentState()
	if st.ready() {
		return nil // without the step
	}

	waitingSince := time.Now()
	ctx, span := apptracing.Start(ctx, waitStep, "sidecar", s.spec.Name)
	defer span.End(&err)
	for ; !st.ready(); st, changed = s.currentState() {
		left, err := s.remainingWaitTime(st, waitingSince)
		if err != nil {
			return err
		}
		select {
		case <-changed:
		case <-time.After(left):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// remainingWaitTime is how much longer a request may wait on st, or why it may
// not. A process that exited, which the supervisor doesn't know yet, is taken to
// have gone down at waitingSince, when the request began to wait.
func (s *ProcessSupervisor) remainingWaitTime(st state, waitingSince time.Time) (time.Duration, error) {
	if st.status() == statusStopped {
		return 0, st.stopped
	}
	downAt := st.downAt
	if downAt.IsZero() {
		downAt = waitingSince
	}
	down := time.Since(downAt)
	if left := s.spec.Restart.MaxWait - down; left > 0 {
		return left, nil
	}
	return 0, fmt.Errorf("%s exited, and isn't back after %s", s.spec.Name, rounded(down))
}

// ready reports whether the sidecar takes requests.
func (st state) ready() bool {
	if st.proc == nil {
		return false
	}
	select {
	case <-st.proc.Done():
		return false
	default:
		return true
	}
}

// currentState is the state now, and a channel that closes once it changes. Both
// are read under one lock, so that no change between them is missed.
func (s *ProcessSupervisor) currentState() (st state, changed <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state, s.stateChanged
}

// setState replaces the state, and wakes every request waiting for a change.
func (s *ProcessSupervisor) setState(st state) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = st
	close(s.stateChanged) // wakes them all, where a send would wake one
	s.stateChanged = make(chan struct{})
}

// rounded is d as a log record or an error shows it.
func rounded(d time.Duration) string { return d.Round(time.Millisecond).String() }
