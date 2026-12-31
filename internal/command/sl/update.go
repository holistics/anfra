package sl

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/semanticlayer"
	"github.com/holistics/anfra/shared/apperr"
)

// Update updates table models in the semantic layer from their tables.
var Update = command.Define(command.Def[SLUpdateInput, SLResult]{
	Name:  "sl.update",
	Short: "Update table models in the semantic layer",
	Long: "Update AML table models in the repo from their tables' columns in the catalog. Keep custom fields, comments, and user properties. Write a model's file only when its content changes.\n\n" +
		"Run ingest against the same running server first, so the catalog has the tables' current columns.",
	Errors:     []apperr.AnyCode{repo.WriteFailed, errcode.RepoSettingsInvalid},
	Idempotent: true,
	Needs:      func(SLUpdateInput) command.Sidecars { return command.Sidecars{Node: true} },
	Check:      SLUpdateInput.check,
	Run: func(ctx context.Context, cc command.CommandContext, in SLUpdateInput) (SLResult, error) {
		if err := command.RequireSidecars(cc, command.Sidecars{Node: true}); err != nil {
			return SLResult{}, err
		}
		models, err := semanticlayer.Update(ctx, cc.Clients.Node, cc.Repo, in.Models)
		if err != nil {
			return SLResult{}, err
		}
		return newResult(models), nil
	},
})

// SLUpdateInput names the AML table models to update.
type SLUpdateInput struct {
	Models []string `json:"models,omitempty" cli:"positional" doc:"the AML table models to update, by name, with dots or :: separating namespaces"`
}

func (in SLUpdateInput) check() error {
	return checkNames("models", in.Models, "Name the AML table models to update.")
}

func (SLUpdateInput) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return command.ArgsSchema[SLUpdateInput](s)
}
