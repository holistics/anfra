package templates

import "maps"

// ConfidentScore is the least score a candidate needs to be taken without
// the user, as `anfra template add --yes` takes it. Tuned on the fixture
// repos in testdata/catalogs: every top candidate there that scores this
// much is the right one.
const ConfidentScore = 50

// Unsettled is what a mapping leaves for the user to settle.
type Unsettled struct {
	// Datasets are template datasets with no user dataset.
	Datasets []string `json:"datasets,omitempty"`
	// Fields are fields with no target.
	Fields []string `json:"fields,omitempty"`
	// Values are literals with no value, as "<field>: <literal>".
	Values []string `json:"values,omitempty"`
}

// Empty reports whether nothing is left to settle.
func (u Unsettled) Empty() bool {
	return len(u.Datasets)+len(u.Fields)+len(u.Values) == 0
}

// Complete is given with what it leaves open settled by p where p is
// confident: each template dataset gets its chosen user dataset, each field
// its top candidate when that scores ConfidentScore or more, and each
// literal its match, when its field's target is the one p matched it among.
// What is still open is left to the user, apart from the literals of a field
// with no target, which a plan against the target the user gives matches.
func (p Plan) Complete(given Mapping) (Mapping, Unsettled) {
	m := Mapping{
		Datasets: maps.Clone(given.Datasets),
		Fields:   maps.Clone(given.Fields),
		Values:   map[string]map[string]string{},
	}
	if m.Datasets == nil {
		m.Datasets = map[string]string{}
	}
	if m.Fields == nil {
		m.Fields = map[string]string{}
	}
	for f, values := range given.Values {
		m.Values[f] = maps.Clone(values)
	}
	var left Unsettled
	for _, d := range p.Datasets {
		if _, ok := m.Datasets[d.Dataset]; ok {
			continue
		}
		if d.Chosen == "" {
			left.Datasets = append(left.Datasets, d.Dataset)
			continue
		}
		m.Datasets[d.Dataset] = d.Chosen
	}
	for _, f := range p.Fields {
		if _, ok := m.Fields[f.Field]; !ok {
			if len(f.Candidates) == 0 || f.Candidates[0].Score < ConfidentScore {
				left.Fields = append(left.Fields, f.Field)
				continue
			}
			m.Fields[f.Field] = f.Candidates[0].Target
		}
		for _, v := range f.Values {
			if _, ok := m.Values[f.Field][v.Literal]; ok {
				continue
			}
			if v.Match == "" || m.Fields[f.Field] != f.ValuesOf {
				left.Values = append(left.Values, f.Field+": "+v.Literal)
				continue
			}
			if m.Values[f.Field] == nil {
				m.Values[f.Field] = map[string]string{}
			}
			m.Values[f.Field][v.Literal] = v.Match
		}
	}
	return m, left
}
