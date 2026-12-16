package query

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/apperr"
)

// canalAnsweringPrivilege answers every query with one row of one text column,
// cell (a JSON value), or fails when cell is "", and counts the queries.
func canalAnsweringPrivilege(t *testing.T, cell string) (*canalquery.Client, *int) {
	t.Helper()
	var queries int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries++
		if cell == "" {
			http.Error(w, "the check failed", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(strings.Join([]string{
			`{"__holistics_header__":true,"fields":["privilege"],"types":["text"],"arrow_types":[{"type":"utf8","label":"utf8"}]}`,
			`[` + cell + `]`,
			`{"__holistics_trailer__":true,"metadata":{},"http_code":200}`,
		}, "\n") + "\n"))
	}))
	t.Cleanup(srv.Close)
	return canalquery.NewClient(srv.URL, false).ForTenant("org_1"), &queries
}

// loginQuery is a query on a data source named warehouse, of dbType, connecting
// as identity.
func loginQuery(dbType, identity string) DataSourceQuery {
	return DataSourceQuery{ds: datasource.DataSource{Name: "warehouse", DBType: dbType, Identity: identity, Connection: map[string]any{}}}
}

// noFailure is a report that fails the test: no check should fail.
func noFailure(t *testing.T) func(context.Context, error) {
	return func(_ context.Context, err error) { t.Errorf("no check should fail, but: %v", err) }
}

// A login with a dangerous privilege is refused, checked once: the next query
// on the same login reuses the check's outcome.
func TestDataSourceSafetyGuardRefuseOnce(t *testing.T) {
	canal, queries := canalAnsweringPrivilege(t, `"superuser"`)
	guard := NewDataSourceSafetyGuard(noFailure(t))
	want := `Data source "warehouse" connects as a Postgres superuser, so SQL run through it can run commands on the database server. Connect with a login that can only read the schemas your models use.`
	for range 2 {
		err := guard.Check(context.Background(), canal, loginQuery("postgresql", "conn1:a"))
		if apperr.From(err).Code != DangerousPrivileges.Code() || apperr.From(err).Message != want {
			t.Fatalf("err = %v, want dangerous_privileges: %s", err, want)
		}
		if d, ok := apperr.DetailsOf(err, DangerousPrivileges); !ok || d != (DangerousPrivilege{DataSource: "warehouse", Privilege: "superuser"}) {
			t.Errorf("details = %+v, %v; want the data source and its privilege", d, ok)
		}
	}
	if *queries != 1 {
		t.Errorf("checked %d times, want once", *queries)
	}
}

// A data source that accepts the danger is never checked.
func TestDataSourceSafetyGuardDangerAccepted(t *testing.T) {
	canal, queries := canalAnsweringPrivilege(t, `"superuser"`)
	guard := NewDataSourceSafetyGuard(noFailure(t))
	q := loginQuery("postgresql", "conn1:a")
	q.ds.AllowDangerousPrivileges = true
	if err := guard.Check(context.Background(), canal, q); err != nil {
		t.Errorf("err = %v, want none", err)
	}
	if *queries != 0 {
		t.Errorf("checked %d times, want never", *queries)
	}
}

// A login without a dangerous privilege runs, and another identity is another
// login, checked on its own.
func TestDataSourceSafetyGuardNoPrivilege(t *testing.T) {
	canal, queries := canalAnsweringPrivilege(t, `null`)
	guard := NewDataSourceSafetyGuard(noFailure(t))
	for _, identity := range []string{"conn1:a", "conn1:b", "conn1:a"} {
		if err := guard.Check(context.Background(), canal, loginQuery("postgresql", identity)); err != nil {
			t.Errorf("err = %v, want none", err)
		}
	}
	if *queries != 2 {
		t.Errorf("checked %d times, want twice: once for each identity", *queries)
	}
}

// A data source with no identity is checked each time, as nothing tells its
// login from another.
func TestDataSourceSafetyGuardNoIdentity(t *testing.T) {
	canal, queries := canalAnsweringPrivilege(t, `"FILE"`)
	guard := NewDataSourceSafetyGuard(noFailure(t))
	for range 2 {
		if err := guard.Check(context.Background(), canal, loginQuery("mysql", "")); !strings.Contains(apperr.From(err).Message, "MySQL FILE privilege") {
			t.Errorf("err = %v, want the FILE privilege's refusal", err)
		}
	}
	if *queries != 2 {
		t.Errorf("checked %d times, want twice", *queries)
	}
}

// A type of database anfra doesn't check is never queried.
func TestDataSourceSafetyGuardUncheckedType(t *testing.T) {
	canal, queries := canalAnsweringPrivilege(t, `"superuser"`)
	guard := NewDataSourceSafetyGuard(noFailure(t))
	if err := guard.Check(context.Background(), canal, loginQuery("bigquery", "conn1:a")); err != nil {
		t.Errorf("err = %v, want none", err)
	}
	if *queries != 0 {
		t.Errorf("checked %d times, want never", *queries)
	}
}

// A check that fails, or answers what it doesn't refuse, lets the query run,
// and is reported once: its outcome is kept like any other.
func TestDataSourceSafetyGuardFailed(t *testing.T) {
	for name, cell := range map[string]string{"fails": "", "answers an unknown privilege": `"owner"`} {
		t.Run(name, func(t *testing.T) {
			canal, queries := canalAnsweringPrivilege(t, cell)
			var reported []error
			guard := NewDataSourceSafetyGuard(func(_ context.Context, err error) { reported = append(reported, err) })
			for range 2 {
				if err := guard.Check(context.Background(), canal, loginQuery("postgresql", "conn1:a")); err != nil {
					t.Errorf("err = %v, want none", err)
				}
			}
			if *queries != 1 || len(reported) != 1 {
				t.Fatalf("checked %d times and reported %d errors, want each once", *queries, len(reported))
			}
			if !strings.Contains(reported[0].Error(), `check the login of data source "warehouse"`) {
				t.Errorf("reported %q, want it to name the data source", reported[0])
			}
		})
	}
}

// Every privilege a check can answer has a message that names the data source.
func TestPrivilegeCheckMessages(t *testing.T) {
	for dbType, check := range privilegeChecks {
		for privilege := range check.messages {
			if got := check.message("warehouse", privilege); !strings.HasPrefix(got, `Data source "warehouse" `) {
				t.Errorf("%s %s: message %q doesn't start with the data source", dbType, privilege, got)
			}
		}
	}
}
