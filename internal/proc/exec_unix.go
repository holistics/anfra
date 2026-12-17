//go:build !windows

package proc

import "syscall"

// Exec runs the program at exe in this process's place, with args (its name
// first, as os.Args has it) and env: the terminal and the folder carry on.
func Exec(exe string, args, env []string) error {
	return syscall.Exec(exe, args, env) //nolint:gosec // the caller's own binary and args
}
