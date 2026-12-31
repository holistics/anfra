package ingest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/holistics/anfra/internal/connector"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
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

// warehouses are fake warehouses of data sources. Each answers its first two
// statements, its tables' and its columns', with one table of one column, and
// the rest with no rows; and fails every statement of a data source in
// failing. They record the statements run on each data source.
type warehouses struct {
	of      []datasource.Dialect
	failing map[string]bool
	ran     map[string]int
}

func (w *warehouses) request(t *testing.T) Request {
	t.Helper()
	w.ran = map[string]int{}
	dir := t.TempDir()
	r := repo.Local{Dir: dir, ID: "repo-123", DataDir: filepath.Join(t.TempDir(), "repos", "repo-123"), ConfigDir: filepath.Join(dir, ".anfra")}.Repo()
	req := Request{Context: anfranode.CatalogContextOf(r, "unix:/canal.sock"), Source: "warehouse"}
	for _, ds := range w.of {
		req.DataSources = append(req.DataSources, DataSource{Name: ds.Name, DBType: ds.DBType, RunSQL: w.runSQLOn(ds.Name)})
	}
	return req
}

func (w *warehouses) runSQLOn(dataSource string) connector.RunSQL {
	return func(ctx context.Context, _ string) ([]connector.Row, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		w.ran[dataSource]++

		if w.failing[dataSource] {
			return nil, errors.New("access denied")
		}
		if w.ran[dataSource] > 2 {
			return nil, nil
		}
		return []connector.Row{{"database_name": dataSource, "schema_name": "public", "table_name": "orders", "kind": "table", "column_name": "id", "data_type": "bigint"}}, nil
	}
}

func TestRunSendsTheSchemaOfEverySourceWithAConnector(t *testing.T) {
	var captured []anfranode.CatalogIngestRequest
	w := warehouses{of: []datasource.Dialect{{Name: "duck", DBType: "duckdb"}, {Name: "pg", DBType: "postgresql"}, {Name: "pg_dev", DBType: "postgresql"}, {Name: "sf", DBType: "snowflake"}}}
	req := w.request(t)

	if err := Run(context.Background(), node(t, &captured), req); err != nil {
		t.Fatal(err)
	}

	sent := captured[0]
	if sent.Source != "warehouse" || sent.Context != req.Context {
		t.Fatalf("request = %+v", sent)
	}
	var names []string
	for _, dataSource := range sent.DataSources {
		names = append(names, dataSource.Name+":"+dataSource.DBType)
		table := dataSource.Snapshot.Tables[0]
		if table.FQName.Catalog != dataSource.Name || len(table.Columns) != 1 || len(dataSource.Snapshot.Warnings) != 0 {
			t.Errorf("%s's snapshot = %+v", dataSource.Name, dataSource.Snapshot)
		}
	}
	if !reflect.DeepEqual(names, []string{"pg:postgresql", "pg_dev:postgresql", "sf:snowflake"}) {
		t.Fatalf("data sources = %v", names)
	}
	if w.ran["duck"] != 0 {
		t.Fatal("a data source with no Connector was queried")
	}
}

func TestRunLeavesOutADataSourceItCannotRead(t *testing.T) {
	var captured []anfranode.CatalogIngestRequest
	w := warehouses{of: []datasource.Dialect{{Name: "pg", DBType: "postgresql"}, {Name: "sf", DBType: "snowflake"}}, failing: map[string]bool{"pg": true}}
	req := w.request(t)

	if err := Run(context.Background(), node(t, &captured), req); err != nil || len(captured[0].DataSources) != 1 || captured[0].DataSources[0].Name != "sf" {
		t.Fatalf("Run = %+v, %v", captured, err)
	}

	// A repo without data sources still has a catalog.
	captured, req.DataSources = nil, nil
	if err := Run(context.Background(), node(t, &captured), req); err != nil || len(captured) != 1 || captured[0].DataSources != nil {
		t.Fatalf("no data sources: Run = %+v, %v", captured, err)
	}
}

func TestRunReadsABigQuerySourceByItsSettings(t *testing.T) {
	var captured []anfranode.CatalogIngestRequest
	w := warehouses{of: []datasource.Dialect{{Name: "bq", DBType: "bigquery"}, {Name: "bq_typo", DBType: "bigquery"}, {Name: "bq_unset", DBType: "bigquery"}, {Name: "pg", DBType: "postgresql"}}}
	req := w.request(t)
	settings := func(s map[string]any, err error) connector.ReadSettings {
		return func(context.Context) (map[string]any, error) { return s, err }
	}
	req.DataSources[0].ReadSettings = settings(map[string]any{"datasets": []any{"shop"}}, nil)
	req.DataSources[1].ReadSettings = settings(map[string]any{"datasets": "shop"}, nil)
	req.DataSources[2].ReadSettings = settings(nil, errors.New("a variable isn't set"))

	if err := Run(context.Background(), node(t, &captured), req); err != nil {
		t.Fatal(err)
	}
	if sent := captured[0].DataSources; len(sent) != 2 || sent[0].Name != "bq" || sent[1].Name != "pg" {
		t.Fatalf("data sources = %+v", sent)
	}
	if w.ran["bq"] != 4 || w.ran["bq_typo"] != 0 || w.ran["bq_unset"] != 0 {
		t.Fatalf("statements run = %v", w.ran)
	}
}

func TestRunStopsWhenItsContextEnds(t *testing.T) {
	var captured []anfranode.CatalogIngestRequest
	w := warehouses{of: []datasource.Dialect{{Name: "pg", DBType: "postgresql"}}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := Run(ctx, node(t, &captured), w.request(t)); !errors.Is(err, context.Canceled) || len(captured) != 0 {
		t.Fatalf("Run = %v, requests %+v", err, captured)
	}
}
