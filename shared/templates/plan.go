package templates

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/holistics/anfra/shared/repoformat"
)

// Catalog is the user's datasets as the user reads them, which Plan maps a
// template's apps onto.
type Catalog interface {
	// List is the user's datasets, each with its fields.
	List(ctx context.Context) ([]CatalogDataset, error)
	// Values are field's most common distinct values in dataset, most common
	// first.
	Values(ctx context.Context, dataset, field string) ([]string, error)
}

// CatalogDataset is a user's dataset and its fields.
type CatalogDataset struct {
	Name   string         `json:"name"`
	Label  string         `json:"label"`
	Fields []CatalogField `json:"fields"`
}

// CatalogField is a field of a user's dataset.
type CatalogField struct {
	// Name is how AQL names it in its dataset: model.field, or a bare
	// dataset-level name.
	Name  string    `json:"name"`
	Label string    `json:"label"`
	Kind  FieldKind `json:"kind"`
	Type  string    `json:"type"`
}

// Plan is the mapping Plan recommends, and what the user needs to decide on
// it. It is the shape of `anfra template add --plan --json`.
type Plan struct {
	// Parts are every file of every part the template ships, and whether the
	// selection takes it.
	Parts []PartFile `json:"parts"`
	// Datasets are the template datasets the chosen apps use, in order.
	Datasets []DatasetPlan `json:"datasets"`
	// Fields are the fields the chosen apps use, in order.
	Fields []FieldPlan `json:"fields"`
	// Models are the models the chosen apps name as models, in order.
	Models []ModelPlan `json:"models"`
	// Values are the values the chosen apps compare a field with, in order of
	// field and value.
	Values []ValuePlan `json:"values"`
	// Unmatched are the names with no target, given or recommended.
	Unmatched []Name `json:"unmatched"`
}

// PartFile is a file of a part the template ships.
type PartFile struct {
	// Part is apps, modeling or data.
	Part     string `json:"part"`
	Path     string `json:"path"`
	Size     int    `json:"size"`
	Selected bool   `json:"selected"`
	// Datasets are, for an explorer's app selected, the datasets picked for it.
	Datasets []string `json:"datasets,omitempty"`
}

// DatasetPlan is a template dataset and the user's datasets that could take
// its place.
type DatasetPlan struct {
	Dataset string `json:"dataset"`
	// Fields counts its fields the chosen apps use.
	Fields int `json:"fields"`
	// Candidates are the user's datasets that match any of them, best first.
	Candidates []DatasetCandidate `json:"candidates"`
	// Target is the dataset given, else the top candidate: empty with neither.
	Target string `json:"target,omitempty"`
}

// DatasetCandidate is a user dataset and how many of a template dataset's
// fields match one of its own.
type DatasetCandidate struct {
	Dataset string `json:"dataset"`
	Matched int    `json:"matched"`
}

// FieldPlan is a template field, what the author says of it, and the user's
// fields that could take its place.
type FieldPlan struct {
	// Field is its key: model.field, or a bare dataset-level name.
	Field       string    `json:"field"`
	Kind        FieldKind `json:"kind"`
	Type        string    `json:"type"`
	Label       string    `json:"label,omitempty"`
	Description string    `json:"description,omitempty"`
	Definition  string    `json:"definition,omitempty"`
	Samples     []string  `json:"samples,omitempty"`
	// Datasets are the template datasets the chosen apps use it in.
	Datasets []string `json:"datasets"`
	// Control is whether a filter or a date drill names it: its target must be
	// a field, not an expression.
	Control bool `json:"control"`
	// Candidates are the user's fields whose name or label matches its name,
	// label or a synonym, with its kind and type, best first.
	Candidates []Candidate `json:"candidates"`
	// Choices are the user's fields of its kind and type.
	Choices []string `json:"choices"`
	// Target is the field or expression given, else the top candidate: empty
	// with neither.
	Target string `json:"target,omitempty"`
}

// Candidate is a user field recommended for a template field, and what
// matched.
type Candidate struct {
	Target string `json:"target"`
	Reason string `json:"reason"`
}

// ModelPlan is a template model and the user model recommended for it: the
// one most of its fields' targets are in.
type ModelPlan struct {
	Model string `json:"model"`
	// Fields counts its fields the chosen apps use, and Mapped those with a
	// target in Target.
	Fields int    `json:"fields"`
	Mapped int    `json:"mapped"`
	Target string `json:"target,omitempty"`
}

