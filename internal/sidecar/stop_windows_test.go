//go:build windows

package sidecar

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// helperEnv makes the test binary act as a sidecar instead of running tests.
const helperEnv = "ANFRA_SIDECAR_TEST_HELPER"

func TestMain(m *testing.M) {
	switch os.Getenv(helperEnv) {
	case "ctrl-break": // a sidecar like canal: stops on os.Interrupt, which Ctrl-Break is in Go
		c := make(chan os.Signal, 1)
		signal.Notify(c, os.Interrupt)
		<-c
		os.Exit(0)
	case "stdin-pipe": // a sidecar like anfra-node: has a stdin pipe, stops on Ctrl-Break
		go func() { // its watchdog: stdin closing first means its host died
			_, _ = io.Copy(io.Discard, os.Stdin)
			os.Exit(4)
		}()
		c := make(chan os.Signal, 1)
		signal.Notify(c, os.Interrupt)
		<-c
		os.Exit(0)
	case "exit": // a sidecar that crashed
		os.Exit(1)
	case "no-console": // an anfra started with no console, stopping a sidecar like canal
		os.Exit(stopWithoutConsole())
	case "with-worker": // a sidecar like anfra-node: starts a process, and says its pid
		worker := exec.Command(os.Args[0], "-test.run=^$") //nolint:gosec // the test binary itself
		worker.Env = append(os.Environ(), helperEnv+"=ctrl-break")
		if err := worker.Start(); err != nil {
			os.Exit(1)
		}
		fmt.Println(worker.Process.Pid)
		select {}
	case "host": // an anfra that starts a sidecar, says its pid, and waits to be killed
		p, err := StartProcess(context.Background(), ProcSpec{
			Name: "helper-ctrl-break", Path: os.Args[0], Args: []string{"-test.run=^$"},
			ExtraEnv: []string{helperEnv + "=ctrl-break"},
		})
		if err != nil {
			os.Exit(1)
		}
		fmt.Println(p.cmd.Process.Pid)
		select {}
	}
	os.Exit(m.Run())
}

func startHelper(t *testing.T, mode string, pipeStdin bool) *Process {
	t.Helper()
	p, err := StartProcess(context.Background(), ProcSpec{
		Name:      "helper-" + mode,
		Path:      os.Args[0],
		Args:      []string{"-test.run=^$"},
		ExtraEnv:  []string{helperEnv + "=" + mode},
		PipeStdin: pipeStdin,
	})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond) // let it reach its wait
	return p
}

// A sidecar without a stdin pipe is stopped by Ctrl-Break, and exits by itself: not killed.
func TestCloseSendsCtrlBreak(t *testing.T) {
	p := startHelper(t, "ctrl-break", false)
	start := time.Now()
	p.Close(context.Background())
	<-p.Done()
	if took := time.Since(start); took >= 3*time.Second {
		t.Errorf("stopped after %s: killed after the wait, not stopped by Ctrl-Break", took)
	}
	if code := p.cmd.ProcessState.ExitCode(); code != 0 {
		t.Errorf("exit code %d, want 0 (a clean stop)", code)
	}
}

// A sidecar with a stdin pipe is stopped by Ctrl-Break too, before its stdin
// closes: closing it first would read as its host dying.
func TestCloseStdinPipeLast(t *testing.T) {
	p := startHelper(t, "stdin-pipe", true)
	start := time.Now()
	p.Close(context.Background())
	<-p.Done()
	if took := time.Since(start); took >= 3*time.Second {
		t.Errorf("stopped after %s: killed after the wait, not stopped by Ctrl-Break", took)
	}
	switch code := p.cmd.ProcessState.ExitCode(); code {
	case 0:
	case 4:
		t.Error("its stdin closed before it was stopped")
	default:
		t.Errorf("exit code %d, want 0 (a clean stop)", code)
	}
}

// A sidecar that already exited gets no Ctrl-Break: its pid may be another
// process's now.
func TestCloseAfterExitSendsNothing(t *testing.T) {
	p := startHelper(t, "exit", false)
	<-p.Done()
	var sent []uint32
	ctrlBreak = func(pid uint32) error { sent = append(sent, pid); return nil }
	t.Cleanup(func() { ctrlBreak = sendCtrlBreak })
	p.Close(context.Background())
	if len(sent) > 0 {
		t.Errorf("sent Ctrl-Break to %v, which had already exited", sent)
	}
}

// An anfra with no console (started by an agent, or detached) still stops a
// sidecar with Ctrl-Break, and the sidecar exits by itself: not killed.
func TestCloseSendsCtrlBreakWithoutConsole(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^$") //nolint:gosec // the test binary itself
	cmd.Env = append(os.Environ(), helperEnv+"=no-console")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS}
	err := cmd.Run()
	switch code := cmd.ProcessState.ExitCode(); code {
	case 0:
	case 2:
		t.Fatal("the detached anfra still had a console")
	case 3:
		t.Fatal("killed after the wait, not stopped by Ctrl-Break")
	default:
		t.Fatalf("exit code %d: %v", code, err)
	}
}

// stopWithoutConsole answers 0 when Close stopped the sidecar cleanly.
func stopWithoutConsole() int {
	if hasConsole() {
		return 2
	}
	p, err := StartProcess(context.Background(), ProcSpec{
		Name:     "helper-ctrl-break",
		Path:     os.Args[0],
		Args:     []string{"-test.run=^$"},
		ExtraEnv: []string{helperEnv + "=ctrl-break"},
	})
	if err != nil {
		return 1
	}
	time.Sleep(500 * time.Millisecond)
	start := time.Now()
	p.Close(context.Background())
	<-p.Done()
	if time.Since(start) >= 3*time.Second || p.cmd.ProcessState.ExitCode() != 0 {
		return 3
	}
	return 0
}
