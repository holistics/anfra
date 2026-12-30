//go:build !windows

package sidecar

import "syscall"

// interrupt sends the sidecar SIGTERM.
func (p *Process) interrupt() { _ = p.cmd.Process.Signal(syscall.SIGTERM) }
