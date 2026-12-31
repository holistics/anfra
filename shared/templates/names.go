package templates

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/repoformat"
)

// NameKind is what a template's name names.
type NameKind string

const (
	DatasetName NameKind = "dataset"
	ModelName   NameKind = "model"
	FieldName   NameKind = "field"
	ValueName   NameKind = "value"
)

// Name is a name of the template's: a dataset, a model, a field by model.field
// or a bare dataset-level name, or a value compared with Field.
type Name struct {
	Kind  NameKind `json:"kind"`
	Name  string   `json:"name"`
	Field string   `json:"field,omitempty"`
}

// use is where an app uses one of the template's names, in a string of its app
// declaration or template params block that a mapping rewrites.
type use struct {
	Name
	// start and end are the name's bytes in the app's file.
	start, end int
	// in is the string it's in, which is all of it but in AQL.
	in repoformat.Span
	// aql is whether it's written in in's AQL: a field as AQL, a value quoted.
	aql bool
	// control is whether a filter or a date drill names the field, which takes
	// no expression.
	control bool
	// block is whether it's in the template params block, whose fields the app's
	// code writes into its AQL.
	block bool
	line  int
	// datasets are the template datasets it's used in.
	datasets []string
}

// Parser is anfra-node's aql.references, which reads the names an app's
// queries use. anfra-node's client is one.
type Parser interface {
	AQLReferences(ctx context.Context, req anfranode.AQLReferencesRequest) (anfranode.AQLReferencesResult, error)
}

// uses are the names of t's that app, a Data App definition, uses in its app
// declaration and template params block, in order of where they are. It reads
// text and runs nothing.
func (m Mapper) uses(ctx context.Context, t Template, app []byte) ([]use, error) {
	decl, issues := repoformat.ReadAppDeclaration(app)
	if len(issues) > 0 {
		return nil, fmt.Errorf("its app declaration can't be read: line %d: %s", issues[0].Line, issues[0].Message)
	}
	block, issues := repoformat.ReadTemplateParams(app)
	if len(issues) > 0 {
		return nil, fmt.Errorf("its template params block can't be read: line %d: %s", issues[0].Line, issues[0].Message)
	}
	var uses []use
	if decl != nil {
		var err error
		if uses, err = m.declarationUses(ctx, t, app, decl); err != nil {
			return nil, err
		}
	}
	if block != nil {
		uses = append(uses, blockUses(block)...)
	}
	slices.SortStableFunc(uses, func(a, b use) int { return cmp.Compare(a.start, b.start) })
	return uses, nil
}

// script is an app declaration or a template params block: where its values
// are.
type script interface {
	Span(path ...string) (repoformat.Span, bool)
	Line(path ...string) int
}

// whole is the use of name by the whole string at path in s, if there is one.
func whole(s script, name Name, path ...string) (use, bool) {
	span, ok := s.Span(path...)
	if !ok {
		return use{}, false
	}
	return use{Name: name, start: span.Start, end: span.End, in: span, line: s.Line(path...)}, true
}

func (m Mapper) declarationUses(ctx context.Context, t Template, app []byte, d *repoformat.AppDeclaration) ([]use, error) {
	var uses []use
	add := func(name Name, datasets []string, control bool, path ...string) {
		if u, ok := whole(d, name, path...); ok {
			u.datasets, u.control = datasets, control
			uses = append(uses, u)
		}
	}
	datasetOf := func(query string) []string { return []string{d.Queries[query].Dataset} }
	for _, q := range slices.Sorted(maps.Keys(d.Queries)) {
		query := d.Queries[q]
		add(Name{Kind: DatasetName, Name: query.Dataset}, nil, false, "queries", q, "dataset")
		inAQL, err := m.aqlUses(ctx, t, app, d, q)
		if err != nil {
			return nil, err
		}
		uses = append(uses, inAQL...)
	}
	appliesTo := func(to map[string]repoformat.AppliesTo, path ...string) {
		for _, q := range slices.Sorted(maps.Keys(to)) {
			field := Name{Kind: FieldName, Name: to[q].Field}
			add(field, datasetOf(q), true, slices.Concat(path, []string{q})...)
			add(field, datasetOf(q), true, slices.Concat(path, []string{q, "field"})...)
		}
	}
	for _, f := range slices.Sorted(maps.Keys(d.Filters)) {
		filter := d.Filters[f]
		datasets := []string{filter.Dataset}
		add(Name{Kind: DatasetName, Name: filter.Dataset}, nil, false, "filters", f, "dataset")
		add(Name{Kind: FieldName, Name: filter.Field}, datasets, true, "filters", f, "field")
		value := func(path ...string) {
			if span, ok := d.Span(path...); ok {
				add(Name{Kind: ValueName, Name: stringAt(app, span), Field: filter.Field}, datasets, false, path...)
			}
		}
		if filter.Default != nil {
			for i := range filter.Default.Values {
				value("filters", f, "default", "values", strconv.Itoa(i))
			}
		}
		for i := range filter.SuggestedOptions {
			value("filters", f, "suggestedOptions", strconv.Itoa(i), "value")
		}
		appliesTo(filter.AppliesTo, "filters", f, "appliesTo")
	}
	for _, dd := range slices.Sorted(maps.Keys(d.DateDrills)) {
		appliesTo(d.DateDrills[dd].AppliesTo, "dateDrills", dd, "appliesTo")
	}
	return uses, nil
}

