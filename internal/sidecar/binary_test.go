package sidecar

import (
	"os"
	"path/filepath"
	"testing"
)

// The variable wins over an embedded binary, so a release can run an
// anfra-node the user rebuilt; without it, the embedded one is unpacked.
func TestBinaryPrefersEnv(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())

	t.Setenv("ANFRA_TEST_BIN", "/their/anfra-node")
	got, err := Binary("anfra-test", "ANFRA_TEST_BIN", []byte("embedded"))
	if err != nil {
		t.Fatal(err)
	}
	if got != "/their/anfra-node" {
		t.Errorf("Binary = %s, want the variable's path", got)
	}

	t.Setenv("ANFRA_TEST_BIN", "")
	got, err = Binary("anfra-test", "ANFRA_TEST_BIN", []byte("embedded"))
	if err != nil {
		t.Fatal(err)
	}
	if dir := filepath.Join(os.Getenv("ANFRA_HOME"), "sidecars"); filepath.Dir(got) != dir && filepath.Dir(filepath.Dir(got)) != dir {
		t.Errorf("Binary = %s, want the embedded one unpacked under %s", got, dir)
	}
}
