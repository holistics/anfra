package app

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/command"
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
func dataAppContext(t *testing.T, apps map[string]string) command.CommandContext {
	t.Helper()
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
			result = anfranode.CompileToSQLResult{SQL: "select 1", AQL: "q", DataSource: anfranode.CompileDataSource{Name: "gone"}}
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
		DataApp: func(_ context.Context, id string) (dataapp.App, error) {
			definition, ok := apps[id]
			if !ok {
				return dataapp.App{}, apperr.New(apperr.NotFound, "There's no such Data App.")
			}
			return dataapp.Read([]byte(definition)), nil
		},
	}
}

func invokeErr(cc command.CommandContext, cmd, input string) error {
	_, err := Invoke(context.Background(), cc, cmd, []byte(input))
	return err
}

// Whoever opened a Data App, its calls may name only the datasets it lists. A call from no Data App
// is held to none.
func TestACallFromADataApp(t *testing.T) {
	const list = `<meta name="anfra-datasets" content="sales">`
	// An app declaration adds nothing to the list, whether it's right or not.
	const declares = `<script type="application/anfra-app">{ "queries": { "q": { "dataset": "hr", "aql": "x" } } `
	cc := dataAppContext(t, map[string]string{
		"apps/board.html":    list,
		"apps/blank.html":    `<title>Blank</title>`,
		"apps/declared.html": list + declares + `}</script>`,
		"apps/broken.html":   list + declares + `</script>`,
		"apps/nolist.html":   declares + `}</script>`,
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
		{"query", "", hr, passed},
		{"query", "", sql, passed},

		{"show", "board", `"fqn": "sales"`, passed},
		{"show", "board", `"fqn": "hr"`, errcode.DatasetNotListedInApp},
		{"show", "declared", `"fqn": "hr"`, errcode.DatasetNotListedInApp},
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
	cc.DataApp = nil
	const from = `"call_origin": {"data_app": {"id": "apps/board.html"}}}`
	for cmd, input := range map[string]string{
		"query":        `{"query": "x", "dataset": "sales", ` + from,
		"query.export": `{"query": "x", "dataset": "sales", ` + from,
		"show":         `{` + from,
		"lineage":      `{"targets": [{"parent": "sales"}], ` + from,
	} {
		if err := invokeErr(cc, cmd, input); err == nil || !strings.Contains(err.Error(), "Invocation.DataApp") {
			t.Errorf("%s: %v, want a refusal naming Invocation.DataApp", cmd, err)
		}
	}
}
