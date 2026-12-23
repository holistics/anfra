package catalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/query"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/jsonkit"
)

type warehouseSources struct {
	dialects []datasource.Dialect
	names    []string
	modes    []datasource.DataPermMode
	err      error
}

func (s *warehouseSources) Dialects(context.Context) ([]datasource.Dialect, error) {
	return s.dialects, nil
}

func (s *warehouseSources) Connection(_ context.Context, name string, mode datasource.DataPermMode) (datasource.DataSource, error) {
	s.names = append(s.names, name)
	s.modes = append(s.modes, mode)

	dbType := ""
	for _, dialect := range s.dialects {
		if dialect.Name == name {
			dbType = dialect.DBType
		}
	}

	return datasource.DataSource{Name: name, DBType: dbType, Connection: map[string]any{"password": "secret"}, Settings: map[string]any{"require_ssl": true}}, s.err
}

func TestReadSnapshotsUsesFirstPostgresSourceAndExistingQueryAccess(t *testing.T) {
	sources := &warehouseSources{dialects: []datasource.Dialect{{Name: "duck", DBType: "duckdb"}, {Name: "z", DBType: "postgresql"}, {Name: "a", DBType: "postgresql"}}}
	requests := 0
	rowCount := 1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		var sent map[string]any
		if err := jsonkit.UnmarshalRead(r.Body, &sent); err != nil {
			t.Error(err)
			return
		}

		if sent["tenant_id"] != "org" || sent["dbconfig"].(map[string]any)["password"] != "secret" || sent["dbsetting"].(map[string]any)["require_ssl"] != true {
			t.Error("connection settings or tenant were not forwarded")
		}

		_, _ = fmt.Fprintln(w, `{"__holistics_header__":true,"fields":["database_name","schema_name","table_name","column_name","data_type"],"types":["text","text","text","text","text"]}`)
		for range rowCount {
			_, _ = fmt.Fprintln(w, `["analytics","public","orders","id","bigint"]`)
		}
		_, _ = fmt.Fprintln(w, `{"__holistics_trailer__":true,"metadata":{"record_count":1},"http_code":200}`)
	}))
	defer srv.Close()

	cc := command.CommandContext{DataSources: sources, DataPerms: dataperm.Ungoverned(), TenantID: "org", Clients: command.Clients{CanalQuery: canalquery.NewClient(srv.URL, false)}}

	result, err := readSnapshots(context.Background(), cc)
	if err != nil || result == nil {
		t.Fatalf("load: %+v, %v", result, err)
	}

	if len(result) != 1 || result[0].DBType != "postgresql" || result[0].Name != "z" || requests != 4 || len(result[0].Snapshot.Tables) != 1 {
		t.Fatalf("dataSources = %+v, requests = %d", result, requests)
	}
	for i, name := range sources.names {
		if name != "z" || sources.modes[i] != datasource.DataPermModeUngoverned {
			t.Errorf("connection = %s, %v", name, sources.modes[i])
		}
	}

	encoded, err := jsonkit.Marshal(result)
	if err != nil || strings.Contains(string(encoded), "secret") || strings.Contains(string(encoded), "require_ssl") {
		t.Fatalf("the snapshots contain connection settings: %v", err)
	}

	// A source that can't be read is left out, and the catalog is still built.
	sources.err = errors.New("access denied")
	if dataSources, err := readSnapshots(context.Background(), cc); len(dataSources) != 0 || err != nil {
		t.Fatalf("denied: %v, %v", dataSources, err)
	}
	if requests != 4 {
		t.Fatal("a denied connection reached canal")
	}

	sources.err = nil
	cc.DataPerms = dataperm.Governed(nil)
	connections := len(sources.names)
	if dataSources, err := readSnapshots(context.Background(), cc); len(dataSources) != 0 || err != nil || len(sources.names) != connections {
		t.Fatalf("governed invocation reached a connection: %v, %v", dataSources, err)
	}

	cc.DataPerms = dataperm.Ungoverned()
	cc.QueryLimits = query.Limits{MaxResultRows: 1}
	rowCount = 2
	if dataSources, err := readSnapshots(context.Background(), cc); len(dataSources) != 0 || err != nil {
		t.Fatalf("an oversized snapshot was accepted: %v, %v", dataSources, err)
	}

	// A source of another type causes no warehouse access.
	sources.dialects = []datasource.Dialect{{Name: "duck", DBType: "duckdb"}}
	if dataSources, err := readSnapshots(context.Background(), cc); dataSources != nil || err != nil || requests != 5 {
		t.Fatalf("no Postgres: %v, %v", dataSources, err)
	}
}

