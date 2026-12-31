package query

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
)

// spySources records what is asked of the data sources, answering from set, or
// with err for every Connection.
type spySources struct {
	set         datasource.Set
	err         error
	dialects    int
	connections []string
	modes       []datasource.DataPermMode
}

func (s *spySources) Dialects(ctx context.Context) ([]datasource.Dialect, error) {
	s.dialects++
	return s.set.Dialects(ctx)
}

func (s *spySources) Connection(ctx context.Context, name string, mode datasource.DataPermMode) (datasource.DataSource, error) {
	s.connections = append(s.connections, name)
	s.modes = append(s.modes, mode)
	if s.err != nil {
		return datasource.DataSource{}, s.err
	}
	return s.set.Connection(ctx, name, mode)
}

var warehouse = datasource.Set{
	"warehouse": {Name: "warehouse", DBType: "postgresql", Connection: map[string]any{"password": "secret"}},
	"archive":   {Name: "archive", DBType: "bigquery", Connection: map[string]any{"key": "secret"}},
}

// Compiling asks for every data source's dialect and never for a connection.
func TestCompilingAsksOnlyForDialects(t *testing.T) {
	spy := &spySources{set: warehouse}
	req, err := CompileRequest(context.Background(), Source{Repo: repo.Local{Dir: "/r", ID: "r"}.Repo(), DataSources: spy}, "d", "q")
	if err != nil {
		t.Fatal(err)
	}
	if spy.dialects != 1 || len(spy.connections) != 0 {
		t.Errorf("compiling asked for %d dialects and connections %v; want dialects once, no connection", spy.dialects, spy.connections)
	}
	if len(req.DataSources) != 2 || req.DataSources["archive"].DBType != "bigquery" {
		t.Errorf("dialects sent = %v", req.DataSources)
	}
}

// Putting a compiled query in its data source, to run it, asks for exactly one
// connection, the compiled query's data source's, and no dialects.
func TestRunningAsksForOneConnection(t *testing.T) {
	spy := &spySources{set: warehouse}
	compiled := anfranode.CompileToSQLResult{SQL: "select 1", DataSource: anfranode.CompileDataSource{Name: "warehouse", DBType: "postgresql"}}
	if _, err := InDataSource(context.Background(), spy, compiled); err != nil {
		t.Fatal(err)
	}
	if spy.dialects != 0 || len(spy.connections) != 1 || spy.connections[0] != "warehouse" {
		t.Errorf("running asked for %d dialects and connections %v; want the warehouse connection only", spy.dialects, spy.connections)
	}
	if spy.modes[0] != datasource.DataPermModeGoverned {
		t.Errorf("a compiled query's connection was asked for as %v, want governed", spy.modes[0])
	}
}

// SQL as written is connected in the ungoverned mode, and only for an
// ungoverned caller: a governed one is refused before any connection is asked
// for.
func TestUngovernedSQL(t *testing.T) {
	spy := &spySources{set: warehouse}
	if _, err := InDataSourceUngoverned(context.Background(), dataperm.Governed(nil), spy, "warehouse", "select 1"); !errors.Is(err, errcode.DataPermsUnenforceable) {
		t.Errorf("a governed caller: %v, want data_perms_unenforceable", err)
	}
	if len(spy.connections) != 0 {
		t.Errorf("a governed caller's SQL asked for connections %v", spy.connections)
	}
	if _, err := InDataSourceUngoverned(context.Background(), dataperm.Ungoverned(), spy, "warehouse", "select 1"); err != nil {
		t.Fatal(err)
	}
	if len(spy.modes) != 1 || spy.modes[0] != datasource.DataPermModeUngoverned {
		t.Errorf("SQL as written was connected as %v, want ungoverned", spy.modes)
	}
	if _, err := InDataSourceUngoverned(context.Background(), dataperm.Ungoverned(), spy, "gone", "select 1"); !errors.Is(err, datasource.ErrUnknown) {
		t.Errorf("an unknown data source: %v, want ErrUnknown", err)
	}
}

// A governed caller is refused a data source's settings before they are asked
// for.
func TestSettingsUngoverned(t *testing.T) {
	spy := &spySources{set: datasource.Set{"bq": {Name: "bq", DBType: "bigquery", Settings: map[string]any{"region": "eu"}}}}
	if settings, err := SettingsUngoverned(context.Background(), dataperm.Governed(nil), spy, "bq"); !errors.Is(err, errcode.DataPermsUnenforceable) || settings != nil {
		t.Errorf("a governed caller: %v, %v, want data_perms_unenforceable", settings, err)
	}
	if len(spy.connections) != 0 {
		t.Errorf("a governed caller asked for connections %v", spy.connections)
	}
	if settings, err := SettingsUngoverned(context.Background(), dataperm.Ungoverned(), spy, "bq"); err != nil || settings["region"] != "eu" {
		t.Errorf("settings = %v, %v", settings, err)
	}
}

// A query runs with its data source's connection and settings, and unpooled
// if the data source is.
func TestRunsWithTheDataSourcesSettings(t *testing.T) {
	ds := datasource.DataSource{Name: "w", DBType: "postgresql", Connection: map[string]any{"host": "h"}, Settings: map[string]any{"require_ssl": true}, Unpooled: true}
	st, err := on(ds, canalquery.Statement{SQL: "select 1"})
	if err != nil {
		t.Fatal(err)
	}
	if st.DBConfig["host"] != "h" || st.DBSetting["require_ssl"] != true || !st.Unpooled {
		t.Errorf("statement = %+v", st)
	}
}

// A data source the repo does not have is named in the refusal; a host's own
// refusal (an authorization failure, say) reaches the caller as it is.
func TestConnectionRefusals(t *testing.T) {
	compiled := anfranode.CompileToSQLResult{SQL: "select 1", DataSource: anfranode.CompileDataSource{Name: "gone"}}
	if _, err := InDataSource(context.Background(), &spySources{set: warehouse}, compiled); err == nil || !strings.Contains(err.Error(), `data source "gone", which isn't defined`) {
		t.Errorf("an unknown data source: %v", err)
	}
	denied := errors.New("the host refuses this data source")
	if _, err := InDataSource(context.Background(), &spySources{set: warehouse, err: denied}, compiled); !errors.Is(err, denied) {
		t.Errorf("the host's refusal: %v, want it as it is", err)
	}
}