// ValuePlan is a value the apps compare a field with, and the user's value
// recommended for it, among the values of the field's target.
type ValuePlan struct {
	Field string `json:"field"`
	Value string `json:"value"`
	// Meaning is what the author says the value means.
	Meaning string `json:"meaning,omitempty"`
	// Choices are the most common values of the field's target, read only
	// when it is a field.
	Choices []string `json:"choices"`
	// Target is the value given, else the one choice that differs from it at
	// most by case: empty with neither.
	Target string `json:"target,omitempty"`
}

// Plan recommends a mapping of parts of t onto the user's datasets in
// catalog, with given's targets in place of its own. Only apps installed
// alone from a template that ships modeling are mapped; for any other
// selection the plan lists the parts alone. A value is matched only among the
// values of its field's target, and those are read only for a field and its
// datasets given: a recommendation is never read, since a template's synonyms
// could steer it to any field. One plan reads the values of maxValueReads
// fields at most. The same inputs give the same plan.
func (m Mapper) Plan(ctx context.Context, t Template, parts Parts, catalog Catalog, given Mapping) (Plan, error) {
	shipped := t.Shipped()
	if err := parts.Check(shipped); err != nil {
		return Plan{}, err
	}
	apps := slices.Compact(slices.Sorted(slices.Values(parts.Apps)))
	p := Plan{Parts: partFiles(t, apps, parts), Datasets: []DatasetPlan{}, Fields: []FieldPlan{}, Models: []ModelPlan{}, Values: []ValuePlan{}, Unmatched: []Name{}}
	if parts.Modeling || !shipped.Modeling {
		return p, nil
	}
	used, err := m.appsUse(ctx, t, apps)
	if err != nil {
		return Plan{}, err
	}
	datasets, err := catalog.List(ctx)
	if err != nil {
		return Plan{}, fmt.Errorf("list your datasets: %w", err)
	}
	users := map[string]CatalogDataset{}
	for _, d := range datasets {
		users[d.Name] = d
	}
	for _, d := range slices.Sorted(maps.Keys(given.Datasets)) {
		if _, ok := users[given.Datasets[d]]; !ok {
			return Plan{}, fmt.Errorf("your repo has no dataset %s, given for the template's dataset %s", given.Datasets[d], d)
		}
	}

	for _, key := range slices.Sorted(maps.Keys(used.fields)) {
		f := t.Fields[key]
		p.Fields = append(p.Fields, FieldPlan{
			Field: key, Kind: f.Kind, Type: f.Type, Label: f.Label, Description: f.Description, Definition: f.Definition, Samples: f.Samples,
			Datasets: slices.Sorted(maps.Keys(used.fields[key].datasets)), Control: used.fields[key].control, Candidates: []Candidate{}, Choices: []string{},
		})
	}
	targets := map[string]string{}
	for _, d := range slices.Sorted(maps.Keys(used.datasets)) {
		dp := rankDatasets(t, d, p.Fields, datasets)
		dp.Target = cmp.Or(given.Datasets[d], top(dp.Candidates))
		if dp.Target != "" {
			targets[d] = dp.Target
		} else {
			p.Unmatched = append(p.Unmatched, Name{Kind: DatasetName, Name: d})
		}
		p.Datasets = append(p.Datasets, dp)
	}

	for i, fp := range p.Fields {
		in := targetDatasets(fp.Datasets, targets, users)
		if in != nil {
			p.Fields[i].Candidates = candidates(t, fp.Field, in)
			p.Fields[i].Choices = choices(t.Fields[fp.Field], in[0])
		}
		target, ok := given.Fields[fp.Field]
		if !ok && len(p.Fields[i].Candidates) > 0 {
			target, ok = p.Fields[i].Candidates[0].Target, true
		}
		if ok {
			p.Fields[i].Target = target
		} else {
			p.Unmatched = append(p.Unmatched, Name{Kind: FieldName, Name: fp.Field})
		}
	}

	for _, model := range slices.Sorted(maps.Keys(used.models)) {
		mp := recommendModel(model, p.Fields)
		if target, ok := given.Models[model]; ok {
			mp.Target = target
		}
		if mp.Target == "" {
			p.Unmatched = append(p.Unmatched, Name{Kind: ModelName, Name: model})
		}
		p.Models = append(p.Models, mp)
	}

	values := map[[2]string][]string{}
	for _, v := range slices.SortedFunc(maps.Keys(used.values), func(a, b Name) int {
		return cmp.Or(cmp.Compare(a.Field, b.Field), cmp.Compare(a.Name, b.Name))
	}) {
		vp := ValuePlan{Field: v.Field, Value: v.Name, Meaning: t.Fields[v.Field].Values[v.Name], Choices: []string{}}
		if target, ok := given.Fields[v.Field]; ok && fieldNameRe.MatchString(target) && confirmed(used.valueDatasets(v), given) {
			if in := targetDatasets(used.valueDatasets(v), targets, users); in != nil && slices.ContainsFunc(in[0].Fields, func(f CatalogField) bool { return f.Name == target }) {
				read := [2]string{in[0].Name, target}
				if _, ok := values[read]; !ok && len(values) < maxValueReads {
					if values[read], err = catalog.Values(ctx, in[0].Name, target); err != nil {
						return Plan{}, fmt.Errorf("read the values of %s in your dataset %s: %w", target, in[0].Name, err)
					}
				}
				vp.Choices = values[read]
			}
		}
		vp.Target = given.Values[v.Field][v.Name]
		if vp.Target == "" {
			vp.Target = matchValue(v.Name, vp.Choices)
		}
		if vp.Target == "" {
			p.Unmatched = append(p.Unmatched, Name{Kind: ValueName, Name: v.Name, Field: v.Field})
		}
		p.Values = append(p.Values, vp)
	}
	return p, nil
}

