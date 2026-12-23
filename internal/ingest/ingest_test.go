package ingest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/jsonkit"
)

// node is a fake anfra-node that records each catalog.ingest request.
func node(t *testing.T, captured *[]anfranode.CatalogIngestRequest) *anfranode.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string                         `json:"method"`
			Params anfranode.CatalogIngestRequest `json:"params"`
		}
		if err := jsonkit.UnmarshalRead(r.Body, &req); err != nil || req.Method != "catalog.ingest" {
			t.Errorf("request %s: %v", req.Method, err)
		}
		*captured = append(*captured, req.Params)
		_ = jsonkit.MarshalWrite(w, map[string]any{"jsonrpc": "2.0", "id": 1})
	}))
	t.Cleanup(srv.Close)
	return anfranode.NewClientHTTP(srv.URL)
}

// warehouses is a fake canal-query. It answers each data source's first two
// statements, its tables' and its columns', with one table of one column, and
// the rest with no rows; and fails every statement of a data source in failing.
// It records the data sources it was asked about.
type warehouses struct {
	mu      sync.Mutex
	failing map[string]bool
	ran     map[string]int
}

func (f *warehouses) serve(t *testing.T) *canalquery.Client {
	t.Helper()
	f.ran = map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var sent struct {
			Dbconfig map[string]any `json:"dbconfig"`
		}
		if err := jsonkit.UnmarshalRead(r.Body, &sent); err != nil {
			t.Error(err)
			return
		}
		name, _ := sent.Dbconfig["name"].(string)
		f.mu.Lock()
		f.ran[name]++
		statement := f.ran[name]
		f.mu.Unlock()

		if f.failing[name] {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = fmt.Fprintln(w, `{"error":"access denied"}`)
			return
		}
		_, _ = fmt.Fprintln(w, `{"__holistics_header__":true,"fields":["database_name","schema_name","table_name","kind","column_name","data_type"],"types":["text","text","text","text","text","text"]}`)
		if statement <= 2 {
			_, _ = fmt.Fprintf(w, "[%q,\"public\",\"orders\",\"table\",\"id\",\"bigint\"]\n", name)
		}
		_, _ = fmt.Fprintln(w, `{"__holistics_trailer__":true,"metadata":{},"http_code":200}`)
	}))
	t.Cleanup(srv.Close)
	return canalquery.NewClient(srv.URL, false)
}

// sources are a repo's data sources, each one's connection naming it, for the
// fake canal-query to tell them apart.
type sources []datasource.Dialect

func (s sources) Dialects(context.Context) ([]datasource.Dialect, error) { return s, nil }
func (s sources) Connection(_ context.Context, name string, _ datasource.DataPermMode) (datasource.DataSource, error) {
	for _, d := range s {
		if d.Name == name {
			return datasource.DataSource{Name: name, DBType: d.DBType, Connection: map[string]any{"name": name}}, nil
		}
	}
	return datasource.DataSource{}, datasource.ErrUnknown
}

func localRepo(t *testing.T) (repo.Repo, string) {
	t.Helper()
	dir := t.TempDir()
	return repo.Local{Dir: dir, ID: "repo-123", DataDir: filepath.Join(t.TempDir(), "repos", "repo-123"), ConfigDir: filepath.Join(dir, ".anfra")}.Repo(), dir
}