// aqlUses are the names query q's AQL uses, as anfra-node reads them with AQL
// v2, which templates are written for.
func (m Mapper) aqlUses(ctx context.Context, t Template, app []byte, d *repoformat.AppDeclaration, q string) ([]use, error) {
	query := d.Queries[q]
	refs, err := m.Parser.AQLReferences(ctx, anfranode.AQLReferencesRequest{AQL: query.AQL, Options: &anfranode.AQLReferencesOptions{UseV2Compiler: true}})
	if err != nil {
		return nil, fmt.Errorf("read the names query %s uses: %w", q, err)
	}
	if len(refs.Problems) > 0 {
		p := refs.Problems[0]
		return nil, fmt.Errorf("the names query %s uses can't all be read, so it can't be mapped: line %d of its AQL: %s", q, p.Line, p.Message)
	}
	if len(refs.Names) == 0 && len(refs.Literals) == 0 {
		return nil, nil
	}
	span, _ := d.Span("queries", q, "aql")
	if !span.Raw {
		return nil, fmt.Errorf("query %s's AQL is in quotes, so its names can't be found in the file. Write it between backticks", q)
	}
	offsets := pageOffsets(app[span.Start:span.End])
	datasets := []string{query.Dataset}
	var uses []use
	add := func(name Name, at anfranode.Span) {
		uses = append(uses, use{
			Name: name, start: span.Start + offsets[at.Start], end: span.Start + offsets[at.End], in: span, aql: true,
			line: d.AQLLine(q, 1+strings.Count(query.AQL[:at.Start], "\n")), datasets: datasets,
		})
	}
	for _, n := range refs.Names {
		switch {
		case n.Model != "":
			add(Name{Kind: FieldName, Name: n.Model + "." + n.Name}, n.Span)
		case slices.Contains(t.Models, n.Name):
			add(Name{Kind: ModelName, Name: n.Name}, n.Span)
		default:
			add(Name{Kind: FieldName, Name: n.Name}, n.Span)
		}
	}
	for _, l := range refs.Literals {
		add(Name{Kind: ValueName, Name: l.Value, Field: l.Field}, l.Span)
	}
	return uses, nil
}

func blockUses(b *repoformat.TemplateParams) []use {
	var uses []use
	datasets := slices.Sorted(maps.Values(b.Datasets))
	add := func(name Name, path ...string) {
		if u, ok := whole(b, name, path...); ok {
			u.block = true
			if name.Kind != DatasetName {
				u.datasets = datasets
			}
			uses = append(uses, u)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(b.Datasets)) {
		add(Name{Kind: DatasetName, Name: b.Datasets[k]}, "datasets", k)
	}
	for _, k := range slices.Sorted(maps.Keys(b.Models)) {
		add(Name{Kind: ModelName, Name: b.Models[k]}, "models", k)
	}
	for _, k := range slices.Sorted(maps.Keys(b.Fields)) {
		add(Name{Kind: FieldName, Name: b.Fields[k]}, "fields", k)
	}
	for _, k := range slices.Sorted(maps.Keys(b.Values)) {
		v := b.Values[k]
		add(Name{Kind: ValueName, Name: v.Value, Field: b.Fields[v.Field]}, "values", k, "value")
	}
	return uses
}

// pageOffsets are where each byte of a raw string's text, as the page reads
// it, is in source, the string in the file, and then the end of source. A
// browser turns each line ending into a line feed, and a NUL into U+FFFD.
func pageOffsets(source []byte) []int {
	offsets := make([]int, 0, len(source)+1)
	for i := 0; i < len(source); i++ {
		switch {
		case source[i] == '\r' && i+1 < len(source) && source[i+1] == '\n':
			offsets = append(offsets, i)
			i++
		case source[i] == 0:
			offsets = append(offsets, i, i, i)
		default:
			offsets = append(offsets, i)
		}
	}
	return append(offsets, len(source))
}

// stringAt is the string at span of app, as the page reads it.
func stringAt(app []byte, span repoformat.Span) string {
	source := app[span.Start:span.End]
	if span.Raw {
		s := strings.ReplaceAll(string(source), "\r\n", "\n")
		return strings.NewReplacer("\r", "\n", "\x00", "\ufffd").Replace(s)
	}
	var s string
	_ = jsonkit.Unmarshal(slices.Concat([]byte(`"`), source, []byte(`"`)), &s)
	return s
}
