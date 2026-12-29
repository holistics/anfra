//go:build windows

package sidecar

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/holistics/anfra/internal/robustio"
)

// denyOthersWrite does nothing: on Windows, dir has the access rules of the folder
// above it.
func denyOthersWrite(string) error { return nil }

// unpackInto writes the binary, unless it's there already, to a folder of its
// version in dir, <name>-<hash>\<name>.exe, and libs beside it: Windows runs
// only a file named .exe, and can't replace or delete one while it runs, so an
// anfra still running an older version keeps it, with no lock. replaced is
// whether another file was in the place of one of them.
func (b *EmbeddedBinary) unpackInto(_ context.Context, dir string, shouldRead bool) (path string, replaced bool, err error) {
	dir = filepath.Join(dir, b.version)
	if err := os.MkdirAll(dir, 0o700); err != nil { //nolint:gosec // G703: anfra's own folder
		return "", false, err
	}
	path = filepath.Join(dir, b.name+".exe")
	for _, file := range append([]Library{{Name: b.name + ".exe", Data: b.data}}, b.libs...) {
		fileReplaced, err := writeUnlessThere(filepath.Join(dir, file.Name), file.Data, shouldRead)
		if err != nil {
			return "", false, err
		}
		replaced = replaced || fileReplaced
	}
	return path, replaced, nil
}

// writeUnlessThere writes data to path unless it is there, through a temporary
// file of its own, so several anfras unpacking at once don't write into each
// other's. When the rename fails because another anfra's copy is in place, and
// running, theirs is kept. replaced is whether another file was at path.
func writeUnlessThere(path string, data []byte, shouldRead bool) (replaced bool, err error) {
	_, statErr := os.Lstat(path) //nolint:gosec // G703: anfra's own folder
	if isThere(path, data, shouldRead) {
		return false, nil
	}
	replaced = statErr == nil

	tmp, err := os.CreateTemp(filepath.Dir(path), "*.tmp")
	if err != nil {
		return false, err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = robustio.Rename(tmp.Name(), path) // an antivirus may hold a new .exe for a moment
	}
	if err != nil {
		_ = os.Remove(tmp.Name()) //nolint:gosec // G703: anfra's own folder
		if !isThere(path, data, shouldRead) {
			return false, err
		}
	}
	return replaced, nil
}

// isThere reports whether the file at path holds data (hasContents).
func isThere(path string, data []byte, shouldRead bool) bool {
	f, err := os.Open(path) //nolint:gosec // G703: anfra's own folder
	if err != nil {
		return false
	}
	defer f.Close()
	return hasContents(f, data, shouldRead)
}

// pruneBinaries removes the folders of name's other versions (best-effort). A
// folder whose binary Windows won't delete, because an anfra still runs it, is
// left whole, for a later prune.
func pruneBinaries(sidecars, name, keep string) {
	entries, err := os.ReadDir(sidecars)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.Name() == keep || !e.IsDir() || !strings.HasPrefix(e.Name(), name+"-") {
			continue
		}
		dir := filepath.Join(sidecars, e.Name())
		if err := os.Remove(filepath.Join(dir, name+".exe")); err != nil && !os.IsNotExist(err) {
			continue
		}
		_ = os.RemoveAll(dir)
	}
}
