//go:build !windows

package sidecar

import "syscall"

// interrupt sends the sidecar SIGTERM.
func (p *Process) interrupt() { _ = p.cmd.Process.Signal(syscall.SIGTERM) }

// kill sends SIGKILL to the sidecar's process group.
func (p *Process) kill() { _ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL) }
