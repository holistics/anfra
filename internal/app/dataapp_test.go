package app

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/command/query"
	"github.com/holistics/anfra/internal/dataapp"
	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/jsonkit"
)

// dataAppContext is an ungoverned invocation, as an Admin's is, on a managed repo of the datasets
// sales and hr whose Data Apps are apps, by id.
//
// Any AQL compiles, to a column of users.region.
func dataAppContext(t *testing.T, apps map[string]string) command.CommandContext {
	t.Helper()
	cc, _ := countingDataAppContext(t, apps)
	return cc
}

// countingDataAppContext is dataAppContext, and how many queries it compiled.
func countingDataAppContext(t *testing.T, apps map[string]string) (cc command.CommandContext, compiled *atomic.Int32) {
	t.Helper()
	compiled = &atomic.Int32{}
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string `json:"method"`
		}
		if err := jsonkit.UnmarshalRead(r.Body, &req); err != nil {
			t.Error(err)
		}
		var result any
		switch req.Method {
		case "aql.compile_to_sql":
			compiled.Add(1)
			result = anfranode.CompileToSQLResult{SQL: "select 1", AQL: "q", DataSource: anfranode.CompileDataSource{Name: "gone"},
				Compiler: anfranode.Compiler{Versions: anfranode.CompilerVersions{AnfraNode: "1.2.3", AML: "4", AMLStd: "5", AMQL: "6"}},
				Columns:  []anfranode.ExploreColumn{{Name: "region", FieldName: "region", ModelID: "users"}}}
		case "catalog.lineage":
			result = map[string]any{"results": []any{}}
		default:
			result = jsontext.Value(`{"object": {"kind": "repo", "models": [{"fqn": "people"}], "digests": {"version": "1"}, "datasets": [
				{"kind": "dataset", "fqn": "sales", "name": "sales", "models": [{"fqn": "orders", "name": "orders", "fields": []}]},
				{"kind": "dataset", "fqn": "hr", "name": "hr", "models": [{"fqn": "people", "name": "people", "fields": []}]}
			]}, "diagnostics": []}`)
		}
		_ = jsonkit.MarshalWrite(w, map[string]any{"jsonrpc": "2.0", "id": 1, "result": result})
	}))
	t.Cleanup(node.Close)
	return command.CommandContext{
		Clients:     command.Clients{Node: anfranode.NewClientHTTP(node.URL), CanalQuery: canalquery.NewClient("http://127.0.0.1:9/", false).ForTenant("acme")},
		Repo:        managedRepo(t),
		TenantID:    "acme",
		DataPerms:   dataperm.Ungoverned(),
		DataSources: datasource.Set{"warehouse": {Name: "warehouse", DBType: "postgresql"}},
		LoadDataApp: func(_ context.Context, id string) (dataapp.App, error) {
			definition, ok := apps[id]
			if !ok {
				return dataapp.App{}, apperr.New(apperr.NotFound, "There's no such Data App.")
			}
			return dataapp.Read([]byte(definition)), nil
		},
	}, compiled
}

func invokeErr(cc command.CommandContext, cmd, input string) error {
	_, err := Invoke(context.Background(), cc, cmd, []byte(input))
	return err
}

