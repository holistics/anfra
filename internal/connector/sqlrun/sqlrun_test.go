package sqlrun

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/connector"
	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/query"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/jsonkit"
)

// connections are data sources that record each connection asked of them.
type connections struct {
	modes []datasource.DataPermMode
	err   error
}

func (s *connections) Dialects(context.Context) ([]datasource.Dialect, error) {
	return []datasource.Dialect{{Name: "pg", DBType: "postgresql"}}, nil
}

func (s *connections) Connection(_ context.Context, name string, mode datasource.DataPermMode) (datasource.DataSource, error) {
	s.modes = append(s.modes, mode)
	return datasource.DataSource{Name: name, DBType: "postgresql", Connection: map[string]any{"password": "secret"}, Settings: map[string]any{"require_ssl": true}}, s.err
}

type recordedQueries struct {
	compiled []command.CompiledQuery
	finished []command.FinishedQuery
}

func (o *recordedQueries) QueryCompiled(_ context.Context, q command.CompiledQuery) {
	o.compiled = append(o.compiled, q)
}

func (o *recordedQueries) QueryOnWarehouse(context.Context, command.QueryID, string) {}

func (o *recordedQueries) QueryFinished(_ context.Context, _ command.QueryID, f command.FinishedQuery) {
	o.finished = append(o.finished, f)
}

func TestCanalRunsAsWrittenThroughCanalQuery(t *testing.T) {
	requests, rowCount := 0, 1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		var sent map[string]any
		if err := jsonkit.UnmarshalRead(r.Body, &sent); err != nil {
			t.Error(err)
			return
		}
		if sent["tenant_id"] != "org" || sent["sql"] != "select names" || sent["dbconfig"].(map[string]any)["password"] != "secret" || sent["dbsetting"].(map[string]any)["require_ssl"] != true {
			t.Errorf("sent = %v", sent)
		}

		_, _ = fmt.Fprintln(w, `{"__holistics_header__":true,"fields":["table_name","key_sequence"],"types":["text","number"]}`)
		for range rowCount {
			_, _ = fmt.Fprintln(w, `["orders",1]`)
		}
		_, _ = fmt.Fprintln(w, `{"__holistics_trailer__":true,"metadata":{"record_count":1},"http_code":200}`)
	}))
	defer srv.Close()

	sources, observer := &connections{}, &recordedQueries{}
	cc := command.CommandContext{
		DataPerms: dataperm.Ungoverned(), TenantID: "org",
		Clients: command.Clients{CanalQuery: canalquery.NewClient(srv.URL, false)}, Observers: command.Observers{Queries: observer},
	}

	rows, err := Canal(cc, sources, "pg")(context.Background(), "select names")
	if err != nil || !reflect.DeepEqual(rows, []connector.Row{{"table_name": "orders", "key_sequence": float64(1)}}) {
		t.Fatalf("rows = %v, %v", rows, err)
	}
	if !reflect.DeepEqual(sources.modes, []datasource.DataPermMode{datasource.DataPermModeUngoverned}) {
		t.Errorf("modes = %v", sources.modes)
	}
	if len(observer.compiled) != 1 || observer.compiled[0].DataSource != "pg" || observer.compiled[0].SQL != "select names" ||
		len(observer.finished) != 1 || observer.finished[0].Rows != 1 {
		t.Errorf("observed %+v, %+v", observer.compiled, observer.finished)
	}

	// A refused connection reaches no warehouse.
	sources.err = errors.New("access denied")
	if _, err := Canal(cc, sources, "pg")(context.Background(), "select names"); err == nil || requests != 1 {
		t.Fatalf("a refused connection: %v, requests %d", err, requests)
	}

	// A governed invocation asks for no connection.
	sources.err, sources.modes = nil, nil
	governed := cc
	governed.DataPerms = dataperm.Governed(nil)
	if _, err := Canal(governed, sources, "pg")(context.Background(), "select names"); err == nil || len(sources.modes) != 0 {
		t.Fatalf("governed: %v, connections %v", err, sources.modes)
	}

	// The host's maximum rows bound a result.
	cc.QueryLimits, rowCount = query.Limits{MaxResultRows: 1}, 2
	if _, err := Canal(cc, sources, "pg")(context.Background(), "select names"); !errors.Is(err, query.ResultTooLarge) {
		t.Fatalf("an oversized result: %v", err)
	}
}
