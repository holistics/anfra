package appdeclaration_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/app"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/command/appdeclaration"
	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/declaration"
	"github.com/holistics/anfra/shared/jsonkit"
)

// ecommerce is the repo show answers: one dataset in full, and one in outline, which can't be
// queried.
var ecommerce = anfranode.ShowResult{Object: anfranode.ShowObject{Repo: &anfranode.ShowRepo{Kind: "repo", Datasets: []anfranode.ShowDataset{
	{Kind: "dataset", Fqn: "ecommerce", Name: "ecommerce", Models: []anfranode.ShowModel{{
		Fqn: "orders", Name: "orders", Fields: []anfranode.ShowField{
			{Fqn: "orders.status", Name: "status", Role: "dimension", Type: "text"},
			{Fqn: "orders.revenue", Name: "revenue", Role: "measure", Type: "number"},
		},
	}}},
	{Kind: "dataset", Fqn: "broken", Name: "broken"},
}}}}

// serving is a local repo with the Data Apps files names, under apps/, and an anfra-node answering
// show with shown.
func serving(t *testing.T, shown anfranode.ShowResult, files map[string]string) command.CommandContext {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		file := filepath.Join(dir, "apps", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = jsonkit.MarshalWrite(w, map[string]any{"jsonrpc": "2.0", "id": 1, "result": shown})
	}))
	t.Cleanup(node.Close)
	return command.CommandContext{
		Clients:        command.Clients{Node: anfranode.NewClientHTTP(node.URL)},
		Repo:           repo.Resolve(dir).Repo(),
		AllowLocalRepo: true,
		DataSources:    datasource.Set{},
		DataPerms:      dataperm.Ungoverned(),
	}
}

func declare(t *testing.T, cc command.CommandContext, path string) (declaration.DeclarationResult, error) {
	t.Helper()
	input, _ := jsonkit.Marshal(map[string]string{"path": path})
	out, err := app.Invoke(context.Background(), cc, "app.declaration", input)
	if err != nil {
		return declaration.DeclarationResult{}, err
	}
	res, ok := out.(declaration.DeclarationResult)
	if !ok {
		t.Fatalf("app.declaration answered a %T", out)
	}
	return res, nil
}

func TestAnswersTheDeclarationOfTheDefinitionAtAPath(t *testing.T) {
	cc := serving(t, ecommerce, map[string]string{"sales/dashboard.html": `<script>
  const app = Anfra.createApp({ title: 'Dashboard' });
  app.createQuery('byStatus', { dataset: 'ecommerce', aql: 'ecommerce | select(orders.status, orders.revenue)' });
  app.createFilter('status', { field: 'orders.status', dataset: 'ecommerce' });
</script>`})

	res, err := declare(t, cc, "sales/dashboard.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Problems) != 0 || len(res.Apps) != 1 {
		t.Fatalf("result: %+v", res)
	}
	if valid, _ := appdeclaration.Declaration.Valid(res); !valid {
		t.Error("a complete declaration is not valid")
	}
}

func TestADeclarationWithAProblemIsNotValid(t *testing.T) {
	cc := serving(t, ecommerce, map[string]string{"broken.html": `<script>
  Anfra.createApp({}).createQuery('q', { dataset: 'broken', aql: 'broken' });
</script>`})

	res, err := declare(t, cc, "broken.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Problems) != 1 || res.Problems[0].Kind != declaration.ScriptError || res.Problems[0].Line != 2 {
		t.Fatalf("problems: %+v", res.Problems)
	}
	if valid, _ := appdeclaration.Declaration.Valid(res); valid {
		t.Error("a declaration with a problem is valid")
	}
}

func TestAPathThatNamesNoDefinitionUnderAppsIsAnError(t *testing.T) {
	cc := serving(t, ecommerce, map[string]string{"real.html": `<script>Anfra.createApp({});</script>`, ".hidden/app.html": ``, "notes.txt": ``})
	outside := filepath.Join(t.TempDir(), "outside.html")
	if err := os.WriteFile(outside, []byte(`<script>Anfra.createApp({});</script>`), 0o600); err != nil {
		t.Fatal(err)
	}
	local, _ := cc.Repo.Local()
	if err := os.Symlink(outside, filepath.Join(local.Dir, "apps", "link.html")); err != nil {
		t.Fatal(err)
	}

	for path, code := range map[string]apperr.Code{
		"../outside.html":      apperr.ValidationFailed.Code(),
		"/etc/hosts":           apperr.ValidationFailed.Code(),
		".hidden/app.html":     apperr.ValidationFailed.Code(),
		"sub/../real.html":     apperr.ValidationFailed.Code(),
		"real":                 apperr.ValidationFailed.Code(),
		"notes.txt":            apperr.ValidationFailed.Code(),
		"missing.html":         apperr.NotFound.Code(),
		"link.html":            apperr.NotFound.Code(),
		"sub/missing/app.html": apperr.NotFound.Code(),
	} {
		_, err := declare(t, cc, path)
		if !errors.Is(err, code) {
			t.Errorf("%s: %v, want %s", path, err, code)
		}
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
	definitions, _ := filepath.Glob(filepath.Join("testdata", "apps", "*.html"))
	if len(definitions) == 0 {
		t.Fatal("no fixtures")
	}
	files := map[string]string{}
	for _, definition := range definitions {
		content, err := os.ReadFile(definition)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.Base(definition)] = string(content)
	}
	cc := serving(t, shown, files)

	for name := range files {
		t.Run(name, func(t *testing.T) {
			res, err := declare(t, cc, name)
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
