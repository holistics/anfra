package templates

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/repoformat"
)

// Index is index.json, which anfra template index builds for a templates
// repo, and which every gallery, the CLI and cloud read.
type Index struct {
	Templates map[string]IndexEntry `json:"templates"`
}

// IndexEntry is one template of the index: its manifest's keys, its
// releases, its parts, and what its apps use.
type IndexEntry struct {
	Title           string   `json:"title"`
	Description     string   `json:"description"`
	MinAnfraVersion string   `json:"min_anfra_version,omitempty"`
	Category        string   `json:"category"`
	Tags            []string `json:"tags,omitempty"`
	Authors         []Author `json:"authors,omitempty"`
	Apps            []string `json:"apps,omitempty"`
	Network         []string `json:"network,omitempty"`
	// Featured is its rank in featured.json, from 1: 0 when it isn't there.
	Featured int `json:"featured,omitzero"`
	// Latest is the latest release's version.
	Latest string `json:"latest"`
	// UpdatedAt is when the latest release was made, as RFC 3339.
	UpdatedAt string    `json:"updated_at"`
	Releases  []Release `json:"releases"`
	Parts     PartFiles `json:"parts"`
	// Datasets are, per template dataset the apps name, the fields they use
	// from it.
	Datasets map[string][]string `json:"datasets"`
	// Fields are what the apps use, keyed by model.field or a bare
	// dataset-level name.
	Fields map[string]Field `json:"fields"`
}

// Release is a released version: its commit, and the tarball that holds it,
// an asset of its tag's GitHub Release, with its SHA-256.
type Release struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Tarball string `json:"tarball"`
	SHA256  string `json:"sha256"`
}

// PartFiles are the files of each part a template ships, and whether its
// models are portable: none holds raw SQL, so they can be mapped onto
// another warehouse (phase 2).
type PartFiles struct {
	Apps     []AppFile `json:"apps"`
	Modeling []File    `json:"modeling"`
	Data     []File    `json:"data"`
	Portable bool      `json:"portable"`
}

// File is a file of a template and its size in bytes.
type File struct {
	Path string `json:"path"`
	Size int    `json:"size"`
}

// AppFile is an app of a template, its size in bytes, and the template
// datasets its anfra-datasets meta lists: those it may use. An app of a
// template without modeling lists none, and add lists those the user picks.
type AppFile struct {
	Path     string   `json:"path"`
	Size     int      `json:"size"`
	Datasets []string `json:"datasets"`
}

// QueryUse is a query that uses a field: the app and the query's name.
type QueryUse struct {
	App   string `json:"app"`
	Query string `json:"query"`
}

// samplesRead is how many of a text field's values the index keeps.
const samplesRead = 10

// rawSQL is what marks a model as holding SQL: a query model, or an @sql
// block.
var rawSQL = regexp.MustCompile(`type:\s*['"]query['"]|@sql\b`)

// grain is a date truncation right after a field: `| month()`.
var grain = regexp.MustCompile(`^\s*\|\s*(year|quarter|month|week|day|hour|minute)\s*\(`)

// Entry derives what the index says of t from its files, its apps read with
// the parser, and its own stack: everything but its releases and featured
// rank, which are its repo's. Without a Stack, it derives the parts alone.
func (c Checker) Entry(ctx context.Context, t Template) (IndexEntry, error) {
	m, _, findings := readManifest(t)
	if len(findings) > 0 {
		return IndexEntry{}, fmt.Errorf("its %s", findings[0])
	}
	e := IndexEntry{
		Title: m.Title, Description: m.Description, MinAnfraVersion: m.MinAnfraVersion, Category: m.Category,
		Tags: m.Tags, Authors: m.Authors, Apps: m.Apps, Network: m.Network,
		Parts:    PartFiles{Apps: []AppFile{}, Modeling: []File{}, Data: []File{}, Portable: true},
		Datasets: map[string][]string{}, Fields: map[string]Field{},
	}
	for _, p := range slices.Sorted(maps.Keys(t.Files)) {
		f := File{Path: p, Size: len(t.Files[p])}
		switch {
		case app(p) != "":
			e.Parts.Apps = append(e.Parts.Apps, AppFile{Path: p, Size: f.Size, Datasets: append([]string{}, repoformat.AppDatasets(t.Files[p])...)})
		case modeling(p):
			e.Parts.Modeling = append(e.Parts.Modeling, f)
			if rawSQL.Match(t.Files[p]) {
				e.Parts.Portable = false
			}
		case data(p):
			e.Parts.Data = append(e.Parts.Data, f)
		}
	}
	if c.Stack == nil {
		return e, nil
	}
	datasets, err := c.Stack.List(ctx)
	if err != nil {
		return IndexEntry{}, fmt.Errorf("read the template's datasets: %w", err)
	}
	for _, a := range t.Shipped().Apps {
		if err := c.indexApp(ctx, &e, datasets, a, string(t.Files[appsDir+a])); err != nil {
			return IndexEntry{}, fmt.Errorf("read %s%s: %w", appsDir, a, err)
		}
	}
	for key, f := range e.Fields {
		meaning := m.Fields[key]
		f.Description, f.Synonyms, f.Values = meaning.Description, meaning.Synonyms, meaning.Values
		for _, list := range []*[]string{&f.Datasets, &f.Grains, &f.Literals, &f.Apps} {
			*list = slices.Compact(slices.Sorted(slices.Values(*list)))
		}
		if f.Kind == Dimension && f.Type == "text" && len(f.Datasets) > 0 {
			values, err := c.Stack.Values(ctx, f.Datasets[0], key)
			if err != nil {
				return IndexEntry{}, fmt.Errorf("read the values of %s: %w", key, err)
			}
			f.Samples = values[:min(len(values), samplesRead)]
		}
		e.Fields[key] = f
	}
	for d, keys := range e.Datasets {
		e.Datasets[d] = slices.Compact(slices.Sorted(slices.Values(keys)))
	}
	return e, nil
}

