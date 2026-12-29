//go:build !windows

package sidecar

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/holistics/anfra/internal/filelock"
)

// denyOthersWrite lets only dir's owner add, replace or delete files in it. What
// else its mode allows stays, so other users may still run the binaries.
func denyOthersWrite(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if info.Mode()&0o022 == 0 {
		return nil
	}
	return os.Chmod(dir, info.Mode()&^0o022)
}

// unpackInto writes the binary to dir, as <name>-<hash>, unless it's there
// already, and holds a shared lock on it from then on. replaced is whether
// another file was in its place. There are no libs on Linux and macOS, where
// canal links DuckDB in.
func (b *EmbeddedBinary) unpackInto(ctx context.Context, dir string, shouldRead bool) (path string, replaced bool, err error) {
	path = filepath.Join(dir, b.version)
	if b.file != nil && !isAt(b.file, path) {
		b.file.Close()
		b.file = nil
	}
	if b.file == nil {
		b.file, err = openLocked(ctx, path)
	}
	if err == nil && hasContents(b.file, b.data, shouldRead) {
		return path, false, nil
	}
	replaced = !errors.Is(err, fs.ErrNotExist)

	file, err := writeLocked(ctx, path, b.data)
	if err != nil {
		return "", false, err
	}
	if b.file != nil {
		b.file.Close()
	}
	b.file = file
	return path, replaced, nil
}

// openLocked opens the file at path with a shared lock on it.
func openLocked(ctx context.Context, path string) (*os.File, error) {
	for {
		info, err := os.Lstat(path) //nolint:gosec // G703: anfra's own folder
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() { // a symlink may lead to a file that others can write
			return nil, fmt.Errorf("%s is not a regular file", path)
		}
		f, err := os.Open(path) //nolint:gosec // G703: anfra's own folder
		if err != nil {
			return nil, err
		}
		lockAgainstCleanup(ctx, f)
		if isAt(f, path) {
			return f, nil
		}
		f.Close() // deleted, or replaced, before it was locked
	}
}

// writeLocked writes data to an executable file at path, and returns the file
// with a shared lock on it. It writes to a temporary file of its own first, so
// several anfras unpacking at once don't write into each other's.
func writeLocked(ctx context.Context, path string, data []byte) (_ *os.File, err error) {
	// Named as a version of the binary, so that pruneBinaries deletes one that a
	// crash leaves behind. The lock keeps it until then.
	// Created with its final mode, as a file system such as an SMB mount may refuse
	// a chmod.
	tmp, err := os.OpenFile(path+"."+rand.Text()+".tmp", os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o755) //nolint:gosec // G302, G304: a binary, in anfra's own folder
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name()) //nolint:gosec // G703: anfra's own folder
		}
	}()
	defer tmp.Close()
	lockAgainstCleanup(ctx, tmp)
	if _, err := tmp.Write(data); err != nil {
		return nil, err
	}

	// Hold it open for reading only: Linux doesn't run a file that is open for
	// writing.
	f, err := os.Open(tmp.Name()) //nolint:gosec // G703: anfra's own folder
	if err != nil {
		return nil, err
	}
	lockAgainstCleanup(ctx, f)
	if err := tmp.Close(); err != nil {
		f.Close()
		return nil, err
	}
	if err := os.Rename(tmp.Name(), path); err != nil { //nolint:gosec // G703: anfra's own folder
		f.Close()
		return nil, err
	}
	return f, nil
}

// lockAgainstCleanup takes a shared lock on f, if it can, so that no other
// anfra's pruneBinaries deletes it. It may wait: pruneBinaries holds the
// exclusive one for only a moment. Without the lock, such as on a file system
// that has none, the sidecar still runs: a binary that is deleted is unpacked
// again before the next start.
func lockAgainstCleanup(ctx context.Context, f *os.File) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_ = filelock.LockShared(ctx, f)
}

// isAt reports whether path leads to f itself, not to another file since put in
// its place, nor to a symlink.
func isAt(f *os.File, path string) bool {
	opened, err := f.Stat()
	if err != nil {
		return false
	}
	now, err := os.Lstat(path) //nolint:gosec // G703: anfra's own folder
	return err == nil && os.SameFile(opened, now)
}

// pruneBinaries deletes the files of name's other versions from dir, but those
// that an anfra has locked (best-effort). Other sidecars' stay.
func pruneBinaries(dir, name, keep string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.Name() != keep && strings.HasPrefix(e.Name(), name+"-") && e.Type().IsRegular() {
			removeUnlocked(filepath.Join(dir, e.Name()))
		}
	}
}

// removeUnlocked deletes the file at path unless an anfra has it locked. It
// holds the exclusive lock until the file is gone, so that an anfra about to run
// the file waits, and then sees that it must unpack its own.
func removeUnlocked(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	// Any other error means that the file system has no locks: nobody holds one.
	if err := filelock.TryLock(f); errors.Is(err, filelock.ErrHeld) {
		return
	}
	if isAt(f, path) { // else another anfra has just put a new file there
		_ = os.Remove(path)
	}
}
