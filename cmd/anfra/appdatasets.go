package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/holistics/anfra/internal/app"
	"github.com/holistics/anfra/internal/appdeclaration"
	"github.com/holistics/anfra/internal/appserve"
	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/command"
	querycmd "github.com/holistics/anfra/internal/command/query"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/logkit"
)

// eventAppDeclarationIncomplete is a Data App whose declaration anfra serve
// couldn't read in full, so its datasets may be missing from those served.
var eventAppDeclarationIncomplete = logkit.DefineEvent("serve.app_declaration_incomplete",
	"A Data App's declaration couldn't be read in full, so a server restricted to the Data Apps' datasets "+
		"may leave out datasets it uses.",
	"app", "problem", "line")

// dataAppDatasets are the datasets the repo's Data Apps use, as their
// declarations say: their queries' and their filter controls'. They're all a
// server restricted to using-data-app-datasets lets its callers reach.
type dataAppDatasets struct {
	// datasets are those datasets, as show answers them in full.
	datasets []anfranode.ShowDataset
	// models are the fqns of their models.
	models map[string]bool
	// files are the files that define them and their models, relative to the
	// repo's root.
	files map[string]bool
	// apps is how many Data Apps use one of them.
	apps int
}

// readDataAppDatasets reads each Data App's declaration, with the SDK's
// declaration bundle, against the repo's datasets as show answers them for cc.
// A declaration that stops early is logged, and gives the datasets it declared
// before that: fewer, never more.
func readDataAppDatasets(ctx context.Context, cc command.CommandContext, repoDir string, bundle []byte, logger *slog.Logger) (*dataAppDatasets, error) {
	full, err := showRepo(ctx, cc, `{}`)
	if err != nil {
		return nil, err
	}
	index, err := showRepo(ctx, cc, `{"detail":"index"}`)
	if err != nil {
		return nil, err
	}
	reader, err := appdeclaration.NewReader(bundle) //nolint:contextcheck // it compiles the bundle, which takes no context
	if err != nil {
		return nil, fmt.Errorf("load the SDK's declaration bundle: %w", err)
	}
	var names [][]string // each app's dataset names
	for _, rel := range appPaths(appserve.Catalog(repoDir)) {
		// The path as the repo names it, which the log says.
		path := "apps/" + rel
		definition, err := os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(path))) //nolint:gosec // G304: a file Catalog found under apps/
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		res, err := reader.Read(ctx, definition, full.Datasets)
		if err != nil {
			return nil, fmt.Errorf("read the declaration of %s: %w", path, err)
		}
		for _, p := range res.Problems {
			logger.Warn("Data App's declaration incomplete", logkit.EventKey, eventAppDeclarationIncomplete,
				"app", path, "problem", p.Message, "line", p.Line)
		}
		used, err := datasetsDeclared(res.Apps)
		if err != nil {
			return nil, fmt.Errorf("read the declaration of %s: %w", path, err)
		}
		names = append(names, used)
	}
	return newDataAppDatasets(full, index, names), nil
}

// declarationReader reads a definition's declaration with the SDK's declaration
// bundle, against the repo's datasets as they are at each call. The bundle is
// compiled at the first one.
func declarationReader(cc command.CommandContext, bundle []byte) func(context.Context, []byte) (appdeclaration.Result, error) {
	reader := sync.OnceValues(func() (*appdeclaration.Reader, error) { return appdeclaration.NewReader(bundle) })
	return func(ctx context.Context, definition []byte) (appdeclaration.Result, error) {
		r, err := reader()
		if err != nil {
			return appdeclaration.Result{}, fmt.Errorf("load the SDK's declaration bundle: %w", err)
		}
		repo, err := showRepo(ctx, cc, `{}`)
		if err != nil {
			return appdeclaration.Result{}, err
		}
		return r.Read(ctx, definition, repo.Datasets)
	}
}

// showRepo is show's answer for the whole repo, at the detail input asks for.
func showRepo(ctx context.Context, cc command.CommandContext, input string) (anfranode.ShowRepo, error) {
	out, err := app.Invoke(ctx, cc, "show", []byte(input))
	if err != nil {
		return anfranode.ShowRepo{}, fmt.Errorf("show the repo's datasets: %w", err)
	}
	res, ok := out.(anfranode.ShowResult)
	if !ok || res.Object.Repo == nil {
		return anfranode.ShowRepo{}, fmt.Errorf("show the repo's datasets: answered %T, not the repo", out)
	}
	return *res.Object.Repo, nil
}

// appPaths are the paths of the Data Apps in entries, folders' included,
// relative to apps/.
func appPaths(entries []appserve.Entry) []string {
	var paths []string
	for _, e := range entries {
		if e.Kind == "app" {
			paths = append(paths, e.Path)
		}
		paths = append(paths, appPaths(e.Children)...)
	}
	return paths
}

