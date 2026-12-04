package workdir

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/holistics/anfra/shared/repoformat"
)

// Tree is a folder's files as a merge sees them: each selected file's path and
// blob id, as git names its content (repoformat.BlobID).
type Tree struct {
	dir   string
	files map[string]string // path → blob id
	byID  map[string]string // blob id → a path holding it
	sizes map[string]int    // path → size in bytes
}

// Read selects the folder's files (Files) and hashes each.
func Read(dir string) (Tree, error) {
	paths, err := Files(dir)
	if err != nil {
		return Tree{}, err
	}
	t := Tree{dir: dir, files: make(map[string]string, len(paths)), byID: make(map[string]string, len(paths)), sizes: make(map[string]int, len(paths))}
	for _, p := range paths {
		content, err := ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
		if err != nil {
			return Tree{}, err
		}
		id := repoformat.BlobID(content)
		t.files[p], t.byID[id], t.sizes[p] = id, p, len(content)
	}
	return t, nil
}

// Without is t without path, as if the folder didn't select it.
func (t Tree) Without(path string) Tree {
	id, ok := t.files[path]
	if !ok {
		return t
	}
	out := Tree{dir: t.dir, files: maps.Clone(t.files), byID: maps.Clone(t.byID), sizes: maps.Clone(t.sizes)}
	delete(out.files, path)
	delete(out.sizes, path)
	if out.byID[id] == path {
		delete(out.byID, id)
		for p, other := range out.files {
			if other == id {
				out.byID[id] = p
				break
			}
		}
	}
	return out
}

// Files is the tree's paths and blob ids. Callers mustn't change it.
func (t Tree) Files() map[string]string { return t.files }

// Paths is the tree's paths, sorted.
func (t Tree) Paths() []string { return slices.Sorted(maps.Keys(t.files)) }

// Size is a file's size in bytes, when it was read.
func (t Tree) Size(path string) int { return t.sizes[path] }

// Has reports whether a file in t holds the content of blob id.
func (t Tree) Has(id string) bool {
	_, ok := t.byID[id]
	return ok
}

// SameText reports whether blob id is the text of t's file at path: the file
// itself, or on Windows (ReadsCRLFAsLF) its text with CRLF line breaks, as an
// org that stores it that way has it (a publish from before publish sent LF, or
// another client's).
func (t Tree) SameText(path, id string) bool {
	mine, ok := t.files[path]
	if !ok {
		return false
	}
	if mine == id || !ReadsCRLFAsLF {
		return mine == id
	}
	content, err := ReadFile(filepath.Join(t.dir, filepath.FromSlash(path)))
	return err == nil && repoformat.BlobID(withCRLF(content)) == id
}

// ReadBlob reads a file's content by blob id, from a path holding it. A file
// changed since Read fails: the merge would otherwise work from content
// other than what it classified.
func (t Tree) ReadBlob(_ context.Context, id string) ([]byte, error) {
	p, ok := t.byID[id]
	if !ok {
		return nil, fmt.Errorf("no file in %s has blob %s", t.dir, id)
	}
	content, err := ReadFile(filepath.Join(t.dir, filepath.FromSlash(p)))
	if err != nil {
		return nil, err
	}
	if repoformat.BlobID(content) != id {
		return nil, fmt.Errorf("%s changed while anfra was reading the folder. Run the command again", p)
	}
	return content, nil
}

// Unselected is those of paths that exist in the folder but aren't among its
// selected files: a symlink, or a file this anfra doesn't publish, such as one
// an older anfra did. A merge would read each as deleted, and the next
// publish would delete it from the org, so callers stop and name them.
func (t Tree) Unselected(paths []string) []string {
	var out []string
	for _, p := range paths {
		if _, ok := t.files[p]; ok {
			continue
		}
		if _, err := os.Lstat(filepath.Join(t.dir, filepath.FromSlash(p))); !errors.Is(err, fs.ErrNotExist) {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}
