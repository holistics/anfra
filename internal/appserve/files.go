package appserve

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/holistics/anfra/internal/dataapp"
	"github.com/holistics/anfra/internal/repofiles"
	"github.com/holistics/anfra/shared/repoformat"
)

// Entry is one node of the Data App tree: a Data App definition, or a folder of them.
type Entry struct {
	Kind     string  `json:"kind"`
	Path     string  `json:"path"`
	Label    string  `json:"label,omitempty"`
	Name     string  `json:"name,omitempty"`
	Children []Entry `json:"children,omitempty"`
	// Datasets, of a Data App, are the datasets it lists (repoformat.AppDatasetList), so the page
	// can tell the reader what's wrong with its list before a query fails. nil when it has no
	// <meta name="anfra-datasets"> at all, which an empty list is not.
	Datasets *[]string `json:"datasets,omitzero"`
}

// appEntry is the tree's node for the definition at rel: its label, as every host gives it
// (repoformat.AppLabel), and the datasets it lists.
func appEntry(root, rel string) Entry {
	raw, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) //nolint:gosec // G304: a file Catalog found under apps/
	entry := Entry{Kind: "app", Path: rel, Label: repoformat.AppLabel(rel, raw)}
	if datasets, listed := repoformat.AppDatasetList(raw); listed {
		if datasets == nil {
			datasets = []string{}
		}
		entry.Datasets = &datasets
	}
	return entry
}

func scan(root, rel string, ignore repoformat.Ignore) []Entry {
	dirents, _ := os.ReadDir(filepath.Join(root, rel))
	var folders, apps []Entry
	for _, d := range dirents {
		childRel := d.Name()
		if rel != "" {
			childRel = rel + "/" + d.Name()
		}
		if !ignore.Folder(repoformat.AppsDir + "/" + childRel) { // every part of it, a file's name too
			continue
		}
		switch {
		case d.IsDir():
			// A folder holding no Data Apps, at any depth, is left out of the tree.
			if children := scan(root, childRel, ignore); len(children) > 0 {
				folders = append(folders, Entry{Kind: "folder", Path: childRel, Name: d.Name(), Children: children})
			}
		case d.Type().IsRegular() && strings.HasSuffix(strings.ToLower(d.Name()), ".html"):
			apps = append(apps, appEntry(root, childRel))
		}
	}
	// Folders first, then Data Apps, each alphabetical (ReadDir sorts), as a file tree reads.
	return append(append([]Entry{}, folders...), apps...)
}

// Catalog is every Data App definition under the repo's apps/, as a tree. Paths are relative to
// apps/, with their .html. ignore is the repo's setting, which leaves out the apps it covers.
func Catalog(repoDir string, ignore repoformat.Ignore) []Entry {
	entries := scan(filepath.Join(repoDir, repoformat.AppsDir), "", ignore)
	if entries == nil {
		return []Entry{}
	}
	return entries
}

// ignore is the repo's ignore setting as it is now. While it can't be read, such as halfway through
// an edit, it's the last one read, so that an ignored app doesn't show up meanwhile: the page says
// what's wrong with the settings (Context.Problems).
func (s *Server) ignore() repoformat.Ignore {
	s.ignored.mu.Lock()
	defer s.ignored.mu.Unlock()
	if now, err := repofiles.ReadIgnore(s.opts.RepoDir); err == nil {
		s.ignored.last = now
	}
	return s.ignored.last
}

// file serves a file under apps/: a Data App definition, as written, or what it refers to (an
// image, a script). Never run as the API's origin: a page opened from here is sandboxed, so author
// code reaches the API only through a host's bridge.
func (s *Server) file(w http.ResponseWriter, r *http.Request, rel string) {
	file := dataapp.File(s.opts.RepoDir, rel, s.ignore())
	if file == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Security-Policy", "sandbox allow-scripts")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, file) //nolint:gosec // G703: dataapp.File confines it to apps/
}
