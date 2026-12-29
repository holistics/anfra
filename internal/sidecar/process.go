package sidecar

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/holistics/anfra/shared/logkit"
)

// A sidecar's log events, as the host sees it (docs/designs/logs.md).
var (
	eventSpawned = logkit.DefineEvent("sidecar.spawned", "A sidecar process was started.", "name", "child_pid")
	eventClosing = logkit.DefineEvent("sidecar.closing", "A sidecar process is being stopped.", "name", "child_pid")
	eventUntied  = logkit.DefineEvent("sidecar.untied", "A sidecar may outlive anfra if anfra is killed: tying it to anfra failed (Windows: its Job Object).", "name", "child_pid", "error")
	eventNoGroup = logkit.DefineEvent("sidecar.no_group", "Windows: giving a sidecar a Job Object of its own failed, so processes that it starts may keep running after it exits.", "name", "child_pid", "error")
	// EventReady is a sidecar answering, started here (socket) or already
	// running at a URL (owned false).
	// down_for and attempt are a restart's (ProcessSupervisor).
	EventReady = logkit.DefineEvent("sidecar.ready", "A sidecar is ready for calls.", "name", "url", "socket", "owned", "down_for", "attempt")
)

// Process is the shared lifecycle of any spawned sidecar: orphan-prevention
// (process group + Pdeathsig) and stdio forwarded into the host log sink.
// Protocol/readiness live in each sidecar's own package.
type Process struct {
	name   string
	cmd    *exec.Cmd
	group  *osProcessGroup // it, and the processes it starts
	start  time.Time
	done   chan struct{} // closed once the process has exited
	stdin  *os.File      // held open; closing on host exit trips a stdin-EOF watchdog if the child has one
	logger *slog.Logger

	exitedAt time.Time // set before done closes
}

// ProcSpec is how to spawn a sidecar.
type ProcSpec struct {
	Name string
	Path string
	Args []string
	// Dir is the folder it runs in; empty, anfra's own.
	Dir string
	// ExtraEnv is what the supervisor sets, over anything inherited or
	// forwarded (childEnv).
	ExtraEnv []string
	// DefaultEnv is what the supervisor sets unless anfra's environment sets it
	// for this sidecar, through EnvPrefix.
	DefaultEnv []string
	// EnvPrefix forwards <EnvPrefix><NAME>=value from anfra's environment as
	// NAME=value, to this sidecar only: e.g. ANFRA_CANAL_QUERY_ENV_.
	EnvPrefix string
	Stdout    io.Writer // child stdout sink; defaults to io.Discard
	Stderr    io.Writer // child stderr sink (the log stream); defaults to os.Stderr
	Logger    *slog.Logger
	PipeStdin bool // wire a stdin pipe so the child can use stdin-EOF as a parent-death signal (Node does; canal doesn't)
}

// StartProcess spawns the sidecar spec describes. It does not wait for it to
// be ready: that is the sidecar's protocol, its own package's to check.
//
// ctx carries the trace its log record joins, as slog.Handler.Handle's does: it
// is not for cancellation, and does not bound the sidecar's life, which lasts
// until Close (exec.Command, not exec.CommandContext).
func StartProcess(ctx context.Context, spec ProcSpec) (*Process, error) {
	// No sink supplied → discard. Callers (the sidecar supervisors / host) wire the
	// real destinations; the supervisor takes no opinion on where output goes.
	stdout := spec.Stdout
	if stdout == nil {
		stdout = io.Discard
	}
	stderr := spec.Stderr
	if stderr == nil {
		stderr = io.Discard
	}
	logger := spec.Logger
	if logger == nil {
		logger = slog.Default()
	}

	cmd := exec.Command(spec.Path, spec.Args...) //nolint:gosec // G204: spawns our own bundled/configured sidecar, not untrusted input
	cmd.Dir = spec.Dir
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	// A child process that outlives the sidecar can hold its stdout or stderr
	// open. Without this limit, Wait would return only once that child ends, and
	// the sidecar's exit would go unnoticed until then.
	cmd.WaitDelay = time.Second
	cmd.Env = childEnv(os.Environ(), spec.EnvPrefix, spec.DefaultEnv, spec.ExtraEnv)

	var stdin *os.File
	if spec.PipeStdin {
		r, wr, err := os.Pipe()
		if err != nil {
			return nil, fmt.Errorf("stdin pipe: %w", err)
		}
		cmd.Stdin = r
		stdin = wr
		defer r.Close() // the child keeps its own copy after Start
	}

	configureProc(cmd) // process group + Pdeathsig (platform-specific)

	if err := cmd.Start(); err != nil {
		if stdin != nil {
			stdin.Close()
		}
		return nil, fmt.Errorf("run %s's binary: %w", spec.Name, err)
	}
	logger.InfoContext(ctx, "Sidecar started", logkit.EventKey, eventSpawned, "name", spec.Name, "child_pid", cmd.Process.Pid)
	if err := tieToHost(cmd); err != nil {
		logger.WarnContext(ctx, "Sidecar may outlive anfra", logkit.EventKey, eventUntied, "name", spec.Name, "child_pid", cmd.Process.Pid, "error", err)
	}
	group, err := newOSProcessGroup(cmd)
	if err != nil {
		logger.WarnContext(ctx, "Sidecar may leave processes running", logkit.EventKey, eventNoGroup, "name", spec.Name, "child_pid", cmd.Process.Pid, "error", err)
	}
	p := &Process{name: spec.Name, cmd: cmd, group: group, start: time.Now(), done: make(chan struct{}), stdin: stdin, logger: logger}
	go func() {
		_ = cmd.Wait()
		if stdin != nil {
			stdin.Close() // nobody reads it anymore
		}
		p.exitedAt = time.Now()
		close(p.done)
	}()
	return p, nil
}

