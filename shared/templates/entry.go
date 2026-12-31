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
	own, found, err := c.readOwnModeling(ctx, t)
	switch {
	case err != nil:
		return IndexEntry{}, err
	case len(found) > 0:
		return IndexEntry{}, errors.New(found[0].Message)
	case own == nil:
		return IndexEntry{}, errors.New("its data source can't be added to a repo. Run anfra template check on it")
	}
	defer own.close()
	t.Fields, t.Models = own.fields(), own.models()
	e.Models = t.Models
	for i, a := range e.Parts.Apps {
		content := t.Files[a.Path]
		decl, _ := repoformat.ReadAppDeclaration(content)
		block, _ := repoformat.ReadTemplateParams(content)
		e.Parts.Apps[i].Unmappable = decl == nil && block == nil
		uses, err := c.uses(ctx, t, content)
		if err != nil {
			return IndexEntry{}, fmt.Errorf("read %s: %w", a.Path, err)
		}
		for _, u := range uses {
			f, ok := t.Fields[u.Name.Name]
			if u.Kind != FieldName || !ok {
				continue
			}
			e.Fields[u.Name.Name] = f
			for _, d := range u.datasets {
				if slices.Contains(f.Datasets, d) {
					e.Datasets[d] = append(e.Datasets[d], u.Name.Name)
				}
			}
		}
	}
	for key, f := range e.Fields {
		meaning := m.Fields[key]
		f.Description, f.Synonyms, f.Values = meaning.Description, meaning.Synonyms, meaning.Values
		if f.Kind == Dimension && f.Type == "text" && samples != nil {
			values, err := samples(ctx, f.Datasets[0], key)
			if err != nil {
				return IndexEntry{}, fmt.Errorf("read the values of %s: %w", key, err)
			}
			f.Samples = values[:min(len(values), samplesRead)]
		}
		e.Fields[key] = f
	}
	for d, keys := range e.Datasets {
		slices.Sort(keys)
		e.Datasets[d] = slices.Compact(keys)
	}
	return e, nil
}
