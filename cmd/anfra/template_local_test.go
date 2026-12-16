package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// localMappingFlags map the published fixture's ecommerce-overview onto
// testdata/templates/repo.
var localMappingFlags = []string{
	"--dataset", "ecommerce=sales", "--dataset", "ecommerce_refunds=refunds",
	"--field", "ecommerce_orders.created_at=orders.placed_at",
	"--field", "ecommerce_orders.status=orders.status",
	"--field", "revenue=net_revenue",
	"--field", "total_orders=orders_count",
	"--field", "ecommerce_returns.reason=returns.cause",
	"--field", "ecommerce_returns.amount=returns.amount",
	"--value", "ecommerce_orders.status:completed=delivered",
}

// localTemplate is the published fixture's ecommerce-overview, with its
// data, in a templates repo as its author has it on disk, and a copy of the
// repo at from, the test's working directory, to add it into.
func localTemplate(t *testing.T, from string) (string, string) {
	t.Helper()
	if from != "" {
		var err error
		if from, err = filepath.Abs(from); err != nil {
			t.Fatal(err)
		}
	}
	repo := publishedRepo(t)
	fillTemplateData(t, repo)
	dir := t.TempDir()
	if from != "" {
		if err := os.CopyFS(dir, os.DirFS(from)); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	return filepath.Join(repo, overview), dir
}

func TestTemplateAddMapsAFolderOnDisk(t *testing.T) {
	tpl, dir := localTemplate(t, "testdata/templates/repo")
	rel, err := filepath.Rel(dir, tpl)
	if err != nil {
		t.Fatal(err)
	}
	const folder = "apps/" + overview
	if _, stderr, code := anfra(t, append([]string{"template", "add", rel}, localMappingFlags...)...); code != 0 {
		t.Fatalf("add %s failed: %s", rel, stderr)
	}
	app := readFile(t, dir, folder+"/overview.html")
	for _, want := range []string{"Anfra.dataset('sales')", "orders.placed_at | month()", "orders.status == 'delivered'"} {
		if !strings.Contains(app, want) {
			t.Errorf("overview.html has no %s:\n%s", want, app)
		}
	}
	in := readRecord(t, dir).Installs[folder]
	if in.Template != tpl || in.Version != "" || in.Commit != "" {
		t.Errorf("install %+v, want the template %s with no version or commit", in, tpl)
	}
	if record := readFile(t, dir, ".anfra/templates.yml"); strings.Contains(record, "version:") || strings.Contains(record, "commit:") {
		t.Errorf("the record notes a version or a commit:\n%s", record)
	}

	edit(t, filepath.Join(rel, "apps", "overview.html"), "<h1>", "<h1>Shop ")
	if _, stderr, code := anfra(t, "template", "map", folder, "--field", "revenue=sum(orders.amount)"); code != 0 {
		t.Fatalf("map failed: %s", stderr)
	}
	app = readFile(t, dir, folder+"/overview.html")
	if !strings.Contains(app, "(sum(orders.amount))") || !strings.Contains(app, "<h1>Shop ") {
		t.Errorf("overview.html after map isn't the folder's, re-mapped:\n%s", app)
	}

	moved := tpl + "-moved"
	if err := os.Rename(tpl, moved); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := anfra(t, "template", "map", folder, "--field", "revenue=net_revenue"); code == 0 || !strings.Contains(stderr, tpl) {
		t.Errorf("map of a template whose folder is gone exited %d: %s", code, stderr)
	}
	if err := os.Rename(moved, tpl); err != nil {
		t.Fatal(err)
	}

	if _, stderr, code := anfra(t, "template", "remove", folder); code != 0 {
		t.Fatalf("remove failed: %s", stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, folder)); err == nil || len(readRecord(t, dir).Installs) != 0 {
		t.Errorf("remove left the install: %v", err)
	}
}

func TestTemplateAddInstallsTheStackOfAFolderOnDisk(t *testing.T) {
	tpl, dir := localTemplate(t, "")
	if _, err := initRepo(t.Context(), dir, initOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := anfra(t, "template", "add", tpl, "--modeling", "--data"); code != 0 {
		t.Fatalf("add --modeling --data failed: %s", stderr)
	}
	for _, p := range []string{"models/ecommerce/orders.model.aml", "datasets/ecommerce/ecommerce.dataset.aml", "example-data/ecommerce.duckdb"} {
		want, err := os.ReadFile(filepath.Join(tpl, filepath.FromSlash(p))) //nolint:gosec // G304: the test's own template
		if err != nil {
			t.Fatal(err)
		}
		if readFile(t, dir, p) != string(want) {
			t.Errorf("%s isn't the template's", p)
		}
	}
	for _, p := range []string{".anfra/data_sources.yml", ".anfra/data_sources.yml.example"} {
		if got := readFile(t, dir, p); !strings.Contains(got, "  ecommerce:") {
			t.Errorf("%s has no ecommerce data source:\n%s", p, got)
		}
	}
	if in := readRecord(t, dir).Installs["apps/"+overview]; in.Template != tpl || !in.Parts.Modeling || !in.Parts.Data {
		t.Errorf("install %+v", in)
	}
}

func TestTemplateAddRefusesAFolderWithOnlyTheExampleDataSource(t *testing.T) {
	tpl, dir := localTemplate(t, "")
	if _, err := initRepo(t.Context(), dir, initOptions{}); err != nil {
		t.Fatal(err)
	}
	sources := filepath.Join(tpl, ".anfra", "data_sources.yml")
	if err := os.Rename(sources, sources+".example"); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := anfra(t, "template", "add", tpl, "--modeling", "--data")
	if code == 0 || !strings.Contains(stderr, "rename it to data_sources.yml") {
		t.Fatalf("add of data with only the example data source exited %d: %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "example-data", "ecommerce.duckdb")); err == nil {
		t.Error("add installed the data")
	}
}

func TestTemplateAddExpandsOnlyYourHomeFolder(t *testing.T) {
	tpl, dir := localTemplate(t, "")
	if _, err := initRepo(t.Context(), dir, initOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Dir(tpl))
	if _, stderr, code := anfra(t, "template", "add", "~nobody/"+overview, "--modeling", "--data"); code == 0 || !strings.Contains(stderr, "~nobody") {
		t.Errorf("add of ~nobody/%s exited %d: %s", overview, code, stderr)
	}
	_, stderr, code := anfra(t, "template", "add", "~/"+overview, "--modeling", "--data")
	if code != 0 {
		t.Fatalf("add of ~/%s failed: %s", overview, stderr)
	}
	if in := readRecord(t, dir).Installs["apps/"+overview]; in.Template != tpl {
		t.Errorf("install %+v, want the template %s", in, tpl)
	}
	if !strings.Contains(stderr, "development install") || !strings.Contains(stderr, tpl) {
		t.Errorf("add doesn't warn that only this machine has %s: %s", tpl, stderr)
	}
}
