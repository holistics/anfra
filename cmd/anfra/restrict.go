package main

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/pflag"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/command/catalog"
	querycmd "github.com/holistics/anfra/internal/command/query"
	"github.com/holistics/anfra/internal/command/show"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/apikit"
	"github.com/holistics/anfra/shared/apperr"
)

// restrictToEnv is --restrict-to, when the flag isn't given.
const restrictToEnv = "ANFRA_RESTRICT_TO"

// restriction is what anfra serve's callers are limited to (--restrict-to),
// for a server other people reach. "" for none.
type restriction string

// The values --restrict-to takes. Each allows less than the one before.
const (
	// usingDatasets limits callers to looking at and querying datasets, in
	// AQL, with nothing that deletes or overwrites anything on the server.
	usingDatasets restriction = "using-datasets"
	// usingDataAppDatasets limits them further, to the datasets the repo's
	// Data Apps use (dataAppDatasets).
	usingDataAppDatasets restriction = "using-data-app-datasets"
)

// restrictions are the values --restrict-to takes.
var restrictions = []restriction{usingDatasets, usingDataAppDatasets}

// restrictTo is --restrict-to when given, and otherwise ANFRA_RESTRICT_TO: the
// flag wins, so a command line can turn off what the environment turns on,
// with --restrict-to= (empty). It refuses a value it doesn't know, naming
// where it came from.
func restrictTo(flags *pflag.FlagSet) (restriction, error) {
	from, raw := restrictToEnv, os.Getenv(restrictToEnv)
	if flags.Changed("restrict-to") {
		from, raw = "--restrict-to", flags.Lookup("restrict-to").Value.String()
	}
	r := restriction(strings.TrimSpace(raw))
	if r == "" {
		return "", nil
	}
	for _, known := range restrictions {
		if r == known {
			return r, nil
		}
	}
	names := make([]string, len(restrictions))
	for i, known := range restrictions {
		names[i] = string(known)
	}
	return "", refused(strings.TrimPrefix(from, "--"), "invalid",
		fmt.Sprintf("%s must be %s, not %q.", from, strings.Join(names, " or "), raw))
}

// usingDatasetsOps are the ops a server restricted to using-datasets serves:
// those that look at or query datasets, or say how the server is, and
// nothing that deletes or overwrites (cache.clean, catalog.ingest). An op
// not listed isn't served, so a new op is refused to restricted callers
// until it's added here: add it only if it reaches nothing below datasets (a
// data source, a table, a model on its own) and changes nothing. search
// isn't, since it also finds warehouse tables no dataset uses.
var usingDatasetsOps = []string{
	"version", "status",
	"query", "query.compile", "query.validate", "query.export",
	"show", "lineage",
	// TODO: serve search again once it finds only datasets, not warehouse
	// tables.
	"validate", "cache.status", "apps.list", "apps.get",
}

// usingDataAppDatasetsOps are the ops a server restricted to
// using-data-app-datasets serves: usingDatasetsOps without validate, which
// shows the problems of every file in the repo. Those that name a
// dataset, or something in one, are checked against the Data Apps' datasets
// (mountServed).
var usingDataAppDatasetsOps = []string{
	"version", "status",
	"query", "query.compile", "query.validate", "query.export",
	"show", "lineage",
	// TODO: serve search again once it finds only the Data Apps' datasets,
	// not other datasets or warehouse tables.
	"cache.status", "apps.list", "apps.get",
}

// allows reports whether a server restricted to r serves the op m. A listed
// op that may delete or overwrite something isn't served either, should one
// become so.
func (r restriction) allows(m apikit.Meta) bool {
	var ops []string
	switch r {
	case "":
		return true
	case usingDatasets:
		ops = usingDatasetsOps
	case usingDataAppDatasets:
		ops = usingDataAppDatasetsOps
	}
	return !m.Destructive && slices.ContainsFunc(ops, func(name string) bool { return command.OpName(name) == m.Name })
}

// dataAppOps are the ops that list and read the repo's Data Apps, which a
// server started with --no-apps doesn't serve.
var dataAppOps = []string{"apps.list", "apps.get"}