// Whoever opened a Data App, its calls may name only the datasets it lists. A call from no Data App
// is held to none.
func TestACallFromADataApp(t *testing.T) {
	const list = `<meta name="anfra-datasets" content="sales">`
	// Neither an app declaration, right or not, nor a template params block adds to the list.
	const declares = `<script type="application/anfra-app">{ "queries": { "q": { "dataset": "hr", "aql": "x" } } `
	cc := dataAppContext(t, map[string]string{
		"apps/board.html":    list,
		"apps/blank.html":    `<title>Blank</title>`,
		"apps/declared.html": list + declares + `}</script>`,
		"apps/broken.html":   list + declares + `</script>`,
		"apps/nolist.html":   declares + `}</script>`,
		"apps/named.html":    list + `<script type="application/anfra-template-params">{ "datasets": { "d": "hr" } }</script>`,
	})
	const sales, hr, sql = `"query": "x", "dataset": "sales"`, `"query": "x", "dataset": "hr"`, `"query": "select 1", "lang": "sql", "data_source": "warehouse"`
	// passed is a call let through to the op's own work.
	passed := errors.New("passed")
	for _, c := range []struct {
		cmd, app, input string
		want            error
	}{
		{"query", "board", sales, passed},
		{"query", "board", hr, errcode.DatasetNotListedInApp},
		{"query", "board", sql, errcode.DatasetNotListedInApp},
		{"query.export", "board", sales, passed},
		{"query.export", "board", hr, errcode.DatasetNotListedInApp},
		{"query.export", "board", sql, errcode.DatasetNotListedInApp},
		{"query", "blank", sales, errcode.DatasetNotListedInApp},
		{"query", "gone", sales, apperr.NotFound},
		{"query", "declared", hr, errcode.DatasetNotListedInApp},
		{"query", "broken", hr, errcode.DatasetNotListedInApp},
		{"query", "nolist", hr, errcode.DatasetNotListedInApp},
		{"query", "named", sales, passed},
		{"query", "named", hr, errcode.DatasetNotListedInApp},
		{"query.export", "named", hr, errcode.DatasetNotListedInApp},
		{"query", "", hr, passed},
		{"query", "", sql, passed},

		{"show", "board", `"fqn": "sales"`, passed},
		{"show", "board", `"fqn": "hr"`, errcode.DatasetNotListedInApp},
		{"show", "declared", `"fqn": "hr"`, errcode.DatasetNotListedInApp},
		{"show", "named", `"fqn": "hr"`, errcode.DatasetNotListedInApp},
		{"show", "gone", `"fqn": "sales"`, apperr.NotFound},

		{"lineage", "board", `"targets": [{"parent": " sales "}]`, passed},
		{"lineage", "board", `"targets": [{"parent": "orders", "child": "amount"}]`, passed},
		{"lineage", "board", `"targets": [{"parent": "hr"}]`, errcode.DatasetNotListedInApp},
		{"lineage", "board", `"targets": [{"parent": "sales"}, {"parent": "people"}]`, errcode.DatasetNotListedInApp},
		{"lineage", "gone", `"targets": [{"parent": "sales"}]`, apperr.NotFound},
		{"lineage", "", `"targets": [{"parent": "people"}]`, passed},
	} {
		input := "{" + c.input + "}"
		if c.app != "" {
			input = "{" + c.input + `, "call_origin": {"data_app": {"id": "apps/` + c.app + `.html"}}}`
		}
		err := invokeErr(cc, c.cmd, input)
		refused := errors.Is(err, errcode.DatasetNotListedInApp) || errors.Is(err, apperr.NotFound)
		if c.want == passed && refused || c.want != passed && !errors.Is(err, c.want) {
			t.Errorf("%s %s: %v, want %v", c.cmd, input, err, c.want)
		}
	}
}

// The repo as a Data App is shown it has only the datasets it lists, and nothing else that names others.
func TestADataAppIsShownTheDatasetsItLists(t *testing.T) {
	cc := dataAppContext(t, map[string]string{"apps/board.html": `<meta name="anfra-datasets" content="sales">`})
	shown := func(input string) *anfranode.ShowRepo {
		out, err := Invoke(context.Background(), cc, "show", []byte(input))
		if err != nil {
			t.Fatal(err)
		}
		return out.(anfranode.ShowResult).Object.Repo
	}
	if got := shown(`{"call_origin": {"data_app": {"id": "apps/board.html"}}}`); len(got.Datasets) != 1 || got.Datasets[0].Fqn != "sales" || got.Models != nil || got.Digests != nil {
		t.Errorf("the Data App is shown %+v, want sales alone", got)
	}
	if got := shown(`{}`); len(got.Datasets) != 2 || got.Models == nil {
		t.Errorf("off a Data App: %+v, want the whole repo", got)
	}
}

// A host that doesn't say how to read a managed repo's Data Apps has their calls refused, rather
// than run without the limit.
func TestACallFromADataAppTheHostCantRead(t *testing.T) {
	cc := dataAppContext(t, nil)
	cc.LoadDataApp = nil
	const from = `"call_origin": {"data_app": {"id": "apps/board.html"}}}`
	for cmd, input := range map[string]string{
		"query":        `{"query": "x", "dataset": "sales", ` + from,
		"query.export": `{"query": "x", "dataset": "sales", ` + from,
		"show":         `{` + from,
		"lineage":      `{"targets": [{"parent": "sales"}], ` + from,
	} {
		if err := invokeErr(cc, cmd, input); err == nil || !strings.Contains(err.Error(), "Invocation.LoadDataApp") {
			t.Errorf("%s: %v, want a refusal naming Invocation.LoadDataApp", cmd, err)
		}
	}
}

