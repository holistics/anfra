//go:build windows

package sidecar

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// A sidecar dies with anfra, even when anfra is killed and never stops it.
func TestSidecarDiesWithHost(t *testing.T) {
	host := exec.Command(os.Args[0], "-test.run=^$") //nolint:gosec // the test binary itself
	host.Env = append(os.Environ(), helperEnv+"=host")
	out, err := host.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := host.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("the host didn't say its sidecar's pid: %v", err)
	}
	pid, err := strconv.ParseUint(strings.TrimSpace(line), 10, 32)
	if err != nil {
		t.Fatal(err)
	}
	sidecar, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(sidecar) //nolint:errcheck // a test

	_ = host.Process.Kill() // TerminateProcess: the host gets no chance to stop it
	_ = host.Wait()

	if ev, _ := windows.WaitForSingleObject(sidecar, 1000); ev != windows.WAIT_OBJECT_0 {
		t.Error("the sidecar is still running 1s after its host was killed")
	}
}

// kill ends what a crashed sidecar left running, such as anfra-node's workers,
// and no other sidecar.
func TestKillEndsWhatACrashedSidecarLeft(t *testing.T) {
	other := startHelper(t, "ctrl-break", false)
	defer other.Close(context.Background())
	out, stdout := io.Pipe()
	p, err := StartProcess(context.Background(), ProcSpec{
		Name: "helper-with-worker", Path: os.Args[0], Args: []string{"-test.run=^$"},
		ExtraEnv: []string{helperEnv + "=with-worker"}, Stdout: stdout,
	})
	if err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("the sidecar didn't say its worker's pid: %v", err)
	}
	pid, err := strconv.ParseUint(strings.TrimSpace(line), 10, 32)
	if err != nil {
		t.Fatal(err)
	}
	worker, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(worker) //nolint:errcheck // a test

	_ = p.cmd.Process.Kill() // the sidecar alone, as a crash
	<-p.Done()
	if ev, _ := windows.WaitForSingleObject(worker, 200); ev == windows.WAIT_OBJECT_0 {
		t.Fatal("the worker ended with the sidecar, so this doesn't test kill")
	}
	p.group.kill()
	if ev, _ := windows.WaitForSingleObject(worker, 1000); ev != windows.WAIT_OBJECT_0 {
		t.Error("the worker is still running 1s after kill")
	}
	select {
	case <-other.Done():
		t.Error("kill ended another sidecar too")
	default:
	}
}
