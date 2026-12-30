//go:build windows

package sidecar

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Each version unpacks to a folder of its own. Unpacking a new one leaves an
// older folder whose binary still runs, and removes it once it has exited.
func TestUnpackKeepsRunningVersion(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	exe, err := os.ReadFile(os.Args[0]) //nolint:gosec // G703: this test's binary, one that runs
	if err != nil {
		t.Fatal(err)
	}
	v1, err := NewEmbeddedBinary("anfra-test", exe).Unpack(t.Context(), Config{})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(v1) != "anfra-test.exe" {
		t.Errorf("unpacked to %s, want a file named anfra-test.exe", v1)
	}

	p, err := StartProcess(context.Background(), ProcSpec{
		Name: "helper-stdin-pipe", Path: v1, Args: []string{"-test.run=^$"},
		ExtraEnv: []string{helperEnv + "=stdin-pipe"}, PipeStdin: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	v2data := append(slices.Clone(exe), 0) // another version: Windows ignores bytes past the image
	v2, err := NewEmbeddedBinary("anfra-test", v2data).Unpack(t.Context(), Config{})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(v1) == filepath.Dir(v2) {
		t.Fatalf("both versions in %s", filepath.Dir(v1))
	}
	if !exists(v1) {
		t.Error("the running version was pruned")
	}

	p.Close(context.Background())
	<-p.Done()
	if _, err := NewEmbeddedBinary("anfra-test", v2data).Unpack(t.Context(), Config{}); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Dir(v1)) {
		t.Errorf("the old version's folder is still there after it exited")
	}
	if !exists(v2) {
		t.Error("the new version is gone")
	}
}

// Libraries unpack beside the binary, and a new library is a new version.
func TestUnpackLibraries(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	v1, err := NewEmbeddedBinary("anfra-test", []byte("exe"), Library{Name: "duckdb.dll", Data: []byte("v1")}).Unpack(t.Context(), Config{})
	if err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(filepath.Dir(v1), "duckdb.dll")) {
		t.Error("duckdb.dll isn't beside the binary")
	}
	v2, err := NewEmbeddedBinary("anfra-test", []byte("exe"), Library{Name: "duckdb.dll", Data: []byte("v2")}).Unpack(t.Context(), Config{})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(v1) == filepath.Dir(v2) {
		t.Error("a new library unpacked into the same folder")
	}
}

// A binary or a library of the same size with other contents is unpacked again.
func TestUnpackReplaced(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	b := NewEmbeddedBinary("anfra-test", []byte("exe"), Library{Name: "duckdb.dll", Data: []byte("dll")})
	cfg := Config{ShouldCheckBinary: true}
	path, err := b.Unpack(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	dll := filepath.Join(filepath.Dir(path), "duckdb.dll")
	for _, file := range []string{path, dll} {
		if err := os.WriteFile(file, []byte("bad"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Unpack(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{path: "exe", dll: "dll"} {
		if got, err := os.ReadFile(file); err != nil || string(got) != want {
			t.Errorf("%s holds %q (%v), want %q", file, got, err, want)
		}
	}
}

// exists reports whether path is there.
func exists(path string) bool {
	_, err := os.Stat(path) //nolint:gosec // G703: the test's own temp folder
	return err == nil
}
