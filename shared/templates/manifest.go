package templates

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/holistics/anfra/shared/jsonkit"
)

// manifestFile is the template's manifest, which its author writes.
const manifestFile = "anfra-template.json"

// Manifest is a template's anfra-template.json: only what its author knows.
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

// categories are the gallery's tabs.
var categories = []string{"dashboard", "report", "analysis", "tool"}

// readManifest reads t's manifest, whether it reads at all, and what is
// wrong with it.
func readManifest(t Template) (Manifest, bool, []Finding) {
	content, ok := t.Files[manifestFile]
	if !ok {
		return Manifest{}, false, []Finding{{File: manifestFile, Severity: Error, Message: "the template has no anfra-template.json"}}
	}
	var m Manifest
	if err := jsonkit.UnmarshalReadStrict(bytes.NewReader(content), &m); err != nil {
		return Manifest{}, false, []Finding{{File: manifestFile, Severity: Error, Message: fmt.Sprintf("anfra-template.json isn't valid: %v", err)}}
	}
	var out []Finding
	bad := func(field, msg string) {
		out = append(out, Finding{File: manifestFile, Field: field, Severity: Error, Message: msg})
	}
	if strings.TrimSpace(m.Title) == "" {
		bad("title", "the manifest has no title, which the gallery shows")
	}
	if strings.TrimSpace(m.Description) == "" {
		bad("description", "the manifest has no description, which the gallery shows")
	}
	if !semver.IsValid("v"+m.Version) || strings.ContainsAny(m.Version, "-+") || strings.Count(m.Version, ".") != 2 {
		bad("version", fmt.Sprintf("version %q isn't a release version, such as 1.2.0", m.Version))
	}
	if m.MinAnfraVersion != "" && !semver.IsValid("v"+m.MinAnfraVersion) {
		bad("min_anfra_version", fmt.Sprintf("min_anfra_version %q isn't a version, such as 0.4.0", m.MinAnfraVersion))
	}
	if !slices.Contains(categories, m.Category) {
		bad("category", fmt.Sprintf("category %q isn't one of %s", m.Category, strings.Join(categories, ", ")))
	}
	for _, a := range m.Apps {
		if _, ok := t.Files[a]; !ok || appName(a) == "" {
			bad("apps", fmt.Sprintf("apps lists %s, which isn't an app of the template, an .html file under apps/", a))
		}
	}
	if len(m.Network) > 0 {
		bad("network", "network must be empty. A template that adds an origin would make an Analyst's publish fail, since only an Admin can change apps.allow_origins. Load libraries from jsDelivr, which the SDK allows")
	}
	return m, true, out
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

// ReadTemplate reads the template in dir of fsys: every file under it but its
// own .git, a folder or a file, which a clone of the folder holds. It refuses
// anything else a template can't hold (checkFiles), as untar does, and
// anything but a regular file with one name, so a link can't read a file from
// outside dir.
func ReadTemplate(fsys fs.FS, dir string) (Template, error) {
	t := Template{Files: map[string][]byte{}}
	err := fs.WalkDir(fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(p, dir+"/")
		if dir == "." {
			rel = p
		}
		switch {
		case strings.EqualFold(rel, ".git") && d.IsDir():
			return fs.SkipDir
		case strings.EqualFold(rel, ".git"), d.IsDir():
			return nil
		}
		if err := checkPath(rel); err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("the template's %s isn't a regular file", rel)
		}
		if len(t.Files) == limits.entries {
			return fmt.Errorf("the template holds over %d files", limits.entries)
		}
		t.Files[rel], err = readRegular(fsys, p, limits.file(rel))
		if err != nil {
			return fmt.Errorf("read the template's %s: %w", rel, err)
		}
		return nil
	})
	if err != nil {
		return Template{}, err
	}
	if err := checkFiles(t.Files); err != nil {
		return Template{}, err
	}
	if _, ok := t.Files[manifestFile]; !ok {
		return Template{}, fmt.Errorf("%s has no anfra-template.json, so it isn't a template", dir)
	}
	return t, nil
}

// readRegular is the file at p of fsys, which must be a regular file with one
// name and at most max bytes.
func readRegular(fsys fs.FS, p string, max int) ([]byte, error) {
	f, err := fsys.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("it isn't a regular file")
	}
	n, err := links(f, info)
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, errors.New("it has other names, as a hard link does")
	}
	return readAtMost(f, max)
}

// readAtMost is what r holds, refused once it is over max bytes.
func readAtMost(r io.Reader, max int) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, int64(max)+1))
	if err != nil {
		return nil, err
	}
	if len(b) > max {
		return nil, fmt.Errorf("it is over %d bytes", max)
	}
	return b, nil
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
