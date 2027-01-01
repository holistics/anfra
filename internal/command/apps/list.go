// Package apps is the commands about a repo's Data Apps.
package apps

import (
	"context"
	"errors"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holistics/anfra/internal/command"
)

var errNoDataApps = errors.New("the host supplies no Data Apps (CommandContext.DataApps)")

// List lists the Data Apps the host says the caller may open.
var List = command.Define(command.Def[AppsListRequestParams, AppsListResult]{
	Name:       "apps.list",
	Short:      "List the Data Apps you can open",
	Long:       `List the Data Apps you can open, which are interactive dashboards and reports from the repo's apps/ folder, each with its path and title.`,
	ReadOnly:   true,
	Idempotent: true,
	Run:        list,
})

// AppsListRequestParams is what apps.list takes: nothing yet.
type AppsListRequestParams struct{}

func (AppsListRequestParams) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return command.ArgsSchema[AppsListRequestParams](s)
}

// AppsListResult is the Data Apps the caller may open.
type AppsListResult struct {
	Apps []command.DataAppEntry `json:"apps" doc:"the Data Apps you can open. Empty when there are none."`
}

func list(ctx context.Context, cc command.CommandContext, _ AppsListRequestParams) (AppsListResult, error) {
	if cc.DataApps == nil {
		return AppsListResult{}, errNoDataApps
	}
	apps, err := cc.DataApps.List(ctx)
	if err != nil {
		return AppsListResult{}, err
	}
	return AppsListResult{Apps: append([]command.DataAppEntry{}, apps...)}, nil
}
