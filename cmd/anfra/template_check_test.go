package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/sdkscript/sdkscripttest"
	"github.com/holistics/anfra/internal/sidecar/anfranode/anfranodetest"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/templates"
)

// publishedRepo is a copy of testdata/templates/published, a templates repo
// with a template that ships its whole stack and an apps-only one, as the
// test's working directory. Its tests need an anfra-node with the template
// calls and the SDK's declaration bundle.
func publishedRepo(t *testing.T) string {
	t.Helper()
	anfranodetest.Start(t)
	bundle := sdkscripttest.Load(t, sdkscripttest.Declaration)
	saved := declarationBundle
	declarationBundle = func() ([]byte, bool) { return bundle, true }
	t.Cleanup(func() { declarationBundle = saved })
	t.Setenv("ANFRA_HOME", t.TempDir())
	t.Setenv("ANFRA_SIDECAR_SKIP_VERSION_CHECK", "1")
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/templates/published")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	return dir
}

// checkProblems runs check on the templates, and is the problems it finds.
func checkProblems(t *testing.T, dirs ...string) []templates.Finding {
	t.Helper()
	_, stderr, code := anfra(t, append([]string{"template", "check", "--json"}, dirs...)...)
	if code == 0 {
		return nil
	}
	var res struct {
		Error struct {
			Details struct {
				Problems []templates.Finding `json:"problems"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := jsonkit.Unmarshal([]byte(stderr), &res); err != nil || len(res.Error.Details.Problems) == 0 {
		t.Fatalf("check failed without problems (exit %d): %s", code, stderr)
	}
	return res.Error.Details.Problems
}

// edit replaces old with new in the file p of the working directory, which
// must hold it.
func edit(t *testing.T, p, old, new string) {
	t.Helper()
	content := readFile(t, ".", p)
	if !strings.Contains(content, old) {
		t.Fatalf("%s has no %q", p, old)
	}
	write(t, p, strings.Replace(content, old, new, 1))
}

func write(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil { //nolint:gosec // G703: a test fixture's path
		t.Fatal(err)
	}
}

const (
	overview = "ecommerce-overview"
	catalog  = "metric-catalog"
)

func TestTemplateCheckPassesTheFixtures(t *testing.T) {
	publishedRepo(t)
	stdout, stderr, code := anfra(t, "template", "check", overview, catalog, "--json")
	if code != 0 {
		t.Fatalf("check failed: %s", stderr)
	}
	if !strings.Contains(stdout, `"templates":["ecommerce-overview","metric-catalog"]`) {
		t.Errorf("check's result: %s", stdout)
	}
}

// Each rule of check, broken once in a copy of a fixture that passes: check
// fails on it alone, at the file and line, or the field, the rule names.
func TestTemplateCheckFailsEachRule(t *testing.T) {
	const (
		ov       = overview + "/apps/overview.html"
		refunds  = overview + "/apps/refunds.html"
		cat      = catalog + "/apps/catalog.html"
		manifest = overview + "/manifest.json"
		sources  = overview + "/.anfra/data_sources.yml"
		dataset  = overview + "/datasets/ecommerce/refunds.dataset.aml"
	)
	for _, tc := range []struct {
		rule string
		// template is checked after break_ changes the repo.
		template string
		break_   func(t *testing.T)
		// file, line and field are where the one problem is; message has the
		// words that say which rule it is.
		file    string
		line    int
		field   string
		message string
	}{
		{"manifest isn't JSON", overview, func(t *testing.T) { write(t, manifest, `{ "title": `) }, manifest, 0, "", "isn't valid"},
		{"manifest has a demo key", overview, func(t *testing.T) { edit(t, manifest, `"network": []`, `"network": [], "demo": true`) }, manifest, 0, "", "isn't valid"},
		{"manifest lists a missing app", overview, func(t *testing.T) {
			edit(t, manifest, `"apps/refunds.html"]`, `"apps/refunds.html", "apps/missing.html"]`)
		}, manifest, 0, "apps", "apps/missing.html"},
		{"no preview", overview, func(t *testing.T) { _ = os.Remove(overview + "/preview.png") }, overview + "/preview.png", 0, "", "no preview.png"},
		{"network isn't empty", overview, func(t *testing.T) { edit(t, manifest, `"network": []`, `"network": ["https://cdn.plot.ly"]`) }, manifest, 0, "network", "must be empty"},
		{"modeling without data", overview, func(t *testing.T) {
			_ = os.RemoveAll(overview + "/example-data")
			_ = os.Remove(sources)
		}, overview + "/models", 0, "", "modeling without data"},
		{"data without modeling", catalog, func(t *testing.T) {
			write(t, catalog+"/example-data/catalog.duckdb", "DUCK")
			write(t, catalog+"/.anfra/data_sources.yml", "data_sources:\n  catalog:\n    type: duckdb\n    connection:\n      path: example-data/catalog.duckdb?access_mode=read_only&enable_external_access=false\n")
		}, catalog + "/example-data", 0, "", "data without modeling"},
		{"data source committed as its example", overview, func(t *testing.T) {
			if err := os.Rename(sources, sources+".example"); err != nil {
				t.Fatal(err)
			}
		}, sources + ".example", 0, "", "rename it to data_sources.yml"},
		{"data source isn't DuckDB", overview, func(t *testing.T) { edit(t, sources, "type: duckdb", "type: postgresql") }, sources, 0, "ecommerce", "is \"postgresql\""},
		{"data outside example-data", overview, func(t *testing.T) {
			edit(t, sources, "path: example-data/", "path: data/")
		}, sources, 0, "ecommerce", "directly under example-data/"},
		{"data source not read-only", overview, func(t *testing.T) { edit(t, sources, "access_mode=read_only&", "") }, sources, 0, "ecommerce", "read-only"},
		{"data source with external access", overview, func(t *testing.T) { edit(t, sources, "&enable_external_access=false", "") }, sources, 0, "ecommerce", "enable_external_access=false"},
		{"extraction fails", overview, func(t *testing.T) { edit(t, refunds, "<script>", "<script type=\"text/babel\"></script>\n<script>") }, refunds, 5, "", "text/babel"},
		{"not strict", overview, func(t *testing.T) { edit(t, refunds, "strict: true", "strict: false") }, refunds, 6, "", "strict: true"},
		{"aql.raw", overview, func(t *testing.T) { edit(t, refunds, "aql`explore {", "aql.raw('') && aql`explore {") }, refunds, 10, "", "aql.raw"},
		{"a string literal hole", overview, func(t *testing.T) { edit(t, ov, "status == 'completed'", "status == ${'completed'}") }, ov, 17, "", "${'completed'}"},
		{"a const string hole", overview, func(t *testing.T) {
			edit(t, ov, "const completed = aql`ecommerce_orders.status == 'completed'`", "const done = 'completed'; const completed = aql`ecommerce_orders.status == ${done}`")
		}, ov, 17, "", "${done}"},
		{"a fragment that parses in no form", overview, func(t *testing.T) {
			edit(t, ov, "const completed", "const unused = aql`total_orders ((`;\nconst completed")
		}, ov, 17, "", "parses neither"},
		{"a fragment that reads otherwise under v1 and v2", overview, func(t *testing.T) {
			edit(t, ov, "const completed", "const twice = aql`explore { measures { n: total_orders, m: n * 2 } }`;\nconst completed")
		}, ov, 17, "", "v1 and v2"},
		{"a hole inside a string", overview, func(t *testing.T) {
			edit(t, ov, "status == 'completed'`", "status == '${aql`x`}'`")
		}, ov, 17, "", "inside a literal"},
		{"a hole as a model name", overview, func(t *testing.T) {
			edit(t, ov, "aql`ecommerce_orders.created_at | month()`", "aql`${aql`ecommerce_orders`}.created_at | month()`")
		}, ov, 13, "", "name"},
		{"two datasets define the same bare name", overview, func(t *testing.T) {
			edit(t, dataset, "relationships: []", "relationships: []\n\n  metric revenue {\n    label: 'Refunded'\n    type: 'number'\n    definition: @aql sum(ecommerce_returns.amount) ;;\n  }")
		}, dataset, 0, "revenue", "both define revenue"},
		{"a startup query built from fragments and helpers doesn't validate", overview, func(t *testing.T) {
			edit(t, ov, "trend('orders', F.orders)", "trend('orders', aql`${F.orders} + ecommerce_orders.total`)")
		}, ov, 27, "", "startup query orders doesn't validate"},
		{"an output column without an alias", overview, func(t *testing.T) {
			edit(t, refunds, "refunded: sum(ecommerce_returns.amount)", "sum(ecommerce_returns.amount)")
		}, refunds, 8, "", "startup query by-reason has output columns named after their field"},
		{"the app throws when it runs", overview, func(t *testing.T) {
			edit(t, refunds, "Anfra.dataset('ecommerce_refunds')", "Anfra.dataset('ecommerce_refund')")
			edit(t, refunds, `content="ecommerce_refunds"`, `content="ecommerce_refund"`)
		}, refunds, 10, "", "running the app"},
		{"an app lists no datasets", overview, func(t *testing.T) {
			edit(t, refunds, `<meta name="anfra-datasets" content="ecommerce_refunds">`, "")
		}, refunds, 3, "", `<meta name="anfra-datasets" content="ecommerce_refunds">`},
		{"an app doesn't list a dataset it names", overview, func(t *testing.T) {
			edit(t, refunds, `content="ecommerce_refunds"`, `content=""`)
		}, refunds, 9, "", "doesn't list ecommerce_refunds"},
		{"an app lists a dataset it doesn't name", overview, func(t *testing.T) {
			edit(t, refunds, `content="ecommerce_refunds"`, `content="ecommerce_refunds ecommerce"`)
		}, refunds, 3, "", "lists ecommerce, which"},
		{"an apps-only app lists datasets", catalog, func(t *testing.T) {
			edit(t, cat, `content=""`, `content="sales"`)
		}, cat, 3, "", `content=""`},
		{"an apps-only app has no list", catalog, func(t *testing.T) {
			edit(t, cat, `<meta name="anfra-datasets" content="">`, "")
		}, cat, 3, "", `content=""`},
		{"a used metric without a description", overview, func(t *testing.T) {
			edit(t, manifest, `"total_orders": { "description": "Orders placed" },`, "")
		}, manifest, 0, "total_orders", "no description"},
		{"a field no query uses", overview, func(t *testing.T) {
			edit(t, manifest, `"total_orders": {`, `"ecommerce_orders.id": { "description": "Its ID" }, "total_orders": {`)
		}, manifest, 0, "ecommerce_orders.id", "no query of the apps uses"},
		{"the SDK read through an alias", catalog, func(t *testing.T) {
			edit(t, cat, "const { aql } = Anfra;", "const { aql } = Anfra;\nconst H = window.Anfra;")
		}, cat, 9, "", "Anfra"},
		{"a local script src", catalog, func(t *testing.T) {
			edit(t, cat, "<ul id=\"metrics\"></ul>", "<ul id=\"metrics\"></ul>\n<script src=\"lib/catalog.js\"></script>")
		}, cat, 6, "", "lib/catalog.js"},
		{"an app marked as installed", catalog, func(t *testing.T) {
			edit(t, cat, "<ul id=\"metrics\"></ul>", "<ul id=\"metrics\"></ul>\n<meta name=\"anfra-template\" content=\"catalog/apps/catalog.html\">")
		}, cat, 6, "", "anfra-template"},
		{"an inline handler that uses the SDK", catalog, func(t *testing.T) {
			edit(t, cat, "<ul id=\"metrics\"></ul>", "<ul id=\"metrics\" onclick=\"Anfra.datasets()\"></ul>")
		}, cat, 5, "", "onclick"},
		{"an apps-only app names a dataset", catalog, func(t *testing.T) {
			edit(t, cat, "Anfra.dataset(d.name)", "Anfra.dataset('sales')")
		}, cat, 15, "", "Anfra.dataset('sales')"},
		{"an apps-only app passes a literal", catalog, func(t *testing.T) {
			edit(t, cat, "aql: aql`explore { measures { value: ${measure} } }`", "aql: 'explore { measures { value: count() } }'")
		}, cat, 16, "", "aql is a string literal"},
		{"an apps-only fragment references a field", catalog, func(t *testing.T) {
			edit(t, cat, "measures { value: ${measure} }", "measures { value: ${measure} } filters { orders.status == 'paid' }")
		}, cat, 16, "", "orders.status"},
	} {
		t.Run(tc.rule, func(t *testing.T) {
			publishedRepo(t)
			tc.break_(t)
			problems := checkProblems(t, tc.template)
			if len(problems) != 1 {
				t.Fatalf("check found %d problems, want 1: %+v", len(problems), problems)
			}
			p := problems[0]
			if p.File != tc.file || p.Line != tc.line || p.Field != tc.field || !strings.Contains(p.Message, tc.message) {
				t.Errorf("check found %s, want %s:%d (%s) with %q", p, tc.file, tc.line, tc.field, tc.message)
			}
		})
	}
}

// Templates that share a stack hold identical copies of it: they pass, and
// a model changed in one fails both, each naming the other.
func TestTemplateCheckSharedStacks(t *testing.T) {
	publishedRepo(t)
	const second = "ecommerce-refunds"
	if err := os.CopyFS(second, os.DirFS(overview)); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(second + "/apps/overview.html")
	edit(t, second+"/manifest.json", `"apps/overview.html", `, "")
	edit(t, second+"/manifest.json", `"revenue": { "description": "Net of refunds, excluding tax", "synonyms": ["net sales"] },
    "total_orders": { "description": "Orders placed" },
    "ecommerce_orders.status": { "values": { "completed": "Order paid and not cancelled" } }`, "")
	if problems := checkProblems(t, overview, second); problems != nil {
		t.Fatalf("templates sharing a stack fail: %+v", problems)
	}

	edit(t, second+"/models/ecommerce/orders.model.aml", "dimension total", "dimension total_amount")
	problems := checkProblems(t, overview, second)
	if len(problems) != 2 {
		t.Fatalf("check found %d problems, want one per template: %+v", len(problems), problems)
	}
	for i, want := range [][2]string{{overview, second}, {second, overview}} {
		if p := problems[i]; p.File != want[0]+"/models/ecommerce/orders.model.aml" || !strings.Contains(p.Message, "model ecommerce_orders is also in the template "+want[1]) {
			t.Errorf("problem %d is %s, want the orders model of %s naming %s", i, p, want[0], want[1])
		}
	}
}

// A release ships what git tracks: a data source git ignores, as `anfra
// init` has it ignored, fails check until it is committed.
func TestTemplateCheckFailsADataSourceGitIgnores(t *testing.T) {
	repo := publishedRepo(t)
	write(t, filepath.Join(repo, ".gitignore"), "data_sources.yml\n")
	gitIn(t, repo, "init", "-q", "-b", "main")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "templates")
	problems := checkProblems(t, overview)
	if len(problems) != 1 || problems[0].File != overview+"/.anfra/data_sources.yml" || !strings.Contains(problems[0].Message, "git add -f") {
		t.Fatalf("check found %+v", problems)
	}

	gitIn(t, repo, "add", "-f", overview+"/.anfra/data_sources.yml")
	gitIn(t, repo, "commit", "-q", "-m", "data source")
	if problems := checkProblems(t, overview); problems != nil {
		t.Fatalf("check fails a committed data source: %+v", problems)
	}
}

// A fragment that only separates the fragments aql.join joins names no
// field, so it needn't parse as AQL on its own.
func TestTemplateCheckPassesAFragmentSeparator(t *testing.T) {
	publishedRepo(t)
	const ov = overview + "/apps/overview.html"
	edit(t, ov, "trend('orders', F.orders);", "trend('orders', F.orders);\ntrend('both', aql.join([F.revenue, F.orders], aql` + `));")
	if problems := checkProblems(t, overview); problems != nil {
		t.Fatalf("check fails a fragment separator: %+v", problems)
	}

	edit(t, ov, "aql` + `", "aql` (( `")
	if problems := checkProblems(t, overview); len(problems) == 0 || !strings.Contains(problems[0].Message, "parses neither") {
		t.Fatalf("check of a fragment that only holds (( found %+v", problems)
	}
}
