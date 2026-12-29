package sidecar

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCreateSocketPath(t *testing.T) {
	a, err := createSocketPath("canal-query")
	if err != nil {
		t.Fatal(err)
	}
	defer removeSocket(a)
	b, err := createSocketPath("canal-query")
	if err != nil {
		t.Fatal(err)
	}
	defer removeSocket(b)

	if filepath.Base(a) != "canal-query.sock" {
		t.Errorf("socket = %q, want canal-query.sock", filepath.Base(a))
	}
	if filepath.Dir(a) == filepath.Dir(b) {
		t.Errorf("two sockets share the dir %q", filepath.Dir(a))
	}
	checkPrivate(t, filepath.Dir(a))

	removeSocket(a)
	if _, err := os.Stat(filepath.Dir(a)); !os.IsNotExist(err) {
		t.Errorf("dir left after removeSocket: %v", err)
	}
}
