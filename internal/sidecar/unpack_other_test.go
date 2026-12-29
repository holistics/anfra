//go:build !windows

package sidecar

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// unpack is b's path once unpacked, as a server unpacks it, and what it logged.
func unpack(t *testing.T, b *EmbeddedBinary) (path string, log *logBuffer) {
	t.Helper()
	log = &logBuffer{}
	path, err := b.Unpack(t.Context(), Config{ShouldCheckBinary: true, Logger: slog.New(slog.NewTextHandler(log, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.file.Close() })
	return path, log
}

func wantContents(t *testing.T, path, want string) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || string(got) != want {
		t.Errorf("%s holds %q (%v), want %q", path, got, err, want)
	}
}

// On Linux and macOS a sidecar unpacks to sidecars/<name>-<hash>, a file.
// Unpacking a new version keeps the old one while an anfra has it locked, and
// deletes it once that anfra has ended.
func TestUnpackKeepsAVersionInUse(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	// Each EmbeddedBinary opens the file itself, so their locks conflict as two
	// processes' do.
	v1, v2 := NewEmbeddedBinary("anfra-test", []byte("v1")), NewEmbeddedBinary("anfra-test", []byte("v2"))
	old, _ := unpack(t, v1)
	if want := filepath.Join(os.Getenv("ANFRA_HOME"), "sidecars", "anfra-test-3bfc269594ef6492"); old != want {
		t.Errorf("unpacked to %s, want %s", old, want)
	}
	leftover := old + ".123.tmp" // of an anfra that crashed while it unpacked
	if err := os.WriteFile(leftover, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	unpack(t, v2)
	wantContents(t, old, "v1")
	if _, err := os.Stat(leftover); !os.IsNotExist(err) {
		t.Errorf("the temporary file %s is still there", leftover)
	}

	v1.file.Close() // as the end of its process does
	current, _ := unpack(t, v2)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("the old version %s is still there", old)
	}
	wantContents(t, current, "v2")
}

// A file that isn't the embedded binary is unpacked again, and logged. One that
// is missing is only unpacked again.
func TestUnpackAgain(t *testing.T) {
	for _, c := range []struct {
		name     string
		change   func(path string) error
		replaced int // how many times sidecar.binary_replaced is logged
	}{
		{"unchanged", func(string) error { return nil }, 0},
		{"deleted", os.Remove, 0},
		{"overwritten, at the same size", func(path string) error { return os.WriteFile(path, []byte("bad!"), 0o600) }, 1},
		{"another file, of the same size", func(path string) error {
			if err := os.Remove(path); err != nil {
				return err
			}
			return os.WriteFile(path, []byte("bad!"), 0o600)
		}, 1},
		{"a symlink to the same contents", func(path string) error {
			elsewhere := filepath.Join(filepath.Dir(path), "elsewhere")
			if err := os.Rename(path, elsewhere); err != nil {
				return err
			}
			return os.Symlink(elsewhere, path)
		}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("ANFRA_HOME", t.TempDir())
			b := NewEmbeddedBinary("anfra-test", []byte("good"))
			path, _ := unpack(t, b)
			if err := c.change(path); err != nil {
				t.Fatal(err)
			}
			_, log := unpack(t, b)
			wantContents(t, path, "good")
			if info, err := os.Lstat(path); err != nil || info.Mode() != 0o755 {
				t.Errorf("the binary's mode is %v (%v), want an executable file", info.Mode(), err)
			}
			if got := log.count("sidecar.binary_replaced"); got != c.replaced {
				t.Errorf("%d sidecar.binary_replaced, want %d", got, c.replaced)
			}
		})
	}
}

// A one-shot command compares only the size.
func TestUnpackWithoutTheCheck(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	b := NewEmbeddedBinary("anfra-test", []byte("good"))
	path, _ := unpack(t, b)
	for contents, want := range map[string]string{"bad!": "bad!", "cut": "good"} {
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Unpack(t.Context(), Config{Logger: slog.New(slog.DiscardHandler)}); err != nil {
			t.Fatal(err)
		}
		wantContents(t, path, want)
	}
}

// Only the owner can write to the sidecars' folder, also when it exists already.
// Otherwise its mode stays.
func TestUnpackFolderIsWritableByItsOwnerOnly(t *testing.T) {
	for _, c := range []struct{ before, want os.FileMode }{
		{0, 0o755}, // no folder yet
		{0o755, 0o755},
		{0o775, 0o755},
		{0o777, 0o755},
		{0o700, 0o700},
	} {
		t.Setenv("ANFRA_HOME", t.TempDir())
		dir := filepath.Join(os.Getenv("ANFRA_HOME"), "sidecars")
		if c.before != 0 {
			if err := os.Mkdir(dir, 0o700); err != nil { //nolint:gosec // G703: the test's own folder
				t.Fatal(err)
			}
			if err := os.Chmod(dir, c.before); err != nil { //nolint:gosec // G703: the test's own folder. Mkdir's mode is cut by the umask
				t.Fatal(err)
			}
		}
		unpack(t, NewEmbeddedBinary("anfra-test", []byte("v1")))
		info, err := os.Stat(dir) //nolint:gosec // G703: the test's own folder
		if err != nil {
			t.Fatal(err)
		}
		// A stricter umask than the usual 022 may make a new folder stricter.
		if got := info.Mode().Perm(); got != c.want && (c.before != 0 || got&0o022 != 0) {
			t.Errorf("a folder of mode %o has mode %o after, want %o", c.before, got, c.want)
		}
	}
}

// A sidecar whose binary was deleted, or replaced by a file of the same size,
// is unpacked again and restarted.
func TestProcessSupervisorRestartsFromTheEmbeddedBinary(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	exe, err := os.ReadFile(os.Args[0]) //nolint:gosec // G703: the test's own program
	if err != nil {
		t.Fatal(err)
	}
	b := NewEmbeddedBinary("anfra-test", exe)
	f := newFakeSidecar(t, testPolicy)
	t.Cleanup(func() { _ = b.file.Close() })
	proc := f.spec.Proc
	f.spec.Proc = func(ctx context.Context, socket string) (ProcSpec, error) {
		spec, err := proc(ctx, socket)
		if err == nil {
			spec.Path, err = b.Unpack(ctx, Config{ShouldCheckBinary: true, Logger: spec.Logger})
		}
		return spec, err
	}
	if err := f.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	path := f.proc().cmd.Path

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	f.crash(t)
	if err := dial(t.Context(), f); err != nil {
		t.Fatalf("after the binary was deleted: %v", err)
	}
	if got := f.log.count("sidecar.binary_replaced"); got != 0 {
		t.Errorf("%d sidecar.binary_replaced after the binary was deleted, want none", got)
	}

	// Another file, as Linux refuses to write to a program that runs.
	other := filepath.Join(t.TempDir(), "other")
	if err := os.WriteFile(other, []byte(strings.Repeat("x", len(exe))), 0o755); err != nil { //nolint:gosec // G306: it stands in for a program
		t.Fatal(err)
	}
	if err := os.Rename(other, path); err != nil {
		t.Fatal(err)
	}
	f.crash(t)
	if err := dial(t.Context(), f); err != nil {
		t.Fatalf("after the binary was replaced: %v", err)
	}
	if got := f.log.count("sidecar.binary_replaced"); got != 1 {
		t.Errorf("%d sidecar.binary_replaced after the binary was replaced, want 1", got)
	}
}