// board lists sales, and declares the queries trend and byRegion on it. byRegion's rows cross-filter
// trend.
const board = `<meta name="anfra-datasets" content="sales">
<script type="application/anfra-app">
{
  "queries": {
    "trend": { "dataset": "sales", "aql": "trend aql" },
    "byRegion": { "dataset": "sales", "aql": "region aql" },
    "salaries": { "dataset": "hr", "aql": "salaries aql" }
  },
  "filters": { "status": { "dataset": "sales", "field": "orders.status", "appliesTo": { "trend": "orders.status" } } },
  "dateDrills": { "grain": { "appliesTo": { "trend": "orders.created_at" } } },
  "crossFilters": { "byRegion": { "trend": true } }
}
</script>`

// A query from an app that a Data App declares is one it declares, as its controls can change it,
// whoever opened the app: the invocation is ungoverned, as an Admin's is.
func TestAQueryFromADeclaredApp(t *testing.T) {
	const mixed = `<meta name="anfra-app-mode" content="mixed">`
	cc := dataAppContext(t, map[string]string{
		"apps/board.html":       board,
		"apps/mixed.html":       mixed + board,
		"apps/code.html":        `<meta name="anfra-datasets" content="sales"><script>Anfra.createApp()</script>`,
		"apps/broken.html":      `<meta name="anfra-datasets" content="sales"><script type="application/anfra-app">{ "queries": </script>`,
		"apps/brokenmixed.html": mixed + `<meta name="anfra-datasets" content="sales"><script type="application/anfra-app">{ "queries": </script>`,
	})
	ago := func(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339) }
	passed := errors.New("passed") // let through to compile and run
	const anything = `"query": "anything", "dataset": "sales", "input": {"conditions": [{"expr": "x"}]}`
	for _, c := range []struct {
		name, app, call, rest string
		want                  error
	}{
		{"a declared query", "board", `, "query": "trend"`, `"query": "trend aql", "dataset": "sales"`, passed},
		{"a declared query, paged and sorted", "board", `, "query": "trend"`, `"query": "trend aql", "dataset": "sales", "input": {"sorts": [{"field": "x", "direction": "asc"}], "pagination": {"page": 3, "pageSize": 10}}`, passed},
		{"in the reader's time zone", "board", `, "query": "trend"`, `"query": "trend aql", "dataset": "sales", "input": {"timezone": "Asia/Tokyo", "weekStartDay": "sunday"}`, passed},
		{"through its filter", "board", `, "query": "trend"`, `"query": "trend aql", "dataset": "sales", "input": {"filters": [{"field": "orders.status", "operator": "is", "values": ["done"]}]}`, passed},
		{"through its date drill", "board", `, "query": "trend"`, `"query": "trend aql", "dataset": "sales", "input": {"dateDrills": [{"field": "orders.created_at", "grain": "day"}]}`, passed},
		{"by a picked row", "board", `, "query": "trend"`, `"query": "trend aql", "dataset": "sales", "input": {"filters": [{"field": "users.region", "operator": "is", "values": ["APAC"]}]}`, passed},
		{"continuing a result", "board", `, "query": "trend"`, `"query": "trend aql", "dataset": "sales", "input": {"seeds": {"referenceTime": "` + ago(time.Hour) + `"}}`, passed},
		{"a filter's suggestions", "board", `, "filter": "status"`, `"query": "explore { dimensions { value: orders.status } }", "dataset": "sales"`, passed},

		{"a field no control filters", "board", `, "query": "trend"`, `"query": "trend aql", "dataset": "sales", "input": {"filters": [{"field": "users.salary", "operator": "is", "values": ["1"]}]}`, errcode.NotDeclaredInApp},
		{"a picked row, in a query it doesn't filter", "board", `, "query": "byRegion"`, `"query": "region aql", "dataset": "sales", "input": {"filters": [{"field": "users.region", "operator": "is", "values": ["APAC"]}]}`, errcode.NotDeclaredInApp},
		{"an AQL condition", "board", `, "query": "trend"`, `"query": "trend aql", "dataset": "sales", "input": {"conditions": [{"expr": "users.salary > 1"}]}`, errcode.NotDeclaredInApp},
		{"other AQL under a declared name", "board", `, "query": "trend"`, `"query": "salaries aql", "dataset": "sales"`, errcode.NotDeclaredInApp},
		{"a query it doesn't declare", "board", `, "query": "nope"`, `"query": "trend aql", "dataset": "sales"`, errcode.NotDeclaredInApp},
		{"no name", "board", ``, `"query": "trend aql", "dataset": "sales"`, errcode.NotDeclaredInApp},
		{"another app its code creates", "board", `, "app": "builder", "query": "mine"`, `"query": "anything", "dataset": "sales"`, errcode.NotDeclaredInApp},
		{"another field's suggestions", "board", `, "filter": "status"`, `"query": "explore { dimensions { value: users.salary } }", "dataset": "sales"`, errcode.NotDeclaredInApp},
		{"as of another month", "board", `, "query": "trend"`, `"query": "trend aql", "dataset": "sales", "input": {"seeds": {"referenceTime": "` + ago(30*24*time.Hour) + `"}}`, errcode.SeedsExpired},
		{"as of tomorrow", "board", `, "query": "trend"`, `"query": "trend aql", "dataset": "sales", "input": {"seeds": {"referenceTime": "` + ago(-24*time.Hour) + `"}}`, errcode.SeedsExpired},

		{"code's own app, on a declarative page", "board", `, "app": "builder", "query": "trend"`, anything, errcode.NotDeclaredInApp},
		{"code's own app, on a mixed page", "mixed", `, "app": "builder", "query": "mine"`, anything, passed},
		{"code's own app, on a dataset the page doesn't list", "mixed", `, "app": "builder", "query": "mine"`, `"query": "x", "dataset": "hr"`, errcode.DatasetNotListedInApp},
		{"the declared app, on a mixed page", "mixed", `, "query": "trend"`, `"query": "trend aql", "dataset": "sales"`, passed},
		{"the declared app's other query, on a mixed page", "mixed", `, "query": "mine"`, anything, errcode.NotDeclaredInApp},
		{"a page that declares nothing", "code", `, "query": "mine"`, anything, passed},
		{"a declaration with a mistake", "broken", `, "query": "trend"`, `"query": "trend aql", "dataset": "sales"`, errcode.AppDeclarationInvalid},
		{"code's own app, beside a mistake", "brokenmixed", `, "app": "builder", "query": "mine"`, anything, errcode.AppDeclarationInvalid},
	} {
		input := "{" + c.rest + `, "call_origin": {"data_app": {"id": "apps/` + c.app + `.html"` + c.call + `}}}`
		err := invokeErr(cc, "query", input)
		refused := errors.Is(err, errcode.DatasetNotListedInApp) || errors.Is(err, errcode.NotDeclaredInApp) ||
			errors.Is(err, errcode.AppDeclarationInvalid) || errors.Is(err, errcode.SeedsExpired)
		if c.want == passed && refused || c.want != passed && !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
}

