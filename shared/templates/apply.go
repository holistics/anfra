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
	// Folder is the install folder: where the apps go, and the record's key
	// for Install.
	Folder string
	// Install is the record's entry.
	Install Install
}

// Apply installs parts of t into folder with mapping, and writes nothing.
// Modeling and data are copied byte for byte at their template paths, with
// the data source they need, which must be DuckDB on a file of t under
// example-data/, opened read-only with no access outside it. Apps go under
// folder. Apps installed alone
// from a template that ships modeling are mapped: their dataset handles,
// fields and literals are rewritten to the user's, and every target is
// checked, and the record keeps the part of mapping they used. Otherwise apps
// are copied as they are, and the mapping is ignored.
// The same template, parts and mapping always give the same bytes.
func (m Mapper) Apply(ctx context.Context, t Template, parts Parts, mapping Mapping, folder string) (Changeset, error) {
	return m.apply(ctx, t, parts, mapping, folder, true)
}

// Replay is the install Apply gave with a mapping it recorded, without
// checking the targets in the user's repo: a modeling change since may have
// broken them, and a re-map is how the user mends that.
func (m Mapper) Replay(ctx context.Context, t Template, parts Parts, mapping Mapping, folder string) (Changeset, error) {
	return m.apply(ctx, t, parts, mapping, folder, false)
}

func (m Mapper) apply(ctx context.Context, t Template, parts Parts, mapping Mapping, folder string, check bool) (Changeset, error) {
	shipped := t.Shipped()
	if err := parts.Check(shipped); err != nil {
		return Changeset{}, err
	}
	apps := slices.Compact(slices.Sorted(slices.Values(parts.Apps)))
	mapped := !parts.Modeling && shipped.Modeling
	if !mapped {
		mapping = Mapping{}
	}

	cs := Changeset{Files: map[string][]byte{}, Folder: folder}
	if mapped {
		rewritten, applied, err := m.mapApps(ctx, t, apps, mapping, check)
		if err != nil {
			return Changeset{}, err
		}
		mapping = applied
		for _, a := range apps {
			cs.Files[path.Join(folder, a)] = rewritten[a]
		}
	} else {
		for _, a := range apps {
			cs.Files[path.Join(folder, a)] = t.Files[appsDir+a]
		}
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

	cs.Install = Install{
		Template: t.ID,
		Version:  t.Version,
		Commit:   t.Commit,
		Parts:    Parts{Apps: apps, Modeling: parts.Modeling, Data: parts.Data},
		Mapping:  mapping,
		Files:    map[string]string{},
	}
	for _, p := range slices.Sorted(maps.Keys(cs.Files)) {
		cs.Install.Files[p] = Hash(cs.Files[p])
	}
	return cs, nil
}
