package query

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/holistics/anfra/internal/appdeclaration"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/query"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/logkit"
)

// appErrors are the codes a query from a Data App is refused with, beside dataset_not_listed_in_app,
// which every op with a call origin has.
var appErrors = []apperr.AnyCode{errcode.NotDeclaredInApp, errcode.ExploratoryQueriesNotAllowed, errcode.AppDeclarationInvalid, errcode.SeedsExpired}

var eventSourceInvalid = logkit.DefineEvent("app.cross_filter_source_invalid",
	"A query that a Data App declares to cross-filter others doesn't compile, so picking its rows filters nothing.",
	"app", "query", "dataset", "error")

// How far a declared query may set its reference time from now. A page
// sends one back to page through a result and to export it, so it's from when the page ran the
// query. Another time would show the reader data of a period the app doesn't.
const (
	maxSeedsAge  = 24 * time.Hour
	maxClockSkew = time.Minute
)

// checkDataApp refuses a query from the Data App app that it may not run, whoever its reader is: one
// on a dataset it doesn't list, or in SQL, which reaches past datasets; any, when its declaration has
// a mistake; and one that departs from the declaration it's held to (dataapp.App.DeclarationFor) in
// a way it doesn't allow (allows). An exploratory query isn't held to the declaration, which
// only has to allow such queries.
// exports says the query is for a file.
func (in QueryRequestParams) checkDataApp(ctx context.Context, cc command.CommandContext, app *command.CallingApp, exports bool) error {
	if in.Lang == "sql" {
		return apperr.New(errcode.DatasetNotListedInApp, "A Data App can only query the datasets it lists, in AQL, so it can't run SQL.")
	}
	if err := app.CheckDataset(in.Dataset); err != nil {
		return err
	}
	if mistakes := app.DeclarationMistakes(); len(mistakes) > 0 {
		return apperr.New(errcode.AppDeclarationInvalid, fmt.Sprintf("%s can't run queries, because its app declaration has a mistake on line %d: %s.", app.Call.ID, mistakes[0].Line, strings.TrimSuffix(mistakes[0].Message, ".")))
	}
	declared := app.DeclarationFor(app.Call.App)
	if declared == nil {
		return nil
	}
	if app.Exploratory {
		if !declared.AllowsExploratoryQueries() {
			return apperr.New(errcode.ExploratoryQueriesNotAllowed, "This app doesn't allow exploratory queries. "+
				`Someone who can edit the app can allow them, with "guardrails": { "allowPluginExploratoryQueries": true } in its app declaration.`)
		}
		return nil
	}
	departures, err := in.departures(ctx, cc, *declared, app.Call, exports)
	if err != nil {
		return err
	}
	for _, d := range departures {
		switch {
		case in.allows(d):
		case d.Kind == appdeclaration.SeedsGiven:
			return apperr.New(errcode.SeedsExpired, "These results are from too long ago to continue. Run the query again.")
		case app.Call.App != declared.Name:
			return apperr.New(errcode.NotDeclaredInApp, fmt.Sprintf("%s declares its queries, so an app that its code makes with Anfra.createApp() can't run others. "+
				"To allow them, add <meta name=\"anfra-app-mode\" content=\"mixed\"> to its <head>. Its readers then need access to the datasets to see that app's data.", app.Call.ID))
		default:
			return apperr.New(errcode.NotDeclaredInApp, refusal(d, app.Call))
		}
	}
	return nil
}

// allows reports whether a query held to an app declaration may depart from it in d. Any other
// departure is refused, a kind added later too, until it's allowed here.
func (in QueryRequestParams) allows(d appdeclaration.Departure) bool {
	switch d.Kind {
	case appdeclaration.TimezoneDiffers, appdeclaration.WeekStartDayDiffers:
		return true // an app may let its reader pick them
	case appdeclaration.SeedsGiven:
		return in.seedsAreRecent()
	}
	return false
}

