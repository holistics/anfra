// Package appdeclaration is the app.declaration command: what a Data App in the repo declares,
// read by running its definition (shared/declaration).
package appdeclaration

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/holistics/anfra/internal/aml"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/declaration"
)

// Declaration answers what a Data App declares.
var Declaration = command.Define(command.Def[DeclarationInput, declaration.DeclarationResult]{
	Name:  "app.declaration",
	Short: "Show what a Data App declares: its queries, filters and mappings, as its definition creates them",
	Long: "Show what a Data App declares: its queries, filters and mappings, as its definition creates them.\n\n" +
		"It runs the definition's inline scripts in a sandbox, against the repo's datasets, as an anonymous reader " +
		"whose queries never return, and returns each app's declaration as App.toJSON() returns it in a running page. " +
		"External scripts aren't loaded, and timers, query results and clicks never happen, so an app that adds queries " +
		"later declares only those it has at the start.\n\n" +
		"The declaration may be incomplete when a script throws, the run takes longer than 2s or uses too much memory, " +
		"or the definition creates no app. Each of these is listed in problems, and makes the result invalid.",
	ReadOnly:   true,
	Idempotent: true,
	Timeout:    time.Minute,
	Needs:      func(DeclarationInput) command.Sidecars { return command.Sidecars{Node: true} },
	Normalize: func(in DeclarationInput) DeclarationInput {
		in.Path = strings.TrimSpace(in.Path)
		return in
	},
	Check: DeclarationInput.check,
	Run: func(ctx context.Context, cc command.CommandContext, in DeclarationInput) (declaration.DeclarationResult, error) {
		local, ok := cc.Repo.Local()
		if !ok {
			return declaration.DeclarationResult{}, apperr.New(apperr.NotFound, fmt.Sprintf(
				"Can't read %s, because repo %s has no folder on this machine. Its platform reads a definition at a revision instead.", in.Path, cc.Repo))
		}
		file := repo.AppFile(local.Dir, in.Path)
		if file == "" {
			return declaration.DeclarationResult{}, apperr.New(apperr.NotFound, fmt.Sprintf("No Data App at apps/%s.", in.Path))
		}
		definition, err := os.ReadFile(file) //nolint:gosec // G304: repo.AppFile confines it to apps/
		if err != nil {
			return declaration.DeclarationResult{}, fmt.Errorf("read the Data App: %w", err)
		}
		datasets, err := descriptors(ctx, cc)
		if err != nil {
			return declaration.DeclarationResult{}, err
		}
		return declaration.Read(ctx, definition, datasets)
	},
	Valid: declaration.DeclarationResult.Complete,
})

// DeclarationInput names the Data App whose declaration to show.
type DeclarationInput struct {
	Path string `json:"path" cli:"positional" required:"true" doc:"the Data App's definition, relative to the repo's apps/ folder and with its .html, such as \"sales/dashboard.html\""`
}

func (DeclarationInput) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return command.ArgsSchema[DeclarationInput](s)
}

// check refuses a path that can't name a definition under apps/, before anything is read.
func (in DeclarationInput) check() error {
	if !strings.HasSuffix(strings.ToLower(in.Path), ".html") {
		return command.InvalidArg("path", "invalid", "Name the Data App by its .html file, relative to the repo's apps/ folder, such as sales/dashboard.html.")
	}
	for _, part := range strings.Split(in.Path, "/") {
		if part == "" || strings.HasPrefix(part, ".") {
			return command.InvalidArg("path", "invalid", "The path must name a file under the repo's apps/ folder, relative to it, with no part that starts with a dot.")
		}
	}
	return nil
}

// descriptors are the repo's datasets as a Data App is provisioned with them: each that show can
// show in full, as the SDK's toDescriptor builds it from show (web/sdk/src/api/datasets.ts).
func descriptors(ctx context.Context, cc command.CommandContext) (map[string]declaration.DatasetDescriptor, error) {
	if err := command.RequireSidecars(cc, command.Sidecars{Node: true}); err != nil {
		return nil, err
	}
	sources, err := cc.ResolveDataSources()
	if err != nil {
		return nil, err
	}
	shown, err := aml.Show(ctx, cc.Clients.Node, cc.Repo, sources, "", "")
	if err != nil {
		return nil, fmt.Errorf("show the repo's datasets: %w", err)
	}
	if shown.Object.Repo == nil {
		return nil, fmt.Errorf("show answered a dataset, not the repo")
	}
	datasets := map[string]declaration.DatasetDescriptor{}
	for _, d := range shown.Object.Repo.Datasets {
		if d.Models != nil {
			datasets[d.Fqn] = descriptorOf(d)
		}
	}
	return datasets, nil
}

func descriptorOf(d anfranode.ShowDataset) declaration.DatasetDescriptor {
	out := declaration.DatasetDescriptor{ID: d.Fqn, Name: d.Fqn, Label: d.Label, DataModels: []declaration.DataModel{}, Metrics: []declaration.Metric{}}
	for _, m := range d.Models {
		model := declaration.DataModel{ID: m.Fqn, Name: m.Fqn, Label: m.Label, Fields: []declaration.Field{}}
		for _, f := range m.Fields {
			model.Fields = append(model.Fields, declaration.Field{
				Name: f.Name, Label: f.Label, Type: f.Type,
				IsCustomMeasure: f.Role == "measure", DefinedInDataset: f.DefinedInDataset,
				IsHidden: f.Hidden, IsParam: f.Role == "param",
			})
		}
		out.DataModels = append(out.DataModels, model)
	}
	for _, m := range d.Metrics {
		out.Metrics = append(out.Metrics, declaration.Metric{Name: m.Name, Label: m.Label, Type: m.Type})
	}
	for _, r := range d.Relationships {
		out.Relationships = append(out.Relationships, declaration.Relationship{
			Name: r.Name, From: r.From, To: r.To, Type: r.Type, Active: r.Active, Direction: r.Direction,
		})
	}
	return out
}
