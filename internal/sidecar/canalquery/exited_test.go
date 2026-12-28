package canalquery

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/anfracanal"
	"github.com/holistics/anfra/internal/sidecar/sidecartest"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/jsonkit"
)

// fakeCanal makes this test program a canal-query that exits with status 3 while
// it runs a query, having added a line to the file that fakeCanal names. How far
// it gets first is the query's SQL: what it writes of the result.
const fakeCanal = "CANALQUERY_TEST_FAKE"

func TestMain(m *testing.M) {
	if queries := os.Getenv(fakeCanal); queries != "" {
		runFakeCanal(queries)
	}
	os.Exit(m.Run())
}

func runFakeCanal(queries string) {
	l, err := net.Listen("unix", os.Getenv("SOCKET"))
	if err != nil {
		os.Exit(2)
	}
	_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { //nolint:gosec // a test's
		if r.URL.Path != "/query" {
			return
		}
		var req queryRequest
		if err := jsonkit.UnmarshalRead(r.Body, &req); err != nil {
			os.Exit(4)
		}
		f, _ := os.OpenFile(queries, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // G703: the test's own file
		_, _ = f.WriteString("query\n")
		if req.SQL != "" {
			_, _ = io.WriteString(w, req.SQL)
			_ = http.NewResponseController(w).Flush()
		}
		os.Exit(3)
	}))
	os.Exit(1)
}

// A query that canal-query exits while running fails with sidecar_exited, however
// much of its result has arrived, and isn't sent to the next canal-query. A
// one-shot command's fails the same way.
func TestAQueryThatCanalQueryExitsWhileRunning(t *testing.T) {
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(anfracanal.Query.BinEnv, bin)
	for name, tc := range map[string]struct {
		written string
		rows    int
		policy  sidecar.RestartPolicy
	}{
		"before its result": {"", 0, sidecar.DefaultRestartPolicy},
		"after some rows":   {header + "\n[\"1\"]\n[\"2\"]\n", 2, sidecar.DefaultRestartPolicy},
		"within a row":      {header + "\n[\"1\"]\n[\"2", 1, sidecar.DefaultRestartPolicy},
		"one-shot command":  {header + "\n[\"1\"]\n", 1, sidecar.RestartPolicy{}},
	} {
		t.Run(name, func(t *testing.T) {
			queries := filepath.Join(t.TempDir(), "queries")
			t.Setenv(fakeCanal, queries)
			var spawned sidecartest.Spawned
			canal := New(sidecar.Config{Logger: spawned.Logger(), Restart: tc.policy}, Config{})
			if err := canal.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			defer canal.Close(context.Background())

			rows := 0
			err := canal.Client().ForTenant("test").Stream(t.Context(), Statement{SQL: tc.written, DBType: "postgres"},
				Handler{Row: func(Row) error { rows++; return nil }})
			e := apperr.From(err)
			if e == nil || e.Code != errcode.SidecarExited.Code() || e.Details != (errcode.SidecarExit{Sidecar: Name, ExitCode: 3}) {
				t.Errorf("got %v, want sidecar_exited with its details", err)
			}
			if rows != tc.rows {
				t.Errorf("%d rows arrived, want %d", rows, tc.rows)
			}
			if tc.policy.MaxAttempts > 0 {
				if err := canal.processSupervisor.WaitReady(t.Context()); err != nil {
					t.Error(err)
				}
			}
			if got, _ := os.ReadFile(queries); strings.Count(string(got), "query\n") != 1 {
				t.Errorf("canal-query got the query %d times, want once", strings.Count(string(got), "query\n"))
			}
		})
	}
}
