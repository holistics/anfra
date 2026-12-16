//go:build windows

package proc

import (
	"os"
	"os/exec"
	"os/signal"
	"testing"
	"time"
)

// waitInterruptEnv makes the test binary wait for os.Interrupt, then exit 0,
// as anfra serve does.
const waitInterruptEnv = "ANFRA_TEST_WAIT_INTERRUPT"

func TestMain(m *testing.M) {
	if os.Getenv(waitInterruptEnv) != "" {
		c := make(chan os.Signal, 1)
		signal.Notify(c, os.Interrupt)
		<-c
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// A process started by NewGroup stops on Interrupt by itself: not killed.
func TestInterrupt(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^$") //nolint:gosec // the test binary itself
	cmd.Env = append(os.Environ(), waitInterruptEnv+"=1")
	NewGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	time.Sleep(500 * time.Millisecond) // let it reach its wait

	Interrupt(cmd.Process)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("it didn't stop within 3s")
	}
	if code := cmd.ProcessState.ExitCode(); code != 0 {
		t.Errorf("exit code %d, want 0 (a clean stop)", code)
	}
}
