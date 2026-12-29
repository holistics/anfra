package query

import (
	"context"
	"testing"

	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/anfracanal"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/internal/sidecar/sidecartest"
	"github.com/holistics/anfra/shared/apperr"
)

// The real canal-query opens a DuckDB database that passes the check, and one
// whose path loosens a safe default is refused, naming the setting.
func TestDataSourceSafetyGuardDuckDB(t *testing.T) {
	sidecartest.NeedCanal(t, anfracanal.Query)
	ctx := context.Background()
	cq := canalquery.New(sidecar.Config{StderrWriter: t.Output()}, canalquery.Config{})
	if err := cq.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cq.Close(ctx) })
	canal := cq.Client().ForTenant("acme")

	for path, want := range map[string]string{
		":memory:": "",
		":memory:?allow_extension_repositories=forbidden": "",
		":memory:?allow_extension_repositories=hosts":     "allow_extension_repositories",
		":memory:?allow_extension_repositories=allowed":   "allow_extension_repositories",
		":memory:?allow_community_extensions=true":        "allow_community_extensions",
	} {
		t.Run(path, func(t *testing.T) {
			q := DataSourceQuery{ds: datasource.DataSource{
				Name: "shop", DBType: "duckdb", Connection: map[string]any{"path": path},
			}}
			err := NewDataSourceSafetyGuard(noFailure(t)).Check(ctx, canal, q)
			refused, _ := apperr.DetailsOf(err, DangerousPrivileges)
			if refused.Privilege != want || (err != nil) != (want != "") {
				t.Errorf("err = %v, want a refusal for %q", err, want)
			}
		})
	}
}
