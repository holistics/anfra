package validate

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/apperr"
)

// none is the list of an app that queries no dataset.
const none = `<meta name="anfra-datasets" content="">`

func TestAppReports(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"apps/sales.html":         none + `<script src="chart.js"></script>`,
		"apps/team/overview.html": none + `<link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/a@1/a.css">`,
		"apps/late.html":          none + `<script>Anfra.loadApp()</script><script type="application/anfra-app">{}</script>`,
		"apps/clean.html":         none + `<title>Clean</title>`,
		"apps/logo.png":           "png",
		"apps/.hidden/x.html":     `<img src="x.png">`,
	} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	files := func(globs ...string) map[string]int {
		got := map[string]int{}
		for _, r := range appReports(dir, dataApps(dir), globs, repoReader{datasets: func() map[string]bool { return nil }}) {
			if r.Severity != "warning" || r.Validator != "data_app" {
				t.Errorf("report %+v: want a data_app warning", r)
			}
			got[r.FilePath]++
		}
		return got
	}
	if got := files(); len(got) != 3 || got["apps/late.html"] != 1 || got["apps/sales.html"] != 1 || got["apps/team/overview.html"] != 1 {
		t.Errorf("every app: %v", got)
	}
	if got := files("apps/team"); len(got) != 1 || got["apps/team/overview.html"] != 1 {
		t.Errorf("a folder: %v", got)
	}
	if got := files("apps/*.html"); len(got) != 2 || got["apps/sales.html"] != 1 {
		t.Errorf("a glob: %v", got)
	}
	if got := files("models/*.aml"); len(got) != 0 {
		t.Errorf("no app selected: %v", got)
	}
}

func TestUnmatched(t *testing.T) {
	apps := []string{"apps/sales.html", "apps/team/overview.html"}
	query := "explore { measures { s: sessions } limit:8 }"

	if err := unmatched([]string{"models", "apps/team"}, []string{"apps/team"}, apps, true); err != nil {
		t.Errorf("a glob selecting only a Data App: %v", err)
	}
	if err := unmatched(nil, nil, apps, true); err != nil {
		t.Errorf("no globs: %v", err)
	}

	err := unmatched([]string{"models", query, "nope/*.aml"}, []string{query, "nope/*.aml"}, apps, true)
	if !errors.Is(err, apperr.ValidationFailed) {
		t.Fatalf("got %v, want validation_failed", err)
	}
	vs, _ := apperr.DetailsOf(err, apperr.ValidationFailed)
	want := []apperr.Violation{
		{Field: "globs[1]", Code: "invalid", Message: `"` + query + `" matches no AML file or Data App in the repo; to check a query, use core.query.validate (anfra query validate)`},
		{Field: "globs[2]", Code: "invalid", Message: `"nope/*.aml" matches no AML file or Data App in the repo`},
	}
	if len(vs.Violations) != len(want) {
		t.Fatalf("violations %+v, want %+v", vs.Violations, want)
	}
	for i := range want {
		if vs.Violations[i] != want[i] {
			t.Errorf("violation %d: %+v, want %+v", i, vs.Violations[i], want[i])
		}
	}

	// A managed repo's Data Apps are not checked here: an app's path selects nothing.
	err = unmatched([]string{"apps/sales.html"}, []string{"apps/sales.html"}, nil, false)
	vs, _ = apperr.DetailsOf(err, apperr.ValidationFailed)
	if len(vs.Violations) != 1 || vs.Violations[0].Message != `"apps/sales.html" matches no AML file in the repo` {
		t.Errorf("managed repo: %v", err)
	}
}

func TestRefused(t *testing.T) {
	err := fmt.Errorf("validate AML: %w", &anfranode.RPCError{
		Method: "aml.validate", Code: anfranode.RPCInvalidParams, Message: `path selector "../x" resolves outside the repo`,
		Data: jsontext.Value(`{"code":"invalid_input","path":"paths[1]"}`),
	})
	v, ok := refused(err)
	if want := (apperr.Violation{Field: "globs[1]", Code: "invalid", Message: `path selector "../x" resolves outside the repo`}); !ok || v != want {
		t.Errorf("refused: %+v %v, want %+v", v, ok, want)
	}
	if _, ok := refused(&anfranode.RPCError{Method: "aml.validate", Code: -32603, Message: "boom"}); ok {
		t.Error("anfra-node's own failure taken as a refused glob")
	}
}

