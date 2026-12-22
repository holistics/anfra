package templates

import (
	"context"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
)

// Parser is anfra-node's template calls, which Apply reads apps with.
// anfra-node's client is one.
type Parser interface {
	AppExtract(ctx context.Context, html string) (anfranode.AppExtractResult, error)
	AQLFragmentReferences(ctx context.Context, req anfranode.AQLFragmentRequest) (anfranode.AQLReferencesResult, error)
}

// Datasets reads AQL in the user's repo, for Apply to check field targets.
type Datasets interface {
	// Field reads expr, AQL text, as a field of dataset: its Kind and Type.
	// An error says why it is not one.
	Field(ctx context.Context, dataset, expr string) (Field, error)
}

// Mapper installs templates into one user's repo: it reads apps with Parser,
// and checks field targets in the repo's Datasets. Both are needed only for
// apps installed alone from a template that ships modeling.
type Mapper struct {
	Parser   Parser
	Datasets Datasets
	// UseV2Compiler is the repo's aql.compiler.version, as references are
	// scoped by it. Nil is anfra-node's default, v2.
	UseV2Compiler *bool
}

// Changeset is what an install adds to a repo. Applying it is the caller's.
type Changeset struct {
	// Files are the files to write, by slash-separated path in the repo.
	Files map[string][]byte
	// DataSources are the data sources to add, in order of name.
	DataSources []DataSource
	// Target is where the install goes.
	Target Target
	// Install is the record's entry.
	Install Install
}

// Target is where an install goes: its Name, the record's key for it, and
// the Folder its apps go in.
type Target struct {
	Name   string
	Folder string
}

// Apply installs parts of t at target with mapping, and writes nothing.
// Modeling and data are copied byte for byte at their template paths, with
// the data source they need, which must be DuckDB on a file of t under
// example-data/, opened read-only with no access outside it. Apps go under
// the target's folder, each marked with an anfra-template meta naming the
// install and its file in the template. Apps installed alone
// from a template that ships modeling are mapped: their dataset handles,
// fields and literals are rewritten to the user's, their anfra-datasets meta
// lists the user's datasets the handles became, every target is checked, and
// the record keeps the part of mapping they used. The apps of a template
// without modeling list mapping's Listed datasets, when it has any. Otherwise
// apps are copied as they are, and the mapping is ignored.
// The same template, parts, mapping and target always give the same bytes.
func (m Mapper) Apply(ctx context.Context, t Template, parts Parts, mapping Mapping, target Target) (Changeset, error) {
	return m.apply(ctx, t, parts, mapping, target, true)
}

// Replay is the install Apply gave with a mapping it recorded, without
// checking the targets in the user's repo: a modeling change since may have
// broken them, and a re-map is how the user mends that.
func (m Mapper) Replay(ctx context.Context, t Template, parts Parts, mapping Mapping, target Target) (Changeset, error) {
	return m.apply(ctx, t, parts, mapping, target, false)
}

func (m Mapper) apply(ctx context.Context, t Template, parts Parts, mapping Mapping, target Target, check bool) (Changeset, error) {
	shipped := t.Shipped()
	if err := parts.Check(shipped); err != nil {
		return Changeset{}, err
	}
	apps := slices.Compact(slices.Sorted(slices.Values(parts.Apps)))
	mapped := !parts.Modeling && shipped.Modeling
	if !mapped {
		mapping = Mapping{Listed: listed(shipped, mapping)}
	}

	cs := Changeset{Files: map[string][]byte{}, Target: target}
	ids := map[string]InstalledFile{}
	content := func(a string) []byte { return t.Files[appsDir+a] }
	if len(mapping.Listed) > 0 {
		content = func(a string) []byte { return listDatasets(t.Files[appsDir+a], mapping.Listed) }
	}
	if mapped {
		rewritten, applied, err := m.mapApps(ctx, t, apps, mapping, check)
		if err != nil {
			return Changeset{}, err
		}
		mapping = applied
		content = func(a string) []byte { return rewritten[a] }
	}
	for _, a := range apps {
		p := path.Join(target.Folder, a)
		cs.Files[p] = markApp(content(a), Marker(target.Name, appsDir+a))
		ids[p] = InstalledFile{App: appsDir + a}
	}
	for p, content := range t.Files {
		if parts.Modeling && modeling(p) || parts.Data && data(p) && p != DataSourcesFile {
			cs.Files[p] = content
		}
	}
	if parts.Data && t.Files[DataSourcesFile] != nil {
		sources, err := ParseDataSources(t.Files[DataSourcesFile])
		if err != nil {
			return Changeset{}, fmt.Errorf("the template's %s: %w", DataSourcesFile, err)
		}
		var problems []string
		for _, ds := range sources {
			problems = append(problems, dataSourceProblems(t, ds)...)
		}
		if len(problems) > 0 {
			return Changeset{}, fmt.Errorf("the template's %s can't be added to your repo: %s", DataSourcesFile, strings.Join(problems, "; "))
		}
		cs.DataSources = sources
	}
	for p := range cs.Files {
		switch {
		case modeling(p):
			ids[p] = InstalledFile{Objects: declared(cs.Files[p])}
		case data(p):
			ids[p] = InstalledFile{DataSource: dataSourceOf(cs.DataSources, p)}
		}
	}

	cs.Install = Install{
		Template: t.ID,
		Version:  t.Version,
		Commit:   t.Commit,
		Parts:    Parts{Apps: apps, Modeling: parts.Modeling, Data: parts.Data},
		Mapping:  mapping,
		Files:    map[string]InstalledFile{},
	}
	for _, p := range slices.Sorted(maps.Keys(cs.Files)) {
		f := ids[p]
		f.Hash = Hash(cs.Files[p])
		cs.Install.Files[p] = f
	}
	return cs, nil
}

// listed is the datasets mapping lists for the apps of a template that
// ships shipped: none for one with modeling, whose apps list their own. An
// empty list, a pick of none, stays empty rather than nil.
func listed(shipped Parts, mapping Mapping) DatasetList {
	if shipped.Modeling || mapping.Listed == nil {
		return nil
	}
	picked := slices.Clone(mapping.Listed)
	slices.Sort(picked)
	return slices.Compact(picked)
}

// Marker is what an app's anfra-template meta says: the install's name and
// the app's file in the template, ecommerce-overview/apps/overview.html.
func Marker(install, file string) string {
	return install + "/" + file
}

// dataSourceOf is the name of the data source of sources whose
// connection.path is the data file p, or "".
func dataSourceOf(sources []DataSource, p string) string {
	for _, ds := range sources {
		if dataSourcePath(ds) == p {
			return ds.Name
		}
	}
	return ""
}
