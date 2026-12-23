// Package sl is the semantic-layer commands: sl.add and sl.update generate
// table models from the catalog that ingest built (internal/semanticlayer).
package sl

import (
	"context"
	"fmt"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/semanticlayer"
	"github.com/holistics/anfra/shared/apperr"
)

// Add adds tables to the semantic layer, a model generated for each.
var Add = command.Define(command.Def[SLAddInput, SLResult]{
	Name:  "sl.add",
	Short: "Add tables to the semantic layer",
	Long: "Add tables or views to the semantic layer. This generates an AML model for each from its columns in the catalog, and writes it under models in the repo.\n\n" +
		"Run ingest first against the same running server.",
	Errors:     []apperr.AnyCode{repo.WriteFailed},
	Idempotent: true,
	Needs:      func(SLAddInput) command.Sidecars { return command.Sidecars{Node: true} },
	Check:      SLAddInput.check,
	Run: func(ctx context.Context, cc command.CommandContext, in SLAddInput) (SLResult, error) {
		if err := command.RequireSidecars(cc, command.Sidecars{Node: true}); err != nil {
			return SLResult{}, err
		}
		models, err := semanticlayer.Add(ctx, cc.Clients.Node, cc.Repo, in.DataSource, in.Tables)
		if err != nil {
			return SLResult{}, err
		}
		return newResult(models), nil
	},
})

// SLAddInput is the tables to add, and the data source that holds them.
type SLAddInput struct {
	Tables     []string `json:"tables,omitempty" cli:"positional" doc:"the tables to add, each named in the data source's SQL dialect"`
	DataSource string   `json:"data_source" doc:"the ingested data source that holds the tables"`
}

func (in SLAddInput) check() error {
	if err := checkNames("tables", in.Tables, "Name the tables to add."); err != nil {
		return err
	}
	if strings.TrimSpace(in.DataSource) == "" {
		return command.InvalidArg("data_source", "required", "Name the ingested data source that holds the tables.")
	}
	return nil
}

func (SLAddInput) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return command.ArgsSchema[SLAddInput](s)
}

// checkNames refuses no names, or a blank one, as a violation of arg.
func checkNames(arg string, names []string, msg string) error {
	if len(names) == 0 {
		return command.InvalidArg(arg, "required", msg)
	}
	for i, name := range names {
		if strings.TrimSpace(name) == "" {
			return command.InvalidArg(fmt.Sprintf("%s[%d]", arg, i), "required", msg)
		}
	}
	return nil
}
