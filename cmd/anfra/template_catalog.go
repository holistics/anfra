package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/holistics/anfra/internal/app"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/query"
	"github.com/holistics/anfra/internal/repoconfig"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/templates"
)

// valuesRead is how many of a field's most common values the mapper reads.
const valuesRead = 50

// repoCatalog is the repo's datasets as the template mapper reads them,
// through the repo's own commands: show for its datasets, query compile for
// a target's kind and type, and query for a field's values.
type repoCatalog struct {
	h  hostContext
	cc command.CommandContext
	// datasets are show's, read once.
	datasets []templates.CatalogDataset
	closers  []func()
}

// withTemplateMapper runs fn with a mapper of the repo in the current
// directory: anfra-node reads the apps and the repo, and canal-query, started
// when the mapper first reads values, runs the repo's queries.
func withTemplateMapper(ctx context.Context, fn func(context.Context, templates.Mapper, templates.Catalog) error) error {
	return withRepo(ctx, false, func(ctx context.Context, h hostContext) error {
		node := anfranode.New(h.cfg)
		if err := startSidecar(ctx, anfranode.Name, node.Start); err != nil {
			return err
		}
		defer node.Close(ctx)
		c := &repoCatalog{h: h, cc: h.commandContext(command.Clients{Node: node.Client()})}
		defer c.close()
		v2, err := repoconfig.UseV2Compiler(c.cc)
		if err != nil {
			return err
		}
		return fn(ctx, templates.Mapper{Parser: node.Client(), Datasets: c, UseV2Compiler: &v2}, c)
	})
}

func (c *repoCatalog) close() {
	for _, closeIt := range slices.Backward(c.closers) {
		closeIt()
	}
}

// op runs the repo's command name with args, and reads its answer into out.
func (c *repoCatalog) op(ctx context.Context, name string, args map[string]any, out any) error {
	input, err := jsonkit.Marshal(args)
	if err != nil {
		return err
	}
	res, err := app.Invoke(ctx, c.cc, name, input)
	if err != nil {
		return err
	}
	body, err := jsonkit.Marshal(res)
	if err != nil {
		return err
	}
	return jsonkit.Unmarshal(body, out)
}

// List is the repo's datasets, with their fields and metrics as AQL names
// them. Hidden ones and parameters are left out: they aren't for mapping.
func (c *repoCatalog) List(ctx context.Context) ([]templates.CatalogDataset, error) {
	if c.datasets != nil {
		return c.datasets, nil
	}
	var shown anfranode.ShowResult
	if err := c.op(ctx, "show", map[string]any{}, &shown); err != nil {
		return nil, err
	}
	c.datasets = []templates.CatalogDataset{}
	if shown.Object.Repo == nil {
		return c.datasets, nil
	}
	for _, d := range shown.Object.Repo.Datasets {
		ds := templates.CatalogDataset{Name: d.Fqn, Label: d.Label}
		add := func(name string, f anfranode.ShowField) {
			kind := templates.Dimension
			switch f.Role {
			case "param":
				return
			case "measure", "metric":
				kind = templates.Metric
			}
			if f.Hidden {
				return
			}
			ds.Fields = append(ds.Fields, templates.CatalogField{
				Name: name, Label: f.Label, Kind: kind, Type: f.Type, Description: f.Description, Definition: f.Definition,
			})
		}
		for _, m := range d.Models {
			for _, f := range m.Fields {
				add(m.Fqn+"."+f.Name, f)
			}
		}
		for _, f := range d.Metrics {
			add(f.Name, f)
		}
		c.datasets = append(c.datasets, ds)
	}
	return c.datasets, nil
}

// Field reads expr as a field of dataset: a field or metric of it by name,
// else an expression, compiled as a measure, else as a dimension (a date
// truncation of one). A dimension expression beyond that doesn't read: an
// explore's dimensions take only a dimension.
func (c *repoCatalog) Field(ctx context.Context, dataset, expr string) (templates.Field, error) {
	datasets, err := c.List(ctx)
	if err != nil {
		return templates.Field{}, err
	}
	if i := slices.IndexFunc(datasets, func(d templates.CatalogDataset) bool { return d.Name == dataset }); i >= 0 {
		for _, f := range datasets[i].Fields {
			if f.Name == expr {
				return templates.Field{Kind: f.Kind, Type: f.Type}, nil
			}
		}
	}
	var measureErr error
	for _, block := range []string{"measures", "dimensions"} {
		var compiled struct {
			Columns []struct {
				IsMeasure    bool   `json:"isMeasure"`
				SemanticType string `json:"semantic_type"`
			} `json:"columns"`
		}
		err := c.op(ctx, "query.compile", map[string]any{"dataset": dataset, "query": "explore { " + block + " { f: " + expr + " } }"}, &compiled)
		if err == nil && len(compiled.Columns) == 1 {
			kind := templates.Dimension
			if compiled.Columns[0].IsMeasure {
				kind = templates.Metric
			}
			return templates.Field{Kind: kind, Type: compiled.Columns[0].SemanticType}, nil
		}
		if measureErr == nil {
			measureErr = err
		}
	}
	return templates.Field{}, compileFailure(dataset, measureErr)
}

// compileFailure is why AQL didn't compile in dataset, as the mapper says it
// within its own message: the compiler's words alone.
func compileFailure(dataset string, err error) error {
	e := apperr.From(err)
	if e.Code != query.QueryInvalid.Code() {
		return err
	}
	msg := strings.TrimPrefix(e.Message, fmt.Sprintf("compile AQL for dataset %q: ", dataset))
	return errors.New(strings.TrimSuffix(strings.TrimSpace(msg), "."))
}

// Values are field's most common values in dataset, most common first.
func (c *repoCatalog) Values(ctx context.Context, dataset, field string) ([]string, error) {
	if c.cc.Clients.CanalQuery == nil {
		canal := canalquery.New(c.h.cfg)
		if err := startSidecar(ctx, canalquery.Name, canal.Start); err != nil {
			return nil, err
		}
		c.closers = append(c.closers, func() { canal.Close(ctx) })
		c.cc.Clients.CanalQuery = canal.Client()
	}
	var res struct {
		Result struct {
			Records [][]*string `json:"records"`
		} `json:"result"`
	}
	err := c.op(ctx, "query", map[string]any{
		"dataset": dataset,
		"query":   "explore { dimensions { v: " + field + " } measures { n: count(" + field + ") } sorts { n desc } }",
		"input":   map[string]any{"pagination": map[string]any{"pageSize": valuesRead}},
	}, &res)
	if err != nil {
		return nil, err
	}
	values := []string{}
	for _, r := range res.Result.Records {
		if len(r) > 0 && r[0] != nil {
			values = append(values, *r[0])
		}
	}
	return values, nil
}