// Done is closed once the sidecar has exited, stopped by Close or not.
func (p *Process) Done() <-chan struct{} { return p.done }

// ExitStatus is how the sidecar exited, "exit status 1" or "signal: killed".
// Only once Done is closed.
func (p *Process) ExitStatus() string { return p.cmd.ProcessState.String() }

// ExitCode is the sidecar's exit code, or, if a signal killed it, 128 plus the
// signal's number, as shells and Docker give it. Only once Done is closed.
//
// What a code means depends on the system:
//
//   - Linux and macOS: 137 is SIGKILL (9), and 139 is SIGSEGV (11). Some other
//     signals have different numbers on each: SIGBUS is 7 on Linux, 10 on macOS.
//   - Windows, which has no signals: a crash's code is its exception's, an
//     NTSTATUS value, such as 3221225477 (0xC0000005) for an access violation.
//
// References:
//
//   - 128 plus the signal: https://www.gnu.org/software/bash/manual/html_node/Exit-Status.html
//   - Linux's signals: https://man7.org/linux/man-pages/man7/signal.7.html
//   - macOS's signals (man 3 signal): https://developer.apple.com/library/archive/documentation/System/Conceptual/ManPages_iPhoneOS/man3/signal.3.html
//   - Windows' exit codes: https://learn.microsoft.com/en-us/windows/win32/api/processthreadsapi/nf-processthreadsapi-getexitcodeprocess
//   - Windows' NTSTATUS values: https://learn.microsoft.com/en-us/openspecs/windows_protocols/ms-erref/596a1078-e883-4972-9bbc-49e60bebca55
func (p *Process) ExitCode() int {
	// Never signaled on Windows, which has no signals.
	if ws, ok := p.cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return p.cmd.ProcessState.ExitCode()
}

// exit is when and how the sidecar exited. Only once Done is closed.
func (p *Process) exit() *Exit { return &Exit{At: p.exitedAt, Code: p.ExitCode()} }

// waitForExit waits for the exit of a process whose connection just broke or was
// refused, and reports whether it exited. The exit is known a little later than
// the connection breaks: by up to WaitDelay, when a child process holds the
// sidecar's output open.
func (p *Process) waitForExit(ctx context.Context) (exited bool) {
	select {
	case <-p.done:
		return true
	case <-ctx.Done():
		return false
	case <-time.After(p.cmd.WaitDelay + 500*time.Millisecond):
		return false
	}
}

// Logger is the supervisor's logger (defaulted in StartProcess), so supervisors
// can log their own events without re-defaulting.
func (p *Process) Logger() *slog.Logger { return p.logger }

// Close stops the sidecar: it asks it to stop (SIGTERM on Unix, Ctrl-Break on
// Windows, see stop), then kills it if it has not exited within 3s.
//
// ctx carries the trace its log record joins, as slog.Handler.Handle's does: it
// is not for cancellation, so a sidecar closed after Ctrl-C still gets its 3s.
func (p *Process) Close(ctx context.Context) {
	if p.cmd == nil || p.cmd.Process == nil {
		return
	}
	p.logger.InfoContext(ctx, "Closing sidecar", logkit.EventKey, eventClosing, "name", p.name, "child_pid", p.cmd.Process.Pid)
	p.stop(3 * time.Second)
}

// stop asks the sidecar to stop (interrupt), and kills it if it has not exited
// within wait. Its stdin pipe, if any, closes last: anfra-node's watchdog reads
// stdin closing as anfra dying. A sidecar that already exited gets nothing:
// its pid may be another process's now.
func (p *Process) stop(wait time.Duration) {
	select {
	case <-p.done:
	default:
		p.interrupt()
		select {
		case <-p.done:
		case <-time.After(wait):
			p.group.kill()
		}
	}
	if p.stdin != nil {
		p.stdin.Close()
	}
}