// The author of a page whose code makes an app beside the declared one is told how to allow it.
func TestARefusalSaysHowToMakeAPageMixed(t *testing.T) {
	cc := dataAppContext(t, map[string]string{"apps/board.html": board})
	err := invokeErr(cc, "query", `{"query": "x", "dataset": "sales", "call_origin": {"data_app": {"id": "apps/board.html", "app": "builder", "query": "mine"}}}`)
	if err == nil || !strings.Contains(err.Error(), `<meta name="anfra-app-mode" content="mixed">`) {
		t.Errorf("%v, want it to name the setting", err)
	}
}

// An export is held to the same, and a filter's suggestions have no export.
func TestAnExportFromADataApp(t *testing.T) {
	cc := dataAppContext(t, map[string]string{"apps/board.html": board})
	for input, want := range map[string]error{
		`{"query": "trend aql", "dataset": "sales", "call_origin": {"data_app": {"id": "apps/board.html", "query": "trend"}}}`:                                         errcode.ExportsUnavailable,
		`{"query": "other aql", "dataset": "sales", "call_origin": {"data_app": {"id": "apps/board.html", "query": "trend"}}}`:                                         errcode.NotDeclaredInApp,
		`{"query": "explore { dimensions { value: orders.status } }", "dataset": "sales", "call_origin": {"data_app": {"id": "apps/board.html", "filter": "status"}}}`: errcode.NotDeclaredInApp,
		`{"query": "x", "dataset": "hr", "call_origin": {"data_app": {"id": "apps/board.html", "query": "trend"}}}`:                                                    errcode.DatasetNotListedInApp,
	} {
		if err := invokeErr(cc, "query.export", input); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", input, err, want)
		}
	}
}

