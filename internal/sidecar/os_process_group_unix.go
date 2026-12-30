//go:build !windows

package sidecar

import (
	"os/exec"
	"syscall"
)

// osProcessGroup is a sidecar and the processes that it starts, such as
// anfra-node's workers: its process group (configureProc).
type osProcessGroup struct{ id int }

// newOSProcessGroup is the group of the sidecar that cmd just started.
func newOSProcessGroup(cmd *exec.Cmd) (*osProcessGroup, error) {
	return &osProcessGroup{id: cmd.Process.Pid}, nil
}

// kill ends what still runs of the group, also once the sidecar has exited.
func (g *osProcessGroup) kill() { _ = syscall.Kill(-g.id, syscall.SIGKILL) }
