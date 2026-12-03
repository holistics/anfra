package validate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/templates"
)

func TestTemplateReports(t *testing.T) {
	dir := t.TempDir()
	r := templates.Record{Installs: map[string]templates.Install{
		"apps/sales": {Template: "acme/sales", Version: "1.0.0", Commit: "abc1234", Parts: templates.Parts{Apps: []string{"a.html", "b.html"}},
			Files: map[string]string{"apps/sales/a.html": templates.Hash(nil), "apps/sales/b.html": templates.Hash(nil)}},
	}}
	if err := templates.Write(dir, r); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "apps", "sales"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "apps", "sales", "a.html"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	reports := templateReports(dir, nil)
	if len(reports) != 1 {
		t.Fatalf("reports %+v, want one for the missing b.html", reports)
	}
	got := reports[0]
	if got.Severity != "warning" || got.FilePath != templates.RecordFile || !strings.Contains(got.Message, "apps/sales/b.html") || !strings.Contains(got.Message, "apps/sales") {
		t.Errorf("report %+v", got)
	}
	if got := templateReports(dir, []string{"models"}); len(got) != 0 {
		t.Errorf("a glob that selects no listed file: %+v", got)
	}
	if got := templateReports(dir, []string{"apps/sales"}); len(got) != 1 {
		t.Errorf("a glob that selects the missing file: %+v", got)
	}

	if err := os.WriteFile(filepath.Join(dir, ".anfra", "templates.yml"), []byte("installs: [x]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := templateReports(dir, nil); len(got) != 1 || got[0].Severity != "warning" {
		t.Errorf("an unreadable record: %+v", got)
	}

	if got := templateReports(dir, []string{"models"}); len(got) != 0 {
		t.Errorf("an unreadable record, with a glob that doesn't select it: %+v", got)
	}

	if got := templateReports(t.TempDir(), nil); len(got) != 0 {
		t.Errorf("no record: %+v", got)
	}
}

// A pull brings the record but never a file a publish doesn't carry, such as a
// template's data, so a teammate's missing copy of it is no warning.
func TestTemplateReportsSkipUnpublishedFiles(t *testing.T) {
	dir := t.TempDir()
	r := templates.Record{Installs: map[string]templates.Install{
		"apps/acme/cohorts": {Template: "acme/cohorts", Version: "1.0.0", Commit: "abc1234",
			Parts: templates.Parts{Apps: []string{"cohorts.html"}, Modeling: true, Data: true},
			Files: map[string]string{
				"apps/acme/cohorts/cohorts.html": templates.Hash(nil),
				"example-data/ecommerce.duckdb":  templates.Hash(nil),
			}},
	}}
	if err := templates.Write(dir, r); err != nil {
		t.Fatal(err)
	}
	reports := templateReports(dir, nil)
	if len(reports) != 1 || !strings.Contains(reports[0].Message, "apps/acme/cohorts/cohorts.html") {
		t.Errorf("reports %+v, want only the missing app", reports)
	}
}
