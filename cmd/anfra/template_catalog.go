package main

import (
	"context"
	"os"
	"slices"

	"github.com/holistics/anfra/internal/app"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/repoconfig"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/templates"
)

// valuesRead is how many of a field's most common values the mapper reads.
const valuesRead = 50

// templateTools are what add and remove work with in the repo: anfra-node, as
// the mapper's parser and compiler, and the repo's commands, which read its
// catalog and run its queries.
type templateTools struct {
	h       hostContext
	cc      command.CommandContext
	mapper  templates.Mapper
	catalog *repoCatalog
	v2      bool
}

// withTemplateTools runs fn with the tools of the repo in the current
// directory. anfra-node starts now, and canal-query when the catalog first
// reads values.
func withTemplateTools(ctx context.Context, fn func(context.Context, *templateTools) error) error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	return withTemplateToolsAt(ctx, dir, fn)
}

// withTemplateToolsAt is withTemplateTools for the repo at dir.
func withTemplateToolsAt(ctx context.Context, dir string, fn func(context.Context, *templateTools) error) error {
	return withRepoAt(ctx, dir, hostOptions{}, func(ctx context.Context, h hostContext) error {
		node := anfranode.New(h.cfg, h.nodeCfg)
		if err := startSidecar(ctx, anfranode.Name, node.Start); err != nil {
			return err
		}
		defer node.Close(ctx)
		tools := &templateTools{h: h, cc: h.commandContext(command.Clients{Node: node.Client()})}
		tools.mapper = templates.Mapper{Parser: node.Client(), Compiler: node.Client()}
		tools.catalog = &repoCatalog{tools: tools}
		defer tools.catalog.close()
		var err error
		if tools.v2, err = repoconfig.UseV2Compiler(tools.cc); err != nil {
			return err
		}
		return fn(ctx, tools)
	})
}

// op runs the repo's command name with args, and reads its answer into out.
func (t *templateTools) op(ctx context.Context, name string, args map[string]any, out any) error {
	input, err := jsonkit.Marshal(args)
	if err != nil {
		return err
	}
	res, err := app.Invoke(ctx, t.cc, name, input)
	if err != nil {
		return err
	}
	body, err := jsonkit.Marshal(res)
	if err != nil {
		return err
	}
	return jsonkit.Unmarshal(body, out)
}

// repoCatalog is the repo's datasets as the mapper reads them: show for its
// datasets, and query for a field's values.
type repoCatalog struct {
	tools *templateTools
	// datasets are show's, read once, without hidden fields and parameters,
	// and names, every name each dataset's AQL can read, hidden ones too.
	datasets []templates.CatalogDataset
	names    map[string]map[string]bool
	closers  []func()
}

func (c *repoCatalog) close() {
	for _, closeIt := range slices.Backward(c.closers) {
		closeIt()
	}
}

// List is the repo's datasets, with their fields and metrics as AQL names
// them.
func (c *repoCatalog) List(ctx context.Context) ([]templates.CatalogDataset, error) {
	if c.datasets != nil {
		return c.datasets, nil
	}
	var shown anfranode.ShowResult
	if err := c.tools.op(ctx, "show", map[string]any{}, &shown); err != nil {
		return nil, err
	}
	c.datasets, c.names = []templates.CatalogDataset{}, map[string]map[string]bool{}
	if shown.Object.Repo == nil {
		return c.datasets, nil
	}
	for _, d := range shown.Object.Repo.Datasets {
		ds := templates.CatalogDataset{Name: d.Fqn, Label: d.Label}
		names := map[string]bool{}
		add := func(name string, f anfranode.ShowField) {
			names[name] = true
			kind := templates.Dimension
			switch f.Role {
			case "param":
				return
			case "measure", "metric":
				kind = templates.Metric
			}
			if !f.Hidden {
				ds.Fields = append(ds.Fields, templates.CatalogField{Name: name, Label: f.Label, Kind: kind, Type: f.Type})
			}
		}
		for _, m := range d.Models {
			names[m.Fqn] = true
			for _, f := range m.Fields {
				add(m.Fqn+"."+f.Name, f)
			}
		}
		for _, f := range d.Metrics {
			add(f.Name, f)
		}
		c.datasets = append(c.datasets, ds)
		c.names[d.Fqn] = names
	}
	return c.datasets, nil
}

// Names are what AQL on the repo's dataset can name: its models, their
// fields as model.field, and its metrics. nil when it has no such dataset.
func (c *repoCatalog) Names(ctx context.Context, dataset string) (map[string]bool, error) {
	if _, err := c.List(ctx); err != nil {
		return nil, err
	}
	return c.names[dataset], nil
}

// Values are field's most common values in dataset, most common first.
func (c *repoCatalog) Values(ctx context.Context, dataset, field string) ([]string, error) {
	if c.tools.cc.Clients.CanalQuery == nil {
		canal := canalquery.New(c.tools.h.cfg, c.tools.h.canalQueryCfg)
		if err := startSidecar(ctx, canalquery.Name, canal.Start); err != nil {
			return nil, err
		}
		c.closers = append(c.closers, func() { canal.Close(ctx) })
		c.tools.cc.Clients.CanalQuery = canal.Client()
	}
	var res struct {
		Result struct {
			Records [][]*string `json:"records"`
		} `json:"result"`
	}
	err := c.tools.op(ctx, "query", map[string]any{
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
