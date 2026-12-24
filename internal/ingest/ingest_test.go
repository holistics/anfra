package ingest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sync"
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

// sources are a repo's data sources.
type sources []datasource.Dialect

func (s sources) Dialects(context.Context) ([]datasource.Dialect, error) { return s, nil }
func (s sources) Connection(context.Context, string, datasource.DataPermMode) (datasource.DataSource, error) {
	return datasource.DataSource{}, datasource.ErrUnknown
}

// warehouses are fake warehouses of data sources. Each answers its first two
// statements, its tables' and its columns', with one table of one column, and
// the rest with no rows; and fails every statement of a data source in
// failing. They record the statements run on each data source.
type warehouses struct {
	of      sources
	failing map[string]bool
	mu      sync.Mutex
	ran     map[string]int
}

func (w *warehouses) request(t *testing.T) Request {
	t.Helper()
	w.ran = map[string]int{}
	dir := t.TempDir()
	r := repo.Local{Dir: dir, ID: "repo-123", DataDir: filepath.Join(t.TempDir(), "repos", "repo-123"), ConfigDir: filepath.Join(dir, ".anfra")}.Repo()
	return Request{
		Context:     anfranode.CatalogContextOf(r, "unix:/canal.sock"),
		Source:      "warehouse",
		DataSources: func() (datasource.DataSources, error) { return w.of, nil },
		RunSQL: func(given datasource.DataSources, dataSource string) connector.RunSQL {
			return func(ctx context.Context, _ string) ([]connector.Row, error) {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				if !reflect.DeepEqual(given, w.of) {
					return nil, errors.New("not given the resolved data sources")
				}
				w.mu.Lock()
				w.ran[dataSource]++
				statement := w.ran[dataSource]
				w.mu.Unlock()

				if w.failing[dataSource] {
					return nil, errors.New("access denied")
				}
				if statement > 2 {
					return nil, nil
				}
				return []connector.Row{{"database_name": dataSource, "schema_name": "public", "table_name": "orders", "kind": "table", "column_name": "id", "data_type": "bigint"}}, nil
			}
		},
	}
}

func TestRunSendsTheSchemaOfEverySourceWithAConnector(t *testing.T) {
	var captured []anfranode.CatalogIngestRequest
	w := warehouses{of: sources{{Name: "duck", DBType: "duckdb"}, {Name: "pg", DBType: "postgresql"}, {Name: "pg_dev", DBType: "postgresql"}, {Name: "sf", DBType: "snowflake"}}}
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
	w := warehouses{of: sources{{Name: "pg", DBType: "postgresql"}, {Name: "sf", DBType: "snowflake"}}, failing: map[string]bool{"pg": true}}
	req := w.request(t)

	if err := Run(context.Background(), node(t, &captured), req); err != nil || len(captured[0].DataSources) != 1 || captured[0].DataSources[0].Name != "sf" {
		t.Fatalf("Run = %+v, %v", captured, err)
	}

	// Data sources that cannot be resolved, as a managed repo's whose host
	// supplies none, are all left out, and the catalog is still built.
	captured = nil
	req.DataSources = func() (datasource.DataSources, error) { return nil, errors.New("no data_sources.yml") }
	if err := Run(context.Background(), node(t, &captured), req); err != nil || len(captured) != 1 || captured[0].DataSources != nil {
		t.Fatalf("Run without data sources = %+v, %v", captured, err)
	}
}

func TestRunStopsWhenItsContextEnds(t *testing.T) {
	var captured []anfranode.CatalogIngestRequest
	w := warehouses{of: sources{{Name: "pg", DBType: "postgresql"}}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := Run(ctx, node(t, &captured), w.request(t)); !errors.Is(err, context.Canceled) || len(captured) != 0 {
		t.Fatalf("Run = %v, requests %+v", err, captured)
	}
}