// departures are how the query departs from what the app declares, for the query or filter that call
// names.
func (in QueryRequestParams) departures(ctx context.Context, cc command.CommandContext, app appdeclaration.App, call command.DataAppCall, exports bool) ([]appdeclaration.Departure, error) {
	input := appdeclaration.Input{
		QueryTransforms: in.Input.QueryTransforms, Timezone: in.Input.Timezone, WeekStartDay: in.Input.WeekStartDay,
		Seeds: in.Input.Seeds != nil && *in.Input.Seeds != (Seeds{}),
	}
	if call.Filter != "" && !exports {
		return app.CheckSuggestion(appdeclaration.SuggestionCall{Filter: call.Filter, Dataset: in.Dataset, AQL: in.Query, Input: input}), nil
	}
	// A call that names no query, or a filter's file, departs as an undeclared query.
	return app.Check(appdeclaration.QueryCall{Query: call.Query, Dataset: in.Dataset, AQL: in.Query, Input: input}, declaredColumns(ctx, cc, call.ID, app))
}

// declaredColumns are the columns of the declared queries of the Data App id that can cross-filter
// others, each query's asked for once. A query that doesn't compile shows no rows to pick, so it has
// none.
func declaredColumns(ctx context.Context, cc command.CommandContext, id string, app appdeclaration.App) appdeclaration.ColumnsOfQuery {
	known := map[string][]appdeclaration.CrossFilterColumn{}
	return func(name string) ([]appdeclaration.CrossFilterColumn, error) {
		if columns, ok := known[name]; ok {
			return columns, nil
		}
		compiled, err := compiledQuery(ctx, cc, declaredQuery(id, app, name))
		if err != nil {
			return nil, err
		}
		var columns []appdeclaration.CrossFilterColumn
		for _, c := range compiled.Columns {
			if column, ok := appdeclaration.CrossFilterColumnOf(c); ok {
				columns = append(columns, column)
			}
		}
		known[name] = columns
		return columns, nil
	}
}

func declaredQuery(id string, app appdeclaration.App, name string) command.DataAppQuery {
	q := app.Queries[name]
	return command.DataAppQuery{DataApp: id, Name: name, Dataset: q.Dataset, AQL: q.AQL}
}

// CompileDataAppQueries compiles the queries that checking a call from the Data App id may need: each
// declared one that cross-filters another. No call depends on it, since a call compiles what it needs.
// It's for a host that saves them (CommandContext.LoadOrCompileDataAppQuery), to compile them before a
// reader waits for it. It answers what it compiled up to the first error.
func CompileDataAppQueries(ctx context.Context, cc command.CommandContext, id string) (map[command.DataAppQuery]command.CompiledDataAppQuery, error) {
	cc, err := command.Admit(ctx, cc)
	if err != nil {
		return nil, err
	}
	app, err := cc.ReadDataApp(ctx, id)
	if err != nil {
		return nil, err
	}
	compiled := map[command.DataAppQuery]command.CompiledDataAppQuery{}
	declared := app.Declared()
	if declared == nil {
		return compiled, nil
	}
	for _, name := range declared.CrossFilterSources() {
		q := declaredQuery(id, *declared, name)
		if !app.Lists(q.Dataset) {
			continue // no call may use it
		}
		c, err := compileDeclared(ctx, cc, q)
		if err != nil {
			return compiled, err
		}
		compiled[q] = c
	}
	return compiled, nil
}

// compiledQuery is what q compiles to, as the host saved it or compiled now.
func compiledQuery(ctx context.Context, cc command.CommandContext, q command.DataAppQuery) (command.CompiledDataAppQuery, error) {
	compile := func(ctx context.Context) (command.CompiledDataAppQuery, error) { return compileDeclared(ctx, cc, q) }
	if cc.LoadOrCompileDataAppQuery == nil {
		return compile(ctx)
	}
	return cc.LoadOrCompileDataAppQuery(ctx, q, compile)
}

