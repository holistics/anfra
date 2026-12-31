package templates_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/templates"
)

// checker checks templates with the real anfra-node.
func checker(t *testing.T) templates.Checker {
	t.Helper()
	m := mapper(t)
	return templates.Checker{Mapper: m, Queries: node.sidecar.Client()}
}

// cleanApp is a declarative app that passes check on the ecommerce fixture's
// modeling. Its first query's AQL starts on line 10.
const cleanApp = "<!doctype html>\n" +
	"<html>\n" +
	`<head><meta charset="utf-8"><meta name="anfra-datasets" content="ecommerce"><title>Overview</title>` + "\n" +
	`<script type="application/anfra-app">` + "\n" +
	"{\n" +
	`  "title": "Overview",` + "\n" +
	`  "queries": {` + "\n" +
	`    "byMonth": {` + "\n" +
	`      "dataset": "ecommerce",` + "\n" +
	"      \"aql\": `explore {\n" +
	"        dimensions { month: ecommerce_orders.created_at | month() }\n" +
	"        measures { revenue: revenue, orders: total_orders }\n" +
	"      }`\n" +
	"    }\n" +
	"  },\n" +
	`  "filters": {` + "\n" +
	`    "status": {` + "\n" +
	`      "dataset": "ecommerce", "field": "ecommerce_orders.status", "label": "Status",` + "\n" +
	`      "appliesTo": { "byMonth": "ecommerce_orders.status" }` + "\n" +
	"    }\n" +
	"  }\n" +
	"}\n" +
	"</script>\n" +
	"</head>\n" +
	"<body><script>const app = Anfra.loadApp();</script></body>\n" +
	"</html>\n"

const cleanManifest = `{
  "title": "Shop",
  "description": "Revenue and orders by month.",
  "version": "1.0.0",
  "category": "dashboard",
  "apps": ["apps/overview.html"],
  "fields": {
    "revenue": { "description": "Order totals" },
    "total_orders": { "description": "Orders placed" }
  }
}
`

// cleanTemplate is a template that passes check: the ecommerce fixture's
// modeling and data, with cleanApp and cleanManifest.
func cleanTemplate(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{"anfra-template.json": cleanManifest, "apps/overview.html": cleanApp}
	for _, p := range []string{"preview.png", ".anfra/data_sources.yml", "example-data/ecommerce.duckdb",
		"models/ecommerce/orders.model.aml", "models/ecommerce/returns.model.aml",
		"datasets/ecommerce/ecommerce.dataset.aml", "datasets/ecommerce/returns.dataset.aml"} {
		b, err := os.ReadFile(filepath.Join("testdata/ecommerce", filepath.FromSlash(p)))
		if err != nil {
			t.Fatal(err)
		}
		files[p] = string(b)
	}
	return files
}

// templatesRepo writes a templates repo holding each template of templates,
// by folder, and is its folder.
func templatesRepo(t *testing.T, templates map[string]map[string]string) string {
	t.Helper()
	repo := t.TempDir()
	writeTree(t, repo, map[string]string{"featured.json": "[]\n"})
	for dir, files := range templates {
		writeTree(t, filepath.Join(repo, dir), files)
	}
	return repo
}