func TestRunSendsTheSnapshotOfEverySourceWithAConnector(t *testing.T) {
	var captured []anfranode.CatalogIngestRequest
	var canal warehouses
	r, dir := localRepo(t)
	client := canal.serve(t)
	cc := command.CommandContext{
		Clients: command.Clients{Node: node(t, &captured), CanalQuery: client},
		Repo:    r, DataPerms: dataperm.Ungoverned(), TenantID: "org",
		DataSources: sources{{Name: "duck", DBType: "duckdb"}, {Name: "pg", DBType: "postgresql"}, {Name: "pg_dev", DBType: "postgresql"}, {Name: "sf", DBType: "snowflake"}},
	}

	res, err := Run(context.Background(), cc, "warehouse")
	if err != nil || res != "ingest complete" {
		t.Fatalf("Run = %q, %v", res, err)
	}

	req := captured[0]
	if req.Source != "warehouse" || req.Context != (anfranode.CatalogContext{RepoRef: anfranode.RepoRef{RepoID: "repo-123", RepoPath: dir}, CanalQueryBaseURL: client.BaseURL()}) {
		t.Fatalf("request = %+v", req)
	}
	var names []string
	for _, dataSource := range req.DataSources {
		names = append(names, dataSource.Name+":"+dataSource.DBType)
		table := dataSource.Snapshot.Tables[0]
		if table.FQName.Catalog != dataSource.Name || len(table.Columns) != 1 || len(dataSource.Snapshot.Warnings) != 0 {
			t.Errorf("%s's snapshot = %+v", dataSource.Name, dataSource.Snapshot)
		}
	}
	if !reflect.DeepEqual(names, []string{"pg:postgresql", "pg_dev:postgresql", "sf:snowflake"}) {
		t.Fatalf("data sources = %v", names)
	}
	if canal.ran["duck"] != 0 {
		t.Fatal("a data source with no connector was queried")
	}
}

func TestRunLeavesOutADataSourceItCannotRead(t *testing.T) {
	var captured []anfranode.CatalogIngestRequest
	canal := warehouses{failing: map[string]bool{"pg": true}}
	r, _ := localRepo(t)
	cc := command.CommandContext{
		Clients: command.Clients{Node: node(t, &captured), CanalQuery: canal.serve(t)},
		Repo:    r, DataPerms: dataperm.Ungoverned(), TenantID: "org",
		DataSources: sources{{Name: "pg", DBType: "postgresql"}, {Name: "sf", DBType: "snowflake"}},
	}

	if _, err := Run(context.Background(), cc, ""); err != nil || len(captured[0].DataSources) != 1 || captured[0].DataSources[0].Name != "sf" {
		t.Fatalf("Run = %+v, %v", captured, err)
	}

	// A governed invocation may not run the schema queries, so it leaves them
	// all out, and the catalog is still built.
	captured = nil
	cc.DataPerms = dataperm.Governed(nil)
	if _, err := Run(context.Background(), cc, ""); err != nil || len(captured) != 1 || captured[0].DataSources != nil {
		t.Fatalf("Run governed = %+v, %v", captured, err)
	}

	// A managed repo whose host supplies no data sources has none to read.
	captured = nil
	cc.DataPerms, cc.DataSources = dataperm.Ungoverned(), nil
	cc.Repo, _ = repo.Managed("sales", "sales@0123456789abcdef0123456789abcdef01234567")
	if _, err := Run(context.Background(), cc, ""); err != nil || len(captured) != 1 || captured[0].DataSources != nil {
		t.Fatalf("Run without data sources = %+v, %v", captured, err)
	}
}

func TestRunStopsWhenItsContextEnds(t *testing.T) {
	var captured []anfranode.CatalogIngestRequest
	var canal warehouses
	r, _ := localRepo(t)
	cc := command.CommandContext{
		Clients: command.Clients{Node: node(t, &captured), CanalQuery: canal.serve(t)},
		Repo:    r, DataPerms: dataperm.Ungoverned(), TenantID: "org",
		DataSources: sources{{Name: "pg", DBType: "postgresql"}},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := Run(ctx, cc, ""); !errors.Is(err, context.Canceled) || len(captured) != 0 {
		t.Fatalf("Run = %v, requests %+v", err, captured)
	}
}

func TestRunRequiresItsSidecars(t *testing.T) {
	cc := command.CommandContext{Clients: command.Clients{Node: anfranode.NewClientHTTP("http://127.0.0.1:9001")}, DataPerms: dataperm.Ungoverned()}
	if _, err := Run(context.Background(), cc, ""); !errors.Is(err, errcode.SidecarUnavailable) {
		t.Fatalf("error = %v, want sidecar_unavailable", err)
	}
}