// maxValueReads is how many fields' values one plan reads at most.
const maxValueReads = 20

// confirmed reports whether given maps each of datasets: a plan reads values
// only in the datasets the caller confirms.
func confirmed(datasets []string, given Mapping) bool {
	return !slices.ContainsFunc(datasets, func(d string) bool { _, ok := given.Datasets[d]; return !ok })
}

// appsUse is what the chosen apps of t use, each name once.
type appsUse struct {
	datasets map[string]bool
	models   map[string]bool
	fields   map[string]fieldUse
	// values are by the value and its field.
	values map[Name]bool
}

type fieldUse struct {
	datasets map[string]bool
	control  bool
}

// valueDatasets are the template datasets v's field is used in.
func (a appsUse) valueDatasets(v Name) []string {
	return slices.Sorted(maps.Keys(a.fields[v.Field].datasets))
}

func (m Mapper) appsUse(ctx context.Context, t Template, apps []string) (appsUse, error) {
	a := appsUse{datasets: map[string]bool{}, models: map[string]bool{}, fields: map[string]fieldUse{}, values: map[Name]bool{}}
	for _, name := range apps {
		file := appsDir + name
		for _, d := range repoformat.AppDatasets(t.Files[file]) {
			a.datasets[d] = true
		}
		uses, err := m.uses(ctx, t, t.Files[file])
		if err != nil {
			return appsUse{}, fmt.Errorf("read %s: %w", file, err)
		}
		for _, u := range uses {
			switch u.Kind {
			case DatasetName:
				a.datasets[u.Name.Name] = true
			case ModelName:
				a.models[u.Name.Name] = true
			case FieldName:
				f, ok := a.fields[u.Name.Name]
				if !ok {
					f.datasets = map[string]bool{}
				}
				for _, d := range u.datasets {
					f.datasets[d] = true
				}
				f.control = f.control || u.control
				a.fields[u.Name.Name] = f
			case ValueName:
				a.values[u.Name] = true
			}
		}
	}
	return a, nil
}

// partFiles are the files of each part t ships, selected or not.
func partFiles(t Template, apps []string, parts Parts) []PartFile {
	files := []PartFile{}
	for _, p := range slices.Sorted(maps.Keys(t.Files)) {
		var f PartFile
		switch {
		case appName(p) != "":
			f = PartFile{Part: "apps", Selected: slices.Contains(apps, appName(p))}
		case modeling(p):
			f = PartFile{Part: "modeling", Selected: parts.Modeling}
		case data(p):
			f = PartFile{Part: "data", Selected: parts.Data}
		default:
			continue
		}
		f.Path, f.Size = p, len(t.Files[p])
		files = append(files, f)
	}
	return files
}

// rankDatasets ranks the user's datasets by how many of the fields the
// template dataset d has match one of theirs.
func rankDatasets(t Template, d string, fields []FieldPlan, users []CatalogDataset) DatasetPlan {
	dp := DatasetPlan{Dataset: d, Candidates: []DatasetCandidate{}}
	var keys []string
	for _, fp := range fields {
		if slices.Contains(fp.Datasets, d) {
			keys = append(keys, fp.Field)
		}
	}
	dp.Fields = len(keys)
	for _, u := range users {
		matched := 0
		for _, key := range keys {
			if len(candidates(t, key, []CatalogDataset{u})) > 0 {
				matched++
			}
		}
		if matched > 0 {
			dp.Candidates = append(dp.Candidates, DatasetCandidate{Dataset: u.Name, Matched: matched})
		}
	}
	slices.SortFunc(dp.Candidates, func(a, b DatasetCandidate) int {
		return cmp.Or(cmp.Compare(b.Matched, a.Matched), cmp.Compare(a.Dataset, b.Dataset))
	})
	return dp
}

