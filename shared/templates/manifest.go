package templates

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
)

// manifestFile is the template's manifest, which its author writes.
const manifestFile = "manifest.json"

// Manifest is a template's manifest.json: only what its author knows.
type Manifest struct {
	Title           string   `json:"title"`
	Description     string   `json:"description"`
	Version         string   `json:"version"`
	MinAnfraVersion string   `json:"min_anfra_version,omitempty"`
	Category        string   `json:"category"`
	Tags            []string `json:"tags,omitempty"`
	Authors         []Author `json:"authors,omitempty"`
	// Apps are the template's apps, by path within it: the first opens first.
	Apps []string `json:"apps,omitempty"`
	// Fields are the author's meaning of the fields the apps use, keyed by
	// model.field or a bare dataset-level name.
	Fields map[string]Meaning `json:"fields,omitempty"`
	// Network are the origins the apps load from beyond the SDK's own.
	Network []string `json:"network,omitempty"`
}

// Author is a template's author, for credit in the gallery.
type Author struct {
	Name   string `json:"name"`
	GitHub string `json:"github,omitempty"`
}

// Meaning is what an author says a field means.
type Meaning struct {
	Description string   `json:"description,omitempty"`
	Synonyms    []string `json:"synonyms,omitempty"`
	// Values are what each value the apps compare the field with means.
	Values map[string]string `json:"values,omitempty"`
}

// ReadLocalTemplate reads the template in dir, a folder on disk, as an install
// from a folder takes it: its ID is a LocalTemplate, which leaves out where
// the folder is. Nothing outside dir is read.
func ReadLocalTemplate(dir string) (Template, error) {
	id, err := LocalTemplate(dir)
	if err != nil {
		return Template{}, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Template{}, err
	}
	defer root.Close()
	t, err := ReadTemplate(root.FS(), ".")
	if err != nil {
		return Template{}, err
	}
	t.ID = id
	return t, nil
}

// ReadTemplate reads the template in dir of fsys: every regular file under
// it, but those of a template nested in it. A symlink is left out, as a
// release's tarball leaves it out, so nothing outside dir is read.
func ReadTemplate(fsys fs.FS, dir string) (Template, error) {
	t := Template{Files: map[string][]byte{}}
	err := fs.WalkDir(fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != dir && (d.Name() == ".git" || isTemplate(fsys, p)) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		content, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(p, dir+"/")
		if dir == "." {
			rel = p
		}
		t.Files[rel] = content
		return nil
	})
	if err != nil {
		return Template{}, err
	}
	if _, ok := t.Files[manifestFile]; !ok {
		return Template{}, fmt.Errorf("%s has no manifest.json, so it isn't a template", dir)
	}
	return t, nil
}

func isTemplate(fsys fs.FS, dir string) bool {
	_, err := fs.Stat(fsys, path.Join(dir, manifestFile))
	return err == nil
}

// TemplateDirs are the folders of fsys that hold a template, in order.
func TemplateDirs(fsys fs.FS) ([]string, error) {
	var dirs []string
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "node_modules") {
			return fs.SkipDir
		}
		if !d.IsDir() && d.Name() == manifestFile {
			dirs = append(dirs, path.Dir(p))
		}
		return nil
	})
	return dirs, err
}
