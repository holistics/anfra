package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/command/sl"
	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/jsonkit"
)

// generated is anfra-node's sl.generate answer of one model.
func generated(model anfranode.SLGeneratedModel) anfranode.SLGenerateResult {
	return anfranode.SLGenerateResult{Models: []anfranode.SLGeneratedModel{model}}
}

func TestSLAddReportsManagedRepoWriteFailure(t *testing.T) {
	var node fakeNode
	want := anfranode.SLGeneratedModel{ModelName: "public_orders", Path: "models/public_orders.model.aml", Content: "Model public_orders {}", Changed: true, Warnings: []string{}}
	srv := node.serve(t, generated(want))
	cc := command.CommandContext{
		Clients: command.Clients{Node: anfranode.NewClientHTTP(srv.URL)},
		Repo:    managedRepo(t), DataPerms: dataperm.Ungoverned(),
	}

	_, err := Invoke(t.Context(), cc, "sl.add", []byte(`{"table":"public.orders","data_source":"warehouse"}`))
	if !errors.Is(err, repo.WriteFailed) || !strings.Contains(apperr.From(err).Response("").Message, want.Path) {
		t.Fatalf("write failure = %v", err)
	}
	if len(node.calls) != 1 || node.calls[0] != "sl.generate" {
		t.Fatalf("calls = %v", node.calls)
	}

	params := node.params[0]
	ctx := params["context"].(map[string]any)
	tables, _ := params["tables"].([]any)
	if len(tables) != 1 || tables[0] != "public.orders" || params["dataSource"] != "warehouse" || params["models"] != nil ||
		ctx["revision"] == nil || ctx["dataSources"] != nil {
		t.Fatalf("params = %+v", params)
	}
}

func TestSLWritesGeneratedContentToTheLocalRepo(t *testing.T) {
	local := repo.Resolve(t.TempDir())
	model := anfranode.SLGeneratedModel{ModelName: "orders", Path: "models/orders.model.aml", Content: "Model orders {}\n", Changed: true}
	path := filepath.Join(local.Dir, model.Path)
	run := func(name, args string) {
		t.Helper()
		var node fakeNode
		srv := node.serve(t, generated(model))
		cc := command.CommandContext{
			Clients: command.Clients{Node: anfranode.NewClientHTTP(srv.URL)},
			Repo:    local.Repo(), AllowLocalRepo: true, DataPerms: dataperm.Ungoverned(),
		}
		answer, err := Invoke(t.Context(), cc, name, []byte(args))
		if err != nil {
			t.Fatal(err)
		}
		got := answer.(sl.Result)
		content, err := os.ReadFile(path)
		if err != nil || string(content) != model.Content || got.Path != model.Path {
			t.Fatalf("%s: result %+v, file %q, read error %v", name, got, content, err)
		}
	}
	run("sl.add", `{"table":"public.orders","data_source":"warehouse"}`)

	model.Content = "// updated\n" + model.Content
	run("sl.update", `{"model_name":"orders"}`)

	past := time.Unix(1000, 0)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	model.Changed = false
	run("sl.update", `{"model_name":"orders"}`)
	info, err := os.Stat(path)
	if err != nil || !info.ModTime().Equal(past) {
		t.Fatalf("unchanged model attributes: %v, %v", info, err)
	}
}

// Each command asks for one model, so any other number of models is anfra-node's
// fault, and nothing is written.
func TestSLRefusesAnAnswerOfOtherThanOneModel(t *testing.T) {
	model := anfranode.SLGeneratedModel{ModelName: "orders", Path: "orders.aml", Content: "Model orders {}", Changed: true}
	for _, answer := range []anfranode.SLGenerateResult{{}, {Models: []anfranode.SLGeneratedModel{model, model}}} {
		for name, args := range map[string]string{
			"sl.add":    `{"table":"public.orders","data_source":"warehouse"}`,
			"sl.update": `{"model_name":"orders"}`,
		} {
			local := repo.Resolve(t.TempDir())
			var node fakeNode
			srv := node.serve(t, answer)
			cc := command.CommandContext{
				Clients: command.Clients{Node: anfranode.NewClientHTTP(srv.URL)},
				Repo:    local.Repo(), AllowLocalRepo: true, DataPerms: dataperm.Ungoverned(),
			}
			if _, err := Invoke(t.Context(), cc, name, []byte(args)); err == nil {
				t.Fatalf("%s accepted %d models", name, len(answer.Models))
			}
			if entries, err := os.ReadDir(local.Dir); err != nil || len(entries) != 0 {
				t.Fatalf("%s: repo after %d models = %v, %v", name, len(answer.Models), entries, err)
			}
		}
	}
}

