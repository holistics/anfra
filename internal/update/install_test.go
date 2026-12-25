//go:build !windows

package update

import (
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// binary is an anfra that says it is version, or one that doesn't start when version is "".
func binary(version string) []byte {
	if version == "" {
		return []byte("#!/bin/sh\necho 'dyld: Library not loaded' >&2\nexit 1\n")
	}
	return []byte("#!/bin/sh\necho '{\"version\":\"" + version + "\"}'\n")
}

// releases serves, for any tag, a build that is the given binary.
func releases(t *testing.T, build []byte) *atomic.Int32 {
	t.Helper()
	t.Setenv("ANFRA_HOME", t.TempDir())
	var downloads atomic.Int32
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	_, _ = w.Write(build)
	_ = w.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/releases/download/v0.24.0/") {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodGet {
			downloads.Add(1)
		}
		_, _ = w.Write(gz.Bytes())
	}))
	t.Cleanup(srv.Close)
	setBases(t, srv.URL)
	return &downloads
}

func installed(t *testing.T, version string) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "anfra")
	if err := os.WriteFile(exe, binary(version), 0o755); err != nil { //nolint:gosec // G306: a test's executable
		t.Fatal(err)
	}
	return exe
}

func TestInstallReplacesTheBinary(t *testing.T) {
	releases(t, binary("0.24.0"))
	exe := installed(t, "0.21.0")
	var told, checked atomic.Int32
	progress := InstallProgress{
		Downloading: func(int64, int64) {
			if checked.Load() > 0 {
				t.Error("told of the download after the check")
			}
			told.Add(1)
		},
		Checking: func() { checked.Add(1) },
	}
	if err := Install(context.Background(), exe, "0.24.0", progress); err != nil {
		t.Fatal(err)
	}
	if checked.Load() != 1 {
		t.Errorf("told of the check %d times, want once, after the download", checked.Load())
	}
	if v, err := binaryVersion(context.Background(), exe); err != nil || v != "0.24.0" {
		t.Errorf("the binary says %q (%v), want 0.24.0", v, err)
	}
	if told.Load() == 0 {
		t.Error("the download's progress was never told")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(exe), ".anfra.previous")); !os.IsNotExist(err) {
		t.Errorf("the previous binary is left beside it: %v", err)
	}
}

// A new binary that doesn't start isn't kept: the one that ran is put back.
func TestInstallPutsBackABinaryThatDoesNotStart(t *testing.T) {
	releases(t, binary(""))
	exe := installed(t, "0.21.0")
	err := Install(context.Background(), exe, "0.24.0", InstallProgress{})
	if err == nil || !strings.Contains(err.Error(), "the one you had is back") || !strings.Contains(err.Error(), "dyld: Library not loaded") {
		t.Fatalf("got %v, want the binary put back, and why it didn't start", err)
	}
	if v, err := binaryVersion(context.Background(), exe); err != nil || v != "0.21.0" {
		t.Errorf("the binary says %q (%v), want 0.21.0 back", v, err)
	}
}

// Another repo's server already installed it: nothing to download, only a restart to come.
func TestInstallWhenTheBinaryIsAlreadyThatVersion(t *testing.T) {
	downloads := releases(t, binary("0.24.0"))
	exe := installed(t, "0.24.0")
	checked := false
	if err := Install(context.Background(), exe, "0.24.0", InstallProgress{Checking: func() { checked = true }}); err != nil {
		t.Fatal(err)
	}
	if n := downloads.Load(); n != 0 || checked {
		t.Errorf("%d downloads, checked %v: want neither", n, checked)
	}
}

// A page that loaded before `anfra update` installed something newer never puts an older one over it.
func TestInstallNeverPutsAnOlderReleaseOverANewer(t *testing.T) {
	downloads := releases(t, binary("0.24.0"))
	exe := installed(t, "0.26.0")
	if err := Install(context.Background(), exe, "0.24.0", InstallProgress{}); err != nil {
		t.Fatal(err)
	}
	if v, _ := binaryVersion(context.Background(), exe); v != "0.26.0" || downloads.Load() != 0 {
		t.Errorf("the binary says %q after %d downloads, want 0.26.0 untouched", v, downloads.Load())
	}
}

// One update at a time on an install, whichever process runs it.
func TestInstallWhileAnotherProcessUpdates(t *testing.T) {
	releases(t, binary("0.24.0"))
	unlock, err := lockUpdate()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	exe := installed(t, "0.21.0")
	if err := Install(context.Background(), exe, "0.24.0", InstallProgress{}); err == nil || !strings.Contains(err.Error(), "already updating") {
		t.Errorf("got %v, want it refused while another update runs", err)
	}
}

func TestCheckReplaceable(t *testing.T) {
	if err := CheckReplaceable(installed(t, "0.21.0")); err != nil {
		t.Errorf("a binary in a folder this user writes: %v", err)
	}
	// root writes any folder, whatever its mode.
	if os.Getuid() == 0 {
		t.Skip("run as root: no folder is closed to it")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "anfra")
	if err := os.Chmod(dir, 0o555); err != nil { //nolint:gosec // G302: a folder this user can't write
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) }) //nolint:gosec // G302: back, so the test can clean it
	if err := CheckReplaceable(exe); err == nil || !strings.Contains(err.Error(), "as the user that installed it") {
		t.Errorf("a binary in a folder this user can't write: %v", err)
	}
}