func TestLooksLikeQuery(t *testing.T) {
	for g, want := range map[string]bool{
		"explore { measures { s: sessions } limit:8 }": true,
		"sum(orders.quantity)":                         true,
		"orders | select(orders.id)":                   true,
		"count_distinct(users.id)\n":                   true,
		"models/*.aml":                                 false,
		"models/{orders,users}.model.aml":              false,
		"models/@(orders|users).model.aml":             false,
		"models/!(old).aml":                            false,
		"models/orders.model.aml":                      false,
	} {
		if got := looksLikeQuery(g); got != want {
			t.Errorf("looksLikeQuery(%q) = %v, want %v", g, got, want)
		}
	}
}

// An app's list: missing, or naming what isn't a dataset of the repo, is a
// warning. The repo's datasets are read only when an app lists one.
func TestAppDatasetReports(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"apps/unlisted.html": `<script>app.createQuery('q', { dataset: 'sales' })</script>`,
		"apps/none.html":     none,
		"apps/listed.html":   `<meta name="anfra-datasets" content="sales slaes">`,
	} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	reads := 0
	known := func(datasets map[string]bool) repoReader {
		return repoReader{datasets: sync.OnceValue(func() map[string]bool { reads++; return datasets })}
	}
	messages := func(datasets map[string]bool, globs ...string) map[string][]string {
		got := map[string][]string{}
		for _, r := range appReports(dir, dataApps(dir), globs, known(datasets)) {
			got[r.FilePath] = append(got[r.FilePath], r.Message)
		}
		return got
	}

	got := messages(map[string]bool{"sales": true})
	if len(got) != 2 || len(got["apps/unlisted.html"]) != 1 || !strings.Contains(got["apps/unlisted.html"][0], "doesn't list the datasets it uses") {
		t.Errorf("an app with no list: %q", got)
	}
	if len(got["apps/listed.html"]) != 1 || !strings.Contains(got["apps/listed.html"][0], `It lists "slaes", which isn't a dataset`) {
		t.Errorf("an app listing a name that isn't a dataset: %q", got["apps/listed.html"])
	}
	if reads != 1 {
		t.Errorf("the repo's datasets were read %d times, want once", reads)
	}

	reads = 0
	if got := messages(nil, "apps/none.html", "apps/unlisted.html"); reads != 0 || len(got) != 1 {
		t.Errorf("no app listing a dataset: read %d times, reports %q", reads, got)
	}
	if got := messages(nil, "apps/listed.html"); len(got) != 0 {
		t.Errorf("datasets that can't be read: %q, want no report", got)
	}
}

// declaring is an app that lists sales, and writes its declaration out from line 2.
func declaring(lines ...string) string {
	return `<meta name="anfra-datasets" content="sales">` + "\n" + `<script type="application/anfra-app">` + "\n" + strings.Join(lines, "\n") + "\n</script>\n"
}