func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for p, content := range files {
		f := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(f), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// check checks the template shop, files, in a templates repo of its own.
func check(t *testing.T, files map[string]string) []templates.Finding {
	t.Helper()
	repo := templatesRepo(t, map[string]map[string]string{"shop": files})
	found, err := checker(t).Check(context.Background(), os.DirFS(repo), "shop")
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestCheckPassesACleanTemplate(t *testing.T) {
	if found := check(t, cleanTemplate(t)); len(found) > 0 {
		t.Fatalf("check found %+v", found)
	}
}

// edit is cleanTemplate with set's files written over it, and those set to ""
// removed.
func edit(t *testing.T, set map[string]string) map[string]string {
	t.Helper()
	files := cleanTemplate(t)
	for p, content := range set {
		if content == "" {
			delete(files, p)
		} else {
			files[p] = content
		}
	}
	return files
}

// inApp is cleanApp with old replaced by new, which must be there.
func inApp(t *testing.T, old, new string) string {
	t.Helper()
	if !strings.Contains(cleanApp, old) {
		t.Fatalf("cleanApp has no %q", old)
	}
	return strings.Replace(cleanApp, old, new, 1)
}

func TestCheckFindsEachProblemAtItsFileAndLine(t *testing.T) {
	const app = "apps/overview.html"
	explorer := map[string]string{
		"anfra-template.json": strings.Replace(cleanManifest, `"fields": {
    "revenue": { "description": "Order totals" },
    "total_orders": { "description": "Orders placed" }
  }`, `"fields": {}`, 1),
		"preview.png": "png",
		app:           strings.Replace(cleanApp, `content="ecommerce"`, `content=""`, 1),
	}
	imperative := `<!doctype html>
<html>
<head><meta name="anfra-datasets" content="ecommerce"></head>
<body>
<script>
  const app = Anfra.createApp();
  app.createQuery('byStatus', { dataset: 'ecommerce', aql: "explore { dimensions { s: ecommerce_orders.status } }" });
</script>
</body>
</html>
`
	names := func(block string) string {
		return strings.Replace(imperative, "<body>", "<body>\n<script type=\"application/anfra-template-params\">\n"+block+"\n</script>", 1)
	}
	manifest := func(old, new string) map[string]string {
		if !strings.Contains(cleanManifest, old) {
			t.Fatalf("cleanManifest has no %q", old)
		}
		return edit(t, map[string]string{"anfra-template.json": strings.Replace(cleanManifest, old, new, 1)})
	}
	withoutModeling := edit(t, map[string]string{"models/ecommerce/orders.model.aml": "", "models/ecommerce/returns.model.aml": "", "datasets/ecommerce/ecommerce.dataset.aml": "", "datasets/ecommerce/returns.dataset.aml": ""})
	cases := []struct {
		name     string
		files    map[string]string
		severity templates.Severity
		file     string
		line     int
		message  string
	}{
		{"a file a template can't hold", edit(t, map[string]string{"README.md": "hi"}), templates.Error, "README.md", 0, `the template holds "README.md"`},
		{"no preview", edit(t, map[string]string{"preview.png": ""}), templates.Error, "preview.png", 0, "no preview.png"},
		{"a manifest without a title", edit(t, map[string]string{"anfra-template.json": strings.Replace(cleanManifest, `"Shop"`, `""`, 1)}), templates.Error, "anfra-template.json", 0, "no title"},
		{"a data source that writes", edit(t, map[string]string{".anfra/data_sources.yml": "data_sources:\n  ecommerce:\n    type: duckdb\n    connection:\n      path: example-data/ecommerce.duckdb\n"}), templates.Error, ".anfra/data_sources.yml", 2, "read-only"},
		{"modeling that reads another data source", edit(t, map[string]string{"datasets/ecommerce/returns.dataset.aml": strings.Replace(readFixture(t, "datasets/ecommerce/returns.dataset.aml"), "data_source_name: 'ecommerce'", "data_source_name: 'warehouse'", 1)}), templates.Error, "datasets/ecommerce/returns.dataset.aml", 1, "query only the template's own data source"},
		{"a model named like a dataset's field", edit(t, map[string]string{"datasets/ecommerce/returns.dataset.aml": strings.Replace(readFixture(t, "datasets/ecommerce/returns.dataset.aml"), "relationships: []", "relationships: []\n  metric ecommerce_orders { label: 'N' type: 'number' definition: @aql count(ecommerce_returns.id) ;; }", 1)}), templates.Error, "datasets/ecommerce/returns.dataset.aml", 6, "can't tell one from the other"},
		{"a template block", edit(t, map[string]string{app: inApp(t, "</head>", `<script type="application/anfra-template">{"install":"x","file":"apps/overview.html"}</script>`+"\n</head>")}), templates.Error, app, 24, "came from an install"},
		{"AQL in quotes", edit(t, map[string]string{app: inApp(t, "\"aql\": `explore {\n        dimensions { month: ecommerce_orders.created_at | month() }\n        measures { revenue: revenue, orders: total_orders }\n      }`", `"aql": "explore { measures { revenue: revenue } }"`)}), templates.Error, app, 10, "Write it between backticks"},
		{"a query that doesn't validate", edit(t, map[string]string{app: inApp(t, "orders: total_orders", "orders: ecommerce_orders.nope")}), templates.Error, app, 12, "doesn't work on the template's dataset ecommerce"},
		{"a column without an alias", edit(t, map[string]string{app: inApp(t, "orders: total_orders", "total_orders")}), templates.Error, app, 10, "columns without an alias (total_orders)"},
		{"a column named like another field", edit(t, map[string]string{app: inApp(t, "revenue: revenue", "revenue: sum(ecommerce_orders.id)")}), templates.Error, app, 12, "defines revenue as a column"},
		{"a const named like a metric", edit(t, map[string]string{app: inApp(t, "\"aql\": `explore {", "\"aql\": `const revenue = 5;\nexplore {")}), templates.Error, app, 10, "defines revenue as a const"},
		{"a parameter named like a metric", edit(t, map[string]string{app: inApp(t, "\"aql\": `explore {", "\"aql\": `function f(revenue) = revenue * 2;\nexplore {")}), templates.Error, app, 10, "defines revenue as a parameter"},
		{"a filter on a field the dataset lacks", edit(t, map[string]string{app: inApp(t, `"field": "ecommerce_orders.status"`, `"field": "ecommerce_orders.state"`)}), templates.Error, app, 18, `names "ecommerce_orders.state"`},
		{"anfra-datasets lists another dataset", edit(t, map[string]string{app: inApp(t, `content="ecommerce"`, `content="ecommerce ecommerce_refunds"`)}), templates.Error, app, 3, "lists ecommerce_refunds"},
		{"anfra-datasets misses a dataset", edit(t, map[string]string{app: inApp(t, `content="ecommerce"`, `content="ecommerce_refunds"`)}), templates.Error, app, 3, "doesn't list"},
		{"a template params block naming a field the modeling lacks", edit(t, map[string]string{app: strings.Replace(imperative, "<body>", "<body>\n<script type=\"application/anfra-template-params\">\n{ \"datasets\": { \"shop\": `ecommerce` }, \"fields\": { \"rev\": `revenu` } }\n</script>", 1)}), templates.Error, app, 6, "fields.rev"},
		{"an app with no block", edit(t, map[string]string{app: imperative}), templates.Warning, app, 0, "neither an app declaration nor a template params block"},
		{"a field named in code", edit(t, map[string]string{app: imperative}), templates.Warning, app, 7, "names the template's field ecommerce_orders.status"},
		{"a field described that no app uses", edit(t, map[string]string{"anfra-template.json": strings.Replace(cleanManifest, `"total_orders"`, `"aov"`, 1)}), templates.Warning, "anfra-template.json", 0, "describe aov"},
		{"a metric used without a description", edit(t, map[string]string{"anfra-template.json": strings.Replace(cleanManifest, `"total_orders": { "description": "Orders placed" }`, `"aov": { "description": "Per order" }`, 1)}), templates.Warning, "anfra-template.json", 0, "don't describe it"},
		{"modeling without data", edit(t, map[string]string{"example-data/ecommerce.duckdb": "", ".anfra/data_sources.yml": ""}), templates.Error, "models", 0, "modeling without data"},
		{"data without modeling", withoutModeling, templates.Error, "example-data", 0, "data without modeling"},
		{"nothing shipped", map[string]string{"anfra-template.json": explorer["anfra-template.json"], "preview.png": "png"}, templates.Error, "apps", 0, "ships nothing"},
		{"no data source", edit(t, map[string]string{".anfra/data_sources.yml": ""}), templates.Error, ".anfra/data_sources.yml", 0, "no data source for it"},
		{"data sources under another key", edit(t, map[string]string{".anfra/data_sources.yml": strings.Replace(readFixture(t, ".anfra/data_sources.yml"), "data_sources:", "datasources:", 1)}), templates.Error, ".anfra/data_sources.yml", 0, "declares no data source"},
		{"no data sources declared", edit(t, map[string]string{".anfra/data_sources.yml": "data_sources: {}\n"}), templates.Error, ".anfra/data_sources.yml", 0, "declares no data source"},
		{"data sources that don't read", edit(t, map[string]string{".anfra/data_sources.yml": "data_sources: [\n"}), templates.Error, ".anfra/data_sources.yml", 0, "don't read"},
		{"no anfra-datasets", edit(t, map[string]string{app: inApp(t, `<meta name="anfra-datasets" content="ecommerce">`, "")}), templates.Error, app, 0, `has no <meta name="anfra-datasets">`},
		{"a query on a dataset the modeling lacks", edit(t, map[string]string{app: inApp(t, "\"dataset\": \"ecommerce\",\n", "\"dataset\": \"shop\",\n")}), templates.Error, app, 9, `queries.byMonth uses the dataset "shop"`},
		{"a filter on a dataset the modeling lacks", edit(t, map[string]string{app: inApp(t, `"dataset": "ecommerce", "field"`, `"dataset": "shop", "field"`)}), templates.Error, app, 18, `filters.status uses the dataset "shop"`},
		{"AQL add can't read", edit(t, map[string]string{app: inApp(t, "month: ecommerce_orders.created_at | month() }", "month: ecommerce_orders.created_at | month( }")}), templates.Error, app, 11, "can't read every name queries.byMonth uses"},
		{"an app declaration that doesn't read", edit(t, map[string]string{app: inApp(t, `"title": "Overview",`, `"title": "Overview" "x",`)}), templates.Error, app, 6, "the app declaration can't be read"},
		{"a template params block that doesn't read", edit(t, map[string]string{app: names("{ \"datasets\": { \"shop\" `ecommerce` } }")}), templates.Error, app, 6, "the template params block can't be read"},
		{"a template params block naming a dataset the modeling lacks", edit(t, map[string]string{app: names("{ \"datasets\": { \"shop\": `orders` } }")}), templates.Error, app, 6, "datasets.shop"},
		{"a template params block naming a model no dataset has", edit(t, map[string]string{app: names("{ \"datasets\": { \"shop\": `ecommerce` }, \"models\": { \"o\": `orders` } }")}), templates.Error, app, 6, "models.o"},
		{"a manifest that doesn't read", edit(t, map[string]string{"anfra-template.json": "{"}), templates.Error, "anfra-template.json", 0, "anfra-template.json isn't valid"},
		{"a manifest without a description", manifest(`"Revenue and orders by month."`, `""`), templates.Error, "anfra-template.json", 0, "no description"},
		{"a version that isn't a release", manifest(`"1.0.0"`, `"1.0"`), templates.Error, "anfra-template.json", 0, `version "1.0" isn't a release version`},
		{"a min_anfra_version that isn't a version", manifest(`"version": "1.0.0",`, `"version": "1.0.0", "min_anfra_version": "soon",`), templates.Error, "anfra-template.json", 0, `min_anfra_version "soon"`},
		{"a category the gallery lacks", manifest(`"dashboard"`, `"blog"`), templates.Error, "anfra-template.json", 0, `category "blog"`},
		{"apps listing a file the template lacks", manifest(`["apps/overview.html"]`, `["apps/overview.html", "apps/gone.html"]`), templates.Error, "anfra-template.json", 0, "apps lists apps/gone.html"},
		{"a network origin", manifest(`"category": "dashboard",`, `"category": "dashboard", "network": ["https://example.com"],`), templates.Error, "anfra-template.json", 0, "network must be empty"},
		{"no modeling, with an app declaration", explorer, templates.Error, app, 5, "ships no modeling"},
		{"no modeling, with a template params block", map[string]string{"anfra-template.json": explorer["anfra-template.json"], "preview.png": "png", app: "<html><head><meta name=\"anfra-datasets\" content=\"\"></head><body>\n<script type=\"application/anfra-template-params\">\n{ \"fields\": { \"rev\": `revenue` } }\n</script>\n</body></html>\n"}, templates.Error, app, 3, "nothing has the names its template params block holds"},
		{"no modeling, listing a dataset", map[string]string{"anfra-template.json": explorer["anfra-template.json"], "preview.png": "png", app: "<html><head><meta name=\"anfra-datasets\" content=\"sales\"></head></html>\n"}, templates.Error, app, 1, `content=""`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			found := check(t, tc.files)
			ok := slices.ContainsFunc(found, func(f templates.Finding) bool {
				return f.Severity == tc.severity && f.File == tc.file && f.Line == tc.line && strings.Contains(f.Message, tc.message)
			})
			if !ok {
				t.Errorf("no %s at %s:%d with %q in %+v", tc.severity, tc.file, tc.line, tc.message, found)
			}
		})
	}
}

func TestCheckPassesAColumnThatIsItsField(t *testing.T) {
	files := edit(t, map[string]string{"apps/overview.html": inApp(t, "orders: total_orders", "total_orders: total_orders")})
	if found := check(t, files); len(found) > 0 {
		t.Fatalf("check found %+v", found)
	}
}

func TestCheckRefusesWhatAddRefusesWithItsMessage(t *testing.T) {
	cases := map[string]map[string]string{
		"a stray file":   {"notes/todo.md": "x"},
		"a dot folder":   {"models/.git/config": "x"},
		"case twins":     {"apps/Overview.html": cleanApp},
		"no data source": {".anfra/data_sources.yml": "data_sources: {}\n"},
		"foreign source": {"datasets/ecommerce/returns.dataset.aml": strings.Replace(readFixture(t, "datasets/ecommerce/returns.dataset.aml"), "data_source_name: 'ecommerce'", "data_source_name: 'warehouse'", 1)},
	}
	for name, set := range cases {
		t.Run(name, func(t *testing.T) {
			files := edit(t, set)
			repo := templatesRepo(t, map[string]map[string]string{"shop": files})
			refused := addRefusal(t, filepath.Join(repo, "shop"))
			found, err := checker(t).Check(context.Background(), os.DirFS(repo), "shop")
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(found, func(f templates.Finding) bool {
				return f.Severity == templates.Error && strings.Contains(refused, f.Message)
			}) {
				t.Errorf("check gives none of add's refusal %q: %+v", refused, found)
			}
		})
	}
}

func TestCheckRefusesATemplateAReleaseOfWouldBeTooBigFor(t *testing.T) {
	cases := []struct {
		name    string
		limits  templates.Limits
		message string
	}{
		{"too many files", templates.Limits{Entries: 5}, "the template holds over 5 files"},
		{"too many entries in the tarball, with its folders", templates.Limits{Entries: 10}, "it holds over 10 entries"},
		{"too many bytes unpacked", templates.Limits{Unpacked: 4 << 10}, "the tarball unpacks to over 4096 bytes"},
		{"too many bytes compressed", templates.Limits{Tarball: 1 << 10}, "and add refuses one over 1024 bytes"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			templates.LowerLimits(t, tc.limits)
			found := check(t, cleanTemplate(t))
			if !slices.ContainsFunc(found, func(f templates.Finding) bool {
				return f.Severity == templates.Error && f.File == "" && strings.Contains(f.Message, tc.message)
			}) {
				t.Errorf("no error with %q in %+v", tc.message, found)
			}
		})
	}
}

