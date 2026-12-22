package templates

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/repoformat"
)

// Catalog is the user's datasets as the user reads them, which Plan maps a
// template's apps onto. Field reads the expressions Plan composes.
type Catalog interface {
	Datasets
	// List is the user's datasets, each with its fields.
	List(ctx context.Context) ([]CatalogDataset, error)
	// Values are field's most common distinct values in dataset, most
	// common first.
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
	Name        string    `json:"name"`
	Label       string    `json:"label"`
	Kind        FieldKind `json:"kind"`
	Type        string    `json:"type"`
	Description string    `json:"description"`
	AIContext   string    `json:"ai_context"`
	// Definition is a metric's AQL: sum(orders.amount).
	Definition string `json:"definition"`
}

// Plan is the mapping Plan recommends, for the user to confirm. It is the
// shape of `anfra template add --plan --json`.
type Plan struct {
	// Parts are every file of every part the template ships, and whether the
	// selection takes it.
	Parts []PartFile `json:"parts"`
	// Datasets rank the user's datasets for each template dataset the chosen
	// apps use, best first, in order of template dataset.
	Datasets []DatasetRanking `json:"datasets"`
	// Fields are the fields the chosen apps use, each planned once, in order
	// of key.
	Fields []FieldPlan `json:"fields"`
	// Unmatched are the fields with no candidate.
	Unmatched []string `json:"unmatched"`
	// CheckAfterInstall are the values the chosen apps' filter controls set,
	// which no mapping rewrites: the user checks them after the install.
	CheckAfterInstall []ControlValue `json:"check_after_install"`
}

// PartFile is a file of a part the template ships.
type PartFile struct {
	// Part is apps, modeling or data.
	Part     string `json:"part"`
	Path     string `json:"path"`
	Size     int    `json:"size"`
	Selected bool   `json:"selected"`
	// Datasets are, for an app selected, the datasets it will list in its
	// anfra-datasets meta once installed, so the only ones it can use: the
	// user's its template datasets map onto, or those picked for a template
	// without modeling, or the template's own when installed with modeling.
	Datasets []string `json:"datasets,omitempty"`
}

// DatasetRanking is how the user's datasets cover a template dataset.
type DatasetRanking struct {
	// Dataset is the template dataset.
	Dataset string `json:"dataset"`
	// Fields counts its fields the chosen apps use.
	Fields     int                `json:"fields"`
	Candidates []DatasetCandidate `json:"candidates"`
	// Chosen is the user dataset its fields are planned against: the one
	// the user picked, else the top candidate. Empty when it has none.
	Chosen string `json:"chosen,omitempty"`
}

// DatasetCandidate is a user dataset and how many of a template dataset's
// fields it has a candidate for: "sales: 9 of 11 fields".
type DatasetCandidate struct {
	Dataset string `json:"dataset"`
	Covered int    `json:"covered"`
}

// FieldPlan is a template field and its recommended targets.
type FieldPlan struct {
	// Field is its key: model.field, or a bare dataset-level name.
	Field       string    `json:"field"`
	Kind        FieldKind `json:"kind"`
	Type        string    `json:"type"`
	Description string    `json:"description,omitempty"`
	// Datasets are the template datasets the chosen apps use it in.
	Datasets []string `json:"datasets"`
	// Candidates are the top three, best first: each validates, with the
	// field's kind and type, in every user dataset its template datasets
	// are recommended to map to.
	Candidates []Candidate `json:"candidates"`
	// Values are the literals the apps' AQL compares it with, each matched
	// among the values of ValuesOf.
	Values []ValuePlan `json:"values"`
	// ValuesOf is the target Values are matched among: the one given for
	// the field, else its top candidate. Empty with neither, or no Values.
	ValuesOf string `json:"values_of,omitempty"`
}

// Candidate is a target recommended for a field.
type Candidate struct {
	// Target is AQL: a user field, or an expression composed from the
	// template's definition.
	Target string `json:"target"`
	// Score is from 0 to 100.
	Score  int    `json:"score"`
	Reason string `json:"reason"`
	// composed is whether Target is composed from the template's definition.
	composed bool
}

// ValuePlan is a literal and the user's value recommended for it. An
// unmatched literal has no Match: it is never guessed.
type ValuePlan struct {
	Literal string `json:"literal"`
	Match   string `json:"match,omitempty"`
	Reason  string `json:"reason"`
}

// ControlValue is a value an app's filter control sets on a field.
type ControlValue struct {
	Field string `json:"field"`
	Control
}

