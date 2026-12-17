//go:build windows

package appserve

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// A dot-file isn't served by its short name either (SECRET~1 for .secret),
// which has no dot.
func TestAppFileRefusesShortNameOfDotFile(t *testing.T) {
	repo := t.TempDir()
	for _, f := range []string{"apps/.secret", "apps/.hidden/a.txt"} {
		path := filepath.Join(repo, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{".secret", ".hidden/a.txt"} {
		long := filepath.Join(repo, "apps", filepath.FromSlash(f))
		short := shortName(t, long)
		rel, err := filepath.Rel(shortName(t, filepath.Join(repo, "apps")), short)
		if err != nil {
			t.Fatal(err)
		}
		rel = filepath.ToSlash(rel)
		if rel == f {
			t.Skipf("this drive gives %s no short name", long)
		}
		if got := appFile(repo, rel); got != "" {
			t.Errorf("appFile(%q) = %s, want refused: it is %s", rel, got, f)
		}
	}
}

func shortName(t *testing.T, path string) string {
	t.Helper()
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetShortPathName(p, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 {
		t.Fatalf("short name of %s: %v", path, err)
	}
	return windows.UTF16ToString(buf[:n])
}

// A Data App file's path holds no backslash, which Windows reads as a
// separator, getting past the dot-file rule, and no colon, which reaches a
// file's hidden stream on Windows.
func TestAppFileRefusesBackslashAndColon(t *testing.T) {
	repo := t.TempDir()
	for _, f := range []string{"apps/x.html", "apps/sub/.secret"} {
		path := filepath.Join(repo, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if appFile(repo, "x.html") == "" {
		t.Fatal("x.html isn't served")
	}
	for _, rel := range []string{`sub\.secret`, "x.html:hidden", `sub\..\x.html`} {
		if got := appFile(repo, rel); got != "" {
			t.Errorf("appFile(%q) = %s, want refused", rel, got)
		}
	}
}
