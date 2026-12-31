package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"image/png"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/repoformat"
	"github.com/holistics/anfra/shared/templates"
)

func TestTemplateNewRefusesOutsideATemplatesRepo(t *testing.T) {
	t.Chdir(t.TempDir())
	_, stderr, code := anfra(t, "template", "new", "shop")
	if code == 0 {
		t.Fatal("new made a template outside a templates repo")
	}
	if !strings.Contains(stderr, "anfra template init") {
		t.Errorf("new doesn't say to run init: %s", stderr)
	}
	if _, err := os.Stat("shop"); !os.IsNotExist(err) {
		t.Errorf("new wrote shop/ (%v)", err)
	}
}

func TestTemplateNewStartsATemplateCheckAsksAnAppOf(t *testing.T) {
	repo := publishedRepo(t)
	gitIn(t, repo, "init", "-q", "-b", "main")
	gitIn(t, repo, "remote", "add", "origin", "https://github.com/acme/anfra-templates.git")
	if _, stderr, code := anfra(t, "template", "new", "retail/shop-floor"); code != 0 {
		t.Fatalf("new failed: %s", stderr)
	}
	var m templates.Manifest
	if err := jsonkit.Unmarshal([]byte(readFile(t, repo, "retail/shop-floor/anfra-template.json")), &m); err != nil {
		t.Fatal(err)
	}
	if m.Title != "Shop Floor" || m.Version != "0.0.0" || len(m.Apps) != 0 {
		t.Errorf("manifest %+v", m)
	}
	img, err := png.Decode(bytes.NewReader([]byte(readFile(t, repo, "retail/shop-floor/preview.png"))))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 2*b.Dy() {
		t.Errorf("preview.png is %v, not 2:1", b)
	}
	if info, err := os.Stat(filepath.Join(repo, "retail/shop-floor/apps")); err != nil || !info.IsDir() {
		t.Errorf("no apps/ (%v)", err)
	}
	var featured []string
	if err := jsonkit.Unmarshal([]byte(readFile(t, repo, "featured.json")), &featured); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(featured, []string{"acme/anfra-templates/ecommerce-overview", "acme/anfra-templates/metric-catalog", "acme/anfra-templates/retail/shop-floor"}) {
		t.Errorf("featured.json is %v", featured)
	}

	problems := checkProblems(t, "retail/shop-floor")
	if !slices.ContainsFunc(problems, func(f templates.Finding) bool {
		return f.File == "retail/shop-floor/apps" && strings.Contains(f.Message, "Add an app under apps/")
	}) {
		t.Errorf("check doesn't ask for an app: %+v", problems)
	}

	if _, stderr, code := anfra(t, "template", "new", "retail/shop-floor"); code == 0 || !strings.Contains(stderr, "exists") {
		t.Errorf("new over a folder that exists: exit %d, %s", code, stderr)
	}
}

