package templates

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/holistics/anfra/shared/repoformat"
)

// Repo is what Resolve compares a changeset with: the user's repo, as its
// caller reads it.
type Repo struct {
	// ID is the repo's ID, as anfra-node names it.
	ID string
	// Dir is the repo's folder, which Resolve reads at the changeset's paths
	// and compiles.
	Dir string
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

// Resolve classifies each modeling and data file of cs, and each data source,
// against the repo: new, reused or clash. The apps are left out: they go
// into the install's folder, which the caller refuses when it exists.
//
// A file clashes when the repo has other content at its path, or at its path
// in another case, or when it defines a model or a dataset the repo has
// elsewhere. With no clash, the repo is compiled as it is and with cs's
// modeling laid over it, under its own ID, and Resolve fails unless the
// modeling only adds its own datasets (checkOverlay), and no dataset of the
// repo's already names a data source cs adds (checkSourcesUnclaimed).
func (m Mapper) Resolve(ctx context.Context, cs Changeset, repo Repo) (Resolution, error) {
	var res Resolution
	clashed := false
	for _, p := range slices.Sorted(maps.Keys(cs.Files)) {
		if repoformat.DataApp(p) {
			continue
		}
		r := Resolved{Name: p, Status: New}
		found, err := onDisk(repo.Dir, p)
		if err != nil {
			return Resolution{}, fmt.Errorf("read your repo's %s: %w", p, err)
		}
		switch {
		case found == "":
		case strings.HasPrefix(p, found+"/"):
			r.Status, r.Reason = Clash, "the repo's "+found+" isn't a folder"
		case found != p:
			r.Status, r.Reason = Clash, "the repo has "+found+", the same name in another case or form"
		default:
			same, err := holds(filepath.Join(repo.Dir, filepath.FromSlash(p)), cs.Files[p])
			if err != nil {
				return Resolution{}, fmt.Errorf("read your repo's %s: %w", p, err)
			}
			if same {
				r.Status = Reused
			} else {
				r.Status, r.Reason = Clash, "the repo's "+p+" has other content"
			}
		}
		clashed = clashed || r.Status == Clash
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
		clashed = clashed || r.Status == Clash
		res.DataSources = append(res.DataSources, r)
	}
	addsModeling := slices.ContainsFunc(slices.Collect(maps.Keys(cs.Files)), func(p string) bool { return kindOf(p) == amlFile })
	addsSource := slices.ContainsFunc(res.DataSources, func(r Resolved) bool { return r.Status == New })
	if clashed || !addsModeling && !addsSource {
		return res, nil
	}
	if cs.modeling == nil {
		return Resolution{}, errors.New("the changeset's modeling wasn't checked: resolve the changeset Apply gives")
	}
	return res, m.resolveModeling(ctx, cs, repo, existing, &res)
}

// resolveModeling compiles the repo, B, and the repo with cs's modeling laid
// over it, C, and compares them with cs's modeling alone, A. A model or a
// dataset of A's that B has, at a path that isn't one reused, is a clash.
func (m Mapper) resolveModeling(ctx context.Context, cs Changeset, repo Repo, existing []DataSource, res *Resolution) error {
	a := *cs.modeling
	dialects, err := sourceDialects(existing, cs.DataSources)
	if err != nil {
		return err
	}
	b, err := m.compile(ctx, repo.ID, repo.Dir, dialects)
	if err != nil {
		return err
	}
	if err := checkSourcesUnclaimed(b, existing, cs.DataSources); err != nil {
		return err
	}
	reused := map[string]bool{}
	for _, r := range res.Files {
		reused[r.Name] = r.Status == Reused
	}
	clash := func(kind, name, file, owner string) {
		if owner == "" || owner == file && reused[file] {
			return
		}
		for i := range res.Files {
			if res.Files[i].Name == file && res.Files[i].Status != Clash {
				res.Files[i].Status, res.Files[i].Reason = Clash, "the "+kind+" "+name+" is "+owner+"'s"
			}
		}
	}
	owner := func(name string) (string, string) {
		if d, ok := b.datasets[name]; ok {
			return "dataset", d.Path
		}
		return "model", b.models[name]
	}
	for name, d := range a.datasets {
		kind, file := owner(name)
		clash(kind, name, d.Path, file)
	}
	for name, file := range a.models {
		kind, owned := owner(name)
		clash(kind, name, file, owned)
	}
	if slices.ContainsFunc(res.Files, func(r Resolved) bool { return r.Status == Clash }) {
		return nil
	}

	dir, err := os.MkdirTemp("", "anfra-template-repo-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := copyAML(repo.Dir, dir); err != nil {
		return fmt.Errorf("copy your repo's modeling: %w", err)
	}
	modeling := map[string][]byte{}
	for p, content := range cs.Files {
		if kindOf(p) == amlFile {
			modeling[p] = content
		}
	}
	if err := writeFiles(dir, modeling); err != nil {
		return err
	}
	c, err := m.compile(ctx, repo.ID, dir, dialects)
	if err != nil {
		return err
	}
	return checkOverlay(a, b, c)
}

// checkSourcesUnclaimed fails when a dataset of b, the repo, queries one of
// added, the template's data sources, that existing, the repo's
// data_sources.yml, doesn't set up: the install would point that dataset at
// the template's data.
func checkSourcesUnclaimed(b compiled, existing, added []DataSource) error {
	for _, id := range slices.Sorted(maps.Keys(b.datasets)) {
		d := b.datasets[id]
		for _, dep := range d.RuntimeDeps {
			named := func(ds DataSource) bool { return ds.Name == dep.ID }
			if dep.Kind == "data_source" && slices.ContainsFunc(added, named) && !slices.ContainsFunc(existing, named) {
				return fmt.Errorf("your dataset %s (%s) queries the data source %s, which your %s doesn't set up, and the template's data source has that name: the install would point your dataset at the template's data", id, d.Path, dep.ID, DataSourcesFile)
			}
		}
	}
	return nil
}

// onDisk is what the repo at dir has at p, a slash-separated path, in any
// case or Unicode form, folder by folder: p itself when it's there, else
// another such path, or a file or a link where p has a folder. "" is nothing.
func onDisk(dir, p string) (string, error) {
	segments := strings.Split(p, "/")
	folders := []string{""}
	var found []string
	for i, segment := range segments {
		var next []string
		for _, folder := range folders {
			entries, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(folder)))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return "", err
			}
			for _, e := range entries {
				if sameName(e.Name()) != sameName(segment) {
					continue
				}
				name := path.Join(folder, e.Name())
				switch {
				case i == len(segments)-1 || !e.IsDir():
					found = append(found, name)
				default:
					next = append(next, name)
				}
			}
		}
		folders = next
	}
	switch {
	case slices.Contains(found, p):
		return p, nil
	case len(found) == 0:
		return "", nil
	}
	return found[0], nil
}

// holds reports whether the file at f, a regular one, holds content.
func holds(f string, content []byte) (bool, error) {
	info, err := os.Lstat(f)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(content)) {
		return false, err
	}
	got, err := os.ReadFile(f) //nolint:gosec // G304: the repo's file at a changeset's path
	return bytes.Equal(got, content), err
}

// ReadRepo reads the repo at dir as Resolve compares with it: its
// data_sources.yml, or the committed .example in a clone without it. Its ID
// is the caller's to set.
func ReadRepo(dir string) (Repo, error) {
	r := Repo{Dir: dir}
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