// What in an app declaration won't work is a warning with its line in the file: what the reader
// refuses, and what only the repo can tell.
func TestAppDeclarationReports(t *testing.T) {
	line := 2
	repo := repoReader{
		datasets: func() map[string]bool { return map[string]bool{"sales": true, "hr": true} },
		fields: func(dataset string) (map[string]bool, error) {
			return map[string]bool{"orders.status": dataset == "sales", "staff.team": dataset == "hr", "aov": dataset == "sales"}, nil
		},
		checkAQL: func(_, aql string) ([]anfranode.AQLDiagnostic, error) {
			if strings.Contains(aql, "nope") {
				return []anfranode.AQLDiagnostic{{Severity: "warning", Message: "ignored"}, {Severity: "error", Message: "Unknown field nope", Line: &line}}, nil
			}
			return nil, nil
		},
	}
	unread := repoReader{datasets: func() map[string]bool { return nil }}
	for _, c := range []struct {
		name, html string
		repo       repoReader
		want       []string
	}{
		{"a good one", declaring(`{ "queries": { "q": { "dataset": "sales", "aql": "x" } },`,
			`  "filters": { "f": { "dataset": "sales", "field": "orders.status", "appliesTo": { "q": "orders.status" } }, "m": { "dataset": "sales", "field": "aov" } } }`), repo, nil},
		{"a broken one", declaring(`{`, `  "querys": {}`, `}`), repo, []string{"line 4: "}},
		{"a repeated key", declaring(`{ "queries": {`, `  "q": { "dataset": "sales", "aql": "x" },`, `  "q": { "dataset": "sales", "aql": "y" }`, `} }`), repo, []string{"line 5: "}},
		{"a cross-filter by some dimensions", declaring(`{ "queries": { "a": { "dataset": "sales", "aql": "x" }, "b": { "dataset": "sales", "aql": "y" } },`,
			`  "crossFilters": { "a": {`, `    "b": ["region"]`, `} } }`), repo, []string{"line 5: "}},
		{"a mapping to a query that isn't declared", declaring(`{ "queries": { "q": { "dataset": "sales", "aql": "x" } }, "filters": { "f": { "type": "string", "appliesTo": {`,
			`  "gone": "orders.status"`, `} } } }`), repo, []string{"line 4: "}},
		{"a dataset the app doesn't list", declaring(`{ "queries": { "q": {`, `  "dataset": "hr", "aql": "x" } } }`), repo,
			[]string{`line 4: queries.q uses dataset "hr", which the app doesn't list`}},
		{"a dataset the repo doesn't have", declaring(`{ "queries": { "q": {`, `  "dataset": "slaes", "aql": "nope" } } }`), repo,
			[]string{`line 4: queries.q uses dataset "slaes", which the app doesn't list`, `line 4: queries.q uses dataset "slaes", which isn't a dataset in this folder`}},
		{"fields the dataset doesn't have", declaring(`{ "queries": { "q": { "dataset": "sales", "aql": "x" } },`,
			`  "filters": { "f": { "dataset": "sales",`, `    "field": "orders.sttus",`, `    "appliesTo": {`, `      "q": "staff.team" } } },`,
			`  "dateDrills": { "g": { "appliesTo": {`, `    "q": { "field": "orders.at" } } } } }`), repo,
			[]string{`line 5: filters.f.field names "orders.sttus"`, `line 7: filters.f.appliesTo.q names "staff.team"`, `line 9: dateDrills.g.appliesTo.q names "orders.at"`}},
		{"AQL that fails its check, over several lines", declaring(`{ "queries": { "q": { "dataset": "sales", "aql": `+"`explore {", "  nope", "}` } } }"), repo,
			[]string{`line 4: queries.q doesn't work on dataset "sales": Unknown field nope`}},
		{"a repo that doesn't compile", declaring(`{ "queries": { "q": { "dataset": "slaes", "aql": "nope" } } }`), unread,
			[]string{`line 3: queries.q uses dataset "slaes", which the app doesn't list`}},
		{"no list, said once", `<script type="application/anfra-app">{ "queries": { "q": { "dataset": "sales", "aql": "x" } } }</script>`, repo,
			[]string{"It doesn't list the datasets it uses"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "apps"), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "apps", "a.html"), []byte(c.html), 0o600); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, r := range appReports(dir, dataApps(dir), nil, c.repo) {
				if r.Severity != "warning" || r.Validator != "data_app" || r.FilePath != "apps/a.html" {
					t.Errorf("report %+v: want a data_app warning on the app", r)
				}
				got = append(got, r.Message)
			}
			if !slices.EqualFunc(got, c.want, strings.HasPrefix) {
				t.Errorf("got %q\nwant reports starting %q", got, c.want)
			}
		})
	}
}