func top(cs []DatasetCandidate) string {
	if len(cs) == 0 {
		return ""
	}
	return cs[0].Dataset
}

// targetDatasets are the user's datasets that datasets, template datasets,
// map onto, or nil when one maps onto none.
func targetDatasets(datasets []string, targets map[string]string, users map[string]CatalogDataset) []CatalogDataset {
	var in []CatalogDataset
	for _, d := range datasets {
		u, ok := users[targets[d]]
		if !ok {
			return nil
		}
		if !slices.ContainsFunc(in, func(c CatalogDataset) bool { return c.Name == u.Name }) {
			in = append(in, u)
		}
	}
	return in
}

// candidates are the fields of in[0] that the template field key can map
// onto, best first: those with its kind and type in each of in, whose name or
// label matches its name, label or one of its synonyms.
func candidates(t Template, key string, in []CatalogDataset) []Candidate {
	f, ok := t.Fields[key]
	if !ok {
		return nil
	}
	_, name := splitKey(key)
	phrases := []struct{ text, reason string }{{name, "name"}, {f.Label, "label"}}
	for _, s := range f.Synonyms {
		phrases = append(phrases, struct{ text, reason string }{s, "synonym " + s})
	}
	type ranked struct {
		Candidate
		rank int
	}
	var found []ranked
	for _, u := range in[0].Fields {
		if !sameKindAndType(f, u) || !inEvery(f, u.Name, in[1:]) {
			continue
		}
		_, uName := splitKey(u.Name)
		for rank, p := range phrases {
			if samePhrase(p.text, uName) || samePhrase(p.text, u.Label) {
				found = append(found, ranked{Candidate{Target: u.Name, Reason: p.reason}, rank})
				break
			}
		}
	}
	slices.SortStableFunc(found, func(a, b ranked) int {
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(a.Target, b.Target))
	})
	out := []Candidate{}
	for _, r := range found {
		out = append(out, r.Candidate)
	}
	return out
}

// choices are the fields of u with f's kind and type, in order.
func choices(f Field, u CatalogDataset) []string {
	out := []string{}
	for _, uf := range u.Fields {
		if sameKindAndType(f, uf) {
			out = append(out, uf.Name)
		}
	}
	slices.Sort(out)
	return out
}

func sameKindAndType(f Field, u CatalogField) bool {
	return f.Kind != "" && f.Kind == u.Kind && f.Type == u.Type
}

// inEvery reports whether each of in has the field name, with f's kind and
// type.
func inEvery(f Field, name string, in []CatalogDataset) bool {
	for _, d := range in {
		if !slices.ContainsFunc(d.Fields, func(u CatalogField) bool { return u.Name == name && sameKindAndType(f, u) }) {
			return false
		}
	}
	return true
}

// recommendModel is the plan of model: the user model most of the targets of
// its fields are in, the first by name of those as good.
func recommendModel(model string, fields []FieldPlan) ModelPlan {
	mp := ModelPlan{Model: model}
	counts := map[string]int{}
	for _, fp := range fields {
		if m, _ := splitKey(fp.Field); m != model {
			continue
		}
		mp.Fields++
		if target, _ := splitKey(fp.Target); target != "" && fieldNameRe.MatchString(fp.Target) {
			counts[target]++
		}
	}
	for _, target := range slices.Sorted(maps.Keys(counts)) {
		if counts[target] > mp.Mapped {
			mp.Target, mp.Mapped = target, counts[target]
		}
	}
	return mp
}

// splitKey is a field's model, empty for a dataset-level field, and name.
func splitKey(key string) (model, name string) {
	if m, n, ok := strings.Cut(key, "."); ok {
		return m, n
	}
	return "", key
}

// matchValue is the one of values that differs from value at most by case,
// or "" when there is none, or more than one.
func matchValue(value string, values []string) string {
	if slices.Contains(values, value) {
		return value
	}
	var match string
	for _, v := range values {
		if strings.EqualFold(v, value) {
			if match != "" {
				return ""
			}
			match = v
		}
	}
	return match
}
