// Package show is the show command: an object of the repo, read from its
// compiled AML, by the identity the semantic catalog gives it.
package show

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/holistics/anfra/internal/aml"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/apptracing"
	"github.com/holistics/anfra/shared/telemetry"
)

// Show shows the repo, or a dataset in full.
var Show = command.Define(command.Def[ShowInput, anfranode.ShowResult]{
	Name:  "show",
	Short: "Show the repo's datasets, or one dataset, with their models, fields, and metrics",
	Long: "Show the repo's datasets, or one dataset, with their models, fields, and metrics, as AQL can query them.\n\n" +
		"With no fqn, it shows the repo and every dataset in full, and with a dataset's fqn, that dataset in full. " +
		"It shows names, labels, types, roles, @tags, AQL definitions, and the file that defines each dataset, never SQL or tables. " +
		"At the index detail, it shows only each dataset's fqn, name, and the file that defines it, and the repo's models too, " +
		"which is quicker when you only need to find where something is defined.\n\n" +
		"Problems that affect the result come with it as diagnostics, such as a file that doesn't compile, " +
		"or a data source the repo doesn't configure.",
	ReadOnly:   true,
	Idempotent: true,
	Timeout:    2 * time.Minute,
	Needs:      func(ShowInput) command.Sidecars { return command.Sidecars{Node: true} },
	Errors:     []apperr.AnyCode{errcode.RepoSettingsInvalid},
	// A blank fqn is none: the repo.
	Normalize: func(in ShowInput) ShowInput {
		in.Fqn = strings.TrimSpace(in.Fqn)
		return in
	},
	CheckCallOrigin: command.CallOriginChecks[ShowInput]{
		DataApp: func(_ context.Context, _ command.CommandContext, app *command.CallingApp, in ShowInput) error {
			if in.Fqn == "" {
				return nil // the repo: Run leaves out what the app doesn't list
			}
			return app.CheckDataset(in.Fqn)
		},
	},
	Run: func(ctx context.Context, cc command.CommandContext, in ShowInput) (anfranode.ShowResult, error) {
		if err := command.RequireSidecars(cc, command.Sidecars{Node: true}); err != nil {
			return anfranode.ShowResult{}, err
		}
		// The type is the fqn's: with no fqn, the repo, whatever the type defaulted to.
		fqn, typ := in.Fqn, ""
		if fqn != "" {
			typ = in.Type
			apptracing.SetAttributes(ctx, telemetry.Target.Is(fqn))
		}
		sources, err := cc.ResolveDataSources()
		if err != nil {
			return anfranode.ShowResult{}, err
		}
		res, err := aml.Show(ctx, cc.Clients.Node, cc.Repo, sources, anfranode.ShowRequest{Type: typ, Fqn: fqn, Detail: in.Detail, Digests: in.Digests})
		if v, ok := refused(err); ok {
			return anfranode.ShowResult{}, apperr.EncapsulateWith(err, apperr.ValidationFailed, v.Message, apperr.Violate(v))
		}
		return listedIn(cc.CallingApp(), res), err
	},
})

// listedIn is res, the answer for the repo, with only the datasets that the Data App the call is from
// lists. Its problems stay: the page shows them, not the Data App.
func listedIn(app *command.CallingApp, res anfranode.ShowResult) anfranode.ShowResult {
	if app == nil || res.Object.Repo == nil {
		return res
	}
	cut := *res.Object.Repo
	cut.Datasets = slices.DeleteFunc(slices.Clone(cut.Datasets), func(ds anfranode.ShowDataset) bool { return !app.Lists(ds.Fqn) })
	cut.Models = nil
	cut.Digests = nil
	res.Object.Repo = &cut
	return res
}

// ShowInput is what to show, as the semantic catalog identifies it: an entity
// type and its fqn. No fqn: the repo.
type ShowInput struct {
	Fqn        string              `json:"fqn,omitempty" cli:"positional" doc:"the fqn of the dataset to show, the whole repo by default"`
	Type       string              `json:"type,omitempty" enum:"aml.dataset" default:"aml.dataset" doc:"the catalog's entity type of fqn"`
	Detail     string              `json:"detail,omitempty" enum:"full,index" default:"full" doc:"how much to show of each object. \"full\": a dataset's models, fields and metrics. \"index\": only its fqn, name and the file that defines it, and for the repo, its models too."`
	Digests    bool                `json:"digests,omitempty" doc:"also give digests of what each dataset and file says, to tell what changed between two revisions of the repo. Only for the whole repo at the index detail."`
	CallOrigin *command.CallOrigin `json:"call_origin,omitempty" doc:"where the call started, such as the Data App whose page it's for, as the caller says it. A call from a Data App shows only the datasets the Data App lists. anfra logs it with the request."`
}

// RequestLogAttrs are what the request's log record says of where the call
// started (apikit.RequestLogged).
func (in ShowInput) RequestLogAttrs() []slog.Attr { return in.CallOrigin.LogAttrs() }

func (ShowInput) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return command.ArgsSchema[ShowInput](s)
}

// refused is anfra-node's refusal of what to show, as the violation of the arg
// at fault: an fqn it found nothing at, a type it does not show, a detail it
// does not know, or digests of less than the whole repo's index.
func refused(err error) (apperr.Violation, bool) {
	e, ok := errors.AsType[*anfranode.RPCError](err)
	if !ok {
		return apperr.Violation{}, false
	}
	switch path, _ := e.Path(); path {
	case "fqn", "type", "detail", "digests":
		return apperr.Violation{Field: path, Code: "invalid", Message: e.Message}, true
	}
	return apperr.Violation{}, false
}
