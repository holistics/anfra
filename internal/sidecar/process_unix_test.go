//go:build !windows

package sidecar

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// startScript spawns a shell script as a sidecar.
func startScript(t *testing.T, script string, spec ProcSpec) *Process {
	t.Helper()
	spec.Name, spec.Path, spec.Args = "script", "/bin/sh", []string{"-c", script}
	p, err := StartProcess(t.Context(), spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.stop(0) })
	return p
}

func waitDone(t *testing.T, p *Process) {
	t.Helper()
	select {
	case <-p.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the sidecar didn't exit within 10s")
	}
}

// The stdin pipe is open as long as the sidecar runs, and closed once it has
// exited, though nobody calls Close: each restart would leak a file otherwise.
func TestStdinPipeClosesOnceTheSidecarExits(t *testing.T) {
	p := startScript(t, "read line || exit 4", ProcSpec{PipeStdin: true})
	if _, err := p.stdin.WriteString("line\n"); err != nil {
		t.Fatalf("write to the running sidecar: %v", err)
	}
	waitDone(t, p)
	if got := p.ExitStatus(); got != "exit status 0" {
		t.Errorf("%s, want 0: its stdin closed while it ran", got)
	}
	if _, err := p.stdin.WriteString("line\n"); !errors.Is(err, os.ErrClosed) {
		t.Errorf("write after the exit: %v, want the pipe closed", err)
	}
}

// A sidecar that ignores the request to stop is killed after the wait.
func TestStopKillsASidecarThatIgnoresSIGTERM(t *testing.T) {
	out := &logBuffer{}
	p := startScript(t, "trap '' TERM; echo ready; while :; do sleep 1; done", ProcSpec{Stdout: out})
	for deadline := time.Now().Add(10 * time.Second); !strings.Contains(out.String(), "ready"); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the sidecar didn't start within 10s")
		}
	}
	const wait = 200 * time.Millisecond
	start := time.Now()
	p.stop(wait)
	waitDone(t, p)
	if took := time.Since(start); took < wait {
		t.Errorf("stopped after %s, before the %s it had to stop by itself", took, wait)
	}
	if got := p.ExitStatus(); got != "signal: killed" {
		t.Errorf("%s, want it killed", got)
	}
}
