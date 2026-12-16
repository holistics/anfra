//go:build !windows

package proc

import (
	"os"
	"os/exec"
	"syscall"
)

// NewGroup starts the child in its own process group, so Ctrl-C at the
// terminal doesn't reach it.
func NewGroup(cmd *exec.Cmd) { Detach(cmd) }

// Interrupt asks the process to stop: SIGTERM.
func Interrupt(p *os.Process) { _ = p.Signal(syscall.SIGTERM) }