// serveSampleProject stands in for the sample project's archive on GitHub:
// the modeling in the folder sample, with a few rows of data written
// through a repo of its own, which needs canal-query.
func serveSampleProject(t *testing.T, sample string) {
	t.Helper()
	if os.Getenv("ANFRA_CANAL_BIN") == "" && os.Getenv("ANFRA_CANAL_QUERY_BIN") == "" {
		t.Skip("set ANFRA_CANAL_BIN to write the sample's data")
	}
	back, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	scratch := t.TempDir()
	write(t, filepath.Join(scratch, ".anfra", "data_sources.yml"), "data_sources:\n  ecommerce:\n    type: duckdb\n    connection:\n      path: "+filepath.ToSlash(scratch)+"/ecommerce.duckdb\n")
	t.Chdir(scratch)
	for _, sql := range []string{
		"create schema public",
		"create table public.customers as select * from (values (1, 'Ann', 'ann@example.com', 'France', 'FR', date '2024-01-01'), (2, 'Bo', 'bo@example.com', 'Japan', 'JP', date '2024-02-01')) t(id, name, email, country, country_code, created_at)",
		"create table public.countries as select * from (values ('France', 'FR', 'Europe', 1, 46.0, 2.0, 1000.0), ('Japan', 'JP', 'Asia', 9, 36.0, 138.0, 2000.0)) t(name, code, region, utc_offset, latitude, longitude, monthly_target)",
		"create table public.orders as select * from (values (1, 1, 'completed', date '2024-03-01', 0, timestamp '2024-03-01 10:00:00'), (2, 2, 'completed', date '2024-03-02', 10, timestamp '2024-03-02 11:00:00')) t(id, customer_id, status, ordered_at, discount_pct, ordered_ts)",
		"create table public.products as select * from (values (1, 'Mug', 'Kitchen', 12.0, 'Cups', 'Acme'), (2, 'Lamp', 'Home', 40.0, 'Lights', 'Lumo')) t(id, name, category, price, subcategory, brand)",
		"create table public.order_items as select * from (values (1, 1, 1, 2), (2, 2, 2, 1)) t(id, order_id, product_id, quantity)",
		"create table public.sessions as select * from (values (1, timestamp '2024-03-01 09:00:00', 'France', 'search', 5, 1)) t(id, started_at, country, channel, reached_step, order_id)",
		"checkpoint",
	} {
		if _, stderr, code := anfra(t, "query", "--lang", "sql", "--data-source", "ecommerce", sql); code != 0 {
			t.Fatalf("write the sample's data: %s", stderr)
		}
	}
	t.Chdir(back)

	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	add := func(name string, content []byte) {
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "anfra-sample-ecommerce-main/" + name, Mode: 0o644, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	root := os.DirFS(sample)
	err = fs.WalkDir(root, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := fs.ReadFile(root, p)
		add(p, content)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(scratch, "ecommerce.duckdb")) //nolint:gosec // G304: the test's own file
	if err != nil {
		t.Fatal(err)
	}
	add(sampleData, data)
	add("apps/ecommerce/overview.html", []byte("<html>the sample's own dashboard</html>\n"))
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	serveSample(t, http.StatusOK, b.Bytes())
}

func TestTemplateNewExampleRunsAsItIs(t *testing.T) {
	sample, err := filepath.Abs("testdata/templates/sample")
	if err != nil {
		t.Fatal(err)
	}
	publishedRepo(t)
	repo := t.TempDir()
	if _, stderr, code := anfra(t, "template", "init", repo); code != 0 {
		t.Fatalf("init failed: %s", stderr)
	}
	t.Chdir(repo)
	serveSampleProject(t, sample)
	if _, stderr, code := anfra(t, "template", "new", "shop", "--example"); code != 0 {
		t.Fatalf("new --example failed: %s", stderr)
	}
	if strings.Contains(readFile(t, repo, "shop/apps/overview.html"), "the sample's own dashboard") {
		t.Error("new --example took the sample's dashboard, which has no app declaration")
	}
	if problems := checkProblems(t, "shop"); len(problems) > 0 {
		t.Fatalf("check fails on new --example: %+v", problems)
	}
	// Each query of the dashboard's app declaration answers in the
	// template's folder, as anfra serve runs them.
	decl, issues := repoformat.ReadAppDeclaration([]byte(readFile(t, repo, "shop/apps/overview.html")))
	if decl == nil || len(issues) > 0 || len(decl.Queries) == 0 {
		t.Fatalf("the dashboard's app declaration: %v", issues)
	}
	t.Chdir(filepath.Join(repo, "shop"))
	for name, q := range decl.Queries {
		stdout, stderr, code := anfra(t, "query", "-d", q.Dataset, "--json", q.AQL)
		if code != 0 {
			t.Fatalf("the query %s failed: %s", name, stderr)
		}
		if name == "byCategory" && (!strings.Contains(stdout, "Kitchen") || !strings.Contains(stdout, "24")) {
			t.Errorf("the query %s answered %s", name, stdout)
		}
	}
}

func TestTemplateNewRefusesAFolderThatCantBeReleased(t *testing.T) {
	repo := t.TempDir()
	write(t, filepath.Join(repo, "featured.json"), "[]\n")
	t.Chdir(repo)
	_, stderr, code := anfra(t, "template", "new", "café overview")
	if code == 0 {
		t.Fatal("new made a template no tag could release")
	}
	if !strings.Contains(stderr, "letters, digits") {
		t.Errorf("new doesn't say which names release: %s", stderr)
	}
	if _, err := os.Stat("café overview"); !os.IsNotExist(err) {
		t.Errorf("new wrote the folder (%v)", err)
	}
}

func TestTemplateTitleKeepsNonASCIILetters(t *testing.T) {
	if got := templateTitle("über_ürün-özeti"); got != "Über Ürün Özeti" {
		t.Errorf("the title is %q", got)
	}
}

// new --example's declarative dashboard is a copy kept by hand beside the live
// sample it is installed with, so a field the sample renames fails here.
// It downloads the sample from GitHub, so it runs only with
// ANFRA_TEST_LIVE_SAMPLE set.
func TestTemplateNewExamplePassesCheckOnTheLiveSample(t *testing.T) {
	if os.Getenv("ANFRA_TEST_LIVE_SAMPLE") == "" {
		t.Skip("set ANFRA_TEST_LIVE_SAMPLE=1 to download the live sample from GitHub")
	}
	publishedRepo(t)
	repo := t.TempDir()
	if _, stderr, code := anfra(t, "template", "init", repo); code != 0 {
		t.Fatalf("init failed: %s", stderr)
	}
	t.Chdir(repo)
	if _, stderr, code := anfra(t, "template", "new", "shop", "--example"); code != 0 {
		t.Fatalf("new --example failed: %s", stderr)
	}
	if problems := checkProblems(t, "shop"); len(problems) > 0 {
		t.Fatalf("check fails on new --example with the live sample: %+v", problems)
	}
}
