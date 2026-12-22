package templates

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/holistics/anfra/shared/repoformat"
)

// Repo is what Resolve compares a changeset with: the user's repo, as its
// caller reads it.
type Repo struct {
	// Files are the repo's AML files and its apps' HTML, and its files at a
	// changeset's paths, by slash-separated path.
	Files map[string][]byte
	// DataSources is the repo's data_sources.yml.
	DataSources []byte
}

// Status is how an install's file or data source stands against the repo.
type Status string

const (
	// New: the repo has nothing of its path or names.
	New Status = "new"
	// Reused: the repo has it already, at the same path with the same bytes.
	// It is listed under this install too, and not written.
	Reused Status = "reused"
	// Clash: the repo has it at its path, or a name it declares, with other
	// content. The install is refused.
	Clash Status = "clash"
)

// Resolved is a file or a data source of a changeset, and how it stands.
type Resolved struct {
	// Name is a file's path, or a data source's name.
	Name   string
	Status Status
	// Reason says what a clash clashes with.
	Reason string
}

// Resolution is how a changeset's modeling, data and data sources stand
// against a repo, each in order of name.
type Resolution struct {
	Files       []Resolved
	DataSources []Resolved
}

var declaration = regexp.MustCompile(`(?m)^\s*(Model|Dataset)\s+([A-Za-z_][A-Za-z0-9_]*)`)

// declared are the models and datasets an AML file declares, as "model
// orders", "dataset ecommerce".
func declared(aml []byte) []string {
	var names []string
	for _, m := range declaration.FindAllSubmatch(aml, -1) {
		names = append(names, strings.ToLower(string(m[1]))+" "+string(m[2]))
	}
	return names
}

// Resolve classifies each modeling and data file of cs, and each data source,
// against the repo: new, reused or clash. The apps are left out: they go
// into the install's folder, which the caller refuses when it exists.
func Resolve(cs Changeset, repo Repo) (Resolution, error) {
	owners := map[string]string{}
	for _, p := range slices.Sorted(maps.Keys(repo.Files)) {
		if strings.HasSuffix(p, ".aml") {
			for _, name := range declared(repo.Files[p]) {
				owners[name] = p
			}
		}
	}

	var res Resolution
	for _, p := range slices.Sorted(maps.Keys(cs.Files)) {
		if cs.Install.Files[p].App != "" {
			continue
		}
		r := Resolved{Name: p, Status: New}
		if existing, ok := repo.Files[p]; ok {
			if bytes.Equal(existing, cs.Files[p]) {
				r.Status = Reused
			} else {
				r.Status, r.Reason = Clash, "the repo's "+p+" has other content"
			}
		} else {
			for _, name := range declared(cs.Files[p]) {
				if owner, ok := owners[name]; ok {
					r.Status, r.Reason = Clash, "the "+name+" is "+owner+"'s"
					break
				}
			}
		}
		res.Files = append(res.Files, r)
	}

	existing, err := ParseDataSources(repo.DataSources)
	if err != nil {
		return Resolution{}, fmt.Errorf("read data_sources.yml: %w", err)
	}
	for _, ds := range cs.DataSources {
		r := Resolved{Name: ds.Name, Status: New}
		if i := slices.IndexFunc(existing, func(e DataSource) bool { return e.Name == ds.Name }); i >= 0 {
			if bytes.Equal(existing[i].Entry, ds.Entry) {
				r.Status = Reused
			} else {
				r.Status, r.Reason = Clash, "the repo's data source "+ds.Name+" is set up differently"
			}
		}
		res.DataSources = append(res.DataSources, r)
	}
	return res, nil
}

// Datasets are the names of the datasets the repo's AML declares, in order.
func (r Repo) Datasets() []string {
	var names []string
	for p, content := range r.Files {
		if !strings.HasSuffix(p, ".aml") {
			continue
		}
		for _, name := range declared(content) {
			if d, ok := strings.CutPrefix(name, "dataset "); ok {
				names = append(names, d)
			}
		}
	}
	slices.Sort(names)
	return names
}

// ReadRepo reads the repo at dir as Resolve and Locate compare with it: its
// AML files and the HTML under apps/, outside dot folders and node_modules,
// and its data_sources.yml, or the committed .example in a clone without it.
func ReadRepo(dir string) (Repo, error) {
	r := Repo{Files: map[string][]byte{}}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p != dir && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if path.Ext(rel) != ".aml" && !repoformat.DataApp(rel) {
			return nil
		}
		r.Files[rel], err = os.ReadFile(p) //nolint:gosec // G304: the repo's own AML and apps
		return err
	})
	if err != nil {
		return Repo{}, err
	}
	for _, p := range []string{DataSourcesFile, DataSourcesFile + ".example"} {
		content, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return Repo{}, err
		}
		r.DataSources = content
		break
	}
	return r, nil
}
