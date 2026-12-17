//go:build windows

package proc

import (
	"os"
	"os/exec"
)

// Exec runs the program at exe in this process's place, with args (its name
// first, as os.Args has it) and env: the terminal and the folder carry on.
// Windows has no exec, so this process runs it, waits for it, and exits with
// its code.
func Exec(exe string, args, env []string) error {
	code, err := run(exe, args[1:], env)
	if err != nil {
		return err
	}
	os.Exit(code)
	return nil
}

// run runs exe with args and env in this process's terminal, and answers its
// exit code.
func run(exe string, args, env []string) (int, error) {
	cmd := exec.Command(exe, args...) //nolint:gosec // the caller's own binary and args
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = env
	if err := cmd.Run(); err != nil {
		if cmd.ProcessState != nil {
			return cmd.ProcessState.ExitCode(), nil
		}
		return 0, err
	}
	return 0, nil
}
