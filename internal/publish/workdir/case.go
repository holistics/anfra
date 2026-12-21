package workdir

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// ignoresCase reports whether the folder's file names ignore case, as
// Windows' and macOS's do by default: a file made in it is found by its name
// in capitals. A variable, for tests on a file system that keeps case.
var ignoresCase = func(repo *os.Root) (bool, error) {
	name := ".anfra-case-" + strconv.FormatInt(rand.Int64(), 36) //nolint:gosec // G404: a unique name, not a secret
	f, err := repo.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false, err
	}
	_ = f.Close()
	defer func() { _ = repo.Remove(name) }()
	_, err = repo.Lstat(strings.ToUpper(name))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// checkCase refuses changes a folder whose names ignore case can't hold: two
// files written whose paths differ only in case, a file written onto one
// spelled otherwise that stays, and a folder spelled otherwise than on disk.
// The last would keep the folder's old spelling, which the next publish would
// send back as a rename. A rename that only changes a file's case passes: the
// old name is deleted first.
func checkCase(repo *os.Root, changes []Change) error {
	deleted := map[string]bool{}
	for _, c := range changes {
		if c.Delete {
			deleted[c.Path] = true
		}
	}
	written := map[string]string{} // by path in lower case
	names := map[string][]string{} // each folder's entries, read once
	for _, c := range changes {
		if c.Delete {
			continue
		}
		key := strings.ToLower(c.Path)
		if other, ok := written[key]; ok {
			return &UnsafePathError{c.Path, fmt.Sprintf("the pull also writes %q, which differs from it only in case, and this folder's file names ignore case, so it can't hold both", other)}
		}
		written[key] = c.Path
		onDisk, err := spelled(repo, names, c.Path)
		if err != nil {
			return err
		}
		if onDisk == "" || onDisk == c.Path {
			continue
		}
		if dir, diskDir := path.Dir(c.Path), path.Dir(onDisk); dir != diskDir {
			return &UnsafePathError{c.Path, fmt.Sprintf("the folder %s is spelled %s here, and this folder's file names ignore case: rename it to %s by hand, then pull again", dir, diskDir, dir)}
		}
		if !deleted[onDisk] {
			return &UnsafePathError{c.Path, fmt.Sprintf("%q is here, and this folder's file names ignore case, so it can't hold both", onDisk)}
		}
	}
	return nil
}

// spelled is p as the folder spells it, part by part, as far as it exists: ""
// when nothing of it does. names caches each folder's entries.
func spelled(repo *os.Root, names map[string][]string, p string) (string, error) {
	dir := "."
	var out []string
	for _, part := range strings.Split(p, "/") {
		entries, ok := names[dir]
		if !ok {
			f, err := repo.Open(filepath.FromSlash(dir))
			if errors.Is(err, fs.ErrNotExist) {
				break
			}
			if err != nil {
				return "", err
			}
			entries, err = f.Readdirnames(-1)
			_ = f.Close()
			if err != nil {
				return "", err
			}
			names[dir] = entries
		}
		found := ""
		for _, e := range entries {
			if e == part {
				found = e
				break
			}
			if found == "" && strings.EqualFold(e, part) {
				found = e
			}
		}
		if found == "" {
			break
		}
		out = append(out, found)
		dir = path.Join(dir, found)
	}
	if len(out) == 0 {
		return "", nil
	}
	return path.Join(append(out, strings.Split(p, "/")[len(out):]...)...), nil
}
