package templates

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/repoformat"
)

// Removal is what removing an install's modeling and data deletes from a
// repo, and what it keeps.
type Removal struct {
	// Files are the template's modeling and data files to delete, in order.
	Files []string
	// Kept are the template's files the repo still has that stay, each with
	// why, in order.
	Kept []Resolved
}

// Removal works out which of t's modeling and data files can be deleted from
// repo: those it holds at the template's path with the template's bytes, that
// nothing left uses. The modeling goes only as a whole, when the repo without
// it compiles as it does now but for the template's datasets, and no app of
// apps, the repo's apps that stay, lists one of those. A data file goes when
// no dataset left queries the template's data source that reads it.
func (m Mapper) Removal(ctx context.Context, t Template, repo Repo, apps map[string][]byte) (Removal, error) {
	var r Removal
	var modeling, data []string
	for _, p := range slices.Sorted(maps.Keys(t.Files)) {
		kind := kindOf(p)
		if kind != amlFile && kind != duckdbFile {
			continue
		}
		found, err := onDisk(repo.Dir, p)
		if err != nil {
			return Removal{}, fmt.Errorf("read your repo's %s: %w", p, err)
		}
		if found != p {
			continue
		}
		same, err := holds(filepath.Join(repo.Dir, filepath.FromSlash(p)), t.Files[p])
		if err != nil {
			return Removal{}, fmt.Errorf("read your repo's %s: %w", p, err)
		}
		switch {
		case !same:
			r.Kept = append(r.Kept, Resolved{Name: p, Status: Clash, Reason: "it isn't the template's: it was edited since"})
		case kind == amlFile:
			modeling = append(modeling, p)
		default:
			data = append(data, p)
		}
	}
	if len(modeling)+len(data) == 0 {
		return r, nil
	}

	existing, err := ParseDataSources(repo.DataSources)
	if err != nil {
		return Removal{}, fmt.Errorf("read data_sources.yml: %w", err)
	}
	dialects, err := sourceDialects(existing)
	if err != nil {
		return Removal{}, err
	}
	b, err := m.compile(ctx, repo.ID, repo.Dir, dialects)
	if err != nil {
		return Removal{}, err
	}
	left := b
	if len(modeling) > 0 {
		d, err := m.compileWithout(ctx, repo, modeling, dialects)
		if err != nil {
			return Removal{}, err
		}
		if why := modelingInUse(b, d, modeling, apps); why != "" {
			for _, p := range modeling {
				r.Kept = append(r.Kept, Resolved{Name: p, Status: Clash, Reason: why})
			}
		} else {
			r.Files, left = modeling, d
		}
	}

	sources, err := ParseDataSources(t.Files[DataSourcesFile])
	if err != nil {
		return Removal{}, fmt.Errorf("the template's %s: %w", DataSourcesFile, err)
	}
	for _, p := range data {
		if why := dataInUse(left, existing, sources, p); why != "" {
			r.Kept = append(r.Kept, Resolved{Name: p, Status: Clash, Reason: why})
		} else {
			r.Files = append(r.Files, p)
		}
	}
	slices.Sort(r.Files)
	slices.SortFunc(r.Kept, func(a, b Resolved) int { return strings.Compare(a.Name, b.Name) })
	return r, nil
}

// compileWithout compiles a copy of repo's AML without files.
func (m Mapper) compileWithout(ctx context.Context, repo Repo, files []string, dialects map[string]anfranode.CompileDataSource) (compiled, error) {
	dir, err := os.MkdirTemp("", "anfra-template-repo-")
	if err != nil {
		return compiled{}, err
	}
	defer os.RemoveAll(dir)
	if err := copyAML(repo.Dir, dir); err != nil {
		return compiled{}, fmt.Errorf("copy your repo's modeling: %w", err)
	}
	for _, p := range files {
		if err := os.Remove(filepath.Join(dir, filepath.FromSlash(p))); err != nil {
			return compiled{}, err
		}
	}
	return m.compile(ctx, repo.ID, dir, dialects)
}

// modelingInUse says why the modeling files can't go, or "" when they can:
// d, the repo without them, must give b's problems, keep b's other datasets
// as they are, and lose only datasets of files, which no app of apps lists.
func modelingInUse(b, d compiled, files []string, apps map[string][]byte) string {
	if p, ok := firstMissing(d.diagnostics, b.diagnostics); ok {
		return "your repo uses it: without the template's modeling, it would give this problem: " + describe(p)
	}
	if p, ok := firstMissing(b.diagnostics, d.diagnostics); ok {
		return "without the template's modeling, your repo would no longer give this problem, so it changes what your modeling means: " + describe(p)
	}
	var gone []string
	for _, id := range slices.Sorted(maps.Keys(b.datasets)) {
		was := b.datasets[id]
		now, ok := d.datasets[id]
		switch {
		case !ok && !slices.Contains(files, was.Path):
			return fmt.Sprintf("without the template's modeling, your dataset %s (%s) would be gone", id, was.Path)
		case !ok:
			gone = append(gone, id)
		case !reflect.DeepEqual(was, now):
			return fmt.Sprintf("your dataset %s (%s) uses it", id, was.Path)
		}
	}
	for _, app := range slices.Sorted(maps.Keys(apps)) {
		for _, listed := range repoformat.AppDatasets(apps[app]) {
			if slices.Contains(gone, listed) {
				return fmt.Sprintf("%s lists its dataset %s", app, listed)
			}
		}
	}
	return ""
}

// dataInUse says why the data file p can't go, or "" when it can: a data
// source of the repo's that reads it isn't one of the template's, or a dataset
// of left queries a data source that reads it.
func dataInUse(left compiled, existing, sources []DataSource, p string) string {
	for _, ds := range existing {
		if dataSourcePath(ds) == p && !slices.ContainsFunc(sources, func(t DataSource) bool { return t.Name == ds.Name }) {
			return fmt.Sprintf("your data source %s reads it", ds.Name)
		}
	}
	for _, ds := range slices.Concat(existing, sources) {
		if dataSourcePath(ds) != p {
			continue
		}
		for _, id := range slices.Sorted(maps.Keys(left.datasets)) {
			for _, dep := range left.datasets[id].RuntimeDeps {
				if dep.Kind == "data_source" && dep.ID == ds.Name {
					return fmt.Sprintf("the dataset %s (%s) queries its data source %s", id, left.datasets[id].Path, ds.Name)
				}
			}
		}
	}
	return ""
}
