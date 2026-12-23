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
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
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

	_, err := Invoke(t.Context(), cc, "sl.add", []byte(`{"tables":["public.orders"],"data_source":"warehouse"}`))
	if !errors.Is(err, repo.WriteFailed) || !strings.Contains(apperr.From(err).Response("").Message, want.Path) {
		t.Fatalf("write failure = %v", err)
	}
	if len(node.calls) != 1 || node.params[0]["context"].(map[string]any)["revision"] == nil {
		t.Fatalf("calls = %v, params = %+v", node.calls, node.params)
	}
}

func TestSLWritesGeneratedContentToTheLocalRepo(t *testing.T) {
	local := repo.Resolve(t.TempDir())
	model := anfranode.SLGeneratedModel{ModelName: "orders", Path: "models/orders.model.aml", Content: "Model orders {}\n", Changed: true}
	path := filepath.Join(local.Dir, model.Path)
	var params map[string]any
	run := func(name, args string, answer anfranode.SLGenerateResult) sl.SLResult {
		t.Helper()
		var node fakeNode
		srv := node.serve(t, answer)
		cc := command.CommandContext{
			Clients: command.Clients{Node: anfranode.NewClientHTTP(srv.URL)},
			Repo:    local.Repo(), AllowLocalRepo: true, DataPerms: dataperm.Ungoverned(),
		}
		result, err := Invoke(t.Context(), cc, name, []byte(args))
		if err != nil {
			t.Fatal(err)
		}
		params = node.params[0]
		return result.(sl.SLResult)
	}
	content := func(path string) string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	customers := anfranode.SLGeneratedModel{ModelName: "customers", Path: "models/customers.model.aml", Content: "Model customers {}\n", Changed: true}
	got := run("sl.add", `{"tables":["public.orders","public.customers"],"data_source":"warehouse"}`, anfranode.SLGenerateResult{Models: []anfranode.SLGeneratedModel{model, customers}})
	if content(path) != model.Content || content(filepath.Join(local.Dir, customers.Path)) != customers.Content ||
		len(got.Models) != 2 || got.Models[1].Path != customers.Path || !got.Models[1].Changed || got.Message != "Wrote 2 models." {
		t.Fatalf("sl.add = %+v", got)
	}
	if tables, _ := params["tables"].([]any); len(tables) != 2 || params["dataSource"] != "warehouse" || params["models"] != nil {
		t.Fatalf("sl.add params = %+v", params)
	}

	// Only a model whose content changed is written.
	past := time.Unix(1000, 0)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	unchanged := model
	unchanged.Changed = false
	customers.Content = "// updated\n" + customers.Content
	got = run("sl.update", `{"models":["orders","customers"]}`, anfranode.SLGenerateResult{Models: []anfranode.SLGeneratedModel{unchanged, customers}})
	if info, err := os.Stat(path); err != nil || !info.ModTime().Equal(past) {
		t.Fatalf("the unchanged model was written: %v, %v", info, err)
	}
	if content(filepath.Join(local.Dir, customers.Path)) != customers.Content || got.Models[0].Changed || got.Message != "Wrote 1 model. 1 model is up to date." {
		t.Fatalf("sl.update = %+v", got)
	}
	if models, _ := params["models"].([]any); len(models) != 2 || models[1] != "customers" || params["tables"] != nil {
		t.Fatalf("sl.update params = %+v", params)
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
		{"sl.add", `{"tables":["public.orders","public.customers"],"data_source":"warehouse"}`, "dataSource", "data_source"},
		{"sl.add", `{"tables":["public.orders","public.customers"],"data_source":"warehouse"}`, "tables[1]", "tables[1]"},
		{"sl.update", `{"models":["sales.orders"]}`, "models[0]", "models[0]"},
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