// compileDeclared compiles q. One that isn't valid has no columns, and the log says why. Nothing runs
// on the data source.
func compileDeclared(ctx context.Context, cc command.CommandContext, q command.DataAppQuery) (command.CompiledDataAppQuery, error) {
	res, err := compileUngoverned(ctx, cc, q)
	if errors.Is(err, query.QueryInvalid) || errors.Is(err, apperr.ValidationFailed) {
		cc.Log().WarnContext(ctx, "Cross-filter source query is invalid", logkit.EventKey, eventSourceInvalid,
			"app", q.DataApp, "query", q.Name, "dataset", q.Dataset, "error", err)
		return command.CompiledDataAppQuery{}, nil
	}
	return command.CompiledDataAppQuery{Columns: res.Columns, Compiler: res.Compiler}, err
}

// compileUngoverned compiles q without the caller's data permissions.
func compileUngoverned(ctx context.Context, cc command.CommandContext, q command.DataAppQuery) (anfranode.CompileToSQLResult, error) {
	var none anfranode.CompileToSQLResult
	aql, _, err := QueryDefinition{Query: q.AQL, Dataset: q.Dataset}.aql()
	if err != nil {
		return none, err
	}
	if err := command.RequireSidecars(cc, command.Sidecars{Node: true}); err != nil {
		return none, err
	}
	src, err := sourceOf(cc)
	if err != nil {
		return none, err
	}
	// The columns may be saved for every caller, so they can't depend on this one's data
	// permissions. No caller is shown them, and the call's own query keeps its permissions.
	src.DataPerms = dataperm.Ungoverned()
	return compileAQL(ctx, cc, src, q.Dataset, aql, query.Run{})
}

// refusal says how a query departs from what the Data App declares, to the app's author.
func refusal(d appdeclaration.Departure, call command.DataAppCall) string {
	const only = " A declared app can only run what its app declaration has."
	what := fmt.Sprintf("query %q", call.Query)
	if call.Filter != "" {
		what = fmt.Sprintf("filter %q", call.Filter)
	}
	switch d.Kind {
	case appdeclaration.QueryNotDeclared:
		if call.Query == "" {
			return fmt.Sprintf("%s can't run a query that isn't one of its declared queries.", call.ID) + only
		}
		return fmt.Sprintf("%s doesn't declare query %q.", call.ID, call.Query) + only
	case appdeclaration.FilterNotDeclared:
		return fmt.Sprintf("%s doesn't declare filter %q with a field to suggest values of.", call.ID, call.Filter) + only
	case appdeclaration.DatasetDiffers:
		return fmt.Sprintf("%s declares %s on another dataset.", call.ID, what) + only
	case appdeclaration.AQLDiffers:
		return fmt.Sprintf("%s declares %s with other AQL.", call.ID, what) + only
	case appdeclaration.AQLConditionAdded:
		return fmt.Sprintf("%s can't add an AQL condition to %s.", call.ID, what) + only
	case appdeclaration.FilterNotMapped:
		field := d.Field
		if d.Aggregation != "" {
			field = d.Aggregation + " of " + field
		}
		return fmt.Sprintf("%s can't filter %s by %s, because it declares no filter or cross-filter that does.", call.ID, what, field)
	case appdeclaration.DateDrillNotMapped:
		return fmt.Sprintf("%s can't change the date grain of %s in %s, because it declares no date drill that does.", call.ID, d.Field, what)
	}
	return fmt.Sprintf("%s doesn't declare this use of %s.", call.ID, what) + only
}

// seedsAreRecent reports whether a page open since yesterday at most could have been given the
// query's seeds.
func (in QueryRequestParams) seedsAreRecent() bool {
	at, err := time.Parse(time.RFC3339Nano, in.Input.Seeds.ReferenceTime)
	if err != nil {
		return false
	}
	age := time.Since(at)
	return age <= maxSeedsAge && age >= -maxClockSkew
}