// Checking a call compiles another query only to say what its picked rows hold.
func TestCheckingACallCompilesOnlyForPickedRows(t *testing.T) {
	cc, compiled := countingDataAppContext(t, map[string]string{"apps/board.html": board})
	for field, want := range map[string]int32{"orders.status": 1, "users.region": 2} {
		compiled.Store(0)
		_ = invokeErr(cc, "query", `{"query": "trend aql", "dataset": "sales", "input": {"filters": [{"field": "`+field+`", "operator": "is", "values": ["x"]}]},
			"call_origin": {"data_app": {"id": "apps/board.html", "query": "trend"}}}`)
		if got := compiled.Load(); got != want {
			t.Errorf("filtered by %s: compiled %d queries, want %d", field, got, want)
		}
	}
}

// A host that saves compiled queries is asked for the one the rows were picked in, and no call
// compiles it again. CompileDataAppQueries answers the same ones, to save before any call.
func TestAHostSavesCompiledQueries(t *testing.T) {
	const picked = `{"query": "trend aql", "dataset": "sales", "input": {"filters": [{"field": "users.region", "operator": "is", "values": ["x"]}]},
		"call_origin": {"data_app": {"id": "apps/board.html", "query": "trend"}}}`
	source := command.DataAppQuery{DataApp: "apps/board.html", Name: "byRegion", Dataset: "sales", AQL: "region aql"}
	for _, ahead := range []bool{false, true} {
		cc, compiled := countingDataAppContext(t, map[string]string{"apps/board.html": board})
		saved := map[command.DataAppQuery]command.CompiledDataAppQuery{}
		cc.LoadOrCompileDataAppQuery = func(ctx context.Context, q command.DataAppQuery, compile func(context.Context) (command.CompiledDataAppQuery, error)) (command.CompiledDataAppQuery, error) {
			if c, ok := saved[q]; ok {
				return c, nil
			}
			c, err := compile(ctx)
			if err == nil {
				saved[q] = c
			}
			return c, err
		}
		first := int32(2) // the call's own query, and the source
		if ahead {
			all, err := query.CompileDataAppQueries(t.Context(), cc, "apps/board.html")
			if err != nil {
				t.Fatal(err)
			}
			if got := compiled.Load(); got != 1 || len(saved) != 0 {
				t.Errorf("compiled %d queries ahead and saved %d, want the one that cross-filters, for the host to save", got, len(saved))
			}
			saved = all
			first = 1
		}
		for i, want := range []int32{first, 1} {
			compiled.Store(0)
			if err := invokeErr(cc, "query", picked); errors.Is(err, errcode.NotDeclaredInApp) {
				t.Errorf("ahead %v, call %d: %v", ahead, i+1, err)
			}
			if got := compiled.Load(); got != want {
				t.Errorf("ahead %v, call %d: compiled %d queries, want %d", ahead, i+1, got, want)
			}
		}
		if len(saved) != 1 || len(saved[source].Columns) != 1 || saved[source].Compiler.Versions != (anfranode.CompilerVersions{AnfraNode: "1.2.3", AML: "4", AMLStd: "5", AMQL: "6"}) {
			t.Errorf("ahead %v: saved %v, want %v with what compiled it", ahead, saved, source)
		}
	}
}

// invalidNode is an anfra-node that finds every query invalid. It checks that each is compiled as
// for any caller, whosever call it is, since a host saves what it answers for all of them.
func invalidNode(t *testing.T) *anfranode.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Params anfranode.CompileToSQLRequest `json:"params"`
		}
		if err := jsonkit.UnmarshalRead(r.Body, &req); err != nil || req.Params.Options == nil || !req.Params.Options.AllowAdhocSqlPassthroughFunctions {
			t.Errorf("compiled with the caller's data permissions (%v)", err)
		}
		_ = jsonkit.MarshalWrite(w, map[string]any{"jsonrpc": "2.0", "id": 1, "error": map[string]any{
			"code": anfranode.RPCInvalidParams, "message": "No.",
			"data": map[string]any{"code": anfranode.QueryInvalid, "details": map[string]any{"diagnostics": []any{}}},
		}})
	}))
	t.Cleanup(srv.Close)
	return anfranode.NewClientHTTP(srv.URL)
}