func TestReadSnapshotsReadsTheFirstSourceOfEachWarehouseAndSkipsOneThatFails(t *testing.T) {
	sources := &warehouseSources{dialects: []datasource.Dialect{
		{Name: "pg", DBType: "postgresql"}, {Name: "sf", DBType: "snowflake"}, {Name: "sf_dev", DBType: "snowflake"},
	}}
	var sql []string
	failSnowflake := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var sent map[string]any
		if err := jsonkit.UnmarshalRead(r.Body, &sent); err != nil {
			t.Error(err)
			return
		}
		statement, _ := sent["sql"].(string)
		sql = append(sql, sent["dbtype"].(string)+": "+strings.TrimSpace(statement))

		if sent["dbtype"] == "snowflake" && failSnowflake {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = fmt.Fprintln(w, `{"error":"insufficient privileges"}`)
			return
		}

		switch {
		case strings.HasPrefix(strings.TrimSpace(statement), "SHOW PRIMARY KEYS"):
			// A SHOW command returns key_sequence as a number.
			_, _ = fmt.Fprintln(w, `{"__holistics_header__":true,"fields":["database_name","schema_name","table_name","column_name","key_sequence","constraint_name"],"types":["text","text","text","text","number","text"]}`)
			_, _ = fmt.Fprintln(w, `["ANALYTICS","PUBLIC","ORDERS","ID",1,"PK_ORDERS"]`)
		case strings.Contains(statement, "INFORMATION_SCHEMA.TABLES") && !strings.Contains(statement, "INFORMATION_SCHEMA.COLUMNS"):
			_, _ = fmt.Fprintln(w, `{"__holistics_header__":true,"fields":["database_name","schema_name","table_name","kind"],"types":["text","text","text","text"]}`)
			_, _ = fmt.Fprintln(w, `["ANALYTICS","PUBLIC","ORDERS","view"]`)
		default:
			_, _ = fmt.Fprintln(w, `{"__holistics_header__":true,"fields":["database_name"],"types":["text"]}`)
		}
		_, _ = fmt.Fprintln(w, `{"__holistics_trailer__":true,"metadata":{},"http_code":200}`)
	}))
	defer srv.Close()

	cc := command.CommandContext{DataSources: sources, DataPerms: dataperm.Ungoverned(), TenantID: "org", Clients: command.Clients{CanalQuery: canalquery.NewClient(srv.URL, false)}}

	result, err := readSnapshots(context.Background(), cc)
	if err != nil || len(result) != 2 {
		t.Fatalf("load: %+v, %v", result, err)
	}
	if result[0].Name != "pg" || result[0].DBType != "postgresql" || result[1].Name != "sf" || result[1].DBType != "snowflake" {
		t.Fatalf("sources = %+v", result)
	}
	snapshot := result[1].Snapshot
	if len(snapshot.Tables) != 1 || snapshot.Tables[0].Kind != "view" || len(snapshot.Tables[0].Constraints) != 1 || snapshot.Tables[0].Constraints[0].OrdinalPosition != 1 {
		t.Fatalf("snowflake snapshot = %+v", snapshot)
	}
	if len(sql) != 8 || !strings.HasPrefix(sql[6], "snowflake: SHOW PRIMARY KEYS IN DATABASE") || !strings.HasPrefix(sql[7], "snowflake: SHOW IMPORTED KEYS IN DATABASE") {
		t.Fatalf("queries = %q", sql)
	}
	for _, name := range sources.names {
		if name == "sf_dev" {
			t.Fatal("a second Snowflake source was read")
		}
	}

	failSnowflake = true
	result, err = readSnapshots(context.Background(), cc)
	if err != nil || len(result) != 1 || result[0].Name != "pg" {
		t.Fatalf("a failed Snowflake source: %+v, %v", result, err)
	}
}