// servedRegistry is the ops of all that a server restricted to r serves, in
// all's order, without dataAppOps when noApps. Each is mounted as it is, but
// when served is set, every call is held to the Data Apps' datasets.
func servedRegistry(all *apikit.Registry[command.CommandContext, command.CommandContext], r restriction, noApps bool, served *dataAppDatasets) *apikit.Registry[command.CommandContext, command.CommandContext] {
	into := apikit.NewRegistry(apikit.RegistryConfig[command.CommandContext, command.CommandContext]{Namespace: errcode.NS})
	for _, o := range all.Ops() {
		off := noApps && slices.ContainsFunc(dataAppOps, func(name string) bool { return command.OpName(name) == o.Meta().Name })
		if r.allows(o.Meta()) && !off {
			mountServed(into, all, o.Meta().Name, served)
		}
	}
	return into
}

// mountServed mounts all's op name into into. An op that names a dataset, or a
// model or field in one, refuses any that served doesn't allow, and show answers
// only those.
func mountServed(into, all *apikit.Registry[command.CommandContext, command.CommandContext], name string, served *dataAppDatasets) {
	var servedErrors []apperr.AnyCode
	if served != nil {
		servedErrors = append(servedErrors, clierr.DatasetNotServed)
	}
	withErrors := apikit.WithErrors(servedErrors...)
	switch name {
	case command.OpName("query"):
		mountChecked(into, all, apikit.OpRef[querycmd.QueryRequestParams]{Name: name},
			func(_ context.Context, _ command.CommandContext, in querycmd.QueryRequestParams) error {
				return served.checkQuery(in.QueryDefinition)
			}, nil, withErrors)
	case command.OpName("query.export"):
		mountChecked(into, all, apikit.OpRef[querycmd.QueryExportRequestParams]{Name: name},
			func(_ context.Context, _ command.CommandContext, in querycmd.QueryExportRequestParams) error {
				return served.checkQuery(in.QueryDefinition)
			}, nil, withErrors)
	case command.OpName("query.compile"):
		mountChecked(into, all, apikit.OpRef[querycmd.QueryCompileRequestParams]{Name: name},
			func(_ context.Context, _ command.CommandContext, in querycmd.QueryCompileRequestParams) error {
				return served.checkQuery(in.QueryDefinition)
			}, nil, withErrors)
	case command.OpName("query.validate"):
		mountChecked(into, all, apikit.OpRef[querycmd.QueryDefinition]{Name: name},
			func(_ context.Context, _ command.CommandContext, in querycmd.QueryDefinition) error {
				return served.checkQuery(in)
			}, nil, withErrors)
	case command.OpName("show"):
		mountChecked(into, all, apikit.OpRef[show.ShowInput]{Name: name},
			func(_ context.Context, _ command.CommandContext, in show.ShowInput) error {
				return served.checkShow(in.Fqn)
			},
			apikit.AnswerWith(func(_ context.Context, _ command.CommandContext, _ show.ShowInput, out anfranode.ShowResult) (anfranode.ShowResult, error) {
				return served.trim(out), nil
			}), withErrors)
	case command.OpName("lineage"):
		mountChecked(into, all, apikit.OpRef[catalog.LineageInput]{Name: name},
			func(_ context.Context, _ command.CommandContext, in catalog.LineageInput) error {
				return served.checkLineage(in.Targets)
			}, nil, withErrors)
	default:
		mountChecked(into, all, apikit.Untyped(name), nil, nil)
	}
}

// mountChecked mounts all's op ref into into as it is, with check run on its
// prepared input, when set, and answer as the caller's answer.
func mountChecked[In any](into, all *apikit.Registry[command.CommandContext, command.CommandContext], ref apikit.OpRef[In],
	check func(context.Context, command.CommandContext, In) error, answer *apikit.Answer[command.CommandContext, In], opts ...apikit.MountOption) {
	m := apikit.Mounting[command.CommandContext, command.CommandContext, command.CommandContext, In]{
		Admit:  func(_ context.Context, cc command.CommandContext) (command.CommandContext, error) { return cc, nil },
		Bind:   func(_ context.Context, cc command.CommandContext) (command.CommandContext, error) { return cc, nil },
		Answer: answer,
	}
	if check != nil {
		m.Authorize = func(ctx context.Context, _, cc command.CommandContext, in In) (command.CommandContext, error) {
			return cc, check(ctx, cc, in)
		}
	}
	apikit.Mount(into, all, ref, m, opts...)
}