// Plan recommends a mapping of parts of t onto the user's datasets in
// catalog. Only apps installed alone from a template that ships modeling
// are mapped; for any other selection the plan lists the parts and nothing
// else. Fields come from the chosen apps only, and are planned against the
// user datasets given, by template dataset, else against the top of each
// ranking. A dataset given for a template dataset the chosen apps don't use
// is ignored. Each literal is matched among the values of its field's given
// target, else its top candidate's. The same inputs give the same plan.
func (m Mapper) Plan(ctx context.Context, t Template, parts Parts, catalog Catalog, given Mapping) (Plan, error) {
	shipped := t.Shipped()
	if err := parts.Check(shipped); err != nil {
		return Plan{}, err
	}
	apps := slices.Compact(slices.Sorted(slices.Values(parts.Apps)))
	p := Plan{
		Parts:             partFiles(t, apps, parts),
		Datasets:          []DatasetRanking{},
		Fields:            []FieldPlan{},
		Unmatched:         []string{},
		CheckAfterInstall: []ControlValue{},
	}
	if parts.Modeling || !shipped.Modeling {
		for i, f := range p.Parts {
			if f.Part == "apps" && f.Selected {
				p.Parts[i].Datasets = listed(shipped, given)
				if parts.Modeling {
					p.Parts[i].Datasets = repoformat.AppDatasets(t.Files[f.Path])
				}
			}
		}
		return p, nil
	}
	refs, err := m.references(ctx, t, apps)
	if err != nil {
		return Plan{}, err
	}
	users, err := catalog.List(ctx)
	if err != nil {
		return Plan{}, fmt.Errorf("list your datasets: %w", err)
	}
	pl := planner{catalog: catalog, datasets: map[string]CatalogDataset{}, values: map[[2]string][]string{}}
	for _, d := range users {
		pl.datasets[d.Name] = d
	}
	for _, d := range refs.datasets {
		if u, ok := given.Datasets[d]; ok {
			if _, ok := pl.datasets[u]; !ok {
				return Plan{}, fmt.Errorf("your repo has no dataset %s, picked for the template dataset %s", u, d)
			}
		}
	}

	for _, key := range slices.Sorted(maps.Keys(refs.literals)) {
		f, ok := t.Fields[key]
		if !ok {
			return Plan{}, fmt.Errorf("the template's index doesn't describe the field %s, which the apps use", key)
		}
		var datasets []string
		for _, d := range f.Datasets {
			if slices.Contains(refs.datasets, d) {
				datasets = append(datasets, d)
			}
		}
		if len(datasets) == 0 {
			return Plan{}, fmt.Errorf("the template's index names none of the chosen apps' datasets for the field %s", key)
		}
		slices.Sort(datasets)
		p.Fields = append(p.Fields, FieldPlan{
			Field: key, Kind: f.Kind, Type: f.Type, Description: f.Description,
			Datasets: slices.Compact(datasets), Candidates: []Candidate{}, Values: []ValuePlan{},
		})
	}

	chosen := map[string]string{}
	for _, d := range refs.datasets {
		r, err := pl.rank(ctx, t, d, p.Fields, refs, slices.Sorted(maps.Keys(pl.datasets)))
		if err != nil {
			return Plan{}, err
		}
		if u, ok := given.Datasets[d]; ok {
			chosen[d] = u
		} else if len(r.Candidates) > 0 {
			chosen[d] = r.Candidates[0].Dataset
		}
		r.Chosen = chosen[d]
		p.Datasets = append(p.Datasets, r)
	}

	mapped := make([][]string, len(p.Fields))
	for i, fp := range p.Fields {
		mapped[i] = mappedDatasets(fp.Datasets, chosen)
		if mapped[i] == nil {
			continue
		}
		cs, err := pl.candidates(ctx, fp.Field, t.Fields[fp.Field], refs.literals[fp.Field], mapped[i])
		if err != nil {
			return Plan{}, err
		}
		p.Fields[i].Candidates = cs
	}
	for i, fp := range p.Fields {
		if mapped[i] == nil || t.Fields[fp.Field].Definition == "" {
			continue
		}
		c, ok, err := m.compose(ctx, pl.catalog, t, fp, p.Fields, mapped[i])
		if err != nil {
			return Plan{}, err
		}
		if ok {
			p.Fields[i].Candidates = best(append(fp.Candidates, c))
		}
	}
	for i, fp := range p.Fields {
		if len(fp.Candidates) == 0 {
			p.Unmatched = append(p.Unmatched, fp.Field)
		}
		literals := refs.literals[fp.Field]
		if len(literals) == 0 {
			continue
		}
		target := given.Fields[fp.Field]
		if target == "" && len(fp.Candidates) > 0 {
			target = fp.Candidates[0].Target
		}
		values, err := pl.targetValues(ctx, mapped[i], target)
		if err != nil {
			return Plan{}, err
		}
		p.Fields[i].ValuesOf = target
		for _, literal := range literals {
			p.Fields[i].Values = append(p.Fields[i].Values, matchValue(literal, t.Fields[fp.Field].Values[literal], values))
		}
	}

	for i, f := range p.Parts {
		if f.Part == "apps" && f.Selected {
			for _, d := range refs.apps[app(f.Path)] {
				if u, ok := chosen[d]; ok {
					p.Parts[i].Datasets = append(p.Parts[i].Datasets, u)
				}
			}
			p.Parts[i].Datasets = slices.Compact(slices.Sorted(slices.Values(p.Parts[i].Datasets)))
		}
	}
	p.CheckAfterInstall = t.Controls(apps)
	return p, nil
}