// datasetsDeclared are the datasets apps name: their queries' and their
// filter controls'.
func datasetsDeclared(apps []map[string]any) ([]string, error) {
	var names []string
	for _, raw := range apps {
		b, err := jsonkit.Marshal(raw)
		if err != nil {
			return nil, err
		}
		var a appdeclaration.App
		if err := jsonkit.Unmarshal(b, &a); err != nil {
			return nil, err
		}
		for _, q := range a.Queries {
			names = append(names, q.Dataset)
		}
		for _, f := range a.Filters {
			if f.Dataset != "" {
				names = append(names, f.Dataset)
			}
		}
	}
	return names, nil
}

// newDataAppDatasets are the datasets of full that apps name, by name or
// fqn, each app's names a list. index gives where their models are defined.
func newDataAppDatasets(full, index anfranode.ShowRepo, apps [][]string) *dataAppDatasets {
	d := &dataAppDatasets{models: map[string]bool{}, files: map[string]bool{}}
	for _, names := range apps {
		used := false
		for _, ds := range full.Datasets {
			if !slices.ContainsFunc(names, func(n string) bool { return n == ds.Name || n == ds.Fqn }) {
				continue
			}
			used = true
			if d.has(ds.Fqn) {
				continue
			}
			d.datasets = append(d.datasets, ds)
			if ds.Location != nil {
				d.files[ds.Location.File] = true
			}
			for _, m := range ds.Models {
				d.models[m.Fqn] = true
			}
		}
		if used {
			d.apps++
		}
	}
	for _, m := range index.Models {
		if d.models[m.Fqn] {
			d.files[m.Location.File] = true
		}
	}
	return d
}

// has reports whether name, a dataset's name or fqn, is one of d's.
func (d *dataAppDatasets) has(name string) bool {
	return slices.ContainsFunc(d.datasets, func(ds anfranode.ShowDataset) bool { return name == ds.Name || name == ds.Fqn })
}

// names are d's datasets' names, in the order the repo has them.
func (d *dataAppDatasets) names() []string {
	names := make([]string, len(d.datasets))
	for i, ds := range d.datasets {
		names[i] = ds.Name
	}
	return names
}

// summary is what the server restricts its callers to, for its startup line:
// the datasets, and how many Data Apps use them.
func (d *dataAppDatasets) summary() string {
	if len(d.datasets) == 0 {
		return "no dataset (no Data App uses one)"
	}
	apps := "Data Apps use"
	if d.apps == 1 {
		apps = "Data App uses"
	}
	return fmt.Sprintf("%s (the datasets %d %s)", strings.Join(d.names(), ", "), d.apps, apps)
}

// checkQuery refuses an AQL query on a dataset that isn't d's. A SQL query
// names none, and the server's governed data permissions refuse it.
func (d *dataAppDatasets) checkQuery(q querycmd.QueryDefinition) error {
	if q.Lang == "sql" || d.has(q.Dataset) {
		return nil
	}
	return datasetNotServed(fmt.Sprintf("No Data App on this server uses dataset %q, so it can't be queried here. "+
		"Query a dataset a Data App uses, which anfra show lists.", q.Dataset))
}

// checkShow refuses to show a dataset that isn't d's. "" is the whole repo,
// which trim cuts down to d's.
func (d *dataAppDatasets) checkShow(fqn string) error {
	if fqn == "" || d.has(fqn) {
		return nil
	}
	return datasetNotServed(fmt.Sprintf("No Data App on this server uses dataset %q, so it can't be shown here. "+
		"Show the whole repo to list the datasets the Data Apps use.", fqn))
}

// checkLineage refuses to trace a target whose parent is neither one of d's
// datasets nor one of their models.
func (d *dataAppDatasets) checkLineage(targets []anfranode.LineageTarget) error {
	for _, t := range targets {
		if !d.has(t.Parent) && !d.models[t.Parent] {
			return datasetNotServed(fmt.Sprintf("No Data App on this server uses %q, so its lineage can't be traced here.", t.Parent))
		}
	}
	return nil
}

// trim is res with only d's datasets, their models, and the problems in the
// files that define them. It has no digests, which cover the whole repo.
func (d *dataAppDatasets) trim(res anfranode.ShowResult) anfranode.ShowResult {
	if r := res.Object.Repo; r != nil {
		cut := *r
		cut.Datasets = slices.DeleteFunc(slices.Clone(r.Datasets), func(ds anfranode.ShowDataset) bool { return !d.has(ds.Fqn) })
		cut.Models = slices.DeleteFunc(slices.Clone(r.Models), func(m anfranode.ShowIndexEntry) bool { return !d.models[m.Fqn] })
		cut.Digests = nil
		res.Object.Repo = &cut
	}
	res.Diagnostics = slices.DeleteFunc(slices.Clone(res.Diagnostics), func(e anfranode.CompileError) bool { return !d.files[e.FilePath] })
	return res
}

// datasetNotServed is the refusal of a dataset, model or field no Data App uses.
func datasetNotServed(msg string) error { return apperr.New(clierr.DatasetNotServed, msg) }
