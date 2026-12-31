package templates

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
)

// checkRepoID is what anfra-node calls a template's modeling while its queries
// are checked: not templateRepoID, since each compiles another folder.
const checkRepoID = "anfra-template-check"

// ownModeling is a template's modeling as anfra-node shows it in full, from a
// folder of its own that its queries are checked in.
type ownModeling struct {
	ref      anfranode.RepoRef
	dialects map[string]anfranode.CompileDataSource
	datasets map[string]ownDataset
	close    func()
}

// ownDataset is a dataset of a template's modeling.
type ownDataset struct {
	file       string
	modelNames []string
	// metrics are its dataset-level fields, by name.
	metrics []string
	// fields are its fields as AQL names them, model.field or a bare name, and
	// catalog what its modeling says of each.
	fields  map[string]bool
	catalog map[string]Field
	// names are every name its AQL reads: its models too.
	names map[string]bool
}

// readOwnModeling compiles t's modeling as Apply does (checkTemplateModeling),
// then shows it in full. It answers nil, with a finding when the modeling
// fails the compile, and nil alone when t's data sources don't read or one
// of them is refused, which checkParts reports. With no data source the
// modeling is compiled against none, as Apply would.
func (c Checker) readOwnModeling(ctx context.Context, t Template) (*ownModeling, []Finding, error) {
	sources, err := ParseDataSources(t.Files[DataSourcesFile])
	if err != nil {
		return nil, nil, nil
	}
	for _, ds := range sources {
		if len(dataSourceProblems(t, ds)) > 0 {
			return nil, nil, nil
		}
	}
	if _, err := c.checkTemplateModeling(ctx, t, sources); err != nil {
		var at modelingError
		errors.As(err, &at)
		return nil, []Finding{{File: at.file, Line: at.line, Severity: Error, Message: err.Error()}}, nil
	}
	dialects, err := sourceDialects(sources)
	if err != nil {
		return nil, nil, err
	}
	dir, err := os.MkdirTemp("", "anfra-template-check-")
	if err != nil {
		return nil, nil, err
	}
	own := &ownModeling{ref: anfranode.RepoRef{RepoID: checkRepoID, RepoPath: dir}, dialects: dialects, datasets: map[string]ownDataset{}, close: func() { _ = os.RemoveAll(dir) }}
	files := map[string][]byte{}
	for p, content := range t.Files {
		if kindOf(p) == amlFile {
			files[p] = content
		}
	}
	if err := writeFiles(dir, files); err != nil {
		own.close()
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, compileTimeout)
	defer cancel()
	shown, err := c.Compiler.ShowAML(ctx, anfranode.ShowRequest{RepoRef: own.ref, DataSources: dialects, Detail: anfranode.ShowFull})
	if err == nil && shown.Object.Repo == nil {
		err = fmt.Errorf("anfra-node answered without the repo")
	}
	if err != nil {
		own.close()
		return nil, nil, fmt.Errorf("show the template's modeling: %w", err)
	}
	for _, d := range shown.Object.Repo.Datasets {
		ds := ownDataset{fields: map[string]bool{}, catalog: map[string]Field{}, names: map[string]bool{}}
		if d.Location != nil {
			ds.file = d.Location.File
		}
		add := func(name string, f anfranode.ShowField) {
			ds.names[name] = true
			kind := Dimension
			switch f.Role {
			case "param":
				return
			case "measure", "metric":
				kind = Metric
			}
			ds.fields[name] = true
			ds.catalog[name] = Field{Label: f.Label, Kind: kind, Type: f.Type, Definition: strings.TrimSpace(f.Definition)}
		}
		for _, m := range d.Models {
			ds.modelNames = append(ds.modelNames, m.Fqn)
			ds.names[m.Fqn] = true
			for _, f := range m.Fields {
				add(m.Fqn+"."+f.Name, f)
			}
		}
		for _, f := range d.Metrics {
			ds.metrics = append(ds.metrics, f.Name)
			add(f.Name, f)
		}
		own.datasets[d.Fqn] = ds
	}
	return own, nil, nil
}

// dataSourceReason is why readOwnModeling found t's data sources can't be
// added: the first of their problems.
func dataSourceReason(t Template) string {
	sources, err := ParseDataSources(t.Files[DataSourcesFile])
	if err != nil {
		return fmt.Sprintf("%s can't be read: %v", DataSourcesFile, err)
	}
	for _, ds := range sources {
		if problems := dataSourceProblems(t, ds); len(problems) > 0 {
			return problems[0]
		}
	}
	return "it was refused"
}

// datasetNames are the modeling's datasets, in order.
func (o *ownModeling) datasetNames() []string {
	return slices.Sorted(maps.Keys(o.datasets))
}

// models are every model of the modeling's datasets, in order.
func (o *ownModeling) models() []string {
	var out []string
	for _, ds := range o.datasets {
		out = append(out, ds.modelNames...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// fields are the modeling's fields as the index describes them, without what
// the manifest and the data add: by key, in each dataset that has it.
func (o *ownModeling) fields() map[string]Field {
	out := map[string]Field{}
	for _, d := range o.datasetNames() {
		for key, cf := range o.datasets[d].catalog {
			cf.Datasets = append(slices.Clone(out[key].Datasets), d)
			out[key] = cf
		}
	}
	return out
}

// nameClashes are the dataset-level fields named like a model of the
// modeling, at their lines in t: AQL then reads a bare name as either, and
// add maps it as a model.
func (o *ownModeling) nameClashes(t Template) []Finding {
	models := o.models()
	var out findings
	for _, d := range o.datasetNames() {
		ds := o.datasets[d]
		for _, name := range ds.metrics {
			if slices.Contains(models, name) {
				out.add(Error, ds.file, declLine(t.Files[ds.file], name, "metric", "dimension", "measure"), "the dataset %s has a field %s, and the template has a model %s, so a query can't tell one from the other. Rename one", d, name, name)
			}
		}
	}
	return out
}
