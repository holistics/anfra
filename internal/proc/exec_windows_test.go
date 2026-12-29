//go:build windows

package proc

import (
	"os"
	"testing"
)

// The program runs with the arguments and environment given, and its exit
// code is answered.
func TestRun(t *testing.T) {
	env := append(os.Environ(), "ANFRA_TEST_MARK=1")
	code, err := run("cmd.exe", []string{"/c", "if defined ANFRA_TEST_MARK (exit 3) else (exit 4)"}, env)
	if err != nil {
		t.Fatal(err)
	}
	if code != 3 {
		t.Errorf("exit code %d, want 3: the program didn't get the environment", code)
	}
}
