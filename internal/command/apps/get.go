package apps

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/repoformat"
)

// Get reads one Data App the host says the caller may open.
var Get = command.Define(command.Def[AppsGetRequestParams, AppsGetResult]{
	Name:  "apps.get",
	Short: "Read a Data App's HTML",
	Long: "Read a Data App's HTML, as its author wrote it, with its path and title. Use it to see how a Data App is built.\n\n" +
		"It doesn't open the Data App or return its data. For the data, query the datasets it uses.",
	Errors:     []apperr.AnyCode{apperr.NotFound},
	ReadOnly:   true,
	Idempotent: true,
	Run:        get,
})

// AppsGetRequestParams names the Data App to read.
type AppsGetRequestParams struct {
	App string `json:"app" cli:"positional" doc:"the Data App's path in the repo, such as apps/sales.html"`
}

func (AppsGetRequestParams) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return command.ArgsSchema[AppsGetRequestParams](s)
}

// AppsGetResult is one Data App, with its definition.
type AppsGetResult struct {
	command.DataAppEntry
	Definition string `json:"definition" doc:"the Data App's HTML, as its author wrote it. Run it only in a sandboxed frame."`
}

func get(ctx context.Context, cc command.CommandContext, in AppsGetRequestParams) (AppsGetResult, error) {
	if cc.DataApps == nil {
		return AppsGetResult{}, errNoDataApps
	}
	definition, err := cc.DataApps.Definition(ctx, in.App)
	if errors.Is(err, apperr.NotFound) {
		return AppsGetResult{}, notFound(ctx, cc.DataApps, in.App, err)
	}
	if err != nil {
		return AppsGetResult{}, err
	}
	return AppsGetResult{
		DataAppEntry: command.DataAppEntry{Path: in.App, Title: repoformat.AppLabel(in.App, definition)},
		Definition:   string(definition),
	}, nil
}

// notFound is err, saying which Data Apps there are.
func notFound(ctx context.Context, dataApps command.DataApps, path string, err error) error {
	apps, listErr := dataApps.List(ctx)
	if listErr != nil {
		return listErr
	}
	message := fmt.Sprintf("There's no Data App at %q.", path)
	if len(apps) == 0 {
		message += " There are no Data Apps to open."
	} else {
		paths := make([]string, len(apps))
		for i, a := range apps {
			paths[i] = a.Path
		}
		message += " Use one of these paths: " + strings.Join(paths, ", ") + "."
	}
	return apperr.Encapsulate(err, apperr.NotFound, message)
}
