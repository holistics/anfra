//go:build !windows

package main

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"
)

// run starts serve again on the new anfra, in this process, so the terminal and the arguments
// carry on. Go opens every file close-on-exec: the socket's is cleared to hand it over.
func (r *serveRestart) run() error {
	env := os.Environ()
	if r.listener != nil {
		fd := r.listener.Fd()
		if _, err := unix.FcntlInt(fd, unix.F_SETFD, 0); err == nil {
			env = append(env, serveListenerFD+"="+strconv.FormatUint(uint64(fd), 10))
		}
	}
	err := syscall.Exec(r.exe, os.Args, env) //nolint:gosec // our own binary, our own args
	// The file would close its socket when collected, before the exec took it.
	runtime.KeepAlive(r.listener)
	return fmt.Errorf("Couldn't start anfra serve again on %s: %w. Start it with `anfra serve`.", r.exe, err) //nolint:staticcheck // ST1005: the whole message, shown as it is
}