// Controls are the values the filter controls of apps, by name, set, which
// no mapping rewrites: the user checks them after the install. In order of
// app, field and value.
func (t Template) Controls(apps []string) []ControlValue {
	values := []ControlValue{}
	for _, key := range slices.Sorted(maps.Keys(t.Fields)) {
		for _, c := range t.Fields[key].Controls {
			if slices.Contains(apps, c.App) {
				values = append(values, ControlValue{Field: key, Control: c})
			}
		}
	}
	slices.SortStableFunc(values, func(a, b ControlValue) int {
		return cmp.Or(cmp.Compare(a.App, b.App), cmp.Compare(a.Field, b.Field), cmp.Compare(a.Value, b.Value))
	})
	return values
}

// partFiles are the files of each part t ships, selected or not.
func partFiles(t Template, apps []string, parts Parts) []PartFile {
	files := []PartFile{}
	for _, p := range slices.Sorted(maps.Keys(t.Files)) {
		var f PartFile
		switch {
		case app(p) != "":
			f = PartFile{Part: "apps", Selected: slices.Contains(apps, app(p))}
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

// appReferences are what a template's apps reference: the template datasets
// their handles name, also by app, and each field their fragments use, with
// the literals they compare it with.
type appReferences struct {
	datasets []string
	apps     map[string][]string
	literals map[string][]string
}

func (m Mapper) references(ctx context.Context, t Template, apps []string) (appReferences, error) {
	refs := appReferences{apps: map[string][]string{}, literals: map[string][]string{}}
	for _, a := range apps {
		ex, frags, err := m.read(ctx, appsDir+a, string(t.Files[appsDir+a]))
		if err != nil {
			return appReferences{}, err
		}
		refs.apps[a] = handleDatasets(ex)
		refs.datasets = append(refs.datasets, refs.apps[a]...)
		for _, f := range frags {
			for _, ref := range f.refs.Fields {
				if _, ok := refs.literals[fieldKey(ref)]; !ok {
					refs.literals[fieldKey(ref)] = nil
				}
			}
			for _, lit := range f.refs.Literals {
				refs.literals[lit.Field] = append(refs.literals[lit.Field], lit.Value)
			}
		}
	}
	slices.Sort(refs.datasets)
	refs.datasets = slices.Compact(refs.datasets)
	for key, literals := range refs.literals {
		slices.Sort(literals)
		refs.literals[key] = slices.Compact(literals)
	}
	return refs, nil
}

// mappedDatasets are the user datasets the template datasets are
// recommended to map to, or nil when one has none.
func mappedDatasets(datasets []string, chosen map[string]string) []string {
	var users []string
	for _, d := range datasets {
		u, ok := chosen[d]
		if !ok {
			return nil
		}
		users = append(users, u)
	}
	slices.Sort(users)
	return slices.Compact(users)
}

// planner reads the catalog for one Plan, and keeps the values it read.
type planner struct {
	catalog  Catalog
	datasets map[string]CatalogDataset
	values   map[[2]string][]string
}

func (pl planner) fieldValues(ctx context.Context, dataset, field string) ([]string, error) {
	k := [2]string{dataset, field}
	if v, ok := pl.values[k]; ok {
		return v, nil
	}
	v, err := pl.catalog.Values(ctx, dataset, field)
	if err != nil {
		return nil, fmt.Errorf("read the values of %s in your dataset %s: %w", field, dataset, err)
	}
	pl.values[k] = v
	return v, nil
}

// targetValues are target's values in each of datasets, each once, in the
// order they come. A composed target has none.
func (pl planner) targetValues(ctx context.Context, datasets []string, target string) ([]string, error) {
	var out []string
	for _, d := range datasets {
		if !slices.ContainsFunc(pl.datasets[d].Fields, func(f CatalogField) bool { return f.Name == target }) {
			continue
		}
		values, err := pl.fieldValues(ctx, d, target)
		if err != nil {
			return nil, err
		}
		for _, v := range values {
			if !slices.Contains(out, v) {
				out = append(out, v)
			}
		}
	}
	return out, nil
}

// rank ranks users, the user datasets, by how many of the template dataset
// d's fields each has a candidate for.
func (pl planner) rank(ctx context.Context, t Template, d string, fields []FieldPlan, refs appReferences, users []string) (DatasetRanking, error) {
	r := DatasetRanking{Dataset: d, Candidates: []DatasetCandidate{}}
	total := map[string]int{}
	for _, fp := range fields {
		if !slices.Contains(fp.Datasets, d) {
			continue
		}
		r.Fields++
		for _, u := range users {
			cs, err := pl.candidates(ctx, fp.Field, t.Fields[fp.Field], refs.literals[fp.Field], []string{u})
			if err != nil {
				return DatasetRanking{}, err
			}
			if len(cs) > 0 {
				total[u] += cs[0].Score
				i := slices.IndexFunc(r.Candidates, func(c DatasetCandidate) bool { return c.Dataset == u })
				if i < 0 {
					r.Candidates = append(r.Candidates, DatasetCandidate{Dataset: u})
					i = len(r.Candidates) - 1
				}
				r.Candidates[i].Covered++
			}
		}
	}
	slices.SortFunc(r.Candidates, func(a, b DatasetCandidate) int {
		return cmp.Or(cmp.Compare(b.Covered, a.Covered), cmp.Compare(total[b.Dataset], total[a.Dataset]), cmp.Compare(a.Dataset, b.Dataset))
	})
	return r, nil
}

// candidates are the best fields of the user's that the template field key
// can map to: fields of datasets[0] that read with f's kind and type in each
// of datasets, scored.
func (pl planner) candidates(ctx context.Context, key string, f Field, literals []string, datasets []string) ([]Candidate, error) {
	var cs []Candidate
	for _, u := range pl.datasets[datasets[0]].Fields {
		if !f.accepts(Field{Kind: u.Kind, Type: u.Type}) || !pl.inEvery(u.Name, f, datasets[1:]) {
			continue
		}
		var values []string
		if len(literals) > 0 {
			var err error
			if values, err = pl.fieldValues(ctx, datasets[0], u.Name); err != nil {
				return nil, err
			}
		}
		if c := score(key, f, literals, u, values); c.Score >= minScore {
			cs = append(cs, c)
		}
	}
	return best(cs), nil
}

// inEvery reports whether each of datasets has the field name, with f's
// kind and type.
func (pl planner) inEvery(name string, f Field, datasets []string) bool {
	for _, d := range datasets {
		i := slices.IndexFunc(pl.datasets[d].Fields, func(u CatalogField) bool { return u.Name == name })
		if i < 0 || !f.accepts(Field{Kind: pl.datasets[d].Fields[i].Kind, Type: pl.datasets[d].Fields[i].Type}) {
			return false
		}
	}
	return true
}

// best are the top three candidates, best first: a user's own field before
// a composed one of the same score.
func best(cs []Candidate) []Candidate {
	slices.SortStableFunc(cs, func(a, b Candidate) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmpBool(a.composed, b.composed), cmp.Compare(a.Target, b.Target))
	})
	if cs == nil {
		cs = []Candidate{}
	}
	return cs[:min(len(cs), 3)]
}

func cmpBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// compose is fp's definition in the template, a metric made of other
// metrics, with each part replaced by its top candidate, when every part
// has one and the result reads with fp's kind and type in each of datasets.
func (m Mapper) compose(ctx context.Context, catalog Catalog, t Template, fp FieldPlan, fields []FieldPlan, datasets []string) (Candidate, bool, error) {
	def := t.Fields[fp.Field].Definition
	refs, err := m.Parser.AQLFragmentReferences(ctx, anfranode.AQLFragmentRequest{
		AQL: def, Options: anfranode.AQLReferencesOptions{UseV2Compiler: m.UseV2Compiler},
	})
	if err != nil {
		return Candidate{}, false, fmt.Errorf("read the definition of %s: %w", fp.Field, err)
	}
	if len(refs.Problems) > 0 || len(refs.Fields) == 0 {
		return Candidate{}, false, nil
	}
	var edits []edit
	for _, ref := range refs.Fields {
		key := fieldKey(ref)
		i := slices.IndexFunc(fields, func(f FieldPlan) bool { return f.Field == key })
		if i < 0 || t.Fields[key].Kind != Metric || len(fields[i].Candidates) == 0 {
			return Candidate{}, false, nil
		}
		edits = append(edits, edit{ref.Span, "(" + fields[i].Candidates[0].Target + ")"})
	}
	target := string(splice(def, edits))
	want := t.Fields[fp.Field]
	for _, d := range datasets {
		got, err := catalog.Field(ctx, d, target)
		if err != nil || !want.accepts(got) {
			return Candidate{}, false, nil
		}
	}
	return Candidate{Target: target, Score: composedScore, Reason: "composed from its definition: " + def, composed: true}, true, nil
}
