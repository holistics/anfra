package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/command/catalog"
	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/jsonkit"
)

// fakeLineageNode is an anfra-node that answers catalog.lineage with answer,
// and keeps the params it was called with.
func fakeLineageNode(t *testing.T, answer string) (*anfranode.Client, *anfranode.CatalogLineageRequest) {
	t.Helper()
	var got anfranode.CatalogLineageRequest
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string                          `json:"method"`
			Params anfranode.CatalogLineageRequest `json:"params"`
		}
		if err := jsonkit.UnmarshalRead(r.Body, &req); err != nil || req.Method != "catalog.lineage" {
			t.Errorf("rpc %q, %v", req.Method, err)
		}
		got = req.Params
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":` + answer + `}`))
	}))
	t.Cleanup(node.Close)
	return anfranode.NewClientHTTP(node.URL), &got
}

func TestLineageDeclaresAnfraNodeAndCanalQuery(t *testing.T) {
	cmd, ok := Find("lineage")
	if !ok {
		t.Fatal("lineage command was not registered")
	}
	if needs := cmd.Needs([]byte(`{"targets":[{"parent":"orders","child":"amount"}]}`)); !needs.Node || !needs.CanalQuery {
		t.Fatalf("lineage sidecars = %+v, want anfra-node and canal-query", needs)
	}
}

func lineageContext(node *anfranode.Client, dir string) command.CommandContext {
	return command.CommandContext{
		Clients:        command.Clients{Node: node, CanalQuery: canalquery.NewClient("http://127.0.0.1:9000/", false)},
		Repo:           repo.Local{Dir: dir, ID: "repo-1", ConfigDir: filepath.Join(dir, ".anfra")}.Repo(),
		AllowLocalRepo: true,
		DataPerms:      dataperm.Ungoverned(),
	}
}

// Each target goes to anfra-node by its parent and child, trimmed, or by its
// parent alone, and comes back as it was asked, in the order asked, a target
// that failed among them.
func TestLineageTracesEachTarget(t *testing.T) {
	node, got := fakeLineageNode(t, `{"results":[`+
		`{"target":{"parent":"ecommerce","child":"revenue"},"query":"needed_by:(id:\"aml.metric:revenue\")","diagram":{"version":2,"query":"needed_by:(id:\"aml.metric:revenue\")","total":0,"matched":[],"schema":{"edges":{},"types":{}},"layers":[],"cards":[]}},`+
		`{"target":{"parent":"orders","child":"amount"},"query":"","error":"parent \"orders\" has no child \"amount\""},`+
		`{"target":{"parent":"customers"},"query":"needed_by:(id:\"aml.model:customers\")","error":"boom"}]}`)
	dir := t.TempDir()
	cc := lineageContext(node, dir)

	out, err := Invoke(context.Background(), cc, "lineage", []byte(`{"targets":[{"parent":" ecommerce ","child":"revenue "},{"parent":"orders","child":"amount"},{"parent":"customers "}],"limit":5,"offset":10}`))
	if err != nil {
		t.Fatal(err)
	}
	want := anfranode.CatalogLineageRequest{
		Context: anfranode.CatalogContext{
			RepoRef: anfranode.RepoRef{RepoID: "repo-1", RepoPath: dir, Files: []string{}}, CanalQueryBaseURL: "http://127.0.0.1:9000",
		},
		Targets: []anfranode.LineageTarget{{Parent: "ecommerce", Child: "revenue"}, {Parent: "orders", Child: "amount"}, {Parent: "customers"}},
		Limit:   5, Offset: 10,
	}
	if !reflect.DeepEqual(*got, want) {
		t.Errorf("sent %+v, want %+v", *got, want)
	}
	res := out.(catalog.LineageResult)
	asked := anfranode.LineageTarget{Parent: " ecommerce ", Child: "revenue "}
	if len(res.Results) != 3 || res.Results[0].Target != asked || res.Results[0].Diagram == nil ||
		res.Results[1].Target != want.Targets[1] || res.Results[1].Error != `parent "orders" has no child "amount"` || res.Results[1].Diagram != nil ||
		res.Results[2].Target != (anfranode.LineageTarget{Parent: "customers "}) || res.Results[2].Error != "boom" {
		t.Errorf("answer = %+v", res)
	}
}

// An answer for another target than the one asked, in its place, is an error,
// not that target's lineage.
func TestLineageRefusesAnAnswerForAnotherTarget(t *testing.T) {
	node, _ := fakeLineageNode(t, `{"results":[`+
		`{"target":{"parent":"orders","child":"amount"},"query":"needed_by:(fqn:orders.amount)","error":"boom"},`+
		`{"target":{"parent":"ecommerce","child":"revenue"},"query":"needed_by:(fqn:ecommerce.revenue)","error":"boom"}]}`)
	_, err := Invoke(context.Background(), lineageContext(node, t.TempDir()), "lineage",
		[]byte(`{"targets":[{"parent":"ecommerce","child":"revenue"},{"parent":"orders","child":"amount"}]}`))
	if err == nil {
		t.Fatal("answers out of order were taken")
	}
}

// A target without a parent, or with a blank child, is refused, by the arg,
// before anfra-node is called.
func TestLineageRefusesWhatIsNotATarget(t *testing.T) {
	node, got := fakeLineageNode(t, `{"results":[]}`)
	cc := lineageContext(node, t.TempDir())
	for _, input := range []string{
		`{}`, `{"targets":[]}`, `{"targets":[{"parent":" ","child":"amount"}]}`, `{"targets":[{"parent":" "}]}`,
		`{"targets":[{"parent":"orders","child":" "}]}`,
	} {
		_, err := Invoke(context.Background(), cc, "lineage", []byte(input))
		if !errors.Is(err, apperr.ValidationFailed) {
			t.Errorf("%s: got %v, want validation_failed", input, err)
		}
	}
	// The schema refuses a target that is not an object with a parent, an
	// empty child, and a limit of no entities.
	for _, input := range []string{
		`{"targets":["orders.amount"]}`, `{"targets":[{"child":"amount"}]}`, `{"targets":[{"parent":"orders","child":""}]}`,
		`{"targets":[{"parent":"orders","child":"amount"}],"limit":0}`,
	} {
		if _, err := Invoke(context.Background(), cc, "lineage", []byte(input)); err == nil {
			t.Errorf("%s was not refused", input)
		}
	}
	if got.Targets != nil {
		t.Errorf("anfra-node was called with %+v", *got)
	}
}
