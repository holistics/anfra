package templates

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/holistics/anfra/shared/repoformat"
)

// samplesRead is how many of a text field's values the index keeps.
const samplesRead = 10

// rawSQL is what marks a model as holding SQL: a query model, or an @sql
// block.
var rawSQL = regexp.MustCompile(`type:\s*['"]query['"]|@sql\b`)

// Samples are a field's most common values in a dataset of the template's
// own data, most common first.
type Samples func(ctx context.Context, dataset, field string) ([]string, error)

// Entry is what the index says of t, from its files and its modeling:
// everything but its releases and featured rank, which are its repo's. The
// fields, models, values and datasets its apps use are read from their app
// declarations and template params blocks, never from their code, and samples
// reads some values of each text dimension from the template's data. t must
// pass Check.
func (c Checker) Entry(ctx context.Context, t Template, samples Samples) (IndexEntry, error) {
	m, _, problems := readManifest(t)
	if len(problems) > 0 {
		return IndexEntry{}, errors.New(problems[0].String())
	}
	e := IndexEntry{
		Title: m.Title, Description: m.Description, MinAnfraVersion: m.MinAnfraVersion, Category: m.Category,
		Tags: m.Tags, Authors: m.Authors, Apps: m.Apps, Network: m.Network,
		Parts:    PartFiles{Apps: []AppFile{}, Modeling: []File{}, Data: []File{}, Portable: true},
		Datasets: map[string][]string{}, Fields: map[string]Field{},
	}
	shipped := t.Shipped()
	for _, p := range slices.Sorted(maps.Keys(t.Files)) {
		f := File{Path: p, Size: len(t.Files[p])}
		switch {
		case appName(p) != "":
			e.Parts.Apps = append(e.Parts.Apps, AppFile{Path: p, Size: f.Size, Datasets: repoformat.AppDatasets(t.Files[p])})
		case modeling(p):
			e.Parts.Modeling = append(e.Parts.Modeling, f)
			if rawSQL.Match(t.Files[p]) {
				e.Parts.Portable = false
			}
		case data(p):
			e.Parts.Data = append(e.Parts.Data, f)
		}
	}
	if !shipped.Modeling {
		return e, nil
	}
	for i, a := range e.Parts.Apps {
		content := t.Files[a.Path]
		decl, _ := repoformat.ReadAppDeclaration(content)
		block, _ := repoformat.ReadTemplateParams(content)
		e.Parts.Apps[i].Unmappable = decl == nil && block == nil
	}
	var err error
	if e.Fields, e.Datasets, e.Models, err = c.used(ctx, t, m.Fields, samples, true); err != nil {
		return IndexEntry{}, err
	}
	return e, nil
}

// Describe is what Entry says of the fields t's apps use and of its models,
// for a template no index describes, such as one read from a folder, which
// may be unfinished. An app whose uses can't be read is left out: Plan reads
// the apps an install picks, and refuses one of those. The manifest gives
// the fields their meaning, and need not be ready for a release; when it
// doesn't read, the fields have none, and unread says why.
func (c Checker) Describe(ctx context.Context, t Template) (fields map[string]Field, models []string, unread *Finding, err error) {
	m, ok, problems := readManifest(t)
	if !ok {
		unread = &problems[0]
	}
	fields, _, models, err = c.used(ctx, t, m.Fields, nil, false)
	return fields, models, unread, err
}

// used is each field t's apps use, with its meaning and samples, the fields
// each template dataset gives them, and t's models. strict refuses an app
// whose uses can't be read; otherwise it is left out.
func (c Checker) used(ctx context.Context, t Template, meanings map[string]Meaning, samples Samples, strict bool) (map[string]Field, map[string][]string, []string, error) {
	own, found, err := c.readOwnModeling(ctx, t)
	switch {
	case err != nil:
		return nil, nil, nil, err
	case len(found) > 0:
		return nil, nil, nil, errors.New(found[0].Message)
	case own == nil:
		return nil, nil, nil, fmt.Errorf("its data source can't be added to a repo: %s. Run anfra template check on it", dataSourceReason(t))
	}
	defer own.close()
	t.Fields, t.Models = own.fields(), own.models()
	fields, datasets := map[string]Field{}, map[string][]string{}
	for _, p := range slices.Sorted(maps.Keys(t.Files)) {
		if appName(p) == "" {
			continue
		}
		uses, err := c.uses(ctx, t, t.Files[p])
		if err != nil && !strict {
			continue
		}
		if err != nil {
			return nil, nil, nil, fmt.Errorf("read %s: %w", p, err)
		}
		for _, u := range uses {
			f, ok := t.Fields[u.Name.Name]
			if u.Kind != FieldName || !ok {
				continue
			}
			fields[u.Name.Name] = f
			for _, d := range u.datasets {
				if slices.Contains(f.Datasets, d) {
					datasets[d] = append(datasets[d], u.Name.Name)
				}
			}
		}
	}
	for key, f := range fields {
		meaning := meanings[key]
		f.Description, f.Synonyms, f.Values = meaning.Description, meaning.Synonyms, meaning.Values
		if f.Kind == Dimension && f.Type == "text" && samples != nil {
			values, err := samples(ctx, f.Datasets[0], key)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("read the values of %s: %w", key, err)
			}
			f.Samples = values[:min(len(values), samplesRead)]
		}
		fields[key] = f
	}
	for d, keys := range datasets {
		slices.Sort(keys)
		datasets[d] = slices.Compact(keys)
	}
	return fields, datasets, t.Models, nil
}
