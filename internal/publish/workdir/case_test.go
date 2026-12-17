package workdir

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for p, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// filesIn is every regular file under dir, by path as the folder spells it.
func filesIn(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	fsys := os.DirFS(dir)
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, _ error) error {
		if d.Type().IsRegular() {
			b, _ := fs.ReadFile(fsys, p)
			out[p] = string(b)
		}
		return nil
	})
	return out
}

func apply(t *testing.T, dir string, changes ...Change) error {
	t.Helper()
	return Apply(dir, filepath.Join(t.TempDir(), "backup"), changes, func(map[string]string) error { return nil })
}

// pretendIgnoresCase runs the test as on a folder whose names ignore case,
// whatever the file system: the checks read the folder's names, which a
// file system that keeps case holds as written.
func pretendIgnoresCase(t *testing.T) {
	t.Helper()
	real := ignoresCase
	ignoresCase = func(*os.Root) (bool, error) { return true, nil }
	t.Cleanup(func() { ignoresCase = real })
}

// Where file names ignore case, pull refuses what the folder can't hold, and
// writes nothing.
func TestApplyRefusesCaseClashes(t *testing.T) {
	pretendIgnoresCase(t)
	for _, c := range []struct {
		name    string
		files   map[string]string
		changes []Change
		names   []string // in the refusal
	}{
		{
			"two files differing only in case",
			map[string]string{"models/a.aml": "a"},
			[]Change{{Path: "models/Orders.aml", Content: []byte("1")}, {Path: "models/orders.aml", Content: []byte("2")}},
			[]string{"models/Orders.aml", "models/orders.aml"},
		},
		{
			"a file written onto one spelled otherwise, which stays",
			map[string]string{"models/Orders.aml": "mine"},
			[]Change{{Path: "models/orders.aml", Content: []byte("theirs")}},
			[]string{"models/orders.aml", "models/Orders.aml"},
		},
		{
			"a folder spelled otherwise",
			map[string]string{"Models/a.aml": "a"},
			[]Change{{Path: "Models/a.aml", Delete: true}, {Path: "models/a.aml", Content: []byte("a")}},
			[]string{"models", "Models"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, c.files)
			err := apply(t, dir, c.changes...)
			var unsafe *UnsafePathError
			if !errors.As(err, &unsafe) {
				t.Fatalf("%v, want refused", err)
			}
			for _, n := range c.names {
				if !strings.Contains(err.Error(), n) {
					t.Errorf("%q doesn't name %s", err, n)
				}
			}
			if got := filesIn(t, dir); !maps.Equal(got, c.files) {
				t.Errorf("written: %v", got)
			}
		})
	}
}

// A rename that only changes a file's case passes the checks: its old name is
// deleted in the same pull.
func TestApplyRenamesCase(t *testing.T) {
	pretendIgnoresCase(t)
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"models/orders.aml": "old"})
	if err := apply(t, dir, Change{Path: "models/Orders.aml", Content: []byte("new")}, Change{Path: "models/orders.aml", Delete: true}); err != nil {
		t.Fatal(err)
	}
	if got, want := filesIn(t, dir), map[string]string{"models/Orders.aml": "new"}; !maps.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// On a file system whose names ignore case, as Windows' and macOS's, a rename
// that only changes case keeps the file: it's deleted before it's written, not
// after. Restore puts the old name back the same way.
func TestApplyRenamesCaseOnDisk(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	insensitive, err := ignoresCase(root)
	_ = root.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !insensitive {
		t.Skip("this file system keeps case")
	}
	writeFiles(t, dir, map[string]string{"models/orders.aml": "old"})
	backup := filepath.Join(t.TempDir(), "backup")
	var before map[string]string
	err = Apply(dir, backup, []Change{{Path: "models/Orders.aml", Content: []byte("new")}, {Path: "models/orders.aml", Delete: true}},
		func(b map[string]string) error { before = b; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if got, want := filesIn(t, dir), map[string]string{"models/Orders.aml": "new"}; !maps.Equal(got, want) {
		t.Errorf("after Apply %v, want %v", got, want)
	}
	if err := Restore(dir, backup, before); err != nil {
		t.Fatal(err)
	}
	if got, want := filesIn(t, dir), map[string]string{"models/orders.aml": "old"}; !maps.Equal(got, want) {
		t.Errorf("after Restore %v, want %v", got, want)
	}
}
