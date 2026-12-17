//go:build windows

package proc

import (
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// NewGroup starts the child in its own process group, so Ctrl-C at the
// terminal doesn't reach it, on this process's console: Windows has no
// SIGTERM, and the Ctrl-Break Interrupt sends reaches only processes on the
// sender's console. Closing the terminal ends it too.
func NewGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

// Interrupt asks the process, started by NewGroup, to stop: Ctrl-Break to its
// group, which Go delivers as os.Interrupt.
func Interrupt(p *os.Process) {
	_ = windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(p.Pid)) //nolint:gosec // G115: a pid fits a DWORD
}
