//go:build windows

package sidecar

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"

	"golang.org/x/sys/windows"
)

// osProcessGroup is a sidecar and the processes that it starts, such as
// anfra-node's workers: a Job Object, which those processes join by themselves.
// It isn't what Windows calls a process group, which only says who gets a
// Ctrl-Break.
type osProcessGroup struct {
	sidecar *os.Process
	job     windows.Handle // 0 when making it failed: kill then ends the sidecar alone
}

// newOSProcessGroup is the group of the sidecar that cmd just started. It can be
// used even when it fails. Call it after tieToHost: Windows then nests the
// group's job in anfra's.
func newOSProcessGroup(cmd *exec.Cmd) (*osProcessGroup, error) {
	g := &osProcessGroup{sidecar: cmd.Process}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return g, fmt.Errorf("create its job: %w", err)
	}
	if err := addToJob(job, cmd); err != nil {
		windows.CloseHandle(job) //nolint:errcheck // nothing to do if it fails
		return g, fmt.Errorf("add it to its job: %w", err)
	}
	g.job = job
	// Unlike closing anfra's job, closing this one ends nothing.
	runtime.AddCleanup(g, func(job windows.Handle) { _ = windows.CloseHandle(job) }, job)
	return g, nil
}

// kill ends what still runs of the group, also once the sidecar has exited.
func (g *osProcessGroup) kill() {
	if g.job == 0 {
		_ = g.sidecar.Kill()
		return
	}
	_ = windows.TerminateJobObject(g.job, 1)
	runtime.KeepAlive(g) // which keeps the job open
}
