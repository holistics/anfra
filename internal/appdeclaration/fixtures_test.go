package appdeclaration_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/appdeclaration"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/jsonkit"
)

// showing is an invocation on a local repo whose anfra-node answers show with shown.
func showing(t *testing.T, shown anfranode.ShowResult) command.CommandContext {
	t.Helper()
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = jsonkit.MarshalWrite(w, map[string]any{"jsonrpc": "2.0", "id": 1, "result": shown})
	}))
	t.Cleanup(node.Close)
	return command.CommandContext{
		Clients:        command.Clients{Node: anfranode.NewClientHTTP(node.URL)},
		Repo:           repo.Resolve(t.TempDir()).Repo(),
		AllowLocalRepo: true,
		DataSources:    datasource.Set{},
		DataPerms:      dataperm.Ungoverned(),
	}
}

// Datasets are what show can show in full: a dataset in outline can't be queried, so it is left out.
func TestDatasetsAreTheOnesShowShowsInFull(t *testing.T) {
	cc := showing(t, anfranode.ShowResult{Object: anfranode.ShowObject{Repo: &anfranode.ShowRepo{Kind: "repo", Datasets: []anfranode.ShowDataset{
		{Kind: "dataset", Fqn: "ecommerce", Name: "ecommerce", Models: []anfranode.ShowModel{{
			Fqn: "orders", Name: "orders", Fields: []anfranode.ShowField{
				{Fqn: "orders.revenue", Name: "revenue", Role: "measure", Type: "number"},
			},
		}}},
		{Kind: "dataset", Fqn: "broken", Name: "broken"},
	}}}})

	datasets, err := appdeclaration.DatasetsOf(context.Background(), cc)
	if err != nil {
		t.Fatal(err)
	}
	if len(datasets) != 1 || !datasets["ecommerce"].DataModels[0].Fields[0].IsCustomMeasure {
		t.Fatalf("datasets: %+v", datasets)
	}
}

// Each fixture is a definition from a sample repo with its datasets (testdata/show.json, the
// repo's show), and what App.toJSON() gave for it in appserve, read from the app's frame in
// Chrome: the declaration is what the page declares.
func TestDeclaresWhatAppserveDeclares(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "show.json"))
	if err != nil {
		t.Fatal(err)
	}
	var shown anfranode.ShowResult
	if err := jsonkit.Unmarshal(raw, &shown); err != nil {
		t.Fatal(err)
	}
	datasets, err := appdeclaration.DatasetsOf(context.Background(), showing(t, shown))
	if err != nil {
		t.Fatal(err)
	}
	definitions, _ := filepath.Glob(filepath.Join("testdata", "apps", "*.html"))
	if len(definitions) == 0 {
		t.Fatal("no fixtures")
	}

	for _, definition := range definitions {
		name := filepath.Base(definition)
		t.Run(name, func(t *testing.T) {
			content, err := os.ReadFile(definition)
			if err != nil {
				t.Fatal(err)
			}
			res, err := appdeclaration.Read(context.Background(), content, datasets)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Problems) != 0 {
				t.Errorf("problems: %+v", res.Problems)
			}
			want, err := os.ReadFile(filepath.Join("testdata", "apps", strings.TrimSuffix(name, ".html")+".json"))
			if err != nil {
				t.Fatal(err)
			}
			if got, want := canonical(t, res.Apps), canonical(t, want); got != want {
				t.Errorf("apps:\n got %s\nwant %s", got, want)
			}
		})
	}
}

// canonical is v (or JSON) as JSON with its keys sorted, for comparing two declarations.
func canonical(t *testing.T, v any) string {
	t.Helper()
	raw, ok := v.([]byte)
	if !ok {
		var err error
		if raw, err = jsonkit.Marshal(v); err != nil {
			t.Fatal(err)
		}
	}
	var decoded any
	if err := jsonkit.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	out, _ := jsonkit.Marshal(decoded)
	return string(out)
}