func TestCheckRefusesTooManyFilesWithAddsMessage(t *testing.T) {
	templates.LowerLimits(t, templates.Limits{Entries: 5})
	repo := templatesRepo(t, map[string]map[string]string{"shop": cleanTemplate(t)})
	refused := addRefusal(t, filepath.Join(repo, "shop"))
	found, err := checker(t).Check(context.Background(), os.DirFS(repo), "shop")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(found, func(f templates.Finding) bool { return f.Message == refused }) {
		t.Errorf("check gives none of add's refusal %q: %+v", refused, found)
	}
}

// addRefusal is why installing the template in dir with its modeling and data
// fails, as add reads it from a folder.
func addRefusal(t *testing.T, dir string) string {
	t.Helper()
	tpl, err := templates.ReadLocalTemplate(dir)
	if err != nil {
		return err.Error()
	}
	_, err = mapper(t).Apply(context.Background(), tpl, templates.Install{ID: "x", Folder: "apps/shop", Parts: templates.Parts{Modeling: true, Data: true}})
	if err == nil {
		t.Fatal("add installs it")
	}
	return err.Error()
}

func TestCheckFindsAStackAnotherTemplateHoldsWithOtherContent(t *testing.T) {
	other := cleanTemplate(t)
	other["models/ecommerce/orders.model.aml"] = strings.Replace(other["models/ecommerce/orders.model.aml"], "'Orders'", "'Sales'", 1)
	repo := templatesRepo(t, map[string]map[string]string{"shop": cleanTemplate(t), "more/shop": other})
	found, err := checker(t).Check(context.Background(), os.DirFS(repo), "shop")
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].File != "models/ecommerce/orders.model.aml" || found[0].Line != 1 || !strings.Contains(found[0].Message, "more/shop") {
		t.Errorf("check found %+v", found)
	}
}

func TestCheckRefusesATemplateAtItsReposRoot(t *testing.T) {
	repo := t.TempDir()
	writeTree(t, repo, cleanTemplate(t))
	found, err := checker(t).Check(context.Background(), os.DirFS(repo), ".")
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].Severity != templates.Error {
		t.Errorf("check found %+v", found)
	}
}

func readFixture(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata/ecommerce", filepath.FromSlash(p)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCheckTarballRefusesFilesThatAreNotTheReleases(t *testing.T) {
	release := tarball(t, commit, templateFiles)
	if err := templates.CheckTarball(release, "ecommerce", filesHash(t, templateFiles, "ecommerce")); err != nil {
		t.Errorf("a release's own tarball is refused: %v", err)
	}
	if err := templates.CheckTarball(release, "ecommerce", filesHash(t, oldFiles, "ecommerce")); err == nil || !strings.Contains(err.Error(), "hash") {
		t.Errorf("CheckTarball() = %v, want a tarball of other files than the release's refused", err)
	}
}
