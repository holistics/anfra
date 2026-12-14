package templates

import (
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/holistics/anfra/shared/jsonkit"
)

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
	// Values are what each literal the AQL compares the field with means.
	Values map[string]string `json:"values,omitempty"`
}

// categories are the gallery's tabs.
var categories = []string{"dashboard", "report", "analysis", "tool"}

// readManifest reads t's manifest, whether it reads at all, and what is
// wrong with it.
func readManifest(t Template) (Manifest, bool, []Finding) {
	content, ok := t.Files[manifestFile]
	if !ok {
		return Manifest{}, false, []Finding{{File: manifestFile, Message: "the template has no manifest.json"}}
	}
	var m Manifest
	if err := jsonkit.UnmarshalReadStrict(bytes.NewReader(content), &m); err != nil {
		return Manifest{}, false, []Finding{{File: manifestFile, Message: fmt.Sprintf("manifest.json isn't valid: %v", err)}}
	}
	var out []Finding
	bad := func(field, msg string) { out = append(out, Finding{File: manifestFile, Field: field, Message: msg}) }
	if strings.TrimSpace(m.Title) == "" {
		bad("title", "the manifest has no title, which the gallery shows")
	}
	if strings.TrimSpace(m.Description) == "" {
		bad("description", "the manifest has no description, which the gallery shows")
	}
	if !semver.IsValid("v"+m.Version) || strings.ContainsAny(m.Version, "-+") {
		bad("version", fmt.Sprintf("version %q isn't a release version, such as 1.2.0", m.Version))
	}
	if m.MinAnfraVersion != "" && !semver.IsValid("v"+m.MinAnfraVersion) {
		bad("min_anfra_version", fmt.Sprintf("min_anfra_version %q isn't a version, such as 0.4.0", m.MinAnfraVersion))
	}
	if !slices.Contains(categories, m.Category) {
		bad("category", fmt.Sprintf("category %q isn't one of %s", m.Category, strings.Join(categories, ", ")))
	}
	for _, a := range m.Apps {
		if _, ok := t.Files[a]; !ok || app(a) == "" {
			bad("apps", fmt.Sprintf("apps lists %s, which isn't an app of the template: an .html file under apps/", a))
		}
	}
	if len(m.Network) > 0 {
		bad("network", "network must be empty: a template that adds an origin would make an Analyst's publish fail, since only an Admin can change apps.allow_origins. Load libraries from jsDelivr, which the SDK allows")
	}
	return m, true, out
}

// ReadTemplate reads the template in dir of fsys: every file under it, but
// those of a template nested in it.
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
