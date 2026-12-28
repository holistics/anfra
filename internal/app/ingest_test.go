package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/apperr"
)

func TestIngestDeclaresRequiredSidecars(t *testing.T) {
	cmd, ok := Find("ingest")
	if !ok {
		t.Fatal("ingest command was not registered")
	}
	needs := cmd.Needs(nil)
	if !needs.Node || !needs.CanalQuery {
		t.Fatalf("ingest sidecars = %+v, want both anfra-node and canal-query", needs)
	}
}

func TestSearchDeclaresRequiredSidecars(t *testing.T) {
	cmd, ok := Find("search")
	if !ok {
		t.Fatal("search command was not registered")
	}
	needs := cmd.Needs([]byte(`{"query":["revenue"]}`)) // a blank query is refused before any sidecar
	if !needs.Node || !needs.CanalQuery {
		t.Fatalf("search sidecars = %+v, want both anfra-node and canal-query", needs)
	}
}

// A command that needs a sidecar refuses to run without it, as
// sidecar_unavailable, rather than calling a client that is not there.
func TestCommandsRefuseWithoutTheirSidecars(t *testing.T) {
	cc := command.CommandContext{DataPerms: dataperm.Ungoverned()}
	for cmd, input := range map[string]string{
		"ingest":    `{}`,
		"search":    `{"query":["revenue"]}`,
		"lineage":   `{"targets":[{"parent":"orders","child":"amount"}]}`,
		"validate":  `{}`,
		"query":     `{"query":"q","dataset":"d"}`,
		"show":      `{"fqn":"ecommerce"}`,
		"sl.add":    `{"tables":["public.orders"],"data_source":"warehouse"}`,
		"sl.update": `{"models":["public_orders"]}`,
	} {
		if _, err := Invoke(context.Background(), cc, cmd, []byte(input)); !errors.Is(err, errcode.SidecarUnavailable) {
			t.Errorf("%s: got %v, want sidecar_unavailable", cmd, err)
		}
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
	if node.params[0]["dataSources"] != nil {
		t.Fatal("a data source that failed to read reached Node")
	}
}

// unlistable are data sources whose dialects cannot be listed.
type unlistable struct{ datasource.Set }

func (unlistable) Dialects(context.Context) ([]datasource.Dialect, error) {
	return nil, errors.New("no such environment variable")
}

// A repo whose data sources cannot be listed still has a catalog, of its
// context sources alone.
func TestIngestContinuesWithoutDataSourcesItCannotList(t *testing.T) {
	for name, sources := range map[string]datasource.DataSources{"not supplied": nil, "unlistable": unlistable{}} {
		var node fakeNode
		srv := node.serve(t, nil)
		cc := command.CommandContext{
			Clients: command.Clients{Node: anfranode.NewClientHTTP(srv.URL), CanalQuery: canalquery.NewClient("http://unused", false)},
			Repo:    managedRepo(t), DataPerms: dataperm.Ungoverned(),
			DataSources: sources,
		}

		if _, err := Invoke(context.Background(), cc, "ingest", []byte(`{}`)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(node.calls) != 1 || node.calls[0] != "catalog.ingest" || node.params[0]["dataSources"] != nil {
			t.Errorf("%s: calls = %v, params = %+v", name, node.calls, node.params)
		}
	}
}

// A sidecar's own code is what a command that needs it fails with, not hidden
// under a wrap, which would answer internal_server_error.
func TestCommandsKeepASidecarsCode(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close() // nothing listens there now
	cc := command.CommandContext{DataPerms: dataperm.Ungoverned(), Repo: repo.Resolve(t.TempDir()).Repo(), AllowLocalRepo: true,
		Clients: command.Clients{Node: anfranode.NewClientHTTP(srv.URL)}, DataSources: datasource.Set{}}
	for cmd, input := range map[string]string{
		"validate":       `{}`,
		"query.compile":  `{"query":"q","dataset":"d"}`,
		"query.validate": `{"query":"q","dataset":"d"}`,
		"show":           `{"fqn":"ecommerce"}`,
	} {
		_, err := Invoke(context.Background(), cc, cmd, []byte(input))
		if e := apperr.From(err); e == nil || e.Code != errcode.SidecarUnavailable {
			t.Errorf("%s: got %v, want sidecar_unavailable outermost", cmd, err)
		}
	}
}