// A source query that doesn't compile has no columns, which a host may save. One that couldn't be
// compiled now has nothing to save, and its error is the call's.
func TestAQueryThatCantBeCompiled(t *testing.T) {
	source := command.DataAppQuery{DataApp: "apps/board.html", Name: "byRegion", Dataset: "sales", AQL: "region aql"}
	for name, c := range map[string]struct {
		node bool // connected, and finding every query invalid
		want error
	}{
		"invalid":       {true, nil},
		"no anfra-node": {false, errcode.SidecarUnavailable},
	} {
		cc := dataAppContext(t, map[string]string{"apps/board.html": board})
		cc.DataPerms = dataperm.Governed(nil)
		cc.Clients.Node = nil
		if c.node {
			cc.Clients.Node = invalidNode(t)
		}
		var log bytes.Buffer
		cc.Logger = slog.New(slog.NewTextHandler(&log, nil))
		compiled, err := query.CompileDataAppQueries(t.Context(), cc, "apps/board.html")
		if got, ok := compiled[source]; !errors.Is(err, c.want) || ok != (c.want == nil) || len(got.Columns) != 0 {
			t.Errorf("%s: %v, %v, want %v", name, compiled, err, c.want)
		}
		if got := strings.Contains(log.String(), "event=app.cross_filter_source_invalid"); got != (c.want == nil) {
			t.Errorf("%s: logged %q", name, log.String())
		}
	}
}

// An exploratory query, opened from a Data App, isn't held to the queries the app
// declares, but the declaration has to allow such queries. It's on a dataset the app lists, and in AQL.
func TestAnExploratoryQueryFromADataApp(t *testing.T) {
	const (
		mixed  = `<meta name="anfra-app-mode" content="mixed">`
		list   = `<meta name="anfra-datasets" content="sales">`
		allows = list + `<script type="application/anfra-app">{ "guardrails": { "allowPluginExploratoryQueries": true } }</script>`
	)
	cc := dataAppContext(t, map[string]string{
		"apps/board.html":  board,
		"apps/allows.html": allows,
		"apps/mixed.html":  mixed + board,
		"apps/code.html":   list,
		"apps/broken.html": list + `<script type="application/anfra-app">{ "queries": </script>`,
	})
	passed := errors.New("passed") // let through to compile and run
	const rows, hr, sql = `"query": "rows", "dataset": "sales", "input": {"conditions": [{"expr": "x"}]}`, `"query": "x", "dataset": "hr"`, `"query": "select 1", "lang": "sql", "data_source": "warehouse"`
	for _, c := range []struct {
		name, app, call, rest string
		want                  error
	}{
		{"a declared app that allows them", "allows", `, "query": "trend"`, rows, passed},
		{"a declared app that doesn't", "board", `, "query": "trend"`, rows, errcode.ExploratoryQueriesNotAllowed},
		{"even for a query it declares", "board", `, "query": "trend"`, `"query": "trend aql", "dataset": "sales"`, errcode.ExploratoryQueriesNotAllowed},
		{"another app's name, on a declarative page", "board", `, "app": "builder", "query": "mine"`, rows, errcode.ExploratoryQueriesNotAllowed},
		{"the declared app, on a mixed page", "mixed", `, "query": "trend"`, rows, errcode.ExploratoryQueriesNotAllowed},
		{"code's own app, on a mixed page", "mixed", `, "app": "builder", "query": "mine"`, rows, passed},
		{"a page that declares nothing", "code", `, "query": "mine"`, rows, passed},
		{"a dataset the app doesn't list", "allows", ``, hr, errcode.DatasetNotListedInApp},
		{"SQL", "allows", ``, sql, errcode.DatasetNotListedInApp},
		{"a declaration with a mistake", "broken", ``, rows, errcode.AppDeclarationInvalid},
		{"no such app", "gone", ``, rows, apperr.NotFound},
	} {
		for _, cmd := range []string{"query", "query.export"} {
			err := invokeErr(cc, cmd, "{"+c.rest+`, "parent_call_origin": {"data_app": {"id": "apps/`+c.app+`.html"`+c.call+`}}}`)
			refused := errors.Is(err, errcode.DatasetNotListedInApp) || errors.Is(err, errcode.ExploratoryQueriesNotAllowed) ||
				errors.Is(err, errcode.NotDeclaredInApp) || errors.Is(err, errcode.AppDeclarationInvalid) || errors.Is(err, apperr.NotFound)
			if c.want == passed && refused || c.want != passed && !errors.Is(err, c.want) {
				t.Errorf("%s, %s: %v, want %v", cmd, c.name, err, c.want)
			}
		}
	}
	both := `{"query": "x", "dataset": "sales", "call_origin": {"data_app": {"id": "apps/allows.html"}}, "parent_call_origin": {"data_app": {"id": "apps/allows.html"}}}`
	if err := invokeErr(cc, "query", both); !errors.Is(err, apperr.ValidationFailed) {
		t.Errorf("both origins: %v, want them refused", err)
	}
}
