package canalquery

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/anfracanal"
	"github.com/holistics/anfra/internal/sidecar/sidecartest"
)

// A query that arrives after canal-query was killed waits for its restart and
// runs under a server's policy; a one-shot command's fails. It needs
// canal-query's binary, and is skipped without it.
func TestRestartAgainstRealBinary(t *testing.T) {
	sidecartest.NeedCanal(t, anfracanal.Query)
	for _, tc := range []struct {
		name     string
		policy   sidecar.RestartPolicy
		restarts bool
	}{
		{"server", sidecar.DefaultRestartPolicy, true},
		{"one-shot command", sidecar.RestartPolicy{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var spawned sidecartest.Spawned
			canal := New(sidecar.Config{Logger: spawned.Logger(), Restart: tc.policy}, Config{EnablePooling: true})
			if err := canal.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			defer canal.Close(context.Background())
			run := func() error {
				_, err := canal.Client().ForTenant("test").Execute(t.Context(), Statement{SQL: "SELECT 42 AS answer", DBType: "duckdb", DBConfig: map[string]any{}, TruncateRows: -1})
				return err
			}
			if err := run(); err != nil {
				t.Fatalf("before the kill: %v", err)
			}
			first := spawned.PID()
			spawned.Kill(t)
			time.Sleep(20 * time.Millisecond) // for the first query's idle connection to close

			start := time.Now()
			err := run()
			t.Logf("the query after the kill: %v, took %s", err, time.Since(start))
			if tc.restarts {
				if err != nil {
					t.Errorf("a query after the kill: %v", err)
				}
				if spawned.PID() == first {
					t.Error("canal-query wasn't started again")
				}
				return
			}
			if !errors.Is(err, errcode.SidecarUnavailable) {
				t.Errorf("a query after the kill: %v, want sidecar_unavailable", err)
			}
		})
	}
}
