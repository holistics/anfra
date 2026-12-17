package appserve

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/holistics/anfra/shared/httpkit"
	"github.com/holistics/anfra/shared/repoformat"
)

// Entry is one node of the Data App tree: a Data App definition, or a folder of them.
type Entry struct {
	Kind     string  `json:"kind"`
	Path     string  `json:"path"`
	Label    string  `json:"label,omitempty"`
	Name     string  `json:"name,omitempty"`
	Children []Entry `json:"children,omitempty"`
}

// labelOf is what the tree calls a definition, as every host does (repoformat.AppLabel).
func labelOf(root, rel string) string {
	raw, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) //nolint:gosec // G304: a file Catalog found under apps/
	return repoformat.AppLabel(rel, raw)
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
			apps = append(apps, Entry{Kind: "app", Path: childRel, Label: labelOf(root, childRel)})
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

// appFile is the file a path under apps/ names, or "" when it names none: outside apps/, a
// dot-file or under a dot-directory, or not a regular file.
func appFile(repoDir, rel string) string {
	// Resolved, so a repo reached through a symlink (macOS's /var, say) still matches its files.
	apps, err := filepath.EvalSymlinks(filepath.Join(repoDir, "apps"))
	if err != nil {
		return ""
	}
	if apps, err = filepath.Abs(apps); err != nil {
		return ""
	}
	// On Windows, neither belongs in a Data App file's path: it reads \ as a
	// separator, which would get past the dot-file rule below, and : as a file's
	// hidden stream.
	if runtime.GOOS == "windows" && strings.ContainsAny(rel, `\:`) {
		return ""
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "" || strings.HasPrefix(part, ".") {
			return ""
		}
	}
	file, err := filepath.EvalSymlinks(filepath.Join(apps, filepath.FromSlash(rel)))
	if err != nil || !strings.HasPrefix(file, apps+string(os.PathSeparator)) {
		return ""
	}
	// On Windows, again on the file's real name: Windows opens a file by its
	// short name too, which has no dot (SECRET~1 for .secret).
	if runtime.GOOS == "windows" {
		for _, part := range strings.Split(strings.TrimPrefix(file, apps+string(os.PathSeparator)), string(os.PathSeparator)) {
			if strings.HasPrefix(part, ".") {
				return ""
			}
		}
	}
	// Confined above: under apps/, through symlinks too, no dot-entries.
	if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() { //nolint:gosec // G703: confined to apps/
		return ""
	}
	return file
}

// file serves a file under apps/: a Data App definition, as written, or what it refers to (an
// image, a script). Never run as the API's origin: a page opened from here is sandboxed, so author
// code reaches the API only through a host's bridge.
func (s *Server) file(w http.ResponseWriter, r *http.Request, rel string) {
	file := appFile(s.opts.RepoDir, rel)
	if file == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Security-Policy", "sandbox allow-scripts")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, file)
}

// declaration answers what the Data App definition at rel declares.
func (s *Server) declaration(w http.ResponseWriter, r *http.Request, rel string) {
	file := appFile(s.opts.RepoDir, rel)
	if file == "" || !strings.HasSuffix(strings.ToLower(file), ".html") {
		http.NotFound(w, r)
		return
	}
	definition, err := os.ReadFile(file) //nolint:gosec // G304: appFile confines it to apps/
	if err != nil {
		httpkit.WriteError(w, r, fmt.Errorf("read apps/%s: %w", rel, err))
		return
	}
	res, err := s.opts.Declaration(r.Context(), definition)
	if err != nil {
		httpkit.WriteError(w, r, fmt.Errorf("read the declaration of apps/%s: %w", rel, err))
		return
	}
	writeJSON(w, res)
}
