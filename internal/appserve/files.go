package appserve

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/holistics/anfra/internal/dataapp"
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

func scan(root, rel string) []Entry {
	dirents, _ := os.ReadDir(filepath.Join(root, rel))
	var folders, apps []Entry
	for _, d := range dirents {
		if strings.HasPrefix(d.Name(), ".") {
			continue
		}
		childRel := d.Name()
		if rel != "" {
			childRel = rel + "/" + d.Name()
		}
		switch {
		case d.IsDir():
			// A folder holding no Data Apps, at any depth, is left out of the tree.
			if children := scan(root, childRel); len(children) > 0 {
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
// apps/, with their .html.
func Catalog(repoDir string) []Entry {
	entries := scan(filepath.Join(repoDir, "apps"), "")
	if entries == nil {
		return []Entry{}
	}
	return entries
}

// file serves a file under apps/: a Data App definition, as written, or what it refers to (an
// image, a script). Never run as the API's origin: a page opened from here is sandboxed, so author
// code reaches the API only through a host's bridge.
func (s *Server) file(w http.ResponseWriter, r *http.Request, rel string) {
	file := dataapp.File(s.opts.RepoDir, rel)
	if file == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Security-Policy", "sandbox allow-scripts")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, file) //nolint:gosec // G703: dataapp.File confines it to apps/
}
