package sl

import (
	"context"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/apperr"
)

// Update updates the semantic layer by generating AML from the table in the catalog.
//
// Like Add, it needs the catalog that ingest built on the same running anfra
// serve.
var Update = command.Define(command.Def[UpdateInput, Result]{
	Name:       "sl.update",
	Short:      "Update a table's model in the semantic layer",
	Long:       "Update an AML table model in the repo from its table's columns in the catalog. Keep custom fields, comments, and user properties. Write the file only when its content changes.\n\nRun ingest against the same running server first, so the catalog has the table's current columns.",
	Errors:     []apperr.AnyCode{repo.WriteFailed},
	Idempotent: true,
	Needs:      func(UpdateInput) command.Sidecars { return command.Sidecars{Node: true} },
	Check:      UpdateInput.check,
	Run: func(ctx context.Context, cc command.CommandContext, in UpdateInput) (Result, error) {
		if err := command.RequireSidecars(cc, command.Sidecars{Node: true}); err != nil {
			return Result{}, err
		}

		model, err := generateModel(ctx, cc, anfranode.SLGenerateRequest{
			Context: anfranode.CatalogContextOf(cc.Repo, ""), Models: []string{in.ModelName},
		}, anfranode.ArgMap{"models[0]": "model_name"})
		if err != nil {
			return Result{}, err
		}

		if model.Changed {
			writes := cc.Repo.WriteFiles([]repo.File{{Path: model.Path, Content: model.Content}})
			if err := writes[0].Err; err != nil {
				return Result{}, err
			}
		}

		result := newResult(model, model.Changed)
		result.Changed = &model.Changed
		return result, nil
	},
})

// UpdateInput names one AML table model.
type UpdateInput struct {
	ModelName string `json:"model_name" cli:"positional" doc:"the AML table model's name, with dots or :: separating namespaces"`
}

func (in UpdateInput) check() error {
	if strings.TrimSpace(in.ModelName) == "" || strings.ContainsRune(in.ModelName, '\x00') {
		return command.InvalidArg("model_name", "required", "Name the AML table model to update.")
	}

	return nil
}

func (UpdateInput) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return command.ArgsSchema[UpdateInput](s)
}