// refusingNode answers every call with anfra-node's refusal of the param at path.
func refusingNode(t *testing.T, path string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = jsonkit.MarshalWrite(w, map[string]any{"jsonrpc": "2.0", "id": 1, "error": map[string]any{
			"code": -32602, "message": "The param is refused.", "data": map[string]any{"code": "invalid_input", "path": path},
		}})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSLMapsARefusedParamToItsArgument(t *testing.T) {
	for _, tc := range []struct{ command, args, param, field string }{
		{"sl.add", `{"table":"public.orders","data_source":"warehouse"}`, "dataSource", "data_source"},
		{"sl.add", `{"table":"public.orders","data_source":"warehouse"}`, "tables[0]", "table"},
		{"sl.update", `{"model_name":"sales.orders"}`, "models[0]", "model_name"},
	} {
		t.Run(tc.command+" "+tc.param, func(t *testing.T) {
			srv := refusingNode(t, tc.param)
			cc := command.CommandContext{Clients: command.Clients{Node: anfranode.NewClientHTTP(srv.URL)}, Repo: managedRepo(t), DataPerms: dataperm.Ungoverned()}

			_, err := Invoke(context.Background(), cc, tc.command, []byte(tc.args))

			details, ok := apperr.DetailsOf(err, apperr.ValidationFailed)
			if !ok || len(details.Violations) != 1 || details.Violations[0].Field != tc.field {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestSLUpdateUsesManagedSource(t *testing.T) {
	var node fakeNode
	want := anfranode.SLGeneratedModel{ModelName: "sales.orders", Path: "models/orders.model.aml", Content: "Model orders {}"}
	srv := node.serve(t, generated(want))
	cc := command.CommandContext{Clients: command.Clients{Node: anfranode.NewClientHTTP(srv.URL)}, Repo: managedRepo(t), DataPerms: dataperm.Ungoverned()}

	result, err := Invoke(context.Background(), cc, "sl.update", []byte(`{"model_name":"sales::orders"}`))
	if err != nil {
		t.Fatal(err)
	}

	file, ok := result.(sl.Result)
	if !ok || file.Changed == nil || *file.Changed || file.Path != want.Path {
		t.Fatalf("file = %+v", result)
	}
	params := node.params[0]
	models, _ := params["models"].([]any)
	if len(node.calls) != 1 || node.calls[0] != "sl.generate" || len(models) != 1 || models[0] != "sales::orders" || params["tables"] != nil {
		t.Fatalf("calls = %v, params = %+v", node.calls, node.params)
	}
	if params["context"].(map[string]any)["revision"] == nil {
		t.Fatal("missing managed revision")
	}
}

func TestIngestContinuesWhenADataSourceCannotBeRead(t *testing.T) {
	var node fakeNode
	srv := node.serve(t, nil)
	cc := command.CommandContext{
		Clients: command.Clients{Node: anfranode.NewClientHTTP(srv.URL), CanalQuery: canalquery.NewClient("http://unused", false)},
		Repo:    managedRepo(t), DataPerms: dataperm.Governed(nil),
		DataSources: datasource.Set{"warehouse": {Name: "warehouse", DBType: "postgresql"}},
	}

	result, err := Invoke(context.Background(), cc, "ingest", []byte(`{"source":"aml"}`))
	if err != nil || result != "ingest complete" {
		t.Fatalf("ingest = %v, %v", result, err)
	}
	if len(node.calls) != 1 || node.calls[0] != "catalog.ingest" || node.params[0]["source"] != "aml" {
		t.Fatalf("calls = %v, params = %+v", node.calls, node.params)
	}
	if node.params[0]["context"].(map[string]any)["dataSources"] != nil {
		t.Fatal("a data source that failed to read reached Node")
	}
}
