package validate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/templates"
)

func write(t *testing.T, dir, p, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(p))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

const (
	appA  = `<head><meta name="anfra-template" content="sales/apps/a.html"></head>`
	model = "Model orders {\n}\n"
)

// salesInstall is a repo with an install of an app and a model, at their
// installed paths.
func salesInstall(t *testing.T) string {
	dir := t.TempDir()
	r := templates.Record{Installs: map[string]templates.Install{
		"sales": {Template: "acme/sales", Version: "1.0.0", Commit: "abc1234", Parts: templates.Parts{Apps: []string{"a.html"}, Modeling: true, Data: true},
			Files: map[string]templates.InstalledFile{
				"apps/sales/a.html":       {Hash: templates.Hash([]byte(appA)), App: "apps/a.html"},
				"models/orders.model.aml": {Hash: templates.Hash([]byte(model)), Objects: []string{"model orders"}},
				"example-data/s.duckdb":   {Hash: templates.Hash(nil), DataSource: "s"},
			}},
	}}
	if err := templates.Write(dir, r); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "apps/sales/a.html", appA)
	write(t, dir, "models/orders.model.aml", model)
	return dir
}

func messages(reports []anfranode.ValidationReport) string {
	var msgs []string
	for _, r := range reports {
		msgs = append(msgs, r.Severity+": "+r.Message)
	}
	return strings.Join(msgs, "\n")
}

// validate reports moved files and leaves the record as it is: it only
// reads, and add, map and remove record the new paths.
func TestTemplateReportsMovedFilesWithoutWritingTheRecord(t *testing.T) {
	dir := salesInstall(t)
	if got := templateReports(dir, nil); len(got) != 0 {
		t.Fatalf("an install in place: %s", messages(got))
	}
	before, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(templates.RecordFile)))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "apps", "sales", "a.html"), filepath.Join(dir, "apps", "my-a.html")); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "models/sales/orders.model.aml", "// ours\n"+model)
	if err := os.Remove(filepath.Join(dir, "models", "orders.model.aml")); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		reports := templateReports(dir, nil)
		got := messages(reports)
		if len(reports) != 2 || !strings.Contains(got, "info: ") || !strings.Contains(got, "apps/sales/a.html") || !strings.Contains(got, "apps/my-a.html") || !strings.Contains(got, "models/sales/orders.model.aml") {
			t.Errorf("reports:\n%s", got)
		}
	}
	after, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(templates.RecordFile)))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Errorf("validate wrote the record:\n%s", after)
	}
}

func readInstall(t *testing.T, dir string) templates.Install {
	t.Helper()
	r, err := templates.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	return r.Installs["sales"]
}

func TestTemplateReportsWarnOnCopiesAndRenamedModels(t *testing.T) {
	dir := salesInstall(t)
	write(t, dir, "apps/copy.html", appA)
	write(t, dir, "models/orders.model.aml", "Model sales_orders {\n}\n")

	reports := templateReports(dir, nil)
	got := messages(reports)
	if len(reports) != 2 || strings.Contains(got, "info: ") ||
		!strings.Contains(got, "apps/copy.html and apps/sales/a.html") || !strings.Contains(got, "models/orders.model.aml") {
		t.Errorf("reports:\n%s", got)
	}
	if len(readInstall(t, dir).Files) != 3 {
		t.Errorf("validate dropped a file: %+v", readInstall(t, dir).Files)
	}
	if got := templateReports(dir, []string{"models"}); len(got) != 1 {
		t.Errorf("a glob that selects the model: %s", messages(got))
	}
}

func TestTemplateReportsOnAnUnreadableRecord(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, templates.RecordFile, "installs: [x]\n")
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

// An app of a template without modeling lists the datasets the user picked.
// validate hints at the repo's datasets it doesn't list, without failing.
func TestTemplateReportsHintAtDatasetsAnAppsOnlyInstallDoesntList(t *testing.T) {
	dir := t.TempDir()
	const app = `<head><meta name="anfra-template" content="catalog/apps/catalog.html"><meta name="anfra-datasets" content="sales"></head>`
	r := templates.Record{Installs: map[string]templates.Install{
		"catalog": {Template: "acme/catalog", Version: "1.0.0", Commit: "abc1234", Parts: templates.Parts{Apps: []string{"catalog.html"}},
			Mapping: templates.Mapping{Listed: []string{"sales"}},
			Files:   map[string]templates.InstalledFile{"apps/catalog/catalog.html": {Hash: templates.Hash([]byte(app)), App: "apps/catalog.html"}}},
	}}
	if err := templates.Write(dir, r); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "apps/catalog/catalog.html", app)
	write(t, dir, "datasets/sales.dataset.aml", "Dataset sales {\n}\n")
	if got := templateReports(dir, nil); len(got) != 0 {
		t.Fatalf("an app listing every dataset: %s", messages(got))
	}

	write(t, dir, "datasets/hr.dataset.aml", "Dataset hr {\n}\n")
	write(t, dir, "datasets/finance.dataset.aml", "Dataset finance {\n}\n")
	got := messages(templateReports(dir, nil))
	if want := "info: apps/catalog/catalog.html doesn't list 2 of the repo's datasets, finance and hr, so it can't use them. `anfra template map catalog --datasets all` lists every dataset."; got != want {
		t.Errorf("reports:\n%s\nwant:\n%s", got, want)
	}
}
