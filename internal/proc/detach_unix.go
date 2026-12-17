//go:build !windows

package proc

import (
	"os/exec"
	"syscall"
)

// Detach puts the child in its own process group so it isn't killed when the
// foreground anfra process (and its group) exits.
func Detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