// indexApp adds what the app a uses to e: its datasets' fields, each field
// with its grains, literals and controls, and the startup queries that use
// it.
func (c Checker) indexApp(ctx context.Context, e *IndexEntry, datasets []CatalogDataset, a, html string) error {
	r, err := c.readApp(ctx, html)
	if err != nil {
		return err
	}
	var handles []string
	for _, d := range r.ex.Datasets {
		handles = append(handles, d.Value)
	}
	// add is the field key as e has it, with the datasets of this app that
	// have it: false when none does.
	add := func(key string) (Field, bool) {
		f, known := e.Fields[key]
		for _, d := range datasets {
			if !slices.Contains(handles, d.Name) {
				continue
			}
			for _, cf := range d.Fields {
				if cf.Name == key {
					f.Kind, f.Type, f.Label, f.Definition = cf.Kind, cf.Type, cf.Label, strings.TrimSpace(cf.Definition)
					f.Datasets = append(f.Datasets, d.Name)
					known = true
				}
			}
		}
		f.Name = key[strings.LastIndex(key, ".")+1:]
		return f, known
	}
	for _, frag := range r.frags {
		text := frag.Span.Of(html)
		for _, ref := range frag.v2.Fields {
			key := fieldKey(ref)
			f, ok := add(key)
			if !ok {
				continue
			}
			if g := grain.FindStringSubmatch(text[ref.Span.End:]); g != nil {
				f.Grains = append(f.Grains, g[1])
			}
			f.Apps = append(f.Apps, a)
			for _, d := range f.Datasets {
				e.Datasets[d] = append(e.Datasets[d], key)
			}
			e.Fields[key] = f
		}
		for _, lit := range frag.v2.Literals {
			if f, ok := e.Fields[lit.Field]; ok {
				f.Literals = append(f.Literals, lit.Value)
				e.Fields[lit.Field] = f
			}
		}
	}

	decl, err := c.Stack.Declare(ctx, []byte(html))
	if err != nil {
		return err
	}
	for _, app := range decl.Apps {
		queries, _ := app["queries"].(map[string]any)
		for _, name := range slices.Sorted(maps.Keys(queries)) {
			q, _ := queries[name].(map[string]any)
			aql, _ := q["aql"].(string)
			refs, err := c.Parser.AQLReferences(ctx, anfranode.AQLQueryRequest{AQL: aql})
			if err != nil {
				return err
			}
			seen := map[string]bool{}
			for _, ref := range refs.Fields {
				key := fieldKey(ref)
				if f, ok := e.Fields[key]; ok && !seen[key] {
					seen[key] = true
					f.Queries = append(f.Queries, QueryUse{App: a, Query: name})
					e.Fields[key] = f
				}
			}
		}
		filters, _ := app["filters"].(map[string]any)
		for _, name := range slices.Sorted(maps.Keys(filters)) {
			filter, _ := filters[name].(map[string]any)
			field, _ := filter["field"].(string)
			f, ok := e.Fields[strings.TrimSpace(field)]
			if !ok {
				continue
			}
			var values []any
			if def, ok := filter["default"].(map[string]any); ok {
				values, _ = def["values"].([]any)
			}
			options, _ := filter["options"].([]any)
			for _, v := range append(values, options...) {
				f.Controls = append(f.Controls, Control{App: a, Call: "createFilter", Value: fmt.Sprint(v)})
			}
			e.Fields[strings.TrimSpace(field)] = f
		}
	}
	return nil
}
